package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidPass 表示趟的名字或资源声明不合法。
	ErrInvalidPass = errors.New("invalid pass")
	// ErrDuplicatePass 表示趟名重复。
	ErrDuplicatePass = errors.New("duplicate pass")
	// ErrUnknownPass 表示没有这个名字的趟。
	ErrUnknownPass = errors.New("unknown pass")
	// ErrInvalidResource 表示外部资源名称为空。
	ErrInvalidResource = errors.New("invalid resource")
	// ErrCycle 表示读写依赖里存在环。
	ErrCycle = errors.New("dependency cycle")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PassDecl 是一趟后处理的读写声明。
type PassDecl struct {
	Name   string
	Reads  []string
	Writes []string
}

// Alias 是一个临时资源与它共用的物理目标。
type Alias struct {
	Resource string
	Target   string
}

// GraphStats 记录累计统计。
type GraphStats struct {
	Passes    int
	Resources int
	Compiles  int
	Cycles    int
	Aliased   int
}

// GraphSnapshot 是后处理图的完整快照。
type GraphSnapshot struct {
	Version  int
	Passes   []PassDecl
	External []string
	Order    []string
	Aliases  []Alias
	Stats    GraphStats
}

// PassGraph 保存趟列表与上一次成功编译的结果。
type PassGraph struct {
	mu       sync.Mutex
	passes   []PassDecl
	external map[string]bool
	order    []string
	aliases  []Alias
	stats    GraphStats
}

// NewPassGraph 构造一个空的后处理图。
func NewPassGraph() *PassGraph {
	return &PassGraph{}
}

// AddPass 增加一趟后处理。
func (g *PassGraph) AddPass(pass PassDecl) error { return errNotImplemented }

// RemovePass 删除一趟后处理。
func (g *PassGraph) RemovePass(name string) error { return errNotImplemented }

// Passes 返回已登记的趟。
func (g *PassGraph) Passes() []PassDecl { return nil }

// SetExternal 设置外部资源清单。
func (g *PassGraph) SetExternal(resources []string) error { return errNotImplemented }

// External 返回外部资源清单。
func (g *PassGraph) External() []string { return nil }

// Compile 重新排序并分配别名。
func (g *PassGraph) Compile() error { return errNotImplemented }

// ExecuteOrder 返回上一次成功编译的执行顺序。
func (g *PassGraph) ExecuteOrder() []string { return nil }

// Aliases 返回上一次成功编译的别名表。
func (g *PassGraph) Aliases() []Alias { return nil }

// Stats 返回累计统计。
func (g *PassGraph) Stats() GraphStats { return GraphStats{} }

// Snapshot 返回后处理图的完整快照。
func (g *PassGraph) Snapshot() GraphSnapshot { return GraphSnapshot{} }

// Restore 用快照替换当前状态。
func (g *PassGraph) Restore(snap GraphSnapshot) error { return errNotImplemented }

// Reset 清空趟列表、外部资源与编译结果。
func (g *PassGraph) Reset() {}
