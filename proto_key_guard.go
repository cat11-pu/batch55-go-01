package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示配置、映射或快照参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrProtectedKey 表示源对象里出现了受保护键。
	ErrProtectedKey = errors.New("protected key")
)

// GuardConfig 保存追加的受保护键。
type GuardConfig struct {
	Extra []string
}

// Conflict 描述一次被拦下的键路径。
type Conflict struct {
	Path string
	Key  string
}

// MergeState 是目标对象与合并计数的可持久化快照。
type MergeState struct {
	Version   int
	Data      map[string]any
	Conflicts int
	Merges    int
}

// GuardStats 汇总合并、拦截与路径展开的计数。
type GuardStats struct {
	Merges  int
	Blocked int
	Paths   int
}

// ProtoKeyGuard 在配置合并前展开键路径并拦截受保护键。
type ProtoKeyGuard struct {
	cfg GuardConfig
}

// NewGuard 用默认受保护段与追加段创建看守。
func NewGuard(cfg GuardConfig) *ProtoKeyGuard {
	return &ProtoKeyGuard{cfg: cfg}
}

// Merge 先做整份路径预检，再一次性应用到目标对象。
func (g *ProtoKeyGuard) Merge(dst, src map[string]any) error {
	return errNotImplemented
}

// Paths 展开源对象的全部键路径。
func (g *ProtoKeyGuard) Paths(src map[string]any) []string {
	return nil
}

// Protected 判断单个键折叠后是否落在受保护集合里。
func (g *ProtoKeyGuard) Protected(key string) bool {
	return false
}

// Fold 把键折叠成用于比较的兼容形态。
func (g *ProtoKeyGuard) Fold(key string) string {
	return ""
}

// Snapshot 导出目标对象与合并计数。
func (g *ProtoKeyGuard) Snapshot(dst map[string]any) (MergeState, error) {
	return MergeState{}, errNotImplemented
}

// Restore 从快照恢复目标对象与合并计数。
func (g *ProtoKeyGuard) Restore(dst map[string]any, s MergeState) error {
	return errNotImplemented
}

// SetProtected 追加受保护键。
func (g *ProtoKeyGuard) SetProtected(keys ...string) error {
	return errNotImplemented
}

// LastConflict 返回最近一次被拦下的路径。
func (g *ProtoKeyGuard) LastConflict() (Conflict, bool) {
	return Conflict{}, false
}

// Stats 返回合并、拦截与路径展开的计数。
func (g *ProtoKeyGuard) Stats() GuardStats {
	return GuardStats{}
}
