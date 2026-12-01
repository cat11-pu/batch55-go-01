package task

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示图编号、根或节点为空，或快照版本/内容不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateNode 表示同一节点 id 重复出现。
	ErrDuplicateNode = errors.New("duplicate node")
	// ErrUnknownRef 表示引用指向不存在的节点。
	ErrUnknownRef = errors.New("unknown ref")
	// ErrMissingRoot 表示根节点不在节点表里。
	ErrMissingRoot = errors.New("missing root")
	// ErrDuplicateGraph 表示同一图编号重复装载。
	ErrDuplicateGraph = errors.New("duplicate graph")
	// ErrGraphNotFound 表示图编号没有装载。
	ErrGraphNotFound = errors.New("graph not found")
)

// Node 是对象图里的一个节点及其引用。
type Node struct {
	ID   string
	Refs []string
}

// AuditConfig 是放大判定配置。
type AuditConfig struct {
	Threshold     int64
	MaxInputBytes int64
}

// ExpansionReport 是引用放大审计的完整结论。
type ExpansionReport struct {
	GraphID       string
	Root          string
	NaiveCount    string
	DistinctCount int
	NodeCount     int
	Ratio         string
	Amplified     bool
	Cycle         []string
	MaxDepth      int
	FirstOverflow string
	InputBytes    int
}

// GraphState 是快照里的一张图。
type GraphState struct {
	ID    string
	Root  string
	Nodes []Node
}

// AuditStats 汇总装载与审计计数。
type AuditStats struct {
	Graphs    int
	Audits    int
	Amplified int
	Cycles    int
}

// AuditState 是可持久化的审计状态。
type AuditState struct {
	Version int
	Graphs  []GraphState
	Stats   AuditStats
}

const auditStateVersion = 1

// inputFixedOverhead 是报文框架与字段分隔等无法按标识长度计入的固定开销（字节）。
const inputFixedOverhead = 64

// graphRecord 是装载后不可变的图：byID 支撑按引用查找，order 保留节点装载顺序。
type graphRecord struct {
	id    string
	root  string
	nodes map[string]Node
	order []string
}

// RefExpansionAudit 维护对象图并计算引用放大。
type RefExpansionAudit struct {
	cfg    AuditConfig
	mu     sync.Mutex
	graphs map[string]*graphRecord
	order  []string
	stats  AuditStats
}

// NewRefExpansionAudit 创建一个空的审计器。
func NewRefExpansionAudit(cfg AuditConfig) *RefExpansionAudit {
	return &RefExpansionAudit{
		cfg:    cfg,
		graphs: make(map[string]*graphRecord),
		order:  make([]string, 0),
	}
}

func (a *RefExpansionAudit) ensureLocked() {
	if a.graphs == nil {
		a.graphs = make(map[string]*graphRecord)
	}
	if a.order == nil {
		a.order = make([]string, 0)
	}
}

func cloneRefs(refs []string) []string {
	return append([]string(nil), refs...)
}

// Load 装载一张带根的对象图。
func (a *RefExpansionAudit) Load(graphID, rootID string, nodes []Node) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if graphID == "" || rootID == "" || len(nodes) == 0 {
		return ErrInvalidInput
	}

	byID := make(map[string]Node, len(nodes))
	nodeOrder := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node.ID == "" {
			return ErrInvalidInput
		}
		if _, exists := byID[node.ID]; exists {
			return ErrDuplicateNode
		}
		byID[node.ID] = Node{ID: node.ID, Refs: cloneRefs(node.Refs)}
		nodeOrder = append(nodeOrder, node.ID)
	}
	for _, node := range nodes {
		for _, ref := range node.Refs {
			if _, ok := byID[ref]; !ok {
				return ErrUnknownRef
			}
		}
	}
	if _, ok := byID[rootID]; !ok {
		return ErrMissingRoot
	}
	if _, exists := a.graphs[graphID]; exists {
		return ErrDuplicateGraph
	}

	a.graphs[graphID] = &graphRecord{
		id:    graphID,
		root:  rootID,
		nodes: byID,
		order: nodeOrder,
	}
	a.order = append(a.order, graphID)
	a.stats.Graphs++
	return nil
}

// Graphs 返回已装载的图编号，顺序与装载顺序一致。
func (a *RefExpansionAudit) Graphs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	graphs := make([]string, len(a.order))
	copy(graphs, a.order)
	return graphs
}

func (a *RefExpansionAudit) graphLocked(graphID string) (*graphRecord, error) {
	record, ok := a.graphs[graphID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrGraphNotFound, graphID)
	}
	return record, nil
}

// Expand 计算一张图的展开、去重与放大结论。
func (a *RefExpansionAudit) Expand(graphID string) (ExpansionReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.graphLocked(graphID)
	if err != nil {
		return ExpansionReport{}, err
	}
	report := buildExpansionReport(record, a.cfg)

	a.stats.Audits++
	if report.Amplified {
		a.stats.Amplified++
	}
	if len(report.Cycle) > 0 {
		a.stats.Cycles++
	}
	return report, nil
}

// Naive 返回朴素展开实例数（十进制完整字符串）；环图返回空串。
func (a *RefExpansionAudit) Naive(graphID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.graphLocked(graphID)
	if err != nil {
		return "", err
	}
	return buildExpansionReport(record, a.cfg).NaiveCount, nil
}

// Distinct 返回按对象身份去重的可达实例数。
func (a *RefExpansionAudit) Distinct(graphID string) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.graphLocked(graphID)
	if err != nil {
		return 0, err
	}
	return buildExpansionReport(record, a.cfg).DistinctCount, nil
}

// Cycle 返回当前展开路径上的首个环路径，无环时返回空切片。
func (a *RefExpansionAudit) Cycle(graphID string) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.graphLocked(graphID)
	if err != nil {
		return nil, err
	}
	return buildExpansionReport(record, a.cfg).Cycle, nil
}

// Amplified 返回是否判定为引用放大。
func (a *RefExpansionAudit) Amplified(graphID string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.graphLocked(graphID)
	if err != nil {
		return false, err
	}
	return buildExpansionReport(record, a.cfg).Amplified, nil
}

// FirstOverflow 返回前序遍历中第一个自身展开量越过阈值的节点路径。
func (a *RefExpansionAudit) FirstOverflow(graphID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.graphLocked(graphID)
	if err != nil {
		return "", err
	}
	return buildExpansionReport(record, a.cfg).FirstOverflow, nil
}

// Snapshot 导出版本 1 的审计状态。
func (a *RefExpansionAudit) Snapshot() (AuditState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	state := AuditState{
		Version: auditStateVersion,
		Graphs:  make([]GraphState, 0, len(a.order)),
		Stats:   a.stats,
	}
	for _, graphID := range a.order {
		record := a.graphs[graphID]
		graph := GraphState{
			ID:    record.id,
			Root:  record.root,
			Nodes: make([]Node, 0, len(record.order)),
		}
		for _, nodeID := range record.order {
			node := record.nodes[nodeID]
			graph.Nodes = append(graph.Nodes, Node{
				ID:   node.ID,
				Refs: cloneRefs(node.Refs),
			})
		}
		state.Graphs = append(state.Graphs, graph)
	}
	return state, nil
}

// Restore 从版本 1 快照恢复审计状态；任何校验失败都返回 ErrInvalidInput 且不改动现状。
func (a *RefExpansionAudit) Restore(state AuditState) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if state.Version != auditStateVersion {
		return ErrInvalidInput
	}

	nextGraphs := make(map[string]*graphRecord, len(state.Graphs))
	nextOrder := make([]string, 0, len(state.Graphs))
	for _, graph := range state.Graphs {
		if graph.ID == "" || graph.Root == "" || len(graph.Nodes) == 0 {
			return ErrInvalidInput
		}
		if _, exists := nextGraphs[graph.ID]; exists {
			return ErrInvalidInput
		}

		byID := make(map[string]Node, len(graph.Nodes))
		nodeOrder := make([]string, 0, len(graph.Nodes))
		for _, node := range graph.Nodes {
			if node.ID == "" {
				return ErrInvalidInput
			}
			if _, exists := byID[node.ID]; exists {
				return ErrInvalidInput
			}
			byID[node.ID] = Node{ID: node.ID, Refs: cloneRefs(node.Refs)}
			nodeOrder = append(nodeOrder, node.ID)
		}
		for _, node := range graph.Nodes {
			for _, ref := range node.Refs {
				if _, ok := byID[ref]; !ok {
					return ErrInvalidInput
				}
			}
		}
		if _, ok := byID[graph.Root]; !ok {
			return ErrInvalidInput
		}

		nextGraphs[graph.ID] = &graphRecord{
			id:    graph.ID,
			root:  graph.Root,
			nodes: byID,
			order: nodeOrder,
		}
		nextOrder = append(nextOrder, graph.ID)
	}

	a.graphs = nextGraphs
	a.order = nextOrder
	a.stats = state.Stats
	return nil
}

// Stats 返回装载与审计计数。
func (a *RefExpansionAudit) Stats() AuditStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

// buildExpansionReport 在持锁状态下对一张不可变图做完整审计，结果对同一输入恒定。
func buildExpansionReport(record *graphRecord, cfg AuditConfig) ExpansionReport {
	report := ExpansionReport{
		GraphID:       record.id,
		Root:          record.root,
		NodeCount:     len(record.nodes),
		InputBytes:    estimateInputBytes(record),
		Cycle:         nil,
		NaiveCount:    "",
		Ratio:         "",
		Amplified:     false,
		FirstOverflow: "",
	}

	reachable := reachableSet(record, record.root)
	report.DistinctCount = len(reachable)
	report.MaxDepth = longestDepth(record, record.root)

	cyclePath := findCyclePath(record, record.root)
	if len(cyclePath) > 0 {
		// 有环时朴素展开无限，朴素数、比值、放大结论与越界路径均不可给出。
		report.Cycle = cyclePath
		return report
	}

	naive := naiveExpansions(record.nodes, record.root)
	rootNaive := naive[record.root]
	report.NaiveCount = rootNaive.String()
	report.Ratio = formatRatio(rootNaive, report.DistinctCount)

	threshold := big.NewInt(cfg.Threshold)
	if rootNaive.Cmp(threshold) > 0 && int64(report.InputBytes) < cfg.MaxInputBytes {
		report.Amplified = true
		report.FirstOverflow = firstOverflowPath(record, naive, cfg.Threshold)
	}
	return report
}

// reachableSet 按对象身份统计从根可达的全部节点。
func reachableSet(record *graphRecord, root string) map[string]struct{} {
	seen := make(map[string]struct{})
	queue := []string{root}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		for _, ref := range record.nodes[id].Refs {
			queue = append(queue, ref)
		}
	}
	return seen
}

// estimateInputBytes 按节点标识长度、每条引用标识长度与固定开销估算报文规模。
func estimateInputBytes(record *graphRecord) int {
	total := inputFixedOverhead
	for _, nodeID := range record.order {
		node := record.nodes[nodeID]
		total += len(node.ID)
		for _, ref := range node.Refs {
			total += len(ref)
		}
	}
	return total
}

// longestDepth 计算展开路径上的最大节点数；环边回到访问中的节点时不继续加深。
func longestDepth(record *graphRecord, root string) int {
	cache := make(map[string]int)
	visiting := make(map[string]bool)

	var dfs func(string) int
	dfs = func(id string) int {
		if depth, ok := cache[id]; ok {
			return depth
		}
		if visiting[id] {
			return 0
		}
		visiting[id] = true
		best := 0
		for _, ref := range record.nodes[id].Refs {
			if depth := dfs(ref); depth > best {
				best = depth
			}
		}
		visiting[id] = false
		cache[id] = 1 + best
		return cache[id]
	}
	return dfs(root)
}

// findCyclePath 按引用顺序做路径 DFS，返回首个回到当前路径上节点的完整环路径（含重复起点）。
func findCyclePath(record *graphRecord, root string) []string {
	const (
		stateUnvisited = 0
		stateOnPath    = 1
		stateDone      = 2
	)
	state := make(map[string]int)
	path := make([]string, 0)
	var cycle []string

	var dfs func(string) bool
	dfs = func(id string) bool {
		state[id] = stateOnPath
		path = append(path, id)

		for _, ref := range record.nodes[id].Refs {
			switch state[ref] {
			case stateOnPath:
				index := 0
				for path[index] != ref {
					index++
				}
				cycle = make([]string, 0, len(path)-index+1)
				cycle = append(cycle, path[index:]...)
				cycle = append(cycle, ref)
				return true
			case stateUnvisited:
				if dfs(ref) {
					return true
				}
			}
		}

		path = path[:len(path)-1]
		state[id] = stateDone
		return false
	}

	dfs(root)
	return cycle
}

// naiveExpansions 以大整数按引用点重复计数：节点自身 1 个实例，每条引用累加目标整棵展开量。
// 同一节点被多处引用时其值按引用次数参与求和，不做身份去重。
func naiveExpansions(nodes map[string]Node, root string) map[string]*big.Int {
	cache := make(map[string]*big.Int)

	var dfs func(string) *big.Int
	dfs = func(id string) *big.Int {
		if value, ok := cache[id]; ok {
			return value
		}
		total := big.NewInt(1)
		for _, ref := range nodes[id].Refs {
			total.Add(total, dfs(ref))
		}
		cache[id] = total
		return total
	}
	dfs(root)
	return cache
}

// formatRatio 计算 naive/distinct，四舍五入保留两位小数并去掉多余的零。
func formatRatio(naive *big.Int, distinct int) string {
	if distinct <= 0 {
		return ""
	}
	denominator := big.NewInt(int64(distinct))
	scaled := new(big.Int).Mul(naive, big.NewInt(100))
	quotient, remainder := new(big.Int).QuoRem(scaled, denominator, new(big.Int))
	if new(big.Int).Lsh(remainder, 1).Cmp(denominator) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	whole := new(big.Int).Quo(quotient, big.NewInt(100))
	fraction := new(big.Int).Rem(quotient, big.NewInt(100))
	fractionText := strings.TrimRight(fmt.Sprintf("%02d", fraction.Int64()), "0")
	if fractionText == "" {
		return whole.String()
	}
	return whole.String() + "." + fractionText
}

// firstOverflowPath 从根按前序检查第一个自身展开量严格超过阈值的节点，返回斜杠连接的路径。
func firstOverflowPath(record *graphRecord, naive map[string]*big.Int, threshold int64) string {
	limit := big.NewInt(threshold)
	path := make([]string, 0)

	var walk func(string) string
	walk = func(id string) string {
		path = append(path, id)
		defer func() { path = path[:len(path)-1] }()

		if value := naive[id]; value != nil && value.Cmp(limit) > 0 {
			return strings.Join(path, "/")
		}
		for _, ref := range record.nodes[id].Refs {
			if result := walk(ref); result != "" {
				return result
			}
		}
		return ""
	}
	return walk(record.root)
}
