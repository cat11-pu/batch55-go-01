package task

import (
	"errors"
	"sync"
)

var (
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

	packet  PacketState
	pending PendingBlock

	windows    map[int]WindowInfo
	current    int
	hasCurrent bool

	blocks map[int][][]byte

	lastSeq    int
	hasLastSeq bool

	stats CaptionStats
}

// NewCaptionRollup 按配置创建字幕重组器。
func NewCaptionRollup(cfg RollupConfig) (*CaptionRollup, error) {
	if cfg.MaxServices < 1 || cfg.MaxServices > 7 {
		return nil, ErrInvalidConfig
	}
	if cfg.MaxPendingBytes < 1 {
		return nil, ErrInvalidConfig
	}
	return &CaptionRollup{
		cfg:     cfg,
		windows: make(map[int]WindowInfo),
		blocks:  make(map[int][][]byte),
	}, nil
}

// Feed 送入一个 cc_data 三元组。
func (c *CaptionRollup) Feed(b0, b1, b2 byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if b0&0x80 == 0 {
		return ErrInvalidTriplet
	}
	switch typ := b0 & 0x03; typ {
	case 3:
		c.stats.Triplets++
		return c.startPacketLocked(int(b1>>6), int(b1&0x3F), b2)
	case 2:
		c.stats.Triplets++
		return c.continuePacketLocked(b1, b2)
	default:
		return ErrInvalidTriplet
	}
}

// FeedService 直接把一个已完成的服务块荷载送入命令解析。
func (c *CaptionRollup) FeedService(service int, payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if service < 1 || service > c.cfg.MaxServices {
		return ErrUnknownService
	}
	data := append([]byte(nil), payload...)
	c.blocks[service] = append(c.blocks[service], data)
	c.stats.Blocks++
	c.interpretLocked(data)
	return nil
}

// Packets 返回已经收齐的 DTVCC 包数。
func (c *CaptionRollup) Packets() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats.Packets
}

// PayloadBytes 返回已收齐包体的总字节数。
func (c *CaptionRollup) PayloadBytes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats.PayloadBytes
}

// SequenceBreaks 返回序列号不连续的次数。
func (c *CaptionRollup) SequenceBreaks() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats.SequenceBreaks
}

// PendingBytes 返回未完成包与半截服务块占用的字节数。
func (c *CaptionRollup) PendingBytes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pendingBytesLocked()
}

// Blocks 返回指定服务已完成服务块的荷载副本。
func (c *CaptionRollup) Blocks(service int) [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored := c.blocks[service]
	out := make([][]byte, len(stored))
	for i, payload := range stored {
		out[i] = append([]byte(nil), payload...)
	}
	return out
}

// WindowLines 返回指定窗口的当前行。
func (c *CaptionRollup) WindowLines(window int) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w, ok := c.windows[window]
	if !ok {
		return nil, ErrNoWindow
	}
	return append([]string(nil), w.Lines...), nil
}

// WindowRows 返回指定窗口的行数上限。
func (c *CaptionRollup) WindowRows(window int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w, ok := c.windows[window]
	if !ok {
		return 0, ErrNoWindow
	}
	return w.RowCount, nil
}

// Stats 返回三元组、包与服务块计数。
func (c *CaptionRollup) Stats() CaptionStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

// Snapshot 导出包、服务块与窗口状态。
func (c *CaptionRollup) Snapshot() CaptionSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return CaptionSnapshot{
		Version:    1,
		Config:     c.cfg,
		Windows:    copyWindows(c.windows),
		Blocks:     copyBlocks(c.blocks),
		Packet:     copyPacket(c.packet),
		Pending:    copyPending(c.pending),
		LastSeq:    c.lastSeq,
		HasLastSeq: c.hasLastSeq,
		Current:    c.current,
		Stats:      c.stats,
	}
}

// Restore 从快照恢复包、服务块与窗口状态。
func (c *CaptionRollup) Restore(snap CaptionSnapshot) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if snap.Version != 1 || snap.Config != c.cfg {
		return ErrSnapshotMismatch
	}
	c.windows = copyWindows(snap.Windows)
	c.blocks = copyBlocks(snap.Blocks)
	c.packet = copyPacket(snap.Packet)
	c.pending = copyPending(snap.Pending)
	c.lastSeq = snap.LastSeq
	c.hasLastSeq = snap.HasLastSeq
	c.current = snap.Current
	_, c.hasCurrent = c.windows[c.current]
	c.stats = snap.Stats
	return nil
}

// Reset 清空包、服务块、窗口与计数。
func (c *CaptionRollup) Reset() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.packet = PacketState{}
	c.pending = PendingBlock{}
	c.windows = make(map[int]WindowInfo)
	c.blocks = make(map[int][][]byte)
	c.current = 0
	c.hasCurrent = false
	c.lastSeq = 0
	c.hasLastSeq = false
	c.stats = CaptionStats{}
	return nil
}

// startPacketLocked 处理新包起点三元组，b1 已拆成序列号与 packet_size。
func (c *CaptionRollup) startPacketLocked(seq, packetSize int, first byte) error {
	if c.packet.Active {
		// 新起点打断未完成包：半包与半截服务块一起丢弃。
		c.stats.Discarded++
		c.packet = PacketState{}
		c.discardPendingLocked()
	}
	need := packetSize*2 - 1
	if need < 1 {
		return ErrInvalidPacket
	}
	c.packet = PacketState{Active: true, Seq: seq, Need: need, Body: []byte{first}}
	if c.pendingBytesLocked() > c.cfg.MaxPendingBytes {
		c.packet = PacketState{}
		c.stats.Discarded++
		return ErrPendingOverflow
	}
	if len(c.packet.Body) == c.packet.Need {
		return c.completePacketLocked()
	}
	return nil
}

// continuePacketLocked 用续接三元组的两个字节补足包体。
func (c *CaptionRollup) continuePacketLocked(b1, b2 byte) error {
	if !c.packet.Active {
		return ErrUnexpectedData
	}
	c.packet.Body = append(c.packet.Body, b1, b2)
	if len(c.packet.Body) > c.packet.Need {
		c.packet = PacketState{}
		c.stats.Discarded++
		c.discardPendingLocked()
		return ErrInvalidPacket
	}
	if c.pendingBytesLocked() > c.cfg.MaxPendingBytes {
		c.packet = PacketState{}
		c.stats.Discarded++
		c.discardPendingLocked()
		return ErrPendingOverflow
	}
	if len(c.packet.Body) == c.packet.Need {
		return c.completePacketLocked()
	}
	return nil
}

// completePacketLocked 校验序列号并把收齐的包体解析成服务块。
func (c *CaptionRollup) completePacketLocked() error {
	body := c.packet.Body
	seq := c.packet.Seq
	c.packet = PacketState{}
	c.stats.Packets++
	c.stats.PayloadBytes += len(body)
	if c.hasLastSeq && seq != (c.lastSeq+1)%4 {
		c.stats.SequenceBreaks++
		c.discardPendingLocked()
	}
	c.lastSeq = seq
	c.hasLastSeq = true
	return c.parseBodyLocked(body)
}

// parseBodyLocked 把包体拆成服务块头与块荷载。
func (c *CaptionRollup) parseBodyLocked(body []byte) error {
	i := 0
	for i < len(body) {
		if c.pending.Active {
			need := c.pending.Size - len(c.pending.Data)
			take := need
			if rest := len(body) - i; rest < take {
				take = rest
			}
			c.pending.Data = append(c.pending.Data, body[i:i+take]...)
			i += take
			if c.pendingBytesLocked() > c.cfg.MaxPendingBytes {
				c.pending = PendingBlock{}
				c.stats.Discarded++
				return ErrPendingOverflow
			}
			if len(c.pending.Data) == c.pending.Size {
				service, data := c.pending.Service, c.pending.Data
				c.pending = PendingBlock{}
				c.archiveBlockLocked(service, data)
			}
			continue
		}
		header := body[i]
		i++
		service := int(header >> 5)
		size := int(header & 0x1F)
		if service < 1 || service > c.cfg.MaxServices {
			c.stats.Discarded++
			if skip := len(body) - i; skip > size {
				i += size
			} else {
				i += skip
			}
			continue
		}
		if size == 0 {
			c.archiveBlockLocked(service, nil)
			continue
		}
		if rest := len(body) - i; size <= rest {
			c.archiveBlockLocked(service, body[i:i+size])
			i += size
			continue
		}
		c.pending = PendingBlock{
			Active:  true,
			Service: service,
			Size:    size,
			Data:    append([]byte(nil), body[i:]...),
		}
		i = len(body)
		if c.pendingBytesLocked() > c.cfg.MaxPendingBytes {
			c.pending = PendingBlock{}
			c.stats.Discarded++
			return ErrPendingOverflow
		}
	}
	return nil
}

// archiveBlockLocked 归档完成的服务块并解释其中的窗口命令。
func (c *CaptionRollup) archiveBlockLocked(service int, payload []byte) {
	data := append([]byte(nil), payload...)
	c.blocks[service] = append(c.blocks[service], data)
	c.stats.Blocks++
	c.interpretLocked(data)
}

// interpretLocked 解释服务块荷载里的窗口命令与可打印字符。
func (c *CaptionRollup) interpretLocked(payload []byte) {
	i := 0
	for i < len(payload) {
		switch b := payload[i]; {
		case b == 0x18: // DefineWindow：窗口号、行数、列数。
			if i+3 >= len(payload) {
				return
			}
			window, rows, cols := int(payload[i+1]), int(payload[i+2]), int(payload[i+3])
			i += 4
			if rows < 1 || rows > 15 || cols < 1 || cols > 42 {
				continue
			}
			c.windows[window] = WindowInfo{
				ID:       window,
				RowCount: rows,
				ColCount: cols,
				Lines:    make([]string, rows),
				PenRow:   rows - 1,
				PenCol:   0,
			}
			c.current, c.hasCurrent = window, true
			c.stats.Commands++
		case b == 0x19: // SetPenLocation：窗口号、行、列。
			if i+3 >= len(payload) {
				return
			}
			window, row, col := int(payload[i+1]), int(payload[i+2]), int(payload[i+3])
			i += 4
			w, ok := c.windows[window]
			if !ok || row >= w.RowCount || col >= w.ColCount {
				continue
			}
			w.PenRow, w.PenCol = row, col
			c.windows[window] = w
			c.current, c.hasCurrent = window, true
			c.stats.Commands++
		case b == 0x0D: // 回车：上卷一行，笔位回到末行行首。
			i++
			w, ok := c.currentWindow()
			if !ok {
				continue
			}
			for row := 0; row < w.RowCount-1; row++ {
				w.Lines[row] = w.Lines[row+1]
			}
			w.Lines[w.RowCount-1] = ""
			w.PenRow, w.PenCol = w.RowCount-1, 0
			c.windows[c.current] = w
			c.stats.Commands++
		case b >= 0x20 && b <= 0x7E: // 可打印字符写到笔位并右移。
			i++
			w, ok := c.currentWindow()
			if !ok || w.PenRow >= w.RowCount || w.PenCol >= w.ColCount {
				continue
			}
			line := w.Lines[w.PenRow]
			for len(line) < w.PenCol {
				line += " "
			}
			if len(line) == w.PenCol {
				line += string(b)
			} else {
				line = line[:w.PenCol] + string(b) + line[w.PenCol+1:]
			}
			w.Lines[w.PenRow] = line
			w.PenCol++
			c.windows[c.current] = w
			c.stats.Commands++
		default:
			i++
		}
	}
}

func (c *CaptionRollup) currentWindow() (WindowInfo, bool) {
	if !c.hasCurrent {
		return WindowInfo{}, false
	}
	w, ok := c.windows[c.current]
	return w, ok
}

func (c *CaptionRollup) discardPendingLocked() {
	if c.pending.Active {
		c.pending = PendingBlock{}
		c.stats.Discarded++
	}
}

func (c *CaptionRollup) pendingBytesLocked() int {
	return len(c.packet.Body) + len(c.pending.Data)
}

func copyWindows(src map[int]WindowInfo) map[int]WindowInfo {
	out := make(map[int]WindowInfo, len(src))
	for id, w := range src {
		w.Lines = append([]string(nil), w.Lines...)
		out[id] = w
	}
	return out
}

func copyBlocks(src map[int][][]byte) map[int][][]byte {
	out := make(map[int][][]byte, len(src))
	for service, blocks := range src {
		copied := make([][]byte, len(blocks))
		for i, payload := range blocks {
			copied[i] = append([]byte(nil), payload...)
		}
		out[service] = copied
	}
	return out
}

func copyPacket(p PacketState) PacketState {
	p.Body = append([]byte(nil), p.Body...)
	return p
}

func copyPending(p PendingBlock) PendingBlock {
	p.Data = append([]byte(nil), p.Data...)
	return p
}
