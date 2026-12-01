package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示节点类型、进程号或快照字段不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownNode 表示节点标识不存在。
	ErrUnknownNode = errors.New("unknown node")
	// ErrRootImmutable 表示根节点不能改型。
	ErrRootImmutable = errors.New("root immutable")
	// ErrDomainUnderThreaded 表示 threaded 节点下不能放 domain 子节点。
	ErrDomainUnderThreaded = errors.New("domain under threaded")
	// ErrThreadedParent 表示 threaded 节点的父节点类型不对。
	ErrThreadedParent = errors.New("threaded parent required")
	// ErrThreadGranularity 表示不能把整个进程挂进 threaded 节点。
	ErrThreadGranularity = errors.New("thread granularity required")
	// ErrThreadedDescendant 表示改回 domain 时仍有 threaded 后代。
	ErrThreadedDescendant = errors.New("threaded descendant")
	// ErrProcessesAttached 表示子树里还有直属进程，不能整体改型。
	ErrProcessesAttached = errors.New("processes attached")
	// ErrNotThreaded 表示目标节点不是 threaded 类型。
	ErrNotThreaded = errors.New("not a threaded node")
	// ErrUnknownThread 表示线程记录不存在。
	ErrUnknownThread = errors.New("unknown thread")
)

// NodeType 是 cgroup v2 节点的类型。
type NodeType int

const (
	// NodeDomain 是普通域节点。
	NodeDomain NodeType = iota
	// NodeDomainThreaded 是线程化子树的根。
	NodeDomainThreaded
	// NodeThreaded 是线程化节点。
	NodeThreaded
)

// String 返回节点类型的可读名称。
func (t NodeType) String() string {
	switch t {
	case NodeDomain:
		return "domain"
	case NodeDomainThreaded:
		return "domain threaded"
	case NodeThreaded:
		return "threaded"
	default:
		return "unknown"
	}
}

func validNodeType(t NodeType) bool {
	return t == NodeDomain || t == NodeDomainThreaded || t == NodeThreaded
}

// ThreadRef 是一条线程归属记录。
type ThreadRef struct {
	PID int
	TID int
}

// NodeInfo 是一个节点的完整状态。
type NodeInfo struct {
	ID        string
	Parent    string
	Type      NodeType
	Processes []int
	Threads   []ThreadRef
	Children  []string
}

// DomainStats 汇总节点、进程与线程计数。
type DomainStats struct {
	Nodes          int
	Domain         int
	DomainThreaded int
	Threaded       int
	Processes      int
	Threads        int
}

// DomainSnapshot 是整棵树的快照。
type DomainSnapshot struct {
	Version int
	Nodes   []NodeInfo
	NextID  int
}

type domainNode struct {
	id        string
	parent    string
	typ       NodeType
	processes map[int]struct{}
	threads   map[ThreadRef]struct{}
	children  []string
}

func newDomainNode(id, parent string, typ NodeType) *domainNode {
	return &domainNode{
		id:        id,
		parent:    parent,
		typ:       typ,
		processes: make(map[int]struct{}),
		threads:   make(map[ThreadRef]struct{}),
	}
}

// ThreadedDomain 维护线程化子树的类型格架与归属。
type ThreadedDomain struct {
	mu           sync.RWMutex
	nodes        map[string]*domainNode
	processOwner map[int]string
	threadOwner  map[ThreadRef]string
	nextID       int
}

// NewThreadedDomain 创建只有根节点的树。
func NewThreadedDomain() *ThreadedDomain {
	d := &ThreadedDomain{
		nodes:        make(map[string]*domainNode),
		processOwner: make(map[int]string),
		threadOwner:  make(map[ThreadRef]string),
		nextID:       1,
	}
	d.nodes["root"] = newDomainNode("root", "", NodeDomain)
	return d
}

// Create 在父节点下创建一个指定类型的子节点。
func (d *ThreadedDomain) Create(parentID string, typ NodeType) (string, error) {
	if !validNodeType(typ) {
		return "", ErrInvalidInput
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	parent, ok := d.nodes[parentID]
	if !ok {
		return "", ErrUnknownNode
	}

	switch parent.typ {
	case NodeDomain:
		if typ == NodeThreaded {
			return "", ErrThreadedParent
		}
	case NodeDomainThreaded:
		// domain threaded 是线程化子树根，允许三种类型的直接子节点。
	case NodeThreaded:
		if typ == NodeDomain {
			return "", ErrDomainUnderThreaded
		}
		if typ == NodeDomainThreaded {
			return "", ErrThreadedParent
		}
	default:
		return "", ErrInvalidInput
	}

	id := d.newNodeIDLocked()
	child := newDomainNode(id, parentID, typ)
	d.nodes[id] = child
	parent.children = append(parent.children, id)
	return id, nil
}

// CreateThreaded 在线程化子树下创建一个 threaded 子节点。
func (d *ThreadedDomain) CreateThreaded(parentID string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	parent, ok := d.nodes[parentID]
	if !ok {
		return "", ErrUnknownNode
	}
	if parent.typ != NodeDomainThreaded && parent.typ != NodeThreaded {
		return "", ErrThreadedParent
	}

	id := d.newNodeIDLocked()
	child := newDomainNode(id, parentID, NodeThreaded)
	d.nodes[id] = child
	parent.children = append(parent.children, id)
	return id, nil
}

func (d *ThreadedDomain) newNodeIDLocked() string {
	for {
		id := fmt.Sprintf("node-%d", d.nextID)
		d.nextID++
		if _, exists := d.nodes[id]; !exists {
			return id
		}
	}
}

// SetType 改变节点类型，必要时整棵子树一起改型。
func (d *ThreadedDomain) SetType(nodeID string, typ NodeType) error {
	if !validNodeType(typ) {
		return ErrInvalidInput
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return ErrUnknownNode
	}
	if nodeID == "root" {
		return ErrRootImmutable
	}

	switch typ {
	case NodeDomainThreaded:
		return d.setDomainThreadedLocked(node)
	case NodeThreaded:
		return d.setThreadedLocked(node)
	case NodeDomain:
		return d.setDomainLocked(node)
	default:
		return ErrInvalidInput
	}
}

func (d *ThreadedDomain) setDomainThreadedLocked(node *domainNode) error {
	parent, ok := d.nodes[node.parent]
	if !ok {
		return ErrUnknownNode
	}
	if parent.typ == NodeThreaded {
		return ErrThreadedParent
	}
	if node.typ == NodeThreaded && len(node.threads) > 0 {
		return ErrInvalidInput
	}

	subtree := d.collectSubtreeLocked(node.id)
	for _, id := range subtree[1:] {
		if len(d.nodes[id].processes) > 0 {
			return ErrProcessesAttached
		}
	}

	node.typ = NodeDomainThreaded
	for _, id := range subtree[1:] {
		d.nodes[id].typ = NodeThreaded
	}
	return nil
}

func (d *ThreadedDomain) setThreadedLocked(node *domainNode) error {
	parent, ok := d.nodes[node.parent]
	if !ok {
		return ErrUnknownNode
	}
	if parent.typ != NodeDomainThreaded && parent.typ != NodeThreaded {
		return ErrThreadedParent
	}

	subtree := d.collectSubtreeLocked(node.id)
	for _, id := range subtree {
		if len(d.nodes[id].processes) > 0 {
			return ErrProcessesAttached
		}
	}

	for _, id := range subtree {
		d.nodes[id].typ = NodeThreaded
	}
	return nil
}

func (d *ThreadedDomain) setDomainLocked(node *domainNode) error {
	switch node.typ {
	case NodeDomain:
		return nil
	case NodeThreaded:
		return ErrDomainUnderThreaded
	}

	subtree := d.collectSubtreeLocked(node.id)
	for _, id := range subtree[1:] {
		if d.nodes[id].typ == NodeThreaded {
			return ErrThreadedDescendant
		}
	}
	node.typ = NodeDomain
	return nil
}

func (d *ThreadedDomain) collectSubtreeLocked(rootID string) []string {
	seen := make(map[string]struct{})
	result := make([]string, 0)
	var walk func(string)
	walk = func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		node, ok := d.nodes[id]
		if !ok {
			return
		}
		seen[id] = struct{}{}
		result = append(result, id)
		for _, childID := range node.children {
			walk(childID)
		}
	}
	walk(rootID)
	return result
}

// AttachProcess 把一个进程整体挂到节点上，节点必须是 domain 或 domain threaded。
func (d *ThreadedDomain) AttachProcess(nodeID string, pid int) error {
	if pid <= 0 {
		return ErrInvalidInput
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return ErrUnknownNode
	}
	if node.typ == NodeThreaded {
		return ErrThreadGranularity
	}

	if ownerID, attached := d.processOwner[pid]; attached {
		if ownerID == nodeID {
			return nil
		}
		if owner, exists := d.nodes[ownerID]; exists {
			delete(owner.processes, pid)
		}
	}

	node.processes[pid] = struct{}{}
	d.processOwner[pid] = nodeID
	return nil
}

// AttachThread 把一条线程挂到 threaded 节点上。
func (d *ThreadedDomain) AttachThread(nodeID string, pid, tid int) error {
	if pid <= 0 || tid <= 0 {
		return ErrInvalidInput
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return ErrUnknownNode
	}
	if node.typ != NodeThreaded {
		return ErrNotThreaded
	}

	ref := ThreadRef{PID: pid, TID: tid}
	if ownerID, attached := d.threadOwner[ref]; attached {
		if ownerID == nodeID {
			return nil
		}
		if owner, exists := d.nodes[ownerID]; exists {
			delete(owner.threads, ref)
		}
	}

	node.threads[ref] = struct{}{}
	d.threadOwner[ref] = nodeID
	return nil
}

// MigrateThread 把已有线程记录迁移到另一个 threaded 节点。
func (d *ThreadedDomain) MigrateThread(targetID string, pid, tid int) error {
	if pid <= 0 || tid <= 0 {
		return ErrInvalidInput
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	target, ok := d.nodes[targetID]
	if !ok {
		return ErrUnknownNode
	}
	if target.typ != NodeThreaded {
		return ErrNotThreaded
	}

	ref := ThreadRef{PID: pid, TID: tid}
	sourceID, ok := d.threadOwner[ref]
	if !ok {
		return ErrUnknownThread
	}
	if sourceID == targetID {
		return nil
	}

	source, ok := d.nodes[sourceID]
	if !ok {
		return ErrUnknownThread
	}
	if _, ok := source.threads[ref]; !ok {
		return ErrUnknownThread
	}

	delete(source.threads, ref)
	target.threads[ref] = struct{}{}
	d.threadOwner[ref] = targetID
	return nil
}

// EffectiveType 返回节点的当前类型。
func (d *ThreadedDomain) EffectiveType(nodeID string) (NodeType, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return 0, false
	}
	return node.typ, true
}

// Node 返回节点状态副本。
func (d *ThreadedDomain) Node(nodeID string) (NodeInfo, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return NodeInfo{}, false
	}
	return d.nodeInfoLocked(node), true
}

func (d *ThreadedDomain) nodeInfoLocked(node *domainNode) NodeInfo {
	processes := make([]int, 0, len(node.processes))
	for pid := range node.processes {
		processes = append(processes, pid)
	}
	sort.Ints(processes)

	threads := make([]ThreadRef, 0, len(node.threads))
	for ref := range node.threads {
		threads = append(threads, ref)
	}
	sort.Slice(threads, func(i, j int) bool {
		if threads[i].PID != threads[j].PID {
			return threads[i].PID < threads[j].PID
		}
		return threads[i].TID < threads[j].TID
	})

	children := append([]string(nil), node.children...)
	if len(children) == 0 {
		children = []string{}
	}

	return NodeInfo{
		ID:        node.id,
		Parent:    node.parent,
		Type:      node.typ,
		Processes: processes,
		Threads:   threads,
		Children:  children,
	}
}

// Children 返回子节点标识。
func (d *ThreadedDomain) Children(nodeID string) []string {
	d.mu.RLock()
	defer d.mu.RUnlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return nil
	}
	children := append([]string(nil), node.children...)
	if len(children) == 0 {
		return []string{}
	}
	return children
}

// Threads 返回节点上的线程记录。
func (d *ThreadedDomain) Threads(nodeID string) []ThreadRef {
	d.mu.RLock()
	defer d.mu.RUnlock()

	node, ok := d.nodes[nodeID]
	if !ok {
		return nil
	}

	threads := make([]ThreadRef, 0, len(node.threads))
	for ref := range node.threads {
		threads = append(threads, ref)
	}
	sort.Slice(threads, func(i, j int) bool {
		if threads[i].PID != threads[j].PID {
			return threads[i].PID < threads[j].PID
		}
		return threads[i].TID < threads[j].TID
	})
	if len(threads) == 0 {
		return []ThreadRef{}
	}
	return threads
}

// ValidateSubtree 校验子树类型与进程归属是否自洽。
func (d *ThreadedDomain) ValidateSubtree(nodeID string) error {
	d.mu.RLock()
	defer d.mu.RUnlock()

	root, ok := d.nodes[nodeID]
	if !ok {
		return ErrUnknownNode
	}

	if nodeID != "root" {
		parent, ok := d.nodes[root.parent]
		if !ok {
			return ErrUnknownNode
		}
		if err := validParentChild(parent, root); err != nil {
			return err
		}
	}

	subtree := d.collectSubtreeLocked(nodeID)
	for _, id := range subtree {
		node := d.nodes[id]
		if !validNodeType(node.typ) {
			return ErrInvalidInput
		}
		if node.typ != NodeThreaded && len(node.threads) > 0 {
			return ErrNotThreaded
		}
		if node.typ == NodeThreaded && len(node.processes) > 0 {
			return ErrThreadGranularity
		}

		for _, childID := range node.children {
			child, ok := d.nodes[childID]
			if !ok {
				return ErrUnknownNode
			}
			if child.parent != node.id {
				return ErrInvalidInput
			}
			if err := validParentChild(node, child); err != nil {
				return err
			}
		}
	}
	return nil
}

func validParentChild(parent, child *domainNode) error {
	switch parent.typ {
	case NodeThreaded:
		if child.typ == NodeDomain {
			return ErrDomainUnderThreaded
		}
		if child.typ != NodeThreaded {
			return ErrThreadedParent
		}
	case NodeDomain:
		if child.typ == NodeThreaded {
			return ErrThreadedParent
		}
	case NodeDomainThreaded:
		// domain threaded 节点允许三种类型的直接子节点。
	default:
		return ErrInvalidInput
	}

	if child.typ == NodeThreaded && parent.typ != NodeDomainThreaded && parent.typ != NodeThreaded {
		return ErrThreadedParent
	}
	return nil
}

// Stats 统计节点、进程与线程数量。
func (d *ThreadedDomain) Stats() DomainStats {
	d.mu.RLock()
	defer d.mu.RUnlock()

	var stats DomainStats
	stats.Nodes = len(d.nodes)
	for _, node := range d.nodes {
		switch node.typ {
		case NodeDomain:
			stats.Domain++
		case NodeDomainThreaded:
			stats.DomainThreaded++
		case NodeThreaded:
			stats.Threaded++
		}
		stats.Processes += len(node.processes)
		stats.Threads += len(node.threads)
	}
	return stats
}

// Snapshot 导出整棵树。
func (d *ThreadedDomain) Snapshot() DomainSnapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()

	ids := make([]string, 0, len(d.nodes))
	for id := range d.nodes {
		if id != "root" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	orderedIDs := make([]string, 0, len(d.nodes))
	orderedIDs = append(orderedIDs, "root")
	orderedIDs = append(orderedIDs, ids...)

	nodes := make([]NodeInfo, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		nodes = append(nodes, d.nodeInfoLocked(d.nodes[id]))
	}

	return DomainSnapshot{
		Version: 1,
		Nodes:   nodes,
		NextID:  d.nextID,
	}
}

// Restore 从快照恢复整棵树。
func (d *ThreadedDomain) Restore(snap DomainSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	candidate, nextID, err := d.buildSnapshotLocked(snap)
	if err != nil {
		return ErrInvalidInput
	}

	d.nodes = candidate.nodes
	d.processOwner = candidate.processOwner
	d.threadOwner = candidate.threadOwner
	d.nextID = nextID
	return nil
}

type restoredState struct {
	nodes        map[string]*domainNode
	processOwner map[int]string
	threadOwner  map[ThreadRef]string
}

func (d *ThreadedDomain) buildSnapshotLocked(snap DomainSnapshot) (restoredState, int, error) {
	state := restoredState{
		nodes:        make(map[string]*domainNode, len(snap.Nodes)),
		processOwner: make(map[int]string),
		threadOwner:  make(map[ThreadRef]string),
	}

	for _, info := range snap.Nodes {
		if info.ID == "" || !validNodeType(info.Type) {
			return restoredState{}, 0, ErrInvalidInput
		}
		if _, exists := state.nodes[info.ID]; exists {
			return restoredState{}, 0, ErrInvalidInput
		}
		state.nodes[info.ID] = newDomainNode(info.ID, info.Parent, info.Type)
	}

	root, ok := state.nodes["root"]
	if !ok || root.parent != "" || root.typ != NodeDomain {
		return restoredState{}, 0, ErrInvalidInput
	}

	for _, info := range snap.Nodes {
		node := state.nodes[info.ID]
		for _, pid := range info.Processes {
			if pid <= 0 {
				return restoredState{}, 0, ErrInvalidInput
			}
			if _, exists := node.processes[pid]; exists {
				return restoredState{}, 0, ErrInvalidInput
			}
			if _, exists := state.processOwner[pid]; exists {
				return restoredState{}, 0, ErrInvalidInput
			}
			node.processes[pid] = struct{}{}
			state.processOwner[pid] = node.id
		}
		for _, ref := range info.Threads {
			if ref.PID <= 0 || ref.TID <= 0 {
				return restoredState{}, 0, ErrInvalidInput
			}
			if _, exists := node.threads[ref]; exists {
				return restoredState{}, 0, ErrInvalidInput
			}
			if _, exists := state.threadOwner[ref]; exists {
				return restoredState{}, 0, ErrInvalidInput
			}
			node.threads[ref] = struct{}{}
			state.threadOwner[ref] = node.id
		}
	}

	for _, info := range snap.Nodes {
		if info.ID == "root" {
			continue
		}
		parent, ok := state.nodes[info.Parent]
		if !ok || info.Parent == "" {
			return restoredState{}, 0, ErrInvalidInput
		}
		parent.children = append(parent.children, info.ID)
	}

	for _, info := range snap.Nodes {
		if len(info.Children) == 0 {
			continue
		}
		node := state.nodes[info.ID]
		if len(info.Children) != len(node.children) {
			return restoredState{}, 0, ErrInvalidInput
		}
		seenChildren := make(map[string]struct{}, len(info.Children))
		for _, childID := range info.Children {
			child, ok := state.nodes[childID]
			if !ok || child.parent != node.id {
				return restoredState{}, 0, ErrInvalidInput
			}
			if _, exists := seenChildren[childID]; exists {
				return restoredState{}, 0, ErrInvalidInput
			}
			seenChildren[childID] = struct{}{}
		}
		node.children = append([]string(nil), info.Children...)
	}

	if err := validateRestoredState(state.nodes); err != nil {
		return restoredState{}, 0, err
	}

	nextID := snap.NextID
	if nextID < 1 {
		nextID = 1
	}
	for id := range state.nodes {
		var generated int
		if _, err := fmt.Sscanf(id, "node-%d", &generated); err == nil && generated >= nextID {
			nextID = generated + 1
		}
	}
	return state, nextID, nil
}

func validateRestoredState(nodes map[string]*domainNode) error {
	if len(nodes) == 0 {
		return ErrInvalidInput
	}
	root, ok := nodes["root"]
	if !ok || root.parent != "" || root.typ != NodeDomain {
		return ErrInvalidInput
	}

	visited := make(map[string]struct{}, len(nodes))
	var walk func(*domainNode) error
	walk = func(node *domainNode) error {
		if _, seen := visited[node.id]; seen {
			return ErrInvalidInput
		}
		visited[node.id] = struct{}{}
		if !validNodeType(node.typ) {
			return ErrInvalidInput
		}
		if node.typ == NodeThreaded && len(node.processes) > 0 {
			return ErrInvalidInput
		}
		if node.typ != NodeThreaded && len(node.threads) > 0 {
			return ErrInvalidInput
		}

		for _, childID := range node.children {
			child, ok := nodes[childID]
			if !ok || child.parent != node.id {
				return ErrInvalidInput
			}
			if err := validParentChild(node, child); err != nil {
				return ErrInvalidInput
			}
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}

	if err := walk(root); err != nil {
		return err
	}
	if len(visited) != len(nodes) {
		return ErrInvalidInput
	}
	return nil
}
