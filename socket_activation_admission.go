package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// SocketAdmission 按 socket 单元管理监听与连接准入。
type SocketAdmission struct{}

// NewSocketAdmission 用单元配置和现有路径元数据创建准入模块。
func NewSocketAdmission(cfg UnitConfig, paths map[string]PathMeta) *SocketAdmission {
	return &SocketAdmission{}
}

// Start 校验路径并建立监听描述符。
func (s *SocketAdmission) Start() error {
	return errNotImplemented
}

// Accept 接受一条连接；Accept 模式下每条连接占一个实例名额。
func (s *SocketAdmission) Accept(peer string) (string, error) {
	return "", errNotImplemented
}

// CloseInstance 关闭一条活动连接实例并释放名额。
func (s *SocketAdmission) CloseInstance(id string) error {
	return errNotImplemented
}

// TakeQueued 取出一条排队连接，按先来先服务。
func (s *SocketAdmission) TakeQueued() (string, bool) {
	return "", false
}

// OpenFDs 返回当前打开的描述符数量。
func (s *SocketAdmission) OpenFDs() int {
	return 0
}

// ActiveInstances 返回当前活动实例，按接受顺序。
func (s *SocketAdmission) ActiveInstances() []Instance {
	return nil
}

// Queued 返回排队连接数。
func (s *SocketAdmission) Queued() int {
	return 0
}

// Rejected 返回被拒绝的连接数。
func (s *SocketAdmission) Rejected() int {
	return 0
}

// Listener 返回监听描述符标识。
func (s *SocketAdmission) Listener() (string, bool) {
	return "", false
}

// Unit 返回单元配置副本。
func (s *SocketAdmission) Unit() UnitConfig {
	return UnitConfig{}
}

// Stats 返回连接、实例与描述符计数。
func (s *SocketAdmission) Stats() SocketStats {
	return SocketStats{}
}

// Snapshot 导出监听、实例、队列与计数。
func (s *SocketAdmission) Snapshot() SocketSnapshot {
	return SocketSnapshot{}
}

// Restore 从快照恢复监听、实例、队列与计数。
func (s *SocketAdmission) Restore(snap SocketSnapshot) error {
	return errNotImplemented
}
