package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidPredicate 表示谓词节点的形状不符合约定。
	ErrInvalidPredicate = errors.New("invalid predicate")
	// ErrUnknownRef 表示引用指向了不存在的节点或任务。
	ErrUnknownRef = errors.New("unknown reference")
	// ErrDuplicateQuest 表示任务标识重复。
	ErrDuplicateQuest = errors.New("duplicate quest")
	// ErrUnknownQuest 表示任务标识没有登记。
	ErrUnknownQuest = errors.New("unknown quest")
	// ErrCycle 表示条件图里存在环。
	ErrCycle = errors.New("cycle detected")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PredKind 是谓词节点的种类。
type PredKind int

const (
	// PredFact 是事实叶子。
	PredFact PredKind = iota
	// PredAnd 是与节点，子节点全部满足才满足。
	PredAnd
	// PredOr 是或节点，任一子节点满足即满足。
	PredOr
	// PredNot 是取反节点，只能套在事实叶子上。
	PredNot
	// PredRef 是指向另一个节点的引用。
	PredRef
)

// Predicate 是条件树里的一个节点。
type Predicate struct {
	NodeID   string
	Kind     PredKind
	Fact     string
	Ref      string
	Children []Predicate
}

// QuestSpec 描述一个任务的前置条件与解锁授予。
type QuestSpec struct {
	ID     string
	Root   Predicate
	Grants []string
}

// QuestGap 是一个仍锁定任务的缺口。
type QuestGap struct {
	Quest string
	Gap   []string
}

// FrontierReport 是一批求值的结果。
type FrontierReport struct {
	Batch    int
	Unlocked []string
	Locked   []QuestGap
	Granted  []string
}

// FrontierStats 是当前读数。
type FrontierStats struct {
	Quests   int
	Facts    int
	Batches  int
	Unlocked int
	Pending  int
}

// FrontierState 是可持久化的条件图与求值状态。
type FrontierState struct {
	Version  int
	Quests   []QuestSpec
	Facts    []string
	Pending  []string
	Unlocked []string
	Batch    int
	Last     FrontierReport
}

// CycleError 是带环上节点路径的环错误。
type CycleError struct {
	Path []string
}

// Error 实现 error 接口。
func (e *CycleError) Error() string {
	return fmt.Sprintf("%v: %s", ErrCycle, strings.Join(e.Path, " -> "))
}

// Unwrap 让 errors.Is 能匹配 ErrCycle。
func (e *CycleError) Unwrap() error { return ErrCycle }

// UnlockFrontier 维护任务前置条件图并按批求值缺口。
type UnlockFrontier struct {
	mu       sync.Mutex
	quests   map[string]QuestSpec
	facts    map[string]bool
	pending  []string
	unlocked map[string]bool
	batch    int
	last     FrontierReport
}

// NewUnlockFrontier 创建一张空的条件图。
func NewUnlockFrontier() *UnlockFrontier {
	f := &UnlockFrontier{}
	f.init()
	return f
}

func (f *UnlockFrontier) init() {
	if f.quests == nil {
		f.quests = make(map[string]QuestSpec)
	}
	if f.facts == nil {
		f.facts = make(map[string]bool)
	}
	if f.unlocked == nil {
		f.unlocked = make(map[string]bool)
	}
}

// AddQuest 登记一个任务并立即校验整张条件图。
func (f *UnlockFrontier) AddQuest(id string, root Predicate, grants []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	if id == "" {
		return ErrInvalidInput
	}
	if _, exists := f.quests[id]; exists {
		return ErrDuplicateQuest
	}
	if err := validateQuestMeta(QuestSpec{ID: id, Grants: grants}); err != nil {
		return err
	}

	candidate := cloneQuestMap(f.quests)
	candidate[id] = QuestSpec{
		ID:     id,
		Root:   clonePredicate(root),
		Grants: cloneStrings(grants),
	}
	if _, err := compileGraph(candidate); err != nil {
		return err
	}

	f.quests = candidate
	return nil
}

// Load 一次性登记一组任务，全部合法才生效。
func (f *UnlockFrontier) Load(specs []QuestSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	pendingIDs := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		if spec.ID == "" {
			return ErrInvalidInput
		}
		if _, exists := f.quests[spec.ID]; exists {
			return ErrDuplicateQuest
		}
		if _, exists := pendingIDs[spec.ID]; exists {
			return ErrDuplicateQuest
		}
		pendingIDs[spec.ID] = struct{}{}
		if err := validateQuestMeta(spec); err != nil {
			return err
		}
	}

	candidate := cloneQuestMap(f.quests)
	for _, spec := range specs {
		candidate[spec.ID] = cloneQuestSpec(spec)
	}
	if _, err := compileGraph(candidate); err != nil {
		return err
	}

	f.quests = candidate
	return nil
}

// RemoveQuest 移除一个任务。
func (f *UnlockFrontier) RemoveQuest(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	if id == "" {
		return ErrInvalidInput
	}
	if _, exists := f.quests[id]; !exists {
		return ErrUnknownQuest
	}

	candidate := cloneQuestMap(f.quests)
	delete(candidate, id)
	if len(candidate) > 0 {
		if _, err := compileGraph(candidate); err != nil {
			return err
		}
	}

	f.quests = candidate
	delete(f.unlocked, id)
	f.last.Unlocked = filterString(f.last.Unlocked, id)
	f.last.Locked = filterQuestGap(f.last.Locked, id)
	return nil
}

// QuestCount 返回已登记任务数。
func (f *UnlockFrontier) QuestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.quests)
}

// SetFact 设置一个事实的取值。
func (f *UnlockFrontier) SetFact(name string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	if name == "" {
		return ErrInvalidInput
	}
	if on {
		f.facts[name] = true
	} else {
		delete(f.facts, name)
	}
	return nil
}

// ClearFact 移除一个事实。
func (f *UnlockFrontier) ClearFact(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	if name == "" {
		return ErrInvalidInput
	}
	delete(f.facts, name)
	return nil
}

// Facts 返回当前为真的事实，按字典序排列。
func (f *UnlockFrontier) Facts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return sortedFactNames(f.facts)
}

// Advance 按进入时的事实快照求值一批任务。
func (f *UnlockFrontier) Advance() (FrontierReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	graph, err := compileGraph(f.quests)
	if err != nil {
		return FrontierReport{}, err
	}

	facts := cloneFactMap(f.facts)
	report := FrontierReport{Batch: f.batch + 1}
	memo := make(map[string]predicateResult)

	pendingSet := make(map[string]struct{}, len(f.pending))
	for _, name := range f.pending {
		pendingSet[name] = struct{}{}
	}

	for _, id := range sortedQuestIDs(f.quests) {
		if f.unlocked[id] {
			continue
		}

		result := evalNode(graph, graph.roots[id], facts, memo)
		if !result.satisfied {
			report.Locked = append(report.Locked, QuestGap{
				Quest: id,
				Gap:   cloneStrings(result.gap),
			})
			continue
		}

		f.unlocked[id] = true
		report.Unlocked = append(report.Unlocked, id)
		for _, grant := range f.quests[id].Grants {
			if grant == "" {
				continue
			}
			if facts[grant] {
				continue
			}
			if _, exists := pendingSet[grant]; exists {
				continue
			}
			pendingSet[grant] = struct{}{}
			f.pending = append(f.pending, grant)
			report.Granted = append(report.Granted, grant)
		}
	}

	f.batch = report.Batch
	f.last = cloneReport(report)
	return cloneReport(report), nil
}

// Commit 把上一批排队的授予事实写入事实集。
func (f *UnlockFrontier) Commit() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	written := len(f.pending)
	for _, name := range f.pending {
		f.facts[name] = true
	}
	f.pending = nil
	return written
}

// Report 返回最近一批的求值结果。
func (f *UnlockFrontier) Report() FrontierReport {
	f.mu.Lock()
	defer f.mu.Unlock()
	return cloneReport(f.last)
}

// Gaps 返回某个任务当前的缺口。
func (f *UnlockFrontier) Gaps(questID string) ([]string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	spec, exists := f.quests[questID]
	if !exists {
		return nil, false
	}
	graph, err := compileGraph(f.quests)
	if err != nil {
		return nil, false
	}
	result := evalNode(graph, graph.roots[spec.ID], cloneFactMap(f.facts), make(map[string]predicateResult))
	return cloneStrings(result.gap), true
}

// Snapshot 导出条件图与求值状态。
func (f *UnlockFrontier) Snapshot() FrontierState {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.init()

	quests := make([]QuestSpec, 0, len(f.quests))
	for _, id := range sortedQuestIDs(f.quests) {
		quests = append(quests, cloneQuestSpec(f.quests[id]))
	}

	unlocked := make([]string, 0, len(f.unlocked))
	for id := range f.unlocked {
		unlocked = append(unlocked, id)
	}
	sort.Strings(unlocked)

	return FrontierState{
		Version:  1,
		Quests:   quests,
		Facts:    sortedFactNames(f.facts),
		Pending:  cloneStrings(f.pending),
		Unlocked: unlocked,
		Batch:    f.batch,
		Last:     cloneReport(f.last),
	}
}

// Restore 从快照恢复条件图与求值状态。
func (f *UnlockFrontier) Restore(st FrontierState) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if st.Version != 1 {
		return ErrInvalidSnapshot
	}

	quests := make(map[string]QuestSpec, len(st.Quests))
	for _, spec := range st.Quests {
		if spec.ID == "" {
			return invalidSnapshot("empty quest id")
		}
		if _, exists := quests[spec.ID]; exists {
			return invalidSnapshot("duplicate quest %q", spec.ID)
		}
		if err := validateQuestMeta(spec); err != nil {
			return invalidSnapshot("%v", err)
		}
		quests[spec.ID] = cloneQuestSpec(spec)
	}
	if _, err := compileGraph(quests); err != nil {
		return invalidSnapshot("%v", err)
	}

	facts, err := factMapFromSlice(st.Facts)
	if err != nil {
		return invalidSnapshot("%v", err)
	}
	pending, err := uniqueStrings(st.Pending)
	if err != nil {
		return invalidSnapshot("invalid pending facts: %v", err)
	}
	unlocked, err := stringSetFromSlice(st.Unlocked)
	if err != nil {
		return invalidSnapshot("invalid unlocked set: %v", err)
	}
	for id := range unlocked {
		if _, exists := quests[id]; !exists {
			return invalidSnapshot("unlocked unknown quest %q", id)
		}
	}
	if st.Batch < 0 {
		return invalidSnapshot("negative batch")
	}

	last := cloneReport(st.Last)
	if err := validateSnapshotReport(last, st.Batch, quests, unlocked); err != nil {
		return err
	}

	f.quests = quests
	f.facts = facts
	f.pending = pending
	f.unlocked = unlocked
	f.batch = st.Batch
	f.last = last
	return nil
}

// Stats 返回任务、事实与批次读数。
func (f *UnlockFrontier) Stats() FrontierStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return FrontierStats{
		Quests:   len(f.quests),
		Facts:    len(f.facts),
		Batches:  f.batch,
		Unlocked: len(f.unlocked),
		Pending:  len(f.pending),
	}
}

func validateQuestMeta(spec QuestSpec) error {
	if spec.ID == "" {
		return ErrInvalidInput
	}
	for _, grant := range spec.Grants {
		if grant == "" {
			return ErrInvalidInput
		}
	}
	return nil
}

type compiledNode struct {
	full     string
	questID  string
	pred     Predicate
	children []string
	target   string
}

type compiledGraph struct {
	nodes map[string]*compiledNode
	roots map[string]string
}

func compileGraph(quests map[string]QuestSpec) (*compiledGraph, error) {
	graph := &compiledGraph{
		nodes: make(map[string]*compiledNode),
		roots: make(map[string]string, len(quests)),
	}

	for _, id := range sortedQuestIDs(quests) {
		spec := quests[id]
		root, err := graph.addNode(id, spec.Root)
		if err != nil {
			return nil, err
		}
		graph.roots[id] = root
	}

	for _, full := range sortedNodeNames(graph.nodes) {
		node := graph.nodes[full]
		switch node.pred.Kind {
		case PredRef:
			target, ok := graph.resolveNode(node.questID, node.pred.Ref)
			if !ok {
				return nil, ErrUnknownRef
			}
			node.target = target
		case PredFact, PredNot:
			if strings.HasPrefix(node.pred.Fact, "quest:") {
				questID := strings.TrimPrefix(node.pred.Fact, "quest:")
				if _, exists := graph.roots[questID]; !exists {
					return nil, ErrUnknownRef
				}
			}
		}
	}

	if err := graph.detectCycle(); err != nil {
		return nil, err
	}
	return graph, nil
}

func (g *compiledGraph) addNode(questID string, pred Predicate) (string, error) {
	if pred.NodeID == "" {
		return "", ErrInvalidPredicate
	}
	switch pred.Kind {
	case PredFact:
		if pred.Fact == "" || pred.Ref != "" || len(pred.Children) != 0 {
			return "", ErrInvalidPredicate
		}
	case PredAnd, PredOr:
		if pred.Fact != "" || pred.Ref != "" || len(pred.Children) < 2 {
			return "", ErrInvalidPredicate
		}
	case PredNot:
		if pred.Fact == "" || pred.Ref != "" || len(pred.Children) != 0 {
			return "", ErrInvalidPredicate
		}
	case PredRef:
		if pred.Ref == "" || pred.Fact != "" || len(pred.Children) != 0 {
			return "", ErrInvalidPredicate
		}
	default:
		return "", ErrInvalidPredicate
	}

	full := questID + "/" + pred.NodeID
	if _, exists := g.nodes[full]; exists {
		return "", ErrInvalidPredicate
	}
	node := &compiledNode{
		full:    full,
		questID: questID,
		pred:    pred,
	}
	g.nodes[full] = node

	if pred.Kind == PredAnd || pred.Kind == PredOr {
		node.children = make([]string, 0, len(pred.Children))
		for _, child := range pred.Children {
			childFull, err := g.addNode(questID, child)
			if err != nil {
				return "", err
			}
			node.children = append(node.children, childFull)
		}
	}
	return full, nil
}

func (g *compiledGraph) resolveNode(questID, ref string) (string, bool) {
	if strings.HasPrefix(ref, "quest:") {
		root, exists := g.roots[strings.TrimPrefix(ref, "quest:")]
		return root, exists
	}
	if _, exists := g.nodes[questID+"/"+ref]; exists {
		return questID + "/" + ref, true
	}
	if _, exists := g.nodes[ref]; exists {
		return ref, true
	}
	return "", false
}

func (g *compiledGraph) detectCycle() error {
	const (
		unvisited = iota
		visiting
		visited
	)

	state := make(map[string]int, len(g.nodes))
	stack := make([]string, 0, len(g.nodes))

	var visit func(string) error
	visit = func(full string) error {
		state[full] = visiting
		stack = append(stack, full)

		for _, next := range g.edges(full) {
			switch state[next] {
			case unvisited:
				if err := visit(next); err != nil {
					return err
				}
			case visiting:
				start := 0
				for i := len(stack) - 1; i >= 0; i-- {
					if stack[i] == next {
						start = i
						break
					}
				}
				path := append([]string(nil), stack[start:]...)
				path = append(path, next)
				return &CycleError{Path: path}
			}
		}

		stack = stack[:len(stack)-1]
		state[full] = visited
		return nil
	}

	order := make([]string, 0, len(g.nodes))
	roots := make([]string, 0, len(g.roots))
	for _, full := range g.roots {
		roots = append(roots, full)
	}
	sort.Strings(roots)
	order = append(order, roots...)
	order = append(order, sortedNodeNames(g.nodes)...)

	for _, full := range order {
		if state[full] == unvisited {
			if err := visit(full); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *compiledGraph) edges(full string) []string {
	node := g.nodes[full]
	if node.pred.Kind == PredRef {
		return []string{node.target}
	}
	return node.children
}

type predicateResult struct {
	satisfied bool
	gap       []string
}

func evalNode(graph *compiledGraph, full string, facts map[string]bool, memo map[string]predicateResult) predicateResult {
	if result, exists := memo[full]; exists {
		return predicateResult{satisfied: result.satisfied, gap: cloneStrings(result.gap)}
	}

	node := graph.nodes[full]
	var result predicateResult
	switch node.pred.Kind {
	case PredFact:
		if facts[node.pred.Fact] {
			result.satisfied = true
		} else {
			result.gap = []string{node.pred.Fact}
		}
	case PredNot:
		if !facts[node.pred.Fact] {
			result.satisfied = true
		} else {
			result.gap = []string{node.pred.Fact}
		}
	case PredRef:
		result = evalNode(graph, node.target, facts, memo)
	case PredAnd:
		result.satisfied = true
		var gaps []string
		for _, child := range node.children {
			childResult := evalNode(graph, child, facts, memo)
			if !childResult.satisfied {
				result.satisfied = false
				gaps = append(gaps, childResult.gap...)
			}
		}
		result.gap = normalizeFacts(gaps)
	case PredOr:
		var (
			haveBest bool
			bestGap  []string
			bestID   string
		)
		for _, child := range node.children {
			childResult := evalNode(graph, child, facts, memo)
			if childResult.satisfied {
				result.satisfied = true
				break
			}
			childID := graph.nodes[child].pred.NodeID
			if !haveBest || len(childResult.gap) < len(bestGap) ||
				(len(childResult.gap) == len(bestGap) && childID < bestID) {
				haveBest = true
				bestGap = cloneStrings(childResult.gap)
				bestID = childID
			}
		}
		if !result.satisfied {
			result.gap = bestGap
		}
	}

	memo[full] = predicateResult{satisfied: result.satisfied, gap: cloneStrings(result.gap)}
	return result
}

func normalizeFacts(facts []string) []string {
	if len(facts) == 0 {
		return nil
	}
	sort.Strings(facts)
	out := facts[:0]
	for _, fact := range facts {
		if fact == "" || (len(out) > 0 && out[len(out)-1] == fact) {
			continue
		}
		out = append(out, fact)
	}
	return out
}

func sortedFactNames(facts map[string]bool) []string {
	names := make([]string, 0, len(facts))
	for name := range facts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedQuestIDs(quests map[string]QuestSpec) []string {
	ids := make([]string, 0, len(quests))
	for id := range quests {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func sortedNodeNames(nodes map[string]*compiledNode) []string {
	names := make([]string, 0, len(nodes))
	for name := range nodes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func clonePredicate(pred Predicate) Predicate {
	out := pred
	if pred.Children != nil {
		out.Children = make([]Predicate, len(pred.Children))
		for i, child := range pred.Children {
			out.Children[i] = clonePredicate(child)
		}
	}
	return out
}

func cloneQuestSpec(spec QuestSpec) QuestSpec {
	return QuestSpec{
		ID:     spec.ID,
		Root:   clonePredicate(spec.Root),
		Grants: cloneStrings(spec.Grants),
	}
}

func cloneQuestMap(quests map[string]QuestSpec) map[string]QuestSpec {
	out := make(map[string]QuestSpec, len(quests))
	for id, spec := range quests {
		out[id] = cloneQuestSpec(spec)
	}
	return out
}

func cloneFactMap(facts map[string]bool) map[string]bool {
	out := make(map[string]bool, len(facts))
	for name, on := range facts {
		if on {
			out[name] = true
		}
	}
	return out
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

func cloneReport(report FrontierReport) FrontierReport {
	out := report
	out.Unlocked = cloneStrings(report.Unlocked)
	out.Granted = cloneStrings(report.Granted)
	if report.Locked != nil {
		out.Locked = make([]QuestGap, len(report.Locked))
		for i, item := range report.Locked {
			out.Locked[i] = QuestGap{
				Quest: item.Quest,
				Gap:   cloneStrings(item.Gap),
			}
		}
	}
	return out
}

func filterString(values []string, excluded string) []string {
	if values == nil {
		return nil
	}
	out := values[:0]
	for _, value := range values {
		if value != excluded {
			out = append(out, value)
		}
	}
	return out
}

func filterQuestGap(values []QuestGap, excluded string) []QuestGap {
	if values == nil {
		return nil
	}
	out := values[:0]
	for _, value := range values {
		if value.Quest != excluded {
			out = append(out, value)
		}
	}
	return out
}

func factMapFromSlice(names []string) (map[string]bool, error) {
	facts := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" {
			return nil, fmt.Errorf("empty fact name")
		}
		if facts[name] {
			return nil, fmt.Errorf("duplicate fact %q", name)
		}
		facts[name] = true
	}
	return facts, nil
}

func uniqueStrings(values []string) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			return nil, fmt.Errorf("empty value")
		}
		if _, exists := seen[value]; exists {
			return nil, fmt.Errorf("duplicate value %q", value)
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out, nil
}

func stringSetFromSlice(values []string) (map[string]bool, error) {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" {
			return nil, fmt.Errorf("empty value")
		}
		if out[value] {
			return nil, fmt.Errorf("duplicate value %q", value)
		}
		out[value] = true
	}
	return out, nil
}

func validateSnapshotReport(report FrontierReport, batch int, quests map[string]QuestSpec, unlocked map[string]bool) error {
	if report.Batch != batch {
		return invalidSnapshot("last report batch %d does not match batch %d", report.Batch, batch)
	}
	if batch == 0 && (len(unlocked) > 0 || len(report.Unlocked) > 0 || len(report.Locked) > 0 || len(report.Granted) > 0) {
		return invalidSnapshot("unlocked state without an advance batch")
	}

	unlockedInReport, err := stringSetFromSlice(report.Unlocked)
	if err != nil {
		return invalidSnapshot("invalid last unlocked list: %v", err)
	}
	for id := range unlockedInReport {
		if _, exists := quests[id]; !exists {
			return invalidSnapshot("last report contains unknown quest %q", id)
		}
		if !unlocked[id] {
			return invalidSnapshot("last report unlocked quest %q is not unlocked", id)
		}
	}

	lockedQuests := make(map[string]struct{}, len(report.Locked))
	for _, item := range report.Locked {
		if item.Quest == "" {
			return invalidSnapshot("last report contains an empty locked quest")
		}
		if _, exists := lockedQuests[item.Quest]; exists {
			return invalidSnapshot("last report contains duplicate locked quest %q", item.Quest)
		}
		lockedQuests[item.Quest] = struct{}{}
		if _, exists := quests[item.Quest]; !exists {
			return invalidSnapshot("last report contains unknown quest %q", item.Quest)
		}
		if unlocked[item.Quest] {
			return invalidSnapshot("last report locked quest %q is already unlocked", item.Quest)
		}
		if _, exists := unlockedInReport[item.Quest]; exists {
			return invalidSnapshot("last report contains quest %q in both lists", item.Quest)
		}
		for _, gap := range item.Gap {
			if gap == "" {
				return invalidSnapshot("last report contains an empty gap fact")
			}
		}
	}

	if _, err := stringSetFromSlice(report.Granted); err != nil {
		return invalidSnapshot("invalid last granted list: %v", err)
	}
	return nil
}

func invalidSnapshot(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidSnapshot, fmt.Sprintf(format, args...))
}
