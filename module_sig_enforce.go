package task

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoSignature 表示强制模式下模块没有签名。
	ErrNoSignature = errors.New("missing module signature")
	// ErrDigestMismatch 表示摘要与签名包声明不符。
	ErrDigestMismatch = errors.New("digest mismatch")
	// ErrRevoked 表示签名证书命中吊销表。
	ErrRevoked = errors.New("signer revoked")
	// ErrUnknownKey 表示密钥环里没有对应证书。
	ErrUnknownKey = errors.New("unknown signing key")
	// ErrDuplicateCert 表示同一 keyid 与 serial 重复登记。
	ErrDuplicateCert = errors.New("duplicate certificate")
	// ErrDuplicateModule 表示同名模块已加载。
	ErrDuplicateModule = errors.New("duplicate module")
	// ErrUnknownModule 表示模块没有加载过。
	ErrUnknownModule = errors.New("unknown module")
	// ErrUnsupportedAlgo 表示摘要算法不受支持。
	ErrUnsupportedAlgo = errors.New("unsupported digest algorithm")
)

// KeyRef 标识一张签名证书。
type KeyRef struct {
	KeyID  string
	Serial int
	Algo   string
}

// Module 是一次加载请求携带的模块描述。
type Module struct {
	Name         string
	HeaderAlgo   string
	SigAlgo      string
	Content      string
	Digest       string
	HasSignature bool
	SignerKeyID  string
	SignerSerial int
}

// EnforceConfig 保存加载模式。
type EnforceConfig struct {
	Mode string
}

// LoadedModule 是已加载模块的签名者信息。
type LoadedModule struct {
	Name   string
	Signer KeyRef
}

// EnforceStats 汇总当前状态。
type EnforceStats struct {
	Loaded   int
	Rejected int
	Tainted  bool
	RefCount int
}

// EnforceSnapshot 是导出状态。
type EnforceSnapshot struct {
	Version     int
	Mode        string
	Certs       []KeyRef
	Revocations []KeyRef
	Modules     []LoadedModule
	Taint       []string
	Rejected    int
}

// loadedEntry 是注册表中的模块条目；只有全部校验通过后才会创建。
type loadedEntry struct {
	name   string
	signer KeyRef
	refs   int
}

// ModuleSigEnforce 负责模块签名算法绑定、吊销判定与加载失败回滚。
type ModuleSigEnforce struct {
	mu sync.Mutex

	cfg      EnforceConfig
	certs    map[KeyRef]string
	revoked  map[KeyRef]struct{}
	modules  map[string]*loadedEntry
	taint    []string
	rejected int
}

func supportedAlgo(algo string) bool {
	switch algo {
	case "SHA256", "SHA1", "MD5":
		return true
	default:
		return false
	}
}

func normalizeMode(mode string) string {
	if mode == "permissive" {
		return "permissive"
	}
	return "enforce"
}

// NewModuleSigEnforce 创建一个签名校验器。
func NewModuleSigEnforce(cfg EnforceConfig) *ModuleSigEnforce {
	return &ModuleSigEnforce{
		cfg:     EnforceConfig{Mode: normalizeMode(cfg.Mode)},
		certs:   make(map[KeyRef]string),
		revoked: make(map[KeyRef]struct{}),
		modules: make(map[string]*loadedEntry),
	}
}

// AddCert 往密钥环里登记一张证书。
func (m *ModuleSigEnforce) AddCert(keyid string, serial int, algo string) error {
	if keyid == "" || serial <= 0 || !supportedAlgo(algo) {
		return ErrInvalidInput
	}
	ref := KeyRef{KeyID: keyid, Serial: serial, Algo: algo}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.certs[ref]; exists {
		return ErrDuplicateCert
	}
	m.certs[ref] = algo
	return nil
}

// Revoke 把 (keyid, serial) 加入吊销表。
func (m *ModuleSigEnforce) Revoke(keyid string, serial int) error {
	if keyid == "" || serial <= 0 {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	known := false
	for ref := range m.certs {
		if ref.KeyID == keyid && ref.Serial == serial {
			known = true
			break
		}
	}
	if !known {
		return ErrUnknownKey
	}
	m.revoked[KeyRef{KeyID: keyid, Serial: serial}] = struct{}{}
	return nil
}

// Revocations 返回吊销表副本。
func (m *ModuleSigEnforce) Revocations() []KeyRef {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]KeyRef, 0, len(m.revoked))
	for ref := range m.revoked {
		out = append(out, ref)
	}
	sortKeyRefs(out)
	return out
}

// Load 校验并加载一个模块。
func (m *ModuleSigEnforce) Load(mod Module) error {
	if mod.Name == "" {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, loaded := m.modules[mod.Name]; loaded {
		m.rejected++
		return ErrDuplicateModule
	}

	if !mod.HasSignature {
		if m.cfg.Mode == "enforce" {
			m.rejected++
			return ErrNoSignature
		}
		m.registerLocked(mod.Name, KeyRef{})
		m.addTaintLocked("OUT_OF_TREE")
		return nil
	}

	// 摘要算法只认签名包声明的 SigAlgo；HeaderAlgo 不参与裁决。
	if !supportedAlgo(mod.SigAlgo) {
		m.rejected++
		return ErrUnsupportedAlgo
	}
	if ComputeDigest(mod.SigAlgo, mod.Content) != mod.Digest {
		m.rejected++
		return ErrDigestMismatch
	}

	signer := KeyRef{KeyID: mod.SignerKeyID, Serial: mod.SignerSerial, Algo: mod.SigAlgo}
	if _, exists := m.certs[signer]; !exists {
		m.rejected++
		return ErrUnknownKey
	}
	if _, isRevoked := m.revoked[KeyRef{KeyID: signer.KeyID, Serial: signer.Serial}]; isRevoked {
		m.rejected++
		return ErrRevoked
	}

	// 全部校验通过后才写注册表，任何中途失败都不留痕迹。
	m.registerLocked(mod.Name, signer)
	return nil
}

func (m *ModuleSigEnforce) registerLocked(name string, signer KeyRef) {
	m.modules[name] = &loadedEntry{name: name, signer: signer, refs: 1}
}

func (m *ModuleSigEnforce) addTaintLocked(mark string) {
	for _, existing := range m.taint {
		if existing == mark {
			return
		}
	}
	m.taint = append(m.taint, mark)
}

// Unload 卸载一个模块。
func (m *ModuleSigEnforce) Unload(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.modules[name]; !exists {
		return ErrUnknownModule
	}
	delete(m.modules, name)
	return nil
}

// Registered 返回已加载模块名。
func (m *ModuleSigEnforce) Registered() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	names := make([]string, 0, len(m.modules))
	for name := range m.modules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RefCount 返回模块引用计数。
func (m *ModuleSigEnforce) RefCount(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	if entry, exists := m.modules[name]; exists {
		return entry.refs
	}
	return 0
}

// Signer 返回模块的签名者信息。
func (m *ModuleSigEnforce) Signer(name string) (KeyRef, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, exists := m.modules[name]
	if !exists {
		return KeyRef{}, false
	}
	return entry.signer, true
}

// Taint 返回内核污点标记。
func (m *ModuleSigEnforce) Taint() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]string(nil), m.taint...)
}

// SetMode 切换加载模式。
func (m *ModuleSigEnforce) SetMode(mode string) error {
	if mode != "enforce" && mode != "permissive" {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.cfg.Mode = mode
	return nil
}

// Mode 返回当前加载模式。
func (m *ModuleSigEnforce) Mode() string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.cfg.Mode
}

// ComputeDigest 按算法计算内容的摘要。
func (m *ModuleSigEnforce) ComputeDigest(algo, content string) string {
	return ComputeDigest(algo, content)
}

// ComputeDigest 按算法计算内容的摘要，不支持的算法返回空串。
func ComputeDigest(algo, content string) string {
	data := []byte(content)
	switch algo {
	case "SHA256":
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	case "SHA1":
		sum := sha1.Sum(data)
		return hex.EncodeToString(sum[:])
	case "MD5":
		sum := md5.Sum(data)
		return hex.EncodeToString(sum[:])
	default:
		return ""
	}
}

// Stats 返回状态汇总。
func (m *ModuleSigEnforce) Stats() EnforceStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	stats := EnforceStats{
		Loaded:   len(m.modules),
		Rejected: m.rejected,
		Tainted:  len(m.taint) > 0,
	}
	for _, entry := range m.modules {
		stats.RefCount += entry.refs
	}
	return stats
}

// Snapshot 导出当前状态。
func (m *ModuleSigEnforce) Snapshot() EnforceSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	certs := make([]KeyRef, 0, len(m.certs))
	for ref := range m.certs {
		certs = append(certs, ref)
	}
	sortKeyRefs(certs)

	revocations := make([]KeyRef, 0, len(m.revoked))
	for ref := range m.revoked {
		revocations = append(revocations, ref)
	}
	sortKeyRefs(revocations)

	modules := make([]LoadedModule, 0, len(m.modules))
	for name, entry := range m.modules {
		modules = append(modules, LoadedModule{Name: name, Signer: entry.signer})
	}
	sort.Slice(modules, func(i, j int) bool { return modules[i].Name < modules[j].Name })

	return EnforceSnapshot{
		Version:     1,
		Mode:        m.cfg.Mode,
		Certs:       certs,
		Revocations: revocations,
		Modules:     modules,
		Taint:       append([]string(nil), m.taint...),
		Rejected:    m.rejected,
	}
}

// Restore 从快照恢复状态。
func (m *ModuleSigEnforce) Restore(snap EnforceSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	certs := make(map[KeyRef]string, len(snap.Certs))
	for _, ref := range snap.Certs {
		certs[ref] = ref.Algo
	}

	revoked := make(map[KeyRef]struct{}, len(snap.Revocations))
	for _, ref := range snap.Revocations {
		revoked[KeyRef{KeyID: ref.KeyID, Serial: ref.Serial}] = struct{}{}
	}

	modules := make(map[string]*loadedEntry, len(snap.Modules))
	for _, loaded := range snap.Modules {
		modules[loaded.Name] = &loadedEntry{name: loaded.Name, signer: loaded.Signer, refs: 1}
	}

	m.cfg.Mode = normalizeMode(snap.Mode)
	m.certs = certs
	m.revoked = revoked
	m.modules = modules
	m.taint = append([]string(nil), snap.Taint...)
	m.rejected = snap.Rejected
	return nil
}

func sortKeyRefs(refs []KeyRef) {
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].KeyID != refs[j].KeyID {
			return refs[i].KeyID < refs[j].KeyID
		}
		return refs[i].Serial < refs[j].Serial
	})
}
