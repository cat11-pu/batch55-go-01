package task

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// ErrInvalidInput 表示扫描配置、路径或豁免登记参数不符合约定。
var ErrInvalidInput = errors.New("invalid input")

const (
	snapshotVersion  = 1
	defaultThreshold = 3.5
	defaultCapacity  = 256
	minCandidateLen  = 12
)

// ScanConfig 保存熵阈值与发现表容量。
type ScanConfig struct {
	Threshold float64
	Capacity  int
}

// Finding 是一条凭据发现。
type Finding struct {
	Kind        string
	Value       string
	Fingerprint string
	Entropy     float64
	Occurrences int
	Locations   []string
}

// Progress 记录已登记文件数、已扫描文件数与跳过文件数。
type Progress struct {
	Files   int
	Scanned int
	Skipped int
}

// LedgerState 是可持久化的发现表与扫描进度。
type LedgerState struct {
	Version  int
	Findings []Finding
	Files    map[string]uint64
	Scanned  []string
	Skipped  int
	Exempted int
	Dropped  int
}

// LedgerStats 汇总发现、扫描、豁免与淘汰的计数。
type LedgerStats struct {
	Findings int
	Scanned  int
	Skipped  int
	Exempted int
	Dropped  int
}

// prefixRule 描述一个登记过的凭据前缀及其归属类别。
type prefixRule struct {
	prefix string
	kind   string
}

// registeredPrefixes 是账本唯一认可的前缀登记表，覆盖云厂商、
// 代码托管与协作工具三类；巡检清单中的 sk_live 密钥前缀一并登记。
var registeredPrefixes = []prefixRule{
	// 云厂商
	{prefix: "AKIA", kind: "aws"},
	{prefix: "ASIA", kind: "aws"},
	{prefix: "AGPA", kind: "aws"},
	{prefix: "AIDA", kind: "aws"},
	{prefix: "AROA", kind: "aws"},
	{prefix: "ANPA", kind: "aws"},
	{prefix: "ANVA", kind: "aws"},
	{prefix: "APKA", kind: "aws"},
	{prefix: "AIza", kind: "google"},
	{prefix: "LTAI", kind: "alibaba-cloud"},
	{prefix: "AKID", kind: "tencent-cloud"},
	{prefix: "ocid1.", kind: "oracle-cloud"},
	{prefix: "dop_v1_", kind: "digitalocean"},
	// 代码托管
	{prefix: "ghp_", kind: "github"},
	{prefix: "gho_", kind: "github"},
	{prefix: "ghu_", kind: "github"},
	{prefix: "ghs_", kind: "github"},
	{prefix: "ghr_", kind: "github"},
	{prefix: "github_pat_", kind: "github"},
	{prefix: "glpat-", kind: "gitlab"},
	{prefix: "glrt-", kind: "gitlab"},
	{prefix: "gitee_", kind: "gitee"},
	// 协作工具
	{prefix: "xoxb-", kind: "slack"},
	{prefix: "xoxp-", kind: "slack"},
	{prefix: "xoxa-", kind: "slack"},
	{prefix: "xoxr-", kind: "slack"},
	{prefix: "xoxs-", kind: "slack"},
	{prefix: "ntn_", kind: "notion"},
	{prefix: "cli_", kind: "lark"},
	// 支付密钥（巡检互相矛盾清单中出现的 sk_live 前缀）
	{prefix: "sk_live_", kind: "stripe"},
	{prefix: "sk_test_", kind: "stripe"},
	{prefix: "rk_live_", kind: "stripe"},
	{prefix: "rk_test_", kind: "stripe"},
}

// exemptRule 是一条按路径前缀与值双条件生效的豁免规则。
type exemptRule struct {
	pathPrefix string
	value      string
}

// SecretLedger 扫描仓库里的硬编码凭据并维护跨文件发现表。
type SecretLedger struct {
	mu sync.Mutex

	cfg ScanConfig

	// findings 以指纹为键保存发现表，去重合并与容量淘汰在同一临界区提交。
	findings map[string]*Finding
	// pathFps 记录每个路径当前内容贡献的指纹，用于内容改动后的整路径替换。
	pathFps map[string]map[string]struct{}

	// files 是路径到文件内容指纹的映射，即快照中的文件指纹。
	files map[string]uint64
	// scanned 是已扫描/补记路径的去重集合。
	scanned map[string]struct{}

	// exempts 是已登记的豁免规则集合，重复登记幂等。
	exempts map[exemptRule]struct{}

	skipped  int
	exempted int
	dropped  int
}

// NewLedger 按阈值与容量创建凭据账本；阈值小于等于 0 取 3.5，
// 容量小于等于 0 取 256，二者在账本生命周期内不再变化。
func NewLedger(cfg ScanConfig) *SecretLedger {
	if cfg.Threshold <= 0 {
		cfg.Threshold = defaultThreshold
	}
	if cfg.Capacity <= 0 {
		cfg.Capacity = defaultCapacity
	}
	return &SecretLedger{
		cfg:      cfg,
		findings: make(map[string]*Finding),
		pathFps:  make(map[string]map[string]struct{}),
		files:    make(map[string]uint64),
		scanned:  make(map[string]struct{}),
		exempts:  make(map[exemptRule]struct{}),
	}
}

// Entropy 计算字符串的香农熵，熵按字符出现频率以 2 为底计算。
func (l *SecretLedger) Entropy(s string) float64 {
	return shannonEntropy(s)
}

// ScanFile 扫描一个文件的行内容并返回该文件贡献的发现。
func (l *SecretLedger) ScanFile(path string, lines []string) ([]Finding, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: scan path must not be empty", ErrInvalidInput)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// 同一文件同样内容的重复扫描直接回放既有发现，不新增发现也不改计数。
	contentFP := hashLines(lines)
	if previous, ok := l.files[path]; ok && previous == contentFP {
		return l.findingsForPathLocked(path), nil
	}

	// 登记文件指纹，并把路径计入已扫描集合（幂等）。
	l.files[path] = contentFP
	if _, ok := l.scanned[path]; !ok {
		l.scanned[path] = struct{}{}
	}
	if l.pathFps[path] == nil {
		l.pathFps[path] = make(map[string]struct{})
	}

	// 内容改动重扫：先摘除该路径上一轮的全部旧贡献，旧值随之退出结果。
	l.replacePathLocked(path)

	contributed := make([]Finding, 0)
	seenFingerprints := make(map[string]struct{})
	produced := 0

	for _, line := range lines {
		for _, token := range splitCandidates(line) {
			prefix, kind, recognized := matchPrefix(token)
			if !recognized {
				continue
			}
			// 长度不足 12，或前缀之后没有内容的候选直接跳过。
			if len(token) < minCandidateLen || len(token) == len(prefix) {
				continue
			}
			// 候选值同时过前缀模式与香农熵两个门槛；阈值比较取大于等于。
			entropy := shannonEntropy(token)
			if entropy < l.cfg.Threshold {
				continue
			}
			// 豁免只在路径以登记前缀开头且值完全相等时生效。
			if l.isExemptLocked(path, token) {
				l.exempted++
				continue
			}

			fingerprint := buildFingerprint(prefix, token)
			if _, duplicated := seenFingerprints[fingerprint]; duplicated {
				continue
			}
			seenFingerprints[fingerprint] = struct{}{}

			finding, exists := l.findings[fingerprint]
			if !exists {
				finding = &Finding{
					Kind:        kind,
					Value:       token,
					Fingerprint: fingerprint,
					Entropy:     entropy,
					Locations:   make([]string, 0, 1),
				}
				l.findings[fingerprint] = finding
			}
			finding.Occurrences++
			if !containsPath(finding.Locations, path) {
				finding.Locations = append(finding.Locations, path)
			}
			l.pathFps[path][fingerprint] = struct{}{}

			produced++
			contributed = append(contributed, cloneFinding(finding))
		}
	}

	// 跨文件指纹去重与容量淘汰在同一临界区内一次性提交。
	l.enforceCapacityLocked()

	// 跳过指这一遍扫描没有产出任何新发现。
	if produced == 0 {
		l.skipped++
	}

	return contributed, nil
}

// Allow 登记一条按路径前缀与值双条件生效的豁免；两个参数均不能为空，
// 重复登记幂等。
func (l *SecretLedger) Allow(pathPrefix, value string) error {
	if pathPrefix == "" || value == "" {
		return fmt.Errorf("%w: path prefix and value must not be empty", ErrInvalidInput)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.exempts[exemptRule{pathPrefix: pathPrefix, value: value}] = struct{}{}
	return nil
}

// Findings 返回按熵降序、首次出现路径升序排列的发现副本。
func (l *SecretLedger) Findings() []Finding {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sortedFindingsLocked()
}

// Progress 返回已登记文件数、已扫描文件数与跳过文件数。
func (l *SecretLedger) Progress() (Progress, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return Progress{
		Files:   len(l.files),
		Scanned: len(l.scanned),
		Skipped: l.skipped,
	}, nil
}

// MarkScanned 补记一个已处理路径，重复补记幂等；空路径返回 ErrInvalidInput。
func (l *SecretLedger) MarkScanned(path string) error {
	if path == "" {
		return fmt.Errorf("%w: scanned path must not be empty", ErrInvalidInput)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.scanned[path] = struct{}{}
	return nil
}

// Snapshot 导出版本固定为 1 的发现表、文件指纹、已扫描路径与三项计数。
func (l *SecretLedger) Snapshot() (LedgerState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	findings := l.sortedFindingsLocked()

	files := make(map[string]uint64, len(l.files))
	for path, fingerprint := range l.files {
		files[path] = fingerprint
	}

	scanned := make([]string, 0, len(l.scanned))
	for path := range l.scanned {
		scanned = append(scanned, path)
	}
	sort.Strings(scanned)

	return LedgerState{
		Version:  snapshotVersion,
		Findings: findings,
		Files:    files,
		Scanned:  scanned,
		Skipped:  l.skipped,
		Exempted: l.exempted,
		Dropped:  l.dropped,
	}, nil
}

// Restore 从快照恢复发现表与扫描进度；遇到其他版本返回 ErrInvalidInput。
func (l *SecretLedger) Restore(state LedgerState) error {
	if state.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrInvalidInput, state.Version)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.findings = make(map[string]*Finding, len(state.Findings))
	l.pathFps = make(map[string]map[string]struct{})
	for i := range state.Findings {
		finding := cloneFinding(&state.Findings[i])
		if finding.Fingerprint == "" {
			finding.Fingerprint = fingerprintForValue(finding.Value)
		}
		stored := finding
		l.findings[finding.Fingerprint] = &stored
		for _, path := range finding.Locations {
			if l.pathFps[path] == nil {
				l.pathFps[path] = make(map[string]struct{})
			}
			l.pathFps[path][finding.Fingerprint] = struct{}{}
		}
	}

	l.files = make(map[string]uint64, len(state.Files))
	for path, fingerprint := range state.Files {
		l.files[path] = fingerprint
	}

	l.scanned = make(map[string]struct{}, len(state.Scanned))
	for _, path := range state.Scanned {
		if path != "" {
			l.scanned[path] = struct{}{}
		}
	}

	l.skipped = state.Skipped
	l.exempted = state.Exempted
	l.dropped = state.Dropped
	// 豁免清单属于运行期登记，不包含在版本 1 快照内，重启后由调用方重新 Allow。
	l.exempts = make(map[exemptRule]struct{})

	return nil
}

// Stats 汇总发现数、已扫描数、跳过数、豁免数与淘汰数。
func (l *SecretLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return LedgerStats{
		Findings: len(l.findings),
		Scanned:  len(l.scanned),
		Skipped:  l.skipped,
		Exempted: l.exempted,
		Dropped:  l.dropped,
	}
}

// sortedFindingsLocked 返回按熵降序、首次出现路径升序排列的发现副本。
func (l *SecretLedger) sortedFindingsLocked() []Finding {
	out := make([]Finding, 0, len(l.findings))
	for _, finding := range l.findings {
		out = append(out, cloneFinding(finding))
	}
	sortFindings(out)
	return out
}

// findingsForPathLocked 返回指定路径当前贡献的发现副本。
func (l *SecretLedger) findingsForPathLocked(path string) []Finding {
	out := make([]Finding, 0)
	for _, finding := range l.findings {
		if containsPath(finding.Locations, path) {
			out = append(out, cloneFinding(finding))
		}
	}
	sortFindings(out)
	return out
}

// replacePathLocked 摘除指定路径对所有指纹的旧贡献；当某条发现不再有
// 任何位置时从表中删除。内容替换不属于容量淘汰，不累计 Dropped。
func (l *SecretLedger) replacePathLocked(path string) {
	for fingerprint := range l.pathFps[path] {
		finding, ok := l.findings[fingerprint]
		if !ok {
			continue
		}
		finding.Occurrences--
		finding.Locations = removePath(finding.Locations, path)
		if finding.Occurrences <= 0 || len(finding.Locations) == 0 {
			delete(l.findings, fingerprint)
		}
	}
	l.pathFps[path] = make(map[string]struct{})
}

// enforceCapacityLocked 在表容量超限时按熵保留高的、淘汰低的，
// 并记录淘汰数；整个过程与扫描合并处于同一临界区。
func (l *SecretLedger) enforceCapacityLocked() {
	excess := len(l.findings) - l.cfg.Capacity
	if excess <= 0 {
		return
	}
	ranked := l.sortedFindingsLocked()
	for i := len(ranked) - 1; i >= 0 && excess > 0; i-- {
		delete(l.findings, ranked[i].Fingerprint)
		l.dropped++
		excess--
	}
}

func (l *SecretLedger) isExemptLocked(path, value string) bool {
	for rule := range l.exempts {
		if strings.HasPrefix(path, rule.pathPrefix) && value == rule.value {
			return true
		}
	}
	return false
}

func sortFindings(findings []Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Entropy != findings[j].Entropy {
			return findings[i].Entropy > findings[j].Entropy
		}
		leftPath := firstLocation(findings[i])
		rightPath := firstLocation(findings[j])
		if leftPath != rightPath {
			return leftPath < rightPath
		}
		return findings[i].Fingerprint < findings[j].Fingerprint
	})
}

func firstLocation(finding Finding) string {
	if len(finding.Locations) > 0 {
		return finding.Locations[0]
	}
	return ""
}

func cloneFinding(finding *Finding) Finding {
	copied := *finding
	if finding.Locations != nil {
		copied.Locations = append(make([]string, 0, len(finding.Locations)), finding.Locations...)
	}
	return copied
}

func containsPath(locations []string, path string) bool {
	for _, location := range locations {
		if location == path {
			return true
		}
	}
	return false
}

// removePath 从位置列表中移除指定路径，保持其余路径顺序。
func removePath(locations []string, path string) []string {
	kept := locations[:0]
	for _, location := range locations {
		if location != path {
			kept = append(kept, location)
		}
	}
	return kept
}

// splitCandidates 把一行切成候选串：凭据字符集为字母、数字与 _ - .，
// 空白、引号、赋值符号等其余字符一律作为分隔。
func splitCandidates(line string) []string {
	candidates := make([]string, 0)
	var builder strings.Builder
	flush := func() {
		if builder.Len() > 0 {
			candidates = append(candidates, builder.String())
			builder.Reset()
		}
	}
	for _, r := range line {
		if isCredentialChar(r) {
			builder.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return candidates
}

func isCredentialChar(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z':
		return true
	case r >= 'A' && r <= 'Z':
		return true
	case r >= '0' && r <= '9':
		return true
	case r == '_' || r == '-' || r == '.':
		return true
	default:
		return false
	}
}

// matchPrefix 在登记表中选择最长匹配的登记前缀。
func matchPrefix(token string) (prefix, kind string, ok bool) {
	longest := 0
	for _, rule := range registeredPrefixes {
		if len(rule.prefix) <= longest {
			continue
		}
		if strings.HasPrefix(token, rule.prefix) {
			prefix = rule.prefix
			kind = rule.kind
			ok = true
			longest = len(rule.prefix)
		}
	}
	return prefix, kind, ok
}

// buildFingerprint 用规范化的登记前缀加候选长度构造去重指纹。
func buildFingerprint(prefix, value string) string {
	return prefix + ":len=" + strconv.Itoa(len(value))
}

// fingerprintForValue 为缺少指纹的快照条目按其前缀补算指纹。
func fingerprintForValue(value string) string {
	if prefix, _, recognized := matchPrefix(value); recognized {
		return buildFingerprint(prefix, value)
	}
	return "value:len=" + strconv.Itoa(len(value))
}

// shannonEntropy 按字符出现频率计算香农熵（以 2 为底）。
func shannonEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	counts := make(map[rune]int)
	total := 0
	for _, r := range s {
		counts[r]++
		total++
	}
	entropy := 0.0
	for _, count := range counts {
		probability := float64(count) / float64(total)
		entropy -= probability * math.Log2(probability)
	}
	return entropy
}

// hashLines 计算文件内容指纹（FNV-1a 64），用于同内容重扫幂等判断。
func hashLines(lines []string) uint64 {
	hash := fnv.New64a()
	for index, line := range lines {
		if index > 0 {
			_, _ = hash.Write([]byte{'\n'})
		}
		_, _ = hash.Write([]byte(line))
	}
	return hash.Sum64()
}
