package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownNamespace 表示命名空间不存在。
	ErrUnknownNamespace = errors.New("unknown namespace")
	// ErrUnknownInterface 表示接口不存在。
	ErrUnknownInterface = errors.New("unknown interface")
	// ErrUnknownDevice 表示路由引用的设备从未登记。
	ErrUnknownDevice = errors.New("unknown device")
	// ErrForeignDevice 表示设备当前归属另一个命名空间。
	ErrForeignDevice = errors.New("foreign device")
	// ErrDuplicate 表示命名空间、接口、规则或路由重复。
	ErrDuplicate = errors.New("duplicate entry")
	// ErrNoRoute 表示策略链上没有命中的路由。
	ErrNoRoute = errors.New("no route")
)

// 路由状态取值。
const (
	StateActive   = "active"
	StateOrphaned = "orphaned"
)

// Route 是命名空间里的一条路由。
type Route struct {
	Dst    string
	Dev    string
	Metric int
	Table  int
	State  string
}

// Rule 是一条策略规则。
type Rule struct {
	Priority int
	Table    int
}

// MigrationStats 汇总当前状态。
type MigrationStats struct {
	Namespaces int
	Interfaces int
	Routes     int
	Orphaned   int
	Moves      int
}

// MigrationSnapshot 是导出状态。
type MigrationSnapshot struct {
	Version    int
	Namespaces []string
	Interfaces map[string]string
	Routes     map[string][]Route
	Rules      map[string][]Rule
	Moves      int
}

// IfaceMigrationGuard 负责接口跨命名空间迁移后的引用失效与查找期归属校验。
type IfaceMigrationGuard struct{}

// NewIfaceMigrationGuard 创建一个迁移守卫。
func NewIfaceMigrationGuard() *IfaceMigrationGuard { return &IfaceMigrationGuard{} }

// AddNamespace 登记一个命名空间。
func (g *IfaceMigrationGuard) AddNamespace(ns string) error { return errNotImplemented }

// AddInterface 在命名空间里登记一个接口。
func (g *IfaceMigrationGuard) AddInterface(ns, name string) error { return errNotImplemented }

// Owner 返回接口当前的归属命名空间。
func (g *IfaceMigrationGuard) Owner(name string) (string, bool) { return "", false }

// MoveInterface 把接口迁到另一个命名空间。
func (g *IfaceMigrationGuard) MoveInterface(name, to string) error { return errNotImplemented }

// AddRoute 在命名空间里新增一条路由。
func (g *IfaceMigrationGuard) AddRoute(ns, dst, dev string, metric, table int) error {
	return errNotImplemented
}

// AddRule 在命名空间的策略链上新增一条规则。
func (g *IfaceMigrationGuard) AddRule(ns string, priority, table int) error {
	return errNotImplemented
}

// Lookup 按策略链查找一个目的地址对应的路由。
func (g *IfaceMigrationGuard) Lookup(ns, ip string) (Route, error) {
	return Route{}, errNotImplemented
}

// Routes 返回命名空间里的全部路由，含孤置条目。
func (g *IfaceMigrationGuard) Routes(ns string) []Route { return nil }

// Rules 返回命名空间的策略规则。
func (g *IfaceMigrationGuard) Rules(ns string) []Rule { return nil }

// Orphans 返回命名空间里被置为孤置的路由。
func (g *IfaceMigrationGuard) Orphans(ns string) []Route { return nil }

// Stats 返回状态汇总。
func (g *IfaceMigrationGuard) Stats() MigrationStats { return MigrationStats{} }

// Snapshot 导出当前状态。
func (g *IfaceMigrationGuard) Snapshot() MigrationSnapshot { return MigrationSnapshot{} }

// Restore 从快照恢复状态。
func (g *IfaceMigrationGuard) Restore(snap MigrationSnapshot) error { return errNotImplemented }
