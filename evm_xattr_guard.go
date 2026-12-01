package task

import "errors"

const (
	// KeyUnloaded 表示 EVM 密钥尚未加载。
	KeyUnloaded = "unloaded"
	// KeyLoaded 表示 EVM 密钥已经加载。
	KeyLoaded = "loaded"
	// KeyRotating 表示新旧密钥正在轮换。
	KeyRotating = "rotating"

	// VerdictValid 表示标记与当前受保护清单一致。
	VerdictValid = "valid"
	// VerdictInvalid 表示标记校验不通过。
	VerdictInvalid = "invalid"
	// VerdictUnknown 表示缺少密钥，无法判断。
	VerdictUnknown = "unknown"
	// VerdictUnprotected 表示文件没有标记。
	VerdictUnprotected = "unprotected"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示属性名、路径或密钥材料不符合要求。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoKey 表示 EVM 密钥尚未加载。
	ErrNoKey = errors.New("no key loaded")
	// ErrKeyLoaded 表示密钥已经加载，需要走轮换。
	ErrKeyLoaded = errors.New("key already loaded")
	// ErrRotationActive 表示轮换已经开始。
	ErrRotationActive = errors.New("rotation active")
	// ErrNoRotation 表示当前没有进行中的轮换。
	ErrNoRotation = errors.New("no rotation")
	// ErrUnknownMark 表示文件没有完整性标记。
	ErrUnknownMark = errors.New("unknown mark")
)

// EvmMark 是一个文件的完整性标记。
type EvmMark struct {
	Path  string
	Attrs map[string][]byte
	MAC   string
}

// GuardStats 汇总判定与标记计数。
type GuardStats struct {
	Valid       int
	Invalid     int
	Unknown     int
	Unprotected int
	Marks       int
	Rotations   int
}

// GuardSnapshot 是密钥、清单与标记表的可持久化快照。
type GuardSnapshot struct {
	Version   int
	State     string
	Protected []string
	Current   []byte
	Old       []byte
	Marks     []EvmMark
}

// EvmXattrGuard 校验受保护扩展属性的 HMAC 并管理密钥代际。
type EvmXattrGuard struct{}

// NewEvmXattrGuard 创建一个未加载密钥的守卫。
func NewEvmXattrGuard() *EvmXattrGuard {
	return &EvmXattrGuard{}
}

// LoadKey 加载当前密钥。
func (g *EvmXattrGuard) LoadKey(key []byte) error {
	return errNotImplemented
}

// BeginRotation 开始新旧密钥轮换。
func (g *EvmXattrGuard) BeginRotation(next []byte) error {
	return errNotImplemented
}

// EndRotation 结束轮换并丢弃旧密钥。
func (g *EvmXattrGuard) EndRotation() error {
	return errNotImplemented
}

// KeyState 返回密钥状态。
func (g *EvmXattrGuard) KeyState() string {
	return ""
}

// SetProtected 设置受保护属性名清单。
func (g *EvmXattrGuard) SetProtected(names []string) error {
	return errNotImplemented
}

// Protected 返回受保护属性名清单副本。
func (g *EvmXattrGuard) Protected() []string {
	return nil
}

// Mark 为一个文件计算并保存完整性标记。
func (g *EvmXattrGuard) Mark(path string, attrs map[string][]byte) (string, error) {
	return "", errNotImplemented
}

// SetAttrs 替换文件当前的属性集合，不重算标记。
func (g *EvmXattrGuard) SetAttrs(path string, attrs map[string][]byte) error {
	return errNotImplemented
}

// Verify 校验一个文件的完整性标记。
func (g *EvmXattrGuard) Verify(path string) (string, error) {
	return "", errNotImplemented
}

// Remove 删除一个文件的标记。
func (g *EvmXattrGuard) Remove(path string) error {
	return errNotImplemented
}

// Files 返回有标记的文件路径。
func (g *EvmXattrGuard) Files() []string {
	return nil
}

// Stats 返回判定与标记计数。
func (g *EvmXattrGuard) Stats() GuardStats {
	return GuardStats{}
}

// Snapshot 导出密钥、清单与标记表。
func (g *EvmXattrGuard) Snapshot() GuardSnapshot {
	return GuardSnapshot{}
}

// Restore 从快照恢复状态。
func (g *EvmXattrGuard) Restore(snap GuardSnapshot) error {
	return errNotImplemented
}
