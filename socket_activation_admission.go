package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	// ErrInvalidInput 表示单元配置或快照字段不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNotStarted 表示监听尚未建立。
	ErrNotStarted = errors.New("not started")
	// ErrAlreadyStarted 表示单元已经建立过监听。
	ErrAlreadyStarted = errors.New("already started")
	// ErrTooManyConnections 表示连接名额已满。
	ErrTooManyConnections = errors.New("too many connections")
	// ErrUnknownInstance 表示实例标识不存在。
	ErrUnknownInstance = errors.New("unknown instance")
	// ErrWrongMode 表示操作不适用于当前接受模式。
	ErrWrongMode = errors.New("wrong accept mode")
	// ErrPathOwnedByOther 表示监听路径已被其他属主占用。
	ErrPathOwnedByOther = errors.New("path owned by other")
	// ErrPathIsDirectory 表示监听路径实际是目录。
	ErrPathIsDirectory = errors.New("path is directory")
	// ErrPathNotDirectory 表示目录路径实际不是目录。
	ErrPathNotDirectory = errors.New("path is not directory")
)

// UnitConfig 是 socket 单元的静态配置。
type UnitConfig struct {
	ListenPath     string
	Directory      string
	Accept         bool
	MaxConnections int
	SocketMode     uint32
	DirectoryMode  uint32
	Owner          string
}

// PathMeta 是监听路径或目录的现有元数据。
type PathMeta struct {
	Owner string
	Mode  uint32
	IsDir bool
}

// Instance 是 Accept 模式下的一条活动连接实例。
type Instance struct {
	ID   string
	Peer string
	FD   string
}

// SocketStats 汇总连接、实例与描述符计数。
type SocketStats struct {
	Accepted   int
	Rejected   int
	Instances  int
	Queued     int
	Dispatched int
	OpenFDs    int
}

// SocketSnapshot 是监听、实例、队列与计数的可持久化快照。
type SocketSnapshot struct {
	Version    int
	Config     UnitConfig
	Started    bool
	ListenerFD string
	Order      []string
	Instances  []Instance
	Queue      []string
	Accepted   int
	Rejected   int
	Dispatched int
	NextFD     int
	NextInst   int
}

const (
	snapshotVersion = 1
	singleServiceID = "service"
)

// SocketAdmission 按 socket 单元管理监听与连接准入。
// 所有读写操作共用 mu 一把锁，名额判断与实例写入在同一临界区内原子完成。
type SocketAdmission struct {
	mu sync.Mutex

	cfg        UnitConfig
	paths      map[string]PathMeta
	started    bool
	listenerFD string

	order     []string
	instances map[string]Instance
	queue     []string

	accepted   int
	rejected   int
	dispatched int

	nextFD   int
	nextInst int
}

// NewSocketAdmission 用单元配置和现有路径元数据创建准入模块。
func NewSocketAdmission(cfg UnitConfig, paths map[string]PathMeta) *SocketAdmission {
	copiedPaths := make(map[string]PathMeta, len(paths))
	for path, meta := range paths {
		copiedPaths[path] = meta
	}
	return &SocketAdmission{
		cfg:       cfg,
		paths:     copiedPaths,
		instances: make(map[string]Instance),
		nextFD:    1,
		nextInst:  1,
	}
}

// Start 校验路径并建立监听描述符。
func (s *SocketAdmission) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.started {
		return ErrAlreadyStarted
	}
	if s.cfg.ListenPath == "" || s.cfg.MaxConnections < 0 {
		return ErrInvalidInput
	}

	// 先校验路径类型，再校验属主；任何失败都在创建监听描述符之前返回。
	if meta, ok := s.paths[s.cfg.Directory]; ok && s.cfg.Directory != "" && !meta.IsDir {
		return ErrPathNotDirectory
	}
	if meta, ok := s.paths[s.cfg.ListenPath]; ok && meta.IsDir {
		return ErrPathIsDirectory
	}
	if s.cfg.Directory != "" {
		if meta, ok := s.paths[s.cfg.Directory]; ok && meta.Owner != s.cfg.Owner {
			return ErrPathOwnedByOther
		}
	}
	if meta, ok := s.paths[s.cfg.ListenPath]; ok && meta.Owner != s.cfg.Owner {
		return ErrPathOwnedByOther
	}

	s.listenerFD = fmt.Sprintf("listener-fd-%d", s.nextFD)
	s.nextFD++
	s.started = true
	return nil
}

// Accept 接受一条连接；Accept 模式下每条连接占一个实例名额。
func (s *SocketAdmission) Accept(peer string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.started {
		return "", ErrNotStarted
	}
	if peer == "" {
		return "", ErrInvalidInput
	}

	if !s.cfg.Accept {
		// 单服务模式：连接全部排队交给同一个服务，连接上限不生效。
		s.queue = append(s.queue, peer)
		s.accepted++
		return singleServiceID, nil
	}

	// 名额判断先于任何描述符或实例的创建。
	if len(s.order) >= s.cfg.MaxConnections {
		s.rejected++
		return "", ErrTooManyConnections
	}

	id := fmt.Sprintf("inst-%d", s.nextInst)
	s.nextInst++
	fd := fmt.Sprintf("conn-fd-%d", s.nextFD)
	s.nextFD++

	inst := Instance{ID: id, Peer: peer, FD: fd}
	s.instances[id] = inst
	s.order = append(s.order, id)
	s.accepted++
	return id, nil
}

// CloseInstance 关闭一条活动连接实例并释放名额。
func (s *SocketAdmission) CloseInstance(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.cfg.Accept {
		return ErrWrongMode
	}
	if _, ok := s.instances[id]; !ok {
		return ErrUnknownInstance
	}

	delete(s.instances, id)
	for index, known := range s.order {
		if known == id {
			s.order = append(s.order[:index], s.order[index+1:]...)
			break
		}
	}
	return nil
}

// TakeQueued 取出一条排队连接，按先来先服务。
func (s *SocketAdmission) TakeQueued() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.queue) == 0 {
		return "", false
	}
	peer := s.queue[0]
	s.queue = s.queue[1:]
	s.dispatched++
	return peer, true
}

// OpenFDs 返回当前打开的描述符数量。
func (s *SocketAdmission) OpenFDs() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	open := len(s.order)
	if s.started {
		open++
	}
	return open
}

// ActiveInstances 返回当前活动实例，按接受顺序。
func (s *SocketAdmission) ActiveInstances() []Instance {
	s.mu.Lock()
	defer s.mu.Unlock()

	active := make([]Instance, 0, len(s.order))
	for _, id := range s.order {
		active = append(active, s.instances[id])
	}
	return active
}

// Queued 返回排队连接数。
func (s *SocketAdmission) Queued() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.queue)
}

// Rejected 返回被拒绝的连接数。
func (s *SocketAdmission) Rejected() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.rejected
}

// Listener 返回监听描述符标识。
func (s *SocketAdmission) Listener() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.listenerFD, s.started
}

// Unit 返回单元配置副本。
func (s *SocketAdmission) Unit() UnitConfig {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.cfg
}

// Stats 返回连接、实例与描述符计数。
func (s *SocketAdmission) Stats() SocketStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	open := len(s.order)
	if s.started {
		open++
	}
	return SocketStats{
		Accepted:   s.accepted,
		Rejected:   s.rejected,
		Instances:  len(s.order),
		Queued:     len(s.queue),
		Dispatched: s.dispatched,
		OpenFDs:    open,
	}
}

// Snapshot 导出监听、实例、队列与计数。
func (s *SocketAdmission) Snapshot() SocketSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	snap := SocketSnapshot{
		Version:    snapshotVersion,
		Config:     s.cfg,
		Started:    s.started,
		ListenerFD: s.listenerFD,
		Order:      append([]string(nil), s.order...),
		Queue:      append([]string(nil), s.queue...),
		Accepted:   s.accepted,
		Rejected:   s.rejected,
		Dispatched: s.dispatched,
		NextFD:     s.nextFD,
		NextInst:   s.nextInst,
	}
	snap.Instances = make([]Instance, 0, len(s.order))
	for _, id := range s.order {
		snap.Instances = append(snap.Instances, s.instances[id])
	}
	return snap
}

// Restore 从快照恢复监听、实例、队列与计数。
func (s *SocketAdmission) Restore(snap SocketSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}
	if snap.Config.ListenPath == "" {
		return ErrInvalidInput
	}
	if snap.Accepted < 0 || snap.Rejected < 0 || snap.Dispatched < 0 {
		return ErrInvalidInput
	}
	if len(snap.Order) != len(snap.Instances) {
		return ErrInvalidInput
	}
	if snap.Started && snap.ListenerFD == "" {
		return ErrInvalidInput
	}

	seen := make(map[string]bool, len(snap.Instances))
	for index, inst := range snap.Instances {
		if inst.ID == "" || inst.ID != snap.Order[index] || seen[inst.ID] {
			return ErrInvalidInput
		}
		seen[inst.ID] = true
	}

	instances := make(map[string]Instance, len(snap.Instances))
	for _, inst := range snap.Instances {
		instances[inst.ID] = inst
	}

	s.cfg = snap.Config
	s.started = snap.Started
	s.listenerFD = snap.ListenerFD
	s.order = append([]string(nil), snap.Order...)
	s.instances = instances
	s.queue = append([]string(nil), snap.Queue...)
	s.accepted = snap.Accepted
	s.rejected = snap.Rejected
	s.dispatched = snap.Dispatched
	s.nextFD = snap.NextFD
	s.nextInst = snap.NextInst
	return nil
}
