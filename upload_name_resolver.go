package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

const snapshotVersion = 1

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示名字、扩展名或快照参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrEmptyExt 表示归一之后拿不到扩展名。
	ErrEmptyExt = errors.New("empty extension")
	// ErrExtNotAllowed 表示扩展名不在白名单里。
	ErrExtNotAllowed = errors.New("extension not allowed")
	// ErrTypeMismatch 表示扩展名与头部字节嗅探出的类型不一致。
	ErrTypeMismatch = errors.New("type mismatch")
	// ErrUnsupportedType 表示头部字节认不出真实类型。
	ErrUnsupportedType = errors.New("unsupported type")
)

// NameInfo 是一次名字归一的结果。
type NameInfo struct {
	Original string
	Base     string
	Stream   string
	Stem     string
	Ext      string
	Allowed  bool
}

// NameState 是可持久化的白名单与计数。
type NameState struct {
	Version    int
	Allow      []string
	Resolved   int
	Rejected   int
	Mismatched int
}

// NameStats 汇总解析、拒绝与类型不一致的计数。
type NameStats struct {
	Resolved   int
	Rejected   int
	Mismatched int
	AllowCount int
}

// UploadName 在落盘之前判定上传名字与内容类型。
type UploadName struct {
	mu         sync.Mutex
	allow      map[string]bool
	resolved   int
	rejected   int
	mismatched int
}

// normalizeAllowExt 把白名单条目或 Allow 入参归一为小写扩展名：
// 去掉两端空白与前导点，再转小写；空串或含字母数字以外字符时返回 false。
func normalizeAllowExt(raw string) (string, bool) {
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "."))
	if ext == "" {
		return "", false
	}
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return "", false
		}
	}
	return ext, true
}

// normalizeName 按固定流水线归一上传名字：先取路径分隔符后的最后一段，
// 再切掉 "::" 引导的数据流后缀，然后剥掉尾部的点与空白，
// 最后取最后一个点之后的片段并转小写作为扩展名。
func normalizeName(name string) (base, stream, stem, ext string, err error) {
	if name == "" {
		return "", "", "", "", ErrInvalidInput
	}

	base = name
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.Index(base, "::"); i >= 0 {
		stream = base[i+2:]
		base = base[:i]
	}
	base = strings.TrimRight(base, ". \t\r\n")
	if base == "" {
		return "", stream, "", "", ErrInvalidInput
	}

	dot := strings.LastIndex(base, ".")
	if dot < 0 || dot == len(base)-1 {
		return base, stream, base, "", ErrEmptyExt
	}

	ext = strings.ToLower(base[dot+1:])
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return base, stream, base[:dot], "", ErrInvalidInput
		}
	}
	return base, stream, base[:dot], ext, nil
}

// sameSniffKind 把互为别名的扩展名归并到同一种嗅探类型。
func sameSniffKind(nameExt, sniffed string) bool {
	switch nameExt {
	case "jpeg":
		nameExt = "jpg"
	case "htm":
		nameExt = "html"
	}
	return nameExt == sniffed
}

// NewResolver 用小写扩展名清单创建解析器。
func NewResolver(allow []string) *UploadName {
	u := &UploadName{allow: make(map[string]bool, len(allow))}
	for _, entry := range allow {
		if ext, ok := normalizeAllowExt(entry); ok {
			u.allow[ext] = true
		}
	}
	return u
}

// resolveLocked 在同一临界区内完成归一、白名单判定与计数。
// 调用方必须已经持有 u.mu。
func (u *UploadName) resolveLocked(name string) (NameInfo, error) {
	base, stream, stem, ext, err := normalizeName(name)
	info := NameInfo{
		Original: name,
		Base:     base,
		Stream:   stream,
		Stem:     stem,
		Ext:      ext,
	}
	if err != nil {
		u.rejected++
		return info, err
	}

	info.Allowed = u.allow[ext]
	if !info.Allowed {
		u.rejected++
		return info, ErrExtNotAllowed
	}

	u.resolved++
	return info, nil
}

// Resolve 归一文件名并核对白名单。
func (u *UploadName) Resolve(name string) (NameInfo, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.resolveLocked(name)
}

// Ext 只返回归一后的扩展名；归一失败返回空串，不改变任何计数。
func (u *UploadName) Ext(name string) string {
	_, _, _, ext, err := normalizeName(name)
	if err != nil {
		return ""
	}
	return ext
}

// Stem 只返回归一后的主干；归一失败返回空串，不改变任何计数。
func (u *UploadName) Stem(name string) string {
	_, _, stem, _, err := normalizeName(name)
	if err != nil {
		return ""
	}
	return stem
}

// Sniff 按头部字节嗅探真实类型。
func (u *UploadName) Sniff(head []byte) (string, error) {
	if len(head) == 0 {
		return "", ErrInvalidInput
	}

	if len(head) >= 8 && head[0] == 0x89 && head[1] == 'P' && head[2] == 'N' && head[3] == 'G' &&
		head[4] == 0x0D && head[5] == 0x0A && head[6] == 0x1A && head[7] == 0x0A {
		return "png", nil
	}
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return "jpg", nil
	}
	if len(head) >= 6 {
		switch string(head[:6]) {
		case "GIF87a", "GIF89a":
			return "gif", nil
		}
	}
	if len(head) >= 4 && head[0] == 'P' && head[1] == 'K' && head[2] == 0x03 && head[3] == 0x04 {
		return "zip", nil
	}

	lowerHead := strings.ToLower(strings.TrimSpace(string(head)))
	for _, prefix := range []string{"<script", "<!doctype html", "<html", "<body", "<iframe"} {
		if strings.HasPrefix(lowerHead, prefix) {
			return "html", nil
		}
	}
	return "", ErrUnsupportedType
}

// CrossCheck 把名字的扩展名与头部字节嗅探出的类型合起来判定。
func (u *UploadName) CrossCheck(name string, head []byte) error {
	u.mu.Lock()
	defer u.mu.Unlock()

	info, err := u.resolveLocked(name)
	if err != nil {
		return err
	}

	kind, err := u.Sniff(head)
	if err != nil {
		return err
	}
	if !sameSniffKind(info.Ext, kind) {
		u.mismatched++
		return ErrTypeMismatch
	}
	return nil
}

// Allow 追加一条白名单扩展名，重复登记幂等。
func (u *UploadName) Allow(ext string) error {
	norm, ok := normalizeAllowExt(ext)
	if !ok {
		return ErrInvalidInput
	}
	u.mu.Lock()
	u.allow[norm] = true
	u.mu.Unlock()
	return nil
}

// Snapshot 导出排序后的白名单与三项计数。
func (u *UploadName) Snapshot() (NameState, error) {
	u.mu.Lock()
	defer u.mu.Unlock()

	allow := make([]string, 0, len(u.allow))
	for ext := range u.allow {
		allow = append(allow, ext)
	}
	sort.Strings(allow)
	return NameState{
		Version:    snapshotVersion,
		Allow:      allow,
		Resolved:   u.resolved,
		Rejected:   u.rejected,
		Mismatched: u.mismatched,
	}, nil
}

// Restore 从同一份快照整体恢复白名单与三项计数；版本不符返回 ErrInvalidInput。
func (u *UploadName) Restore(snapshot NameState) error {
	if snapshot.Version != snapshotVersion {
		return ErrInvalidInput
	}

	nextAllow := make(map[string]bool, len(snapshot.Allow))
	for _, entry := range snapshot.Allow {
		if ext, ok := normalizeAllowExt(entry); ok {
			nextAllow[ext] = true
		}
	}

	u.mu.Lock()
	u.allow = nextAllow
	u.resolved = snapshot.Resolved
	u.rejected = snapshot.Rejected
	u.mismatched = snapshot.Mismatched
	u.mu.Unlock()
	return nil
}

// Stats 返回解析、拒绝与类型不一致的计数以及当前白名单条数。
func (u *UploadName) Stats() NameStats {
	u.mu.Lock()
	defer u.mu.Unlock()
	return NameStats{
		Resolved:   u.resolved,
		Rejected:   u.rejected,
		Mismatched: u.mismatched,
		AllowCount: len(u.allow),
	}
}
