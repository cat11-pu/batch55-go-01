package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

const (
	snapshotVersion  = 1
	defaultMaxPoints = 64
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空或取值越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidType 表示传播类型不受支持。
	ErrInvalidType = errors.New("invalid propagation type")
	// ErrMountExists 表示挂载 ID 或挂载路径已经登记。
	ErrMountExists = errors.New("mount already registered")
	// ErrNoMount 表示挂载点不存在。
	ErrNoMount = errors.New("no such mount")
	// ErrMountLimit 表示挂载点数量已达上限。
	ErrMountLimit = errors.New("mount limit reached")
	// ErrUnbindable 表示挂载点被标记为 unbindable，不参与任何传播。
	ErrUnbindable = errors.New("unbindable mount")
	// ErrDuplicateEvent 表示同一挂载 ID 的事件已经生效过。
	ErrDuplicateEvent = errors.New("duplicate mount event")
	// ErrNotAttached 表示该挂载 ID 不在挂载点上。
	ErrNotAttached = errors.New("mount not attached")
	// ErrMasterInvalid 表示 slave 的 master 挂载不合法。
	ErrMasterInvalid = errors.New("invalid master mount")
)

// PropType 是挂载点的传播类型。
type PropType string

const (
	// PropPrivate 表示私有挂载，不参与传播。
	PropPrivate PropType = "private"
	// PropShared 表示共享挂载，组内双向传播。
	PropShared PropType = "shared"
	// PropSlave 表示从属挂载，只接收 master 组的事件。
	PropSlave PropType = "slave"
	// PropUnbindable 表示不可绑定挂载，与外界完全隔离。
	PropUnbindable PropType = "unbindable"
)

// MountSpec 是一条挂载点登记信息。
type MountSpec struct {
	ID       uint64
	Name     string
	ParentID uint64
	Type     PropType
	MasterID uint64
}

// MountInfo 是查询返回的挂载点信息。
type MountInfo struct {
	ID       uint64
	Path     string
	Type     PropType
	Group    uint64
	MasterID uint64
	Receipts []uint64
}

// AttachRequest 描述一次在挂载点上发生的挂载事件。
type AttachRequest struct {
	PointID uint64
	MountID uint64
	Name    string
}

// DetachRequest 描述一次在挂载点上发生的卸载事件。
type DetachRequest struct {
	PointID uint64
	MountID uint64
}

// PeerTableConfig 是挂载表的容量配置。
type PeerTableConfig struct {
	MaxPoints int
}

// MountRecord 是一条可持久化的挂载点记录。
type MountRecord struct {
	ID       uint64
	Name     string
	ParentID uint64
	Type     PropType
	Group    uint64
	MasterID uint64
	Receipts []uint64
}

// PeerTableState 是挂载表的可持久化快照。
type PeerTableState struct {
	Version   int
	NextGroup uint64
	Points    map[uint64]MountRecord
	Events    int
}

// mountPoint 是挂载表内部的可变节点。receipts 按 MountID 升序保存，
// 表示当前记录在该挂载点上的挂载事件。
type mountPoint struct {
	id       uint64
	name     string
	path     string
	parentID uint64
	propType PropType
	group    uint64
	masterID uint64
	receipts []uint64
}

// PropagationPeerTable 维护挂载点拓扑、peer group 与挂载事件的单向传播。
// 所有公开方法都由同一把互斥锁保护，组表与挂载表始终在同一临界区内更新，
// 因此不会观察到传播或复制到一半的中间态。
type PropagationPeerTable struct {
	mu        sync.Mutex
	maxPoints int
	points    map[uint64]*mountPoint
	pathIndex map[string]uint64
	nextGroup uint64
	nextID    uint64
	events    int
	active    map[uint64]struct{}
}

// NewPropagationPeerTable 按配置创建挂载传播表。MaxPoints 小于等于零时
// 按默认容量 64 处理。
func NewPropagationPeerTable(cfg PeerTableConfig) *PropagationPeerTable {
	maxPoints := cfg.MaxPoints
	if maxPoints <= 0 {
		maxPoints = defaultMaxPoints
	}
	return &PropagationPeerTable{
		maxPoints: maxPoints,
		points:    make(map[uint64]*mountPoint),
		pathIndex: make(map[string]uint64),
		active:    make(map[uint64]struct{}),
	}
}

func isValidPropType(propType PropType) bool {
	switch propType {
	case PropPrivate, PropShared, PropSlave, PropUnbindable:
		return true
	default:
		return false
	}
}

// nameAllowed 按挂载层级校验名称：根挂载（ParentID==0）必须是以斜杠开头
// 且不止一个斜杠的绝对路径；子挂载名称非空且不含斜杠。
func (t *PropagationPeerTable) nameAllowed(parentID uint64, name string) bool {
	if parentID == 0 {
		return len(name) >= 2 && strings.HasPrefix(name, "/")
	}
	return name != "" && !strings.ContainsRune(name, '/')
}

func joinMountPath(parentPath, name string) string {
	if parentPath == "" {
		return name
	}
	return parentPath + "/" + name
}

// insertReceipt 把 MountID 以升序方式插入 receipts，已存在时原样返回。
func insertReceipt(receipts []uint64, mountID uint64) []uint64 {
	index := sort.Search(len(receipts), func(i int) bool { return receipts[i] >= mountID })
	if index < len(receipts) && receipts[index] == mountID {
		return receipts
	}
	receipts = append(receipts, 0)
	copy(receipts[index+1:], receipts[index:])
	receipts[index] = mountID
	return receipts
}

func sortedCopy(ids []uint64) []uint64 {
	if len(ids) == 0 {
		return nil
	}
	out := append([]uint64(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// groupSharedMembers 返回某 peer group 内全部 shared 挂载点 ID（升序）。
// slave 虽然沿用 master 的组号，但不是组内的双向 peer，传播走 master 边。
// 调用方必须持有 t.mu。
func (t *PropagationPeerTable) groupSharedMembers(group uint64) []uint64 {
	var ids []uint64
	for id, point := range t.points {
		if point.group == group && point.propType == PropShared {
			ids = append(ids, id)
		}
	}
	return sortedCopy(ids)
}

// directDownstream 返回 MasterID 指向 masterID 的全部挂载点 ID（升序）。
// 这是 master -> slave 的有向传播边。调用方必须持有 t.mu。
func (t *PropagationPeerTable) directDownstream(masterID uint64) []uint64 {
	var ids []uint64
	for id, point := range t.points {
		if point.masterID == masterID {
			ids = append(ids, id)
		}
	}
	return sortedCopy(ids)
}

// treeChildren 返回挂载树中直接挂在 parentID 下的挂载点 ID（升序）。
// 调用方必须持有 t.mu。
func (t *PropagationPeerTable) treeChildren(parentID uint64) []uint64 {
	var ids []uint64
	for id, point := range t.points {
		if point.parentID == parentID {
			ids = append(ids, id)
		}
	}
	return sortedCopy(ids)
}

// collectSubtree 按父先子后的 BFS 顺序返回 sourceID 及其整棵挂载子树。
// 调用方必须持有 t.mu。
func (t *PropagationPeerTable) collectSubtree(sourceID uint64) []*mountPoint {
	subtree := make([]*mountPoint, 0)
	queue := []uint64{sourceID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		point := t.points[id]
		if point == nil {
			continue
		}
		subtree = append(subtree, point)
		queue = append(queue, t.treeChildren(id)...)
	}
	return subtree
}

// propagationReceivers 计算一次源自 origin 的挂载事件应当送达的全部挂载点，
// 不含事件源自身，结果按 ID 升序。传播规则：
//   - shared 源：先沿 peer group 的双向边到达同组其他 shared 成员，
//     再从每个到达点沿 master->slave 有向边向下游闭包传播；
//   - slave 源：只沿 master->slave 边向下游传播，绝不沿组边回传 master 组；
//   - private/unbindable 不接收也不转发事件（unbindable 在 Attach 入口被拒绝）。
//
// 调用方必须持有 t.mu。
func (t *PropagationPeerTable) propagationReceivers(origin *mountPoint) []uint64 {
	seen := map[uint64]struct{}{origin.id: {}}
	receivers := make([]uint64, 0)
	queue := []uint64{origin.id}

	visit := func(candidateID uint64) {
		candidate, ok := t.points[candidateID]
		if !ok {
			return
		}
		if candidate.propType == PropPrivate || candidate.propType == PropUnbindable {
			return
		}
		if _, already := seen[candidateID]; already {
			return
		}
		seen[candidateID] = struct{}{}
		receivers = append(receivers, candidateID)
		queue = append(queue, candidateID)
	}

	for len(queue) > 0 {
		currentID := queue[0]
		queue = queue[1:]
		current := t.points[currentID]
		if current == nil {
			continue
		}
		switch current.propType {
		case PropShared:
			if current.group != 0 {
				for _, peerID := range t.groupSharedMembers(current.group) {
					if peerID != currentID {
						visit(peerID)
					}
				}
			}
			for _, downstreamID := range t.directDownstream(current.id) {
				visit(downstreamID)
			}
		case PropSlave:
			// slave 自己发起的事件不回传 master 所在组，只继续传下游 slave。
			for _, downstreamID := range t.directDownstream(current.id) {
				visit(downstreamID)
			}
		}
	}

	return sortedCopy(receivers)
}

// AddMount 登记一个挂载点并确定它的 peer group 与 master 关系。
func (t *PropagationPeerTable) AddMount(spec MountSpec) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !isValidPropType(spec.Type) {
		return ErrInvalidType
	}
	if spec.ID == 0 || !t.nameAllowed(spec.ParentID, spec.Name) {
		return ErrInvalidInput
	}
	if _, exists := t.points[spec.ID]; exists {
		return ErrMountExists
	}
	var parent *mountPoint
	if spec.ParentID != 0 {
		var ok bool
		parent, ok = t.points[spec.ParentID]
		if !ok {
			return ErrNoMount
		}
	}
	path := spec.Name
	if parent != nil {
		path = joinMountPath(parent.path, spec.Name)
	}
	if _, exists := t.pathIndex[path]; exists {
		return ErrMountExists
	}
	if len(t.points) >= t.maxPoints {
		return ErrMountLimit
	}

	group := uint64(0)
	masterID := uint64(0)
	switch spec.Type {
	case PropShared:
		t.nextGroup++
		group = t.nextGroup
	case PropSlave:
		master, ok := t.points[spec.MasterID]
		if spec.MasterID == 0 || !ok || master.group == 0 {
			return ErrMasterInvalid
		}
		group = master.group
		masterID = spec.MasterID
	case PropPrivate, PropUnbindable:
		// 这类挂载与任何 peer group 无关，MasterID 与组号都归零。
	}

	point := &mountPoint{
		id:       spec.ID,
		name:     spec.Name,
		path:     path,
		parentID: spec.ParentID,
		propType: spec.Type,
		group:    group,
		masterID: masterID,
	}
	t.points[spec.ID] = point
	t.pathIndex[path] = spec.ID
	return nil
}

// Attach 在挂载点上记录一次挂载事件并返回收到传播的挂载点。
func (t *PropagationPeerTable) Attach(req AttachRequest) ([]uint64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if req.MountID == 0 || req.Name == "" || strings.ContainsRune(req.Name, '/') {
		return nil, ErrInvalidInput
	}
	origin, ok := t.points[req.PointID]
	if !ok {
		return nil, ErrNoMount
	}
	if origin.propType == PropUnbindable {
		return nil, ErrUnbindable
	}
	if _, duplicate := t.active[req.MountID]; duplicate {
		return nil, ErrDuplicateEvent
	}

	receivers := t.propagationReceivers(origin)

	origin.receipts = insertReceipt(origin.receipts, req.MountID)
	for _, receiverID := range receivers {
		receiver := t.points[receiverID]
		receiver.receipts = insertReceipt(receiver.receipts, req.MountID)
	}
	t.active[req.MountID] = struct{}{}
	t.events++

	return append([]uint64(nil), receivers...), nil
}

// Detach 从事件源和所有接收者上移除该挂载 ID，并返回全部受影响挂载点。
func (t *PropagationPeerTable) Detach(req DetachRequest) ([]uint64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	affected := make([]uint64, 0)
	for id, point := range t.points {
		index := sort.Search(len(point.receipts), func(i int) bool {
			return point.receipts[i] >= req.MountID
		})
		if index < len(point.receipts) && point.receipts[index] == req.MountID {
			point.receipts = append(point.receipts[:index], point.receipts[index+1:]...)
			affected = append(affected, id)
		}
	}
	if len(affected) == 0 {
		return nil, ErrNotAttached
	}

	delete(t.active, req.MountID)
	t.events++
	return sortedCopy(affected), nil
}

// validateCopyTarget 校验 Bind/RecursiveBind 的目标 ID、名称、父挂载与路径。
// 调用方必须持有 t.mu。
func (t *PropagationPeerTable) validateCopyTarget(newID, parentID uint64, name string) (*mountPoint, string, error) {
	if newID == 0 || !t.nameAllowed(parentID, name) {
		return nil, "", ErrInvalidInput
	}
	if _, exists := t.points[newID]; exists {
		return nil, "", ErrMountExists
	}
	var parent *mountPoint
	if parentID != 0 {
		var ok bool
		parent, ok = t.points[parentID]
		if !ok {
			return nil, "", ErrNoMount
		}
	}
	path := name
	if parent != nil {
		path = joinMountPath(parent.path, name)
	}
	if _, exists := t.pathIndex[path]; exists {
		return nil, "", ErrMountExists
	}
	return parent, path, nil
}

// allocateGeneratedID 为递归复制出的后代分配不与任何现存/已规划 ID 冲突的新 ID。
// 调用方必须持有 t.mu。
func (t *PropagationPeerTable) allocateGeneratedID(planned map[uint64]struct{}) uint64 {
	for {
		t.nextID++
		candidate := t.nextID
		if _, exists := t.points[candidate]; exists {
			continue
		}
		if _, used := planned[candidate]; used {
			continue
		}
		planned[candidate] = struct{}{}
		return candidate
	}
}

// Bind 把单个挂载点复制到新父挂载下，副本继承源的类型与 peer group，
// 不复制子树，也不复制既有事件记录。
func (t *PropagationPeerTable) Bind(sourceID, newID, parentID uint64, name string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	source, ok := t.points[sourceID]
	if !ok {
		return ErrNoMount
	}
	if source.propType == PropUnbindable {
		return ErrUnbindable
	}
	_, path, err := t.validateCopyTarget(newID, parentID, name)
	if err != nil {
		return err
	}
	if len(t.points) >= t.maxPoints {
		return ErrMountLimit
	}

	copy := &mountPoint{
		id:       newID,
		name:     name,
		path:     path,
		parentID: parentID,
		propType: source.propType,
		group:    source.group,
		masterID: source.masterID,
	}
	t.points[newID] = copy
	t.pathIndex[path] = newID
	return nil
}

// RecursiveBind 连同整棵子树一起复制；所有副本统一登记为 shared 并归入
// 同一个 peer group：源已属于某个组时沿用该组，否则新建一组。子副本不会
// 保留各自原来的组。
func (t *PropagationPeerTable) RecursiveBind(sourceID, newID, parentID uint64, name string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	source, ok := t.points[sourceID]
	if !ok {
		return ErrNoMount
	}
	if source.propType == PropUnbindable {
		return ErrUnbindable
	}
	_, rootPath, err := t.validateCopyTarget(newID, parentID, name)
	if err != nil {
		return err
	}

	subtree := t.collectSubtree(sourceID)
	if len(t.points)+len(subtree) > t.maxPoints {
		return ErrMountLimit
	}

	// 先规划全部副本的映射路径并做唯一性硬校验，任何冲突都在写入前返回，
	// 保证不会留下复制一半的子树。
	copyPath := make(map[uint64]string, len(subtree))
	plannedPaths := make(map[string]struct{}, len(subtree))
	copyPath[source.id] = rootPath
	plannedPaths[rootPath] = struct{}{}
	for _, node := range subtree[1:] {
		parentPath := copyPath[node.parentID]
		if parentPath == "" {
			if originalParent, exists := t.points[node.parentID]; exists {
				parentPath = originalParent.path
			}
		}
		mappedPath := joinMountPath(parentPath, node.name)
		if _, exists := t.pathIndex[mappedPath]; exists {
			return ErrMountExists
		}
		if _, duplicated := plannedPaths[mappedPath]; duplicated {
			return ErrMountExists
		}
		plannedPaths[mappedPath] = struct{}{}
		copyPath[node.id] = mappedPath
	}

	targetGroup := source.group
	if targetGroup == 0 {
		t.nextGroup++
		targetGroup = t.nextGroup
	}

	plannedIDs := map[uint64]struct{}{newID: {}}
	idMap := make(map[uint64]uint64, len(subtree))
	copies := make([]*mountPoint, 0, len(subtree))
	for index, node := range subtree {
		var copiedID, copiedParent uint64
		var copiedPath, copiedName string
		if index == 0 {
			copiedID = newID
			copiedParent = parentID
			copiedPath = rootPath
			copiedName = name
		} else {
			copiedID = t.allocateGeneratedID(plannedIDs)
			copiedParent = idMap[node.parentID]
			copiedPath = copyPath[node.id]
			copiedName = node.name
		}
		idMap[node.id] = copiedID
		copies = append(copies, &mountPoint{
			id:       copiedID,
			name:     copiedName,
			path:     copiedPath,
			parentID: copiedParent,
			propType: PropShared,
			group:    targetGroup,
		})
	}

	for _, copy := range copies {
		t.points[copy.id] = copy
		t.pathIndex[copy.path] = copy.id
	}
	return nil
}

// SetType 修改挂载点的传播类型。改成 slave 时必须存在合法 master；
// 改成 private 或 unbindable 时退出 peer group 并清除 master 关系。
func (t *PropagationPeerTable) SetType(id uint64, propType PropType) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	point, ok := t.points[id]
	if !ok {
		return ErrNoMount
	}
	if !isValidPropType(propType) {
		return ErrInvalidType
	}

	switch propType {
	case PropSlave:
		master, ok := t.points[point.masterID]
		if point.masterID == 0 || !ok || master.group == 0 {
			return ErrMasterInvalid
		}
		point.propType = PropSlave
		point.group = master.group
	case PropPrivate, PropUnbindable:
		point.propType = propType
		point.group = 0
		point.masterID = 0
	case PropShared:
		point.propType = PropShared
		point.masterID = 0
		if point.group == 0 {
			t.nextGroup++
			point.group = t.nextGroup
		}
	}
	return nil
}

// Lookup 查询挂载点信息；不存在时返回 ok=false。
func (t *PropagationPeerTable) Lookup(id uint64) (MountInfo, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	point, ok := t.points[id]
	if !ok {
		return MountInfo{}, false
	}
	return MountInfo{
		ID:       point.id,
		Path:     point.path,
		Type:     point.propType,
		Group:    point.group,
		MasterID: point.masterID,
		Receipts: append([]uint64(nil), point.receipts...),
	}, true
}

// PeerGroup 返回挂载点所属的 peer group；不存在或不属于任何组时返回 0。
func (t *PropagationPeerTable) PeerGroup(id uint64) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()

	point, ok := t.points[id]
	if !ok {
		return 0
	}
	return point.group
}

// Members 按挂载 ID 升序返回组内全部挂载点。
func (t *PropagationPeerTable) Members(group uint64) []uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()

	var ids []uint64
	for id, point := range t.points {
		if point.group == group {
			ids = append(ids, id)
		}
	}
	return sortedCopy(ids)
}

// Children 按 MountID 升序返回挂载点上当前记录的全部挂载事件 ID。
func (t *PropagationPeerTable) Children(id uint64) []uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()

	point, ok := t.points[id]
	if !ok {
		return nil
	}
	return append([]uint64(nil), point.receipts...)
}

// Events 返回成功的挂载与卸载事件总数。
func (t *PropagationPeerTable) Events() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.events
}

// Snapshot 导出版本 1 的挂载表，包含组号计数与事件计数；返回的是深拷贝，
// 调用方修改快照不会影响表内状态。
func (t *PropagationPeerTable) Snapshot() (PeerTableState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	state := PeerTableState{
		Version:   snapshotVersion,
		NextGroup: t.nextGroup,
		Points:    make(map[uint64]MountRecord, len(t.points)),
		Events:    t.events,
	}
	for id, point := range t.points {
		state.Points[id] = MountRecord{
			ID:       point.id,
			Name:     point.name,
			ParentID: point.parentID,
			Type:     point.propType,
			Group:    point.group,
			MasterID: point.masterID,
			Receipts: append([]uint64(nil), point.receipts...),
		}
	}
	return state, nil
}

// restoredPath 依据快照中的父子关系重算挂载全路径，带记忆化以避免重复遍历。
func restoredPath(id uint64, points map[uint64]*mountPoint, memo map[uint64]string) string {
	if path, ok := memo[id]; ok {
		return path
	}
	point := points[id]
	if point == nil {
		return ""
	}
	if point.parentID == 0 {
		memo[id] = point.name
		return point.name
	}
	parentPath := restoredPath(point.parentID, points, memo)
	path := joinMountPath(parentPath, point.name)
	memo[id] = path
	return path
}

// Restore 从版本 1 快照恢复整张挂载表，组号计数、事件计数与事件条目一并恢复。
// 非版本 1 的快照一律返回 ErrInvalidInput 且不改变当前表。
func (t *PropagationPeerTable) Restore(state PeerTableState) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if state.Version != snapshotVersion {
		return ErrInvalidInput
	}

	points := make(map[uint64]*mountPoint, len(state.Points))
	active := make(map[uint64]struct{})
	maxID := uint64(0)
	for key, record := range state.Points {
		id := record.ID
		if id == 0 {
			id = key
		}
		receipts := sortedCopy(record.Receipts)
		point := &mountPoint{
			id:       id,
			name:     record.Name,
			parentID: record.ParentID,
			propType: record.Type,
			group:    record.Group,
			masterID: record.MasterID,
			receipts: receipts,
		}
		points[id] = point
		if id > maxID {
			maxID = id
		}
		for _, mountID := range receipts {
			active[mountID] = struct{}{}
		}
	}

	pathIndex := make(map[string]uint64, len(points))
	memo := make(map[uint64]string, len(points))
	for id, point := range points {
		point.path = restoredPath(id, points, memo)
		if point.path != "" {
			pathIndex[point.path] = id
		}
	}

	t.points = points
	t.pathIndex = pathIndex
	t.active = active
	t.nextGroup = state.NextGroup
	t.events = state.Events
	t.nextID = maxID
	return nil
}
