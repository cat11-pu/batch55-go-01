package task

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// SnapshotFormatVersion 是 Snapshot/Restore 识别的策略表快照版本号。
const SnapshotFormatVersion = 1

const (
	versionTLS10 uint16 = 0x0301
	versionTLS13 uint16 = 0x0304
)

// DowngradeSentinel 是客户端支持 TLS 1.3 却被协商到低版本时，
// 随机数尾部必须携带的 8 字节降级哨兵（即 "DOWNGRD\x01"）。
var DowngradeSentinel = []byte{0x44, 0x4f, 0x57, 0x4e, 0x47, 0x52, 0x44, 0x01}

// Explain 拒绝项类别。
const (
	RejectKindVersion = "version"
	RejectKindCipher  = "cipher"
	RejectKindALPN    = "alpn"
)

var (
	// ErrInvalidConfig 表示策略配置缺少必要字段。
	ErrInvalidConfig = errors.New("invalid policy config")
	// ErrInvalidVersion 表示版本号超出可登记范围。
	ErrInvalidVersion = errors.New("invalid version")
	// ErrNoCommonVersion 表示双方没有共同支持的版本。
	ErrNoCommonVersion = errors.New("no common version")
	// ErrNoCommonCipher 表示选定版本下没有共同套件。
	ErrNoCommonCipher = errors.New("no common cipher suite")
	// ErrUnknownVersion 表示版本尚未进入允许列表。
	ErrUnknownVersion = errors.New("unknown version")
	// ErrDuplicateALPN 表示 ALPN 列表里出现重复协议。
	ErrDuplicateALPN = errors.New("duplicate alpn protocol")
	// ErrInvalidALPN 表示 ALPN 协议名为空。
	ErrInvalidALPN = errors.New("invalid alpn protocol")
	// ErrALPNNotNegotiated 表示没有 ALPN 交集且策略不允许回落。
	ErrALPNNotNegotiated = errors.New("alpn not negotiated")
	// ErrDowngradeSentinel 表示按低版本放行却缺少降级哨兵。
	ErrDowngradeSentinel = errors.New("downgrade sentinel missing")
	// ErrInvalidSelection 表示传入的选择结果没有版本号。
	ErrInvalidSelection = errors.New("invalid selection")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// PolicyConfig 是协商策略的静态配置。
type PolicyConfig struct {
	Versions        []uint16
	RequireSentinel bool
	FallbackNoALPN  bool
}

// ClientHello 是客户端报价的摘要。
type ClientHello struct {
	Versions   []uint16
	Suites     []uint16
	ALPN       []string
	RandomTail []byte
}

// Selection 是一次协商的结果。
type Selection struct {
	Version uint16
	Cipher  uint16
	ALPN    string
}

// RejectReason 描述客户端报价里被拒的一项。
type RejectReason struct {
	Kind   string
	Value  string
	Detail string
}

// NegotiationStats 是协商计数。
type NegotiationStats struct {
	Negotiated        int
	Failed            int
	DowngradeRejected int
	ALPNFallback      int
}

// PolicyState 是可持久化的策略表快照。
type PolicyState struct {
	Version         int
	Versions        []uint16
	Ciphers         map[uint16][]uint16
	ALPN            []string
	RequireSentinel bool
	FallbackNoALPN  bool
	Stats           NegotiationStats
}

// NegotiationPolicy 按服务端策略表裁决版本、套件与 ALPN。
type NegotiationPolicy struct {
	mu    sync.RWMutex
	table *policyTable
	stats NegotiationStats
}

// policyTable 是一次发布的策略表；内容发布后不可变，
// 热更新通过深拷贝后整体替换指针完成。
type policyTable struct {
	versions        map[uint16]struct{}
	ciphers         map[uint16][]uint16
	alpn            []string
	requireSentinel bool
	fallbackNoALPN  bool
}

// NewNegotiationPolicy 按配置创建协商策略。
func NewNegotiationPolicy(cfg PolicyConfig) *NegotiationPolicy {
	tbl := &policyTable{
		versions:        make(map[uint16]struct{}),
		ciphers:         make(map[uint16][]uint16),
		alpn:            []string{},
		requireSentinel: cfg.RequireSentinel,
		fallbackNoALPN:  cfg.FallbackNoALPN,
	}
	for _, version := range cfg.Versions {
		if validPolicyVersion(version) {
			tbl.versions[version] = struct{}{}
		}
	}
	return &NegotiationPolicy{table: tbl}
}

// validPolicyVersion 报告版本号是否落在允许登记的 0x0301..0x0304 区间。
func validPolicyVersion(version uint16) bool {
	return version >= versionTLS10 && version <= versionTLS13
}

// currentTable 取出当前已发布的策略表指针；表内容发布后不可变。
func (p *NegotiationPolicy) currentTable() *policyTable {
	p.mu.RLock()
	tbl := p.table
	p.mu.RUnlock()
	return tbl
}

// cloneTable 深拷贝策略表，得到可原地修改的新表。
func cloneTable(src *policyTable) *policyTable {
	dst := &policyTable{
		versions:        make(map[uint16]struct{}, len(src.versions)),
		ciphers:         make(map[uint16][]uint16, len(src.ciphers)),
		alpn:            append([]string(nil), src.alpn...),
		requireSentinel: src.requireSentinel,
		fallbackNoALPN:  src.fallbackNoALPN,
	}
	for version := range src.versions {
		dst.versions[version] = struct{}{}
	}
	for version, suites := range src.ciphers {
		dst.ciphers[version] = append([]uint16(nil), suites...)
	}
	return dst
}

func (p *NegotiationPolicy) addNegotiated() {
	p.mu.Lock()
	p.stats.Negotiated++
	p.mu.Unlock()
}

func (p *NegotiationPolicy) addFailed() {
	p.mu.Lock()
	p.stats.Failed++
	p.mu.Unlock()
}

func (p *NegotiationPolicy) addALPNFallback() {
	p.mu.Lock()
	p.stats.ALPNFallback++
	p.mu.Unlock()
}

func (p *NegotiationPolicy) addDowngradeRejected() {
	p.mu.Lock()
	p.stats.DowngradeRejected++
	p.mu.Unlock()
}

// highestCommonVersion 返回双方版本集合交集中的最高值；与客户端报价顺序无关。
func highestCommonVersion(allowed map[uint16]struct{}, offered []uint16) (uint16, bool) {
	var best uint16
	found := false
	for _, version := range offered {
		if _, ok := allowed[version]; !ok {
			continue
		}
		if !found || version > best {
			best = version
			found = true
		}
	}
	return best, found
}

// highestOfferedVersion 返回客户端报价中的最高版本。
func highestOfferedVersion(offered []uint16) (uint16, bool) {
	var best uint16
	found := false
	for _, version := range offered {
		if !found || version > best {
			best = version
			found = true
		}
	}
	return best, found
}

func containsProtocol(protocols []string, want string) bool {
	for _, protocol := range protocols {
		if protocol == want {
			return true
		}
	}
	return false
}

// hasDowngradeSentinel 报告随机数尾部是否以标准降级哨兵结尾。
func hasDowngradeSentinel(tail []byte) bool {
	if len(tail) < len(DowngradeSentinel) {
		return false
	}
	start := len(tail) - len(DowngradeSentinel)
	return bytes.Equal(tail[start:], DowngradeSentinel)
}

func formatVersion(version uint16) string {
	return fmt.Sprintf("0x%04x", version)
}

// AllowVersion 把一个版本加入允许列表；重复登记保持幂等。
func (p *NegotiationPolicy) AllowVersion(v uint16) error {
	if !validPolicyVersion(v) {
		return ErrInvalidVersion
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	tbl := p.table
	if _, ok := tbl.versions[v]; ok {
		return nil
	}
	next := cloneTable(tbl)
	next.versions[v] = struct{}{}
	p.table = next
	return nil
}

// SetCipherOrder 写入某个版本的套件优先表。
func (p *NegotiationPolicy) SetCipherOrder(v uint16, suites []uint16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	tbl := p.table
	if _, ok := tbl.versions[v]; !ok {
		return ErrUnknownVersion
	}
	next := cloneTable(tbl)
	// 整体替换该版本的优先表，并拷贝入参以免调用方后续改动形成别名。
	next.ciphers[v] = append([]uint16(nil), suites...)
	p.table = next
	return nil
}

// SetALPN 设定服务端 ALPN 优先表。
func (p *NegotiationPolicy) SetALPN(protocols []string) error {
	seen := make(map[string]struct{}, len(protocols))
	for _, protocol := range protocols {
		if protocol == "" {
			return ErrInvalidALPN
		}
		if _, duplicate := seen[protocol]; duplicate {
			return ErrDuplicateALPN
		}
		seen[protocol] = struct{}{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	tbl := p.table
	next := cloneTable(tbl)
	next.alpn = append([]string(nil), protocols...)
	p.table = next
	return nil
}

// Negotiate 从客户端报价中选出唯一的版本、套件与 ALPN。
func (p *NegotiationPolicy) Negotiate(hello ClientHello) (Selection, error) {
	tbl := p.currentTable()

	version, ok := highestCommonVersion(tbl.versions, hello.Versions)
	if !ok {
		p.addFailed()
		return Selection{}, ErrNoCommonVersion
	}

	offeredSuites := make(map[uint16]struct{}, len(hello.Suites))
	for _, suite := range hello.Suites {
		offeredSuites[suite] = struct{}{}
	}

	// 套件只在选定版本的服务端优先表中按服务端顺序挑选。
	var cipher uint16
	cipherFound := false
	for _, serverSuite := range tbl.ciphers[version] {
		if _, offered := offeredSuites[serverSuite]; offered {
			cipher = serverSuite
			cipherFound = true
			break
		}
	}
	if !cipherFound {
		p.addFailed()
		return Selection{}, ErrNoCommonCipher
	}

	selection := Selection{Version: version, Cipher: cipher}

	// ALPN 按服务端优先表在客户端列表中找第一个命中项。
	alpn := ""
	for _, serverProtocol := range tbl.alpn {
		if containsProtocol(hello.ALPN, serverProtocol) {
			alpn = serverProtocol
			break
		}
	}
	if alpn == "" {
		if tbl.fallbackNoALPN {
			p.addALPNFallback()
		} else {
			p.addFailed()
			return Selection{}, ErrALPNNotNegotiated
		}
	} else {
		selection.ALPN = alpn
	}

	p.addNegotiated()
	return selection, nil
}

// CheckDowngrade 校验低版本协商是否带有降级哨兵。
func (p *NegotiationPolicy) CheckDowngrade(hello ClientHello, sel Selection) error {
	if sel.Version == 0 {
		return ErrInvalidSelection
	}
	tbl := p.currentTable()
	clientMax, hasClientVersion := highestOfferedVersion(hello.Versions)
	if !hasClientVersion || clientMax <= sel.Version {
		// 客户端最高版本等于（或不高于）协商版本时不存在降级场景。
		return nil
	}
	if !tbl.requireSentinel {
		return nil
	}
	if !hasDowngradeSentinel(hello.RandomTail) {
		p.addDowngradeRejected()
		return ErrDowngradeSentinel
	}
	return nil
}

// Explain 列出客户端报价里被策略拒绝的版本、套件与协议；只读且不改计数。
func (p *NegotiationPolicy) Explain(hello ClientHello) []RejectReason {
	tbl := p.currentTable()
	reasons := make([]RejectReason, 0)

	for _, version := range hello.Versions {
		if _, allowed := tbl.versions[version]; allowed {
			continue
		}
		reasons = append(reasons, RejectReason{
			Kind:   RejectKindVersion,
			Value:  formatVersion(version),
			Detail: fmt.Sprintf("version %s is not enabled by the server policy", formatVersion(version)),
		})
	}

	contextVersion, hasCommonVersion := highestCommonVersion(tbl.versions, hello.Versions)
	if hasCommonVersion {
		registered := make(map[uint16]struct{}, len(tbl.ciphers[contextVersion]))
		for _, suite := range tbl.ciphers[contextVersion] {
			registered[suite] = struct{}{}
		}
		for _, suite := range hello.Suites {
			if _, ok := registered[suite]; ok {
				continue
			}
			reasons = append(reasons, RejectReason{
				Kind:   RejectKindCipher,
				Value:  fmt.Sprintf("0x%04x", suite),
				Detail: fmt.Sprintf("cipher 0x%04x is not registered in the server cipher order for version %s", suite, formatVersion(contextVersion)),
			})
		}
	} else {
		// 没有共同版本时不存在版本上下文，改用所有已登记表的并集解释套件。
		registeredAny := make(map[uint16]struct{})
		for _, suites := range tbl.ciphers {
			for _, suite := range suites {
				registeredAny[suite] = struct{}{}
			}
		}
		for _, suite := range hello.Suites {
			if _, ok := registeredAny[suite]; ok {
				continue
			}
			reasons = append(reasons, RejectReason{
				Kind:   RejectKindCipher,
				Value:  fmt.Sprintf("0x%04x", suite),
				Detail: fmt.Sprintf("cipher 0x%04x is not registered by any enabled server version", suite),
			})
		}
	}

	serverALPN := make(map[string]struct{}, len(tbl.alpn))
	for _, protocol := range tbl.alpn {
		serverALPN[protocol] = struct{}{}
	}
	for _, protocol := range hello.ALPN {
		if _, ok := serverALPN[protocol]; ok {
			continue
		}
		reasons = append(reasons, RejectReason{
			Kind:   RejectKindALPN,
			Value:  protocol,
			Detail: fmt.Sprintf("alpn protocol %q is not in the server ALPN preference list", protocol),
		})
	}

	return reasons
}

// Snapshot 导出策略表与计数。
func (p *NegotiationPolicy) Snapshot() (PolicyState, error) {
	p.mu.RLock()
	tbl := p.table
	stats := p.stats
	p.mu.RUnlock()

	versions := make([]uint16, 0, len(tbl.versions))
	for version := range tbl.versions {
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })

	ciphers := make(map[uint16][]uint16, len(tbl.ciphers))
	for version, suites := range tbl.ciphers {
		ciphers[version] = append([]uint16(nil), suites...)
	}

	return PolicyState{
		Version:         SnapshotFormatVersion,
		Versions:        versions,
		Ciphers:         ciphers,
		ALPN:            append([]string(nil), tbl.alpn...),
		RequireSentinel: tbl.requireSentinel,
		FallbackNoALPN:  tbl.fallbackNoALPN,
		Stats:           stats,
	}, nil
}

// Restore 原子恢复策略表与计数；快照版本未知时保持当前表不变。
func (p *NegotiationPolicy) Restore(s PolicyState) error {
	if s.Version != SnapshotFormatVersion {
		return ErrSnapshotVersion
	}

	// 先在锁外构建完整的新表（全部深拷贝），此过程不触碰当前发布表。
	next := &policyTable{
		versions:        make(map[uint16]struct{}, len(s.Versions)),
		ciphers:         make(map[uint16][]uint16, len(s.Ciphers)),
		alpn:            append([]string(nil), s.ALPN...),
		requireSentinel: s.RequireSentinel,
		fallbackNoALPN:  s.FallbackNoALPN,
	}
	for _, version := range s.Versions {
		next.versions[version] = struct{}{}
	}
	for version, suites := range s.Ciphers {
		next.ciphers[version] = append([]uint16(nil), suites...)
	}

	p.mu.Lock()
	p.table = next
	p.stats = s.Stats
	p.mu.Unlock()
	return nil
}

// Stats 返回协商计数。
func (p *NegotiationPolicy) Stats() NegotiationStats {
	p.mu.RLock()
	stats := p.stats
	p.mu.RUnlock()
	return stats
}

// Reset 只清空计数，保留策略表。
func (p *NegotiationPolicy) Reset() {
	p.mu.Lock()
	p.stats = NegotiationStats{}
	p.mu.Unlock()
}
