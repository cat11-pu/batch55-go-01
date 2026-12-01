package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// ModuleSigEnforce 负责模块签名算法绑定、吊销判定与加载失败回滚。
type ModuleSigEnforce struct {
	cfg EnforceConfig
}

// NewModuleSigEnforce 创建一个签名校验器。
func NewModuleSigEnforce(cfg EnforceConfig) *ModuleSigEnforce {
	return &ModuleSigEnforce{cfg: cfg}
}

// AddCert 往密钥环里登记一张证书。
func (m *ModuleSigEnforce) AddCert(keyid string, serial int, algo string) error {
	return errNotImplemented
}

// Revoke 把 (keyid, serial) 加入吊销表。
func (m *ModuleSigEnforce) Revoke(keyid string, serial int) error { return errNotImplemented }

// Revocations 返回吊销表副本。
func (m *ModuleSigEnforce) Revocations() []KeyRef { return nil }

// Load 校验并加载一个模块。
func (m *ModuleSigEnforce) Load(mod Module) error { return errNotImplemented }

// Unload 卸载一个模块。
func (m *ModuleSigEnforce) Unload(name string) error { return errNotImplemented }

// Registered 返回已加载模块名。
func (m *ModuleSigEnforce) Registered() []string { return nil }

// RefCount 返回模块引用计数。
func (m *ModuleSigEnforce) RefCount(name string) int { return 0 }

// Signer 返回模块的签名者信息。
func (m *ModuleSigEnforce) Signer(name string) (KeyRef, bool) { return KeyRef{}, false }

// Taint 返回内核污点标记。
func (m *ModuleSigEnforce) Taint() []string { return nil }

// SetMode 切换加载模式。
func (m *ModuleSigEnforce) SetMode(mode string) error { return errNotImplemented }

// Mode 返回当前加载模式。
func (m *ModuleSigEnforce) Mode() string { return "" }

// ComputeDigest 按算法计算内容的摘要。
func (m *ModuleSigEnforce) ComputeDigest(algo, content string) string { return "" }

// Stats 返回状态汇总。
func (m *ModuleSigEnforce) Stats() EnforceStats { return EnforceStats{} }

// Snapshot 导出当前状态。
func (m *ModuleSigEnforce) Snapshot() EnforceSnapshot { return EnforceSnapshot{} }

// Restore 从快照恢复状态。
func (m *ModuleSigEnforce) Restore(snap EnforceSnapshot) error { return errNotImplemented }
