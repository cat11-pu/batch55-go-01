package task

import (
	"errors"
	"net"
	"sort"
	"sync"
)

var (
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
type IfaceMigrationGuard struct {
	mu         sync.Mutex
	namespaces map[string]struct{}
	interfaces map[string]string
	routes     map[string][]Route
	rules      map[string][]Rule
	moves      int
}

// NewIfaceMigrationGuard 创建一个迁移守卫。
func NewIfaceMigrationGuard() *IfaceMigrationGuard {
	return &IfaceMigrationGuard{
		namespaces: make(map[string]struct{}),
		interfaces: make(map[string]string),
		routes:     make(map[string][]Route),
		rules:      make(map[string][]Rule),
	}
}

// AddNamespace 登记一个命名空间。
func (g *IfaceMigrationGuard) AddNamespace(ns string) error {
	if ns == "" {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.namespaces[ns]; ok {
		return ErrDuplicate
	}
	g.namespaces[ns] = struct{}{}
	g.routes[ns] = []Route{}
	g.rules[ns] = []Rule{}
	return nil
}

// AddInterface 在命名空间里登记一个接口。
func (g *IfaceMigrationGuard) AddInterface(ns, name string) error {
	if ns == "" || name == "" {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.namespaces[ns]; !ok {
		return ErrUnknownNamespace
	}
	if _, ok := g.interfaces[name]; ok {
		return ErrDuplicate
	}
	g.interfaces[name] = ns
	return nil
}

// Owner 返回接口当前的归属命名空间。
func (g *IfaceMigrationGuard) Owner(name string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	owner, ok := g.interfaces[name]
	return owner, ok
}

// MoveInterface 把接口迁到另一个命名空间。
func (g *IfaceMigrationGuard) MoveInterface(name, to string) error {
	if name == "" || to == "" {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.namespaces[to]; !ok {
		return ErrUnknownNamespace
	}
	from, ok := g.interfaces[name]
	if !ok {
		return ErrUnknownInterface
	}

	for i := range g.routes[from] {
		if g.routes[from][i].Dev == name && g.routes[from][i].State == StateActive {
			g.routes[from][i].State = StateOrphaned
		}
	}
	g.interfaces[name] = to
	for i := range g.routes[to] {
		if g.routes[to][i].Dev == name && g.routes[to][i].State == StateOrphaned {
			g.routes[to][i].State = StateActive
		}
	}
	g.moves++
	return nil
}

// AddRoute 在命名空间里新增一条路由。
func (g *IfaceMigrationGuard) AddRoute(ns, dst, dev string, metric, table int) error {
	if ns == "" || dev == "" {
		return ErrInvalidInput
	}
	_, ipnet, err := net.ParseCIDR(dst)
	if err != nil {
		return ErrInvalidInput
	}
	if metric < 0 || table <= 0 {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.namespaces[ns]; !ok {
		return ErrUnknownNamespace
	}
	owner, ok := g.interfaces[dev]
	if !ok {
		return ErrUnknownDevice
	}
	if owner != ns {
		return ErrForeignDevice
	}
	for _, r := range g.routes[ns] {
		_, existing, perr := net.ParseCIDR(r.Dst)
		if perr == nil && existing.String() == ipnet.String() &&
			r.Dev == dev && r.Metric == metric && r.Table == table {
			return ErrDuplicate
		}
	}
	g.routes[ns] = append(g.routes[ns], Route{
		Dst:    dst,
		Dev:    dev,
		Metric: metric,
		Table:  table,
		State:  StateActive,
	})
	return nil
}

// AddRule 在命名空间的策略链上新增一条规则。
func (g *IfaceMigrationGuard) AddRule(ns string, priority, table int) error {
	if ns == "" {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.namespaces[ns]; !ok {
		return ErrUnknownNamespace
	}
	for _, rule := range g.rules[ns] {
		if rule.Priority == priority {
			return ErrDuplicate
		}
	}
	g.rules[ns] = append(g.rules[ns], Rule{Priority: priority, Table: table})
	return nil
}

// Lookup 按策略链查找一个目的地址对应的路由。
func (g *IfaceMigrationGuard) Lookup(ns, ip string) (Route, error) {
	addr := net.ParseIP(ip)
	if addr == nil {
		return Route{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.namespaces[ns]; !ok {
		return Route{}, ErrUnknownNamespace
	}

	rules := make([]Rule, len(g.rules[ns]))
	copy(rules, g.rules[ns])
	sort.Slice(rules, func(i, j int) bool { return rules[i].Priority < rules[j].Priority })

	for _, rule := range rules {
		var best *Route
		bestPrefix := -1
		for i := range g.routes[ns] {
			r := &g.routes[ns][i]
			if r.Table != rule.Table || r.State != StateActive {
				continue
			}
			_, prefix, perr := net.ParseCIDR(r.Dst)
			if perr != nil || !prefix.Contains(addr) {
				continue
			}
			ones, _ := prefix.Mask.Size()
			if best == nil || ones > bestPrefix ||
				(ones == bestPrefix && r.Metric < best.Metric) {
				best = r
				bestPrefix = ones
			}
		}
		if best != nil {
			return *best, nil
		}
	}
	return Route{}, ErrNoRoute
}

// Routes 返回命名空间里的全部路由，含孤置条目。
func (g *IfaceMigrationGuard) Routes(ns string) []Route {
	g.mu.Lock()
	defer g.mu.Unlock()
	routes, ok := g.routes[ns]
	if !ok {
		return nil
	}
	out := make([]Route, len(routes))
	copy(out, routes)
	return out
}

// Rules 返回命名空间的策略规则。
func (g *IfaceMigrationGuard) Rules(ns string) []Rule {
	g.mu.Lock()
	defer g.mu.Unlock()
	rules, ok := g.rules[ns]
	if !ok {
		return nil
	}
	out := make([]Rule, len(rules))
	copy(out, rules)
	sort.Slice(out, func(i, j int) bool { return out[i].Priority < out[j].Priority })
	return out
}

// Orphans 返回命名空间里被置为孤置的路由。
func (g *IfaceMigrationGuard) Orphans(ns string) []Route {
	g.mu.Lock()
	defer g.mu.Unlock()
	routes, ok := g.routes[ns]
	if !ok {
		return nil
	}
	out := make([]Route, 0)
	for _, r := range routes {
		if r.State == StateOrphaned {
			out = append(out, r)
		}
	}
	return out
}

// Stats 返回状态汇总。
func (g *IfaceMigrationGuard) Stats() MigrationStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := MigrationStats{
		Namespaces: len(g.namespaces),
		Interfaces: len(g.interfaces),
		Moves:      g.moves,
	}
	for _, routes := range g.routes {
		stats.Routes += len(routes)
		for _, r := range routes {
			if r.State == StateOrphaned {
				stats.Orphaned++
			}
		}
	}
	return stats
}

// Snapshot 导出当前状态。
func (g *IfaceMigrationGuard) Snapshot() MigrationSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespaces := make([]string, 0, len(g.namespaces))
	for ns := range g.namespaces {
		namespaces = append(namespaces, ns)
	}
	sort.Strings(namespaces)

	interfaces := make(map[string]string, len(g.interfaces))
	for name, owner := range g.interfaces {
		interfaces[name] = owner
	}
	routes := make(map[string][]Route, len(g.routes))
	for ns, entries := range g.routes {
		copied := make([]Route, len(entries))
		copy(copied, entries)
		routes[ns] = copied
	}
	rules := make(map[string][]Rule, len(g.rules))
	for ns, entries := range g.rules {
		copied := make([]Rule, len(entries))
		copy(copied, entries)
		sort.Slice(copied, func(i, j int) bool { return copied[i].Priority < copied[j].Priority })
		rules[ns] = copied
	}
	return MigrationSnapshot{
		Version:    1,
		Namespaces: namespaces,
		Interfaces: interfaces,
		Routes:     routes,
		Rules:      rules,
		Moves:      g.moves,
	}
}

// Restore 从快照恢复状态。
func (g *IfaceMigrationGuard) Restore(snap MigrationSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	g.namespaces = make(map[string]struct{}, len(snap.Namespaces))
	for _, ns := range snap.Namespaces {
		g.namespaces[ns] = struct{}{}
	}
	g.interfaces = make(map[string]string, len(snap.Interfaces))
	for name, owner := range snap.Interfaces {
		g.interfaces[name] = owner
	}
	g.routes = make(map[string][]Route, len(snap.Routes))
	for ns, entries := range snap.Routes {
		copied := make([]Route, len(entries))
		copy(copied, entries)
		g.routes[ns] = copied
	}
	g.rules = make(map[string][]Rule, len(snap.Rules))
	for ns, entries := range snap.Rules {
		copied := make([]Rule, len(entries))
		copy(copied, entries)
		g.rules[ns] = copied
	}
	g.moves = snap.Moves
	return nil
}
