package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrNotConfigured 表示母版与时间轴还没有配置。
	ErrNotConfigured = errors.New("ledger not configured")
	// ErrInvalidMaster 表示母版静态元数据或时间轴长度不合法。
	ErrInvalidMaster = errors.New("invalid master metadata")
	// ErrInvalidScene 表示场景边界不合法。
	ErrInvalidScene = errors.New("invalid scene boundary")
	// ErrSceneLimit 表示场景数量超过上限。
	ErrSceneLimit = errors.New("scene limit reached")
	// ErrInvalidDecl 表示声明内容不合法。
	ErrInvalidDecl = errors.New("invalid declaration")
	// ErrFrameOutOfRange 表示帧号落在时间轴之外。
	ErrFrameOutOfRange = errors.New("frame out of range")
	// ErrSnapshotMismatch 表示快照版本或内容与当前实现不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// ToneMaster 是静态母版元数据的峰值与平均亮度。
type ToneMaster struct {
	PeakNits int
	AvgNits  int
}

// ToneDecl 是一条动态色调映射声明。
type ToneDecl struct {
	Start    int
	PeakNits int
	AvgNits  int
}

// ToneFrame 是某一帧最终生效的色调映射元数据。
type ToneFrame struct {
	Frame    int
	PeakNits int
	AvgNits  int
	Source   string
}

// ToneInterval 是半开区间 [From, To) 内恒定的生效值。
type ToneInterval struct {
	From     int
	To       int
	PeakNits int
	AvgNits  int
	Source   string
}

// ToneLedgerStats 汇总登记与查询计数。
type ToneLedgerStats struct {
	Declarations int
	Rejected     int
	Queries      int
}

// ToneLedgerSnapshot 是时间轴与声明的可持久化快照。
type ToneLedgerSnapshot struct {
	Version     int
	Master      ToneMaster
	TotalFrames int
	Scenes      []int
	Decls       []ToneDecl
	NextDecl    int
	Stats       ToneLedgerStats
}

// ToneMetaLedger 负责汇总静态母版元数据与场景内声明并逐帧裁定生效值。
type ToneMetaLedger struct {
	mu sync.Mutex

	configured  bool
	master      ToneMaster
	totalFrames int
	scenes      []int
	decls       []ToneDecl
	nextDecl    int
	stats       ToneLedgerStats
}

// NewToneMetaLedger 创建一个尚未配置的元数据账本。
func NewToneMetaLedger() *ToneMetaLedger {
	return &ToneMetaLedger{}
}

// Configure 设置静态母版元数据、时间轴长度并复位场景与声明。
func (l *ToneMetaLedger) Configure(master ToneMaster, totalFrames int) error {
	return errNotImplemented
}

// Master 返回静态母版元数据以及是否已配置。
func (l *ToneMetaLedger) Master() (ToneMaster, bool) {
	return ToneMaster{}, false
}

// TotalFrames 返回时间轴总帧数。
func (l *ToneMetaLedger) TotalFrames() int {
	return 0
}

// RegisterScene 登记一个场景起始帧。
func (l *ToneMetaLedger) RegisterScene(start int) error {
	return errNotImplemented
}

// Scenes 返回场景起始帧列表副本。
func (l *ToneMetaLedger) Scenes() []int {
	return nil
}

// Declare 登记一条动态声明并返回其编号。
func (l *ToneMetaLedger) Declare(decl ToneDecl) (int, error) {
	return 0, errNotImplemented
}

// Declarations 返回声明列表副本。
func (l *ToneMetaLedger) Declarations() []ToneDecl {
	return nil
}

// Effective 返回指定帧最终生效的元数据。
func (l *ToneMetaLedger) Effective(frame int) (ToneFrame, error) {
	return ToneFrame{}, errNotImplemented
}

// IntervalTable 返回无缝覆盖整条时间轴的半开区间表。
func (l *ToneMetaLedger) IntervalTable() ([]ToneInterval, error) {
	return nil, errNotImplemented
}

// SceneAt 返回指定帧所在场景的半开区间。
func (l *ToneMetaLedger) SceneAt(frame int) (start, end int, err error) {
	return 0, 0, errNotImplemented
}

// Reset 清空声明与登记计数，保留母版与场景。
func (l *ToneMetaLedger) Reset() error {
	return errNotImplemented
}

// Snapshot 导出母版、场景、声明与计数。
func (l *ToneMetaLedger) Snapshot() ToneLedgerSnapshot {
	return ToneLedgerSnapshot{}
}

// Restore 从快照恢复母版、场景与声明。
func (l *ToneMetaLedger) Restore(snap ToneLedgerSnapshot) error {
	return errNotImplemented
}

// Stats 返回登记与查询计数。
func (l *ToneMetaLedger) Stats() ToneLedgerStats {
	return ToneLedgerStats{}
}
