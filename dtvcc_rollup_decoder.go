package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidConfig 表示服务数上限或挂起字节上限不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidTriplet 表示三元组不是 DTVCC 数据。
	ErrInvalidTriplet = errors.New("invalid triplet")
	// ErrUnexpectedData 表示没有进行中的包却收到包体字节。
	ErrUnexpectedData = errors.New("unexpected data")
	// ErrInvalidPacket 表示包长为零或包体越界。
	ErrInvalidPacket = errors.New("invalid packet")
	// ErrUnknownService 表示服务号不在配置范围内。
	ErrUnknownService = errors.New("unknown service")
	// ErrNoWindow 表示指定窗口尚未定义。
	ErrNoWindow = errors.New("no window")
	// ErrPendingOverflow 表示挂起字节超过上限。
	ErrPendingOverflow = errors.New("pending overflow")
	// ErrSnapshotMismatch 表示快照版本或配置与当前实例不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// RollupConfig 是字幕重组器的静态配置。
type RollupConfig struct {
	// MaxServices 是允许的最大服务号。
	MaxServices int
	// MaxPendingBytes 是未完成包与半截服务块的字节上限。
	MaxPendingBytes int
}

// WindowInfo 是一个 roll-up 窗口的状态。
type WindowInfo struct {
	ID       int
	RowCount int
	ColCount int
	Lines    []string
	PenRow   int
	PenCol   int
}

// PacketState 是尚未收齐的 DTVCC 包。
type PacketState struct {
	Active bool
	Seq    int
	Need   int
	Body   []byte
}

// PendingBlock 是尚未收齐的服务块。
type PendingBlock struct {
	Active  bool
	Service int
	Size    int
	Data    []byte
}

// CaptionStats 汇总三元组、包与服务块计数。
type CaptionStats struct {
	Triplets       int
	Packets        int
	PayloadBytes   int
	Blocks         int
	Commands       int
	SequenceBreaks int
	Discarded      int
}

// CaptionSnapshot 是字幕重组状态的可持久化快照。
type CaptionSnapshot struct {
	Version    int
	Config     RollupConfig
	Windows    map[int]WindowInfo
	Blocks     map[int][][]byte
	Packet     PacketState
	Pending    PendingBlock
	LastSeq    int
	HasLastSeq bool
	Current    int
	Stats      CaptionStats
}

// CaptionRollup 把 cc_data 三元组重组成字幕服务块并维护 roll-up 窗口。
type CaptionRollup struct {
	mu sync.Mutex

	cfg RollupConfig
}

// NewCaptionRollup 按配置创建字幕重组器。
func NewCaptionRollup(cfg RollupConfig) (*CaptionRollup, error) {
	return &CaptionRollup{cfg: cfg}, nil
}

// Feed 送入一个 cc_data 三元组。
func (c *CaptionRollup) Feed(b0, b1, b2 byte) error {
	return errNotImplemented
}

// FeedService 直接把一个已完成的服务块荷载送入命令解析。
func (c *CaptionRollup) FeedService(service int, payload []byte) error {
	return errNotImplemented
}

// Packets 返回已经收齐的 DTVCC 包数。
func (c *CaptionRollup) Packets() int {
	return 0
}

// PayloadBytes 返回已收齐包体的总字节数。
func (c *CaptionRollup) PayloadBytes() int {
	return 0
}

// SequenceBreaks 返回序列号不连续的次数。
func (c *CaptionRollup) SequenceBreaks() int {
	return 0
}

// PendingBytes 返回未完成包与半截服务块占用的字节数。
func (c *CaptionRollup) PendingBytes() int {
	return 0
}

// Blocks 返回指定服务已完成服务块的荷载副本。
func (c *CaptionRollup) Blocks(service int) [][]byte {
	return nil
}

// WindowLines 返回指定窗口的当前行。
func (c *CaptionRollup) WindowLines(window int) ([]string, error) {
	return nil, errNotImplemented
}

// WindowRows 返回指定窗口的行数上限。
func (c *CaptionRollup) WindowRows(window int) (int, error) {
	return 0, errNotImplemented
}

// Stats 返回三元组、包与服务块计数。
func (c *CaptionRollup) Stats() CaptionStats {
	return CaptionStats{}
}

// Snapshot 导出包、服务块与窗口状态。
func (c *CaptionRollup) Snapshot() CaptionSnapshot {
	return CaptionSnapshot{}
}

// Restore 从快照恢复包、服务块与窗口状态。
func (c *CaptionRollup) Restore(snap CaptionSnapshot) error {
	return errNotImplemented
}

// Reset 清空包、服务块、窗口与计数。
func (c *CaptionRollup) Reset() error {
	return errNotImplemented
}
