package task

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrEmptyInstance 表示模板单元的实例段为空。
	ErrEmptyInstance = errors.New("empty template instance")
	// ErrNotFound 表示所有搜索目录都没有命中。
	ErrNotFound = errors.New("unit not found")
	// ErrDuplicateFile 表示同一路径被重复登记。
	ErrDuplicateFile = errors.New("file already registered")
	// ErrUnknownFile 表示要移除的路径没有登记过。
	ErrUnknownFile = errors.New("unknown file")
	// ErrEscapedName 表示名字里的转义序列不完整或不合规。
	ErrEscapedName = errors.New("invalid escaped name")
)

var defaultSearchDirs = []string{
	"/etc/systemd/system",
	"/run/systemd/system",
	"/usr/lib/systemd/system",
}

// ResolveConfig 保存搜索目录顺序与轨迹上限。
type ResolveConfig struct {
	SearchDirs []string
	MaxTrace   int
}

// ResolvedUnit 是一次解析命中的结果。
type ResolvedUnit struct {
	UnitName     string
	FilePath     string
	Instance     string
	FromTemplate bool
	Masked       bool
}

// Candidate 是解析过程中探查过的一个候选文件。
type Candidate struct {
	Path     string
	UnitName string
	Exact    bool
	Exists   bool
	Masked   bool
}

// ResolveStats 汇总登记与解析计数。
type ResolveStats struct {
	Files        int
	Resolves     int
	MaskedHits   int
	NotFound     int
	TemplateHits int
}

type registeredFile struct {
	masked bool
}

// UnitNameResolution 负责请求名到磁盘单元文件的名字解析。
type UnitNameResolution struct {
	mu         sync.Mutex
	cfg        ResolveConfig
	searchDirs []string
	files      map[string]registeredFile
	stats      ResolveStats
}

// NewUnitNameResolution 创建一个解析器。
func NewUnitNameResolution(cfg ResolveConfig) *UnitNameResolution {
	dirs := cfg.SearchDirs
	if len(dirs) == 0 {
		dirs = defaultSearchDirs
	}

	searchDirs := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		searchDirs = append(searchDirs, filepath.Clean(dir))
	}

	return &UnitNameResolution{
		cfg:        ResolveConfig{SearchDirs: append([]string(nil), searchDirs...), MaxTrace: cfg.MaxTrace},
		searchDirs: searchDirs,
		files:      make(map[string]registeredFile),
	}
}

// SearchDirs 返回生效的搜索目录顺序。
func (r *UnitNameResolution) SearchDirs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]string(nil), r.searchDirs...)
}

// AddUnit 登记一个普通单元文件。
func (r *UnitNameResolution) AddUnit(path string) error {
	return r.addFile(path, false)
}

// AddMask 登记一个指向 /dev/null 的 mask。
func (r *UnitNameResolution) AddMask(path string) error {
	return r.addFile(path, true)
}

func (r *UnitNameResolution) addFile(path string, masked bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	clean, ok := r.registeredPath(path)
	if !ok {
		return ErrInvalidInput
	}
	if _, exists := r.files[clean]; exists {
		return ErrDuplicateFile
	}

	r.files[clean] = registeredFile{masked: masked}
	return nil
}

// RemoveFile 注销一个已登记路径。
func (r *UnitNameResolution) RemoveFile(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if path == "" {
		return ErrUnknownFile
	}
	clean := filepath.Clean(path)
	if _, exists := r.files[clean]; !exists {
		return ErrUnknownFile
	}

	delete(r.files, clean)
	return nil
}

// EncodeName 把单元名转换成磁盘文件名。
func (r *UnitNameResolution) EncodeName(name string) (string, error) {
	var encoded strings.Builder
	encoded.Grow(len(name))

	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '/':
			encoded.WriteByte('-')
		case isPreservedNameByte(c):
			encoded.WriteByte(c)
		default:
			const hex = "0123456789abcdef"
			encoded.WriteString(`\x`)
			encoded.WriteByte(hex[c>>4])
			encoded.WriteByte(hex[c&0x0f])
		}
	}

	return encoded.String(), nil
}

// DecodeName 把磁盘文件名还原成单元名。
func (r *UnitNameResolution) DecodeName(name string) (string, error) {
	var decoded strings.Builder
	decoded.Grow(len(name))

	for i := 0; i < len(name); {
		c := name[i]
		switch c {
		case '-':
			decoded.WriteByte('/')
			i++
		case '\\':
			value, next, ok := decodeEscape(name, i)
			if !ok {
				return "", ErrEscapedName
			}
			decoded.WriteByte(value)
			i = next
		default:
			decoded.WriteByte(c)
			i++
		}
	}

	return decoded.String(), nil
}

// Resolve 解析一个请求名。
func (r *UnitNameResolution) Resolve(request string) (ResolvedUnit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	resolved, err := r.resolve(request, nil, 0)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			r.stats.NotFound++
		}
		return ResolvedUnit{}, err
	}

	r.stats.Resolves++
	if resolved.Masked {
		r.stats.MaskedHits++
	}
	if resolved.FromTemplate {
		r.stats.TemplateHits++
	}

	return resolved, nil
}

// IsMasked 判断一个请求名最终是否命中 mask。
func (r *UnitNameResolution) IsMasked(request string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	resolved, err := r.resolve(request, nil, 0)
	if err != nil {
		return false, err
	}
	return resolved.Masked, nil
}

// Trace 返回解析过程中探查过的候选列表。
func (r *UnitNameResolution) Trace(request string) ([]Candidate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	candidates := make([]Candidate, 0)
	_, err := r.resolve(request, &candidates, r.cfg.MaxTrace)
	return candidates, err
}

// Files 返回已登记路径的字典序切片。
func (r *UnitNameResolution) Files() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	files := make([]string, 0, len(r.files))
	for path := range r.files {
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}

// Stats 返回当前计数快照。
func (r *UnitNameResolution) Stats() ResolveStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := r.stats
	stats.Files = len(r.files)
	return stats
}

func (r *UnitNameResolution) registeredPath(path string) (string, bool) {
	if path == "" || !filepath.IsAbs(path) {
		return "", false
	}

	clean := filepath.Clean(path)
	for _, dir := range r.searchDirs {
		rel, err := filepath.Rel(dir, clean)
		if err != nil || rel == "." || filepath.IsAbs(rel) {
			continue
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return clean, true
	}

	return "", false
}

func (r *UnitNameResolution) resolve(request string, candidates *[]Candidate, maxCandidates int) (ResolvedUnit, error) {
	unitName, instance, templateName, fromTemplate, err := canonicalName(request)
	if err != nil {
		return ResolvedUnit{}, err
	}

	exactEncoding, err := r.EncodeName(unitName)
	if err != nil {
		return ResolvedUnit{}, err
	}

	var templateEncoding string
	if fromTemplate {
		templateEncoding, err = r.EncodeName(templateName)
		if err != nil {
			return ResolvedUnit{}, err
		}
	}

	for _, dir := range r.searchDirs {
		exactPath := filepath.Join(dir, exactEncoding)
		if resolved, hit, err := r.consider(
			candidates, maxCandidates, exactPath, exactEncoding, true,
			unitName, instance, false,
		); hit || err != nil {
			return resolved, err
		}

		if !fromTemplate {
			continue
		}

		templatePath := filepath.Join(dir, templateEncoding)
		if resolved, hit, err := r.consider(
			candidates, maxCandidates, templatePath, templateEncoding, false,
			unitName, instance, true,
		); hit || err != nil {
			return resolved, err
		}
	}

	return ResolvedUnit{}, ErrNotFound
}

func (r *UnitNameResolution) consider(
	candidates *[]Candidate,
	maxCandidates int,
	path string,
	encodedName string,
	exact bool,
	unitName string,
	instance string,
	fromTemplate bool,
) (ResolvedUnit, bool, error) {
	file, exists := r.files[path]
	candidate := Candidate{
		Path:     path,
		UnitName: encodedName,
		Exact:    exact,
		Exists:   exists,
		Masked:   exists && file.masked,
	}

	if candidates != nil && (maxCandidates <= 0 || len(*candidates) < maxCandidates) {
		*candidates = append(*candidates, candidate)
	}

	if !exists {
		return ResolvedUnit{}, false, nil
	}

	return ResolvedUnit{
		UnitName:     unitName,
		FilePath:     path,
		Instance:     instance,
		FromTemplate: fromTemplate,
		Masked:       file.masked,
	}, true, nil
}

func canonicalName(request string) (unitName, instance, templateName string, fromTemplate bool, err error) {
	if request == "" {
		return "", "", "", false, ErrInvalidInput
	}

	unitName, err = unescapeName(request)
	if err != nil {
		return "", "", "", false, err
	}

	at := strings.IndexByte(unitName, '@')
	if at < 0 {
		return unitName, "", "", false, nil
	}

	suffixAt := strings.LastIndexByte(unitName[at+1:], '.')
	if suffixAt >= 0 {
		suffixAt += at + 1
	} else {
		suffixAt = len(unitName)
	}

	instance = unitName[at+1 : suffixAt]
	if instance == "" {
		return "", "", "", false, ErrEmptyInstance
	}

	templateName = unitName[:at+1] + unitName[suffixAt:]
	return unitName, instance, templateName, true, nil
}

func unescapeName(name string) (string, error) {
	var unescaped strings.Builder
	unescaped.Grow(len(name))

	for i := 0; i < len(name); {
		if name[i] != '\\' {
			unescaped.WriteByte(name[i])
			i++
			continue
		}

		value, next, ok := decodeEscape(name, i)
		if !ok {
			return "", ErrEscapedName
		}
		unescaped.WriteByte(value)
		i = next
	}

	return unescaped.String(), nil
}

func decodeEscape(name string, at int) (byte, int, bool) {
	if at+3 >= len(name) || name[at] != '\\' || name[at+1] != 'x' {
		return 0, at, false
	}

	high, ok := hexDigit(name[at+2])
	if !ok {
		return 0, at, false
	}
	low, ok := hexDigit(name[at+3])
	if !ok {
		return 0, at, false
	}

	return high<<4 | low, at + 4, true
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func isPreservedNameByte(c byte) bool {
	return c >= '0' && c <= '9' ||
		c >= 'a' && c <= 'z' ||
		c >= 'A' && c <= 'Z' ||
		c == ':' || c == '_' || c == '.' || c == '@'
}
