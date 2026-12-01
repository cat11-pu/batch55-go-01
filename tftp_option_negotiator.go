package task

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示文件名或配置缺失。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidState 表示当前阶段不允许该操作。
	ErrInvalidState = errors.New("invalid state")
	// ErrOptionInvalid 表示识别到的选项值超出范围。
	ErrOptionInvalid = errors.New("option invalid")
	// ErrOptionUnexpected 表示确认帧里出现了没有提议过的选项。
	ErrOptionUnexpected = errors.New("option unexpected")
	// ErrOptionMismatch 表示确认值与提议值不一致。
	ErrOptionMismatch = errors.New("option mismatch")
	// ErrBlockOutstanding 表示上一块还没有确认。
	ErrBlockOutstanding = errors.New("block outstanding")
	// ErrUnexpectedAck 表示确认块号与待确认块不一致。
	ErrUnexpectedAck = errors.New("unexpected ack")
	// ErrRetryExhausted 表示同一块的重传次数已经用尽。
	ErrRetryExhausted = errors.New("retry exhausted")
	// ErrTransferDone 表示全部块都已确认。
	ErrTransferDone = errors.New("transfer done")
)

const (
	phaseIdle         = "idle"
	phaseRequested    = "requested"
	phaseTransferring = "transferring"
	phaseDone         = "done"

	defaultBlockSize = 512
	minBlockSize     = 8
	maxBlockSize     = 65464
	minTimeoutSec    = 1
	maxTimeoutSec    = 255
	snapshotVersion  = 1
)

// TftpConfig 是会话的默认块大小、超时、重传上限与块总数。
type TftpConfig struct {
	BlockSize   int
	Timeout     time.Duration
	MaxRetries  int
	TotalBlocks int
}

// RequestPlan 是本次读请求要提议的选项与最终生效参数。
type RequestPlan struct {
	Filename  string
	Mode      string
	BlockSize int
	Timeout   time.Duration
	TSize     int64
	Options   map[string]string
	Fallback  bool
}

// Block 是一块待发送的数据描述。
type Block struct {
	Seq    uint32
	Number uint16
	Offset int64
	Size   int
	Last   bool
}

// Progress 是一次确认后的传输进度。
type Progress struct {
	Seq       uint32
	Acked     int
	Remaining int
	Done      bool
}

// Retransmit 是一次超时重传的描述。
type Retransmit struct {
	Seq      uint32
	Number   uint16
	Attempts int
	Last     bool
}

// TftpStats 汇总发送、确认与重传计数。
type TftpStats struct {
	Sent        int
	Acked       int
	Retransmits int
	Duplicates  int
}

// TftpState 是阶段、计划与计数的可持久化快照。
type TftpState struct {
	Version           int
	Config            TftpConfig
	Phase             string
	Plan              RequestPlan
	Seq               uint32
	OutstandingSeq    uint32
	OutstandingNumber uint16
	Attempts          int
	Acked             int
	Sent              int
	Retransmits       int
	Duplicates        int
}

// TftpSession 按选项协商结果逐块推进一次传输。
type TftpSession struct {
	mu sync.Mutex

	cfg  TftpConfig
	plan RequestPlan

	phase string
	seq   uint32

	oackAttempted     bool
	hasOutstanding    bool
	outstandingSeq    uint32
	outstandingNumber uint16
	attempts          int

	sent        int
	acked       int
	retransmits int
	duplicates  int
}

// NewTftpSession 按会话配置创建实例。
func NewTftpSession(cfg TftpConfig) *TftpSession {
	return &TftpSession{cfg: cfg, phase: phaseIdle}
}

// Request 生成读请求的选项提议。
func (s *TftpSession) Request(filename string, opts map[string]string) (RequestPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if filename == "" {
		return RequestPlan{}, ErrInvalidInput
	}
	if s.phase != phaseIdle && s.phase != phaseRequested {
		return RequestPlan{}, ErrInvalidState
	}

	plan := RequestPlan{
		Filename:  filename,
		Mode:      "octet",
		BlockSize: defaultBlockSize,
		Timeout:   s.cfg.Timeout,
		Options:   make(map[string]string),
	}

	blockSize := defaultBlockSize
	timeout := s.cfg.Timeout
	var tsize int64
	fallback := false

	if raw, ok := opts["blksize"]; ok {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < minBlockSize || n > maxBlockSize {
			fallback = true
		} else {
			blockSize = n
			plan.Options["blksize"] = raw
		}
	}
	if raw, ok := opts["timeout"]; ok {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < minTimeoutSec || n > maxTimeoutSec {
			fallback = true
		} else {
			timeout = time.Duration(n) * time.Second
			plan.Options["timeout"] = raw
		}
	}
	if raw, ok := opts["tsize"]; ok {
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n < 0 {
			fallback = true
		} else {
			tsize = n
			plan.Options["tsize"] = raw
		}
	}

	if fallback {
		plan.BlockSize = defaultBlockSize
		plan.Timeout = s.cfg.Timeout
		plan.TSize = 0
		plan.Options = make(map[string]string)
		plan.Fallback = true
	} else {
		plan.BlockSize = blockSize
		plan.Timeout = timeout
		plan.TSize = tsize
		plan.Fallback = false
	}

	s.plan = clonePlan(plan)
	s.phase = phaseRequested
	s.seq = 0
	s.oackAttempted = false
	s.hasOutstanding = false
	s.outstandingSeq = 0
	s.outstandingNumber = 0
	s.attempts = 0
	s.sent = 0
	s.acked = 0
	s.retransmits = 0
	s.duplicates = 0

	return clonePlan(plan), nil
}

// ApplyOACK 应用服务端的选项确认。
func (s *TftpSession) ApplyOACK(opts map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseRequested || s.oackAttempted {
		return ErrInvalidState
	}
	s.oackAttempted = true

	for key := range opts {
		if _, ok := s.plan.Options[key]; !ok {
			return ErrOptionUnexpected
		}
	}
	for key, value := range opts {
		if s.plan.Options[key] != value {
			return ErrOptionMismatch
		}
	}

	s.phase = phaseTransferring
	s.hasOutstanding = false
	s.outstandingSeq = 0
	s.outstandingNumber = 0
	s.attempts = 0
	return nil
}

// NextBlock 返回下一块待发送的数据。
func (s *TftpSession) NextBlock() (Block, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase == phaseDone {
		return Block{}, ErrTransferDone
	}
	if s.phase != phaseTransferring {
		return Block{}, ErrInvalidState
	}
	if s.acked >= s.totalBlocks() {
		s.phase = phaseDone
		return Block{}, ErrTransferDone
	}
	if s.hasOutstanding {
		return Block{}, ErrBlockOutstanding
	}

	s.seq++
	number := uint16(s.seq)
	block := Block{
		Seq:    s.seq,
		Number: number,
		Offset: int64(s.seq-1) * int64(s.plan.BlockSize),
		Size:   s.plan.BlockSize,
		Last:   int(s.seq) == s.totalBlocks(),
	}

	s.hasOutstanding = true
	s.outstandingSeq = block.Seq
	s.outstandingNumber = block.Number
	s.attempts = 0
	s.sent++

	return block, nil
}

// OnAck 处理一次块确认。
func (s *TftpSession) OnAck(block uint16, now time.Time) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase == phaseDone {
		return Progress{}, ErrTransferDone
	}
	if s.phase != phaseTransferring {
		return Progress{}, ErrInvalidState
	}

	if !s.hasOutstanding || block != s.outstandingNumber {
		s.duplicates++
		return Progress{}, ErrUnexpectedAck
	}

	s.hasOutstanding = false
	s.attempts = 0
	s.acked++

	remaining := s.totalBlocks() - s.acked
	if remaining < 0 {
		remaining = 0
	}
	done := s.acked >= s.totalBlocks()
	if done {
		s.phase = phaseDone
	}

	return Progress{
		Seq:       s.outstandingSeq,
		Acked:     s.acked,
		Remaining: remaining,
		Done:      done,
	}, nil
}

// OnTimeout 处理一次超时重传。
func (s *TftpSession) OnTimeout(now time.Time) (Retransmit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase == phaseDone {
		return Retransmit{}, ErrTransferDone
	}
	if s.phase != phaseTransferring || !s.hasOutstanding {
		return Retransmit{}, ErrInvalidState
	}

	if s.attempts >= s.maxRetries() {
		return Retransmit{}, ErrRetryExhausted
	}

	s.attempts++
	s.retransmits++

	return Retransmit{
		Seq:      s.outstandingSeq,
		Number:   s.outstandingNumber,
		Attempts: s.attempts,
		Last:     int(s.outstandingSeq) == s.totalBlocks(),
	}, nil
}

// Plan 返回当前生效的请求计划。
func (s *TftpSession) Plan() RequestPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clonePlan(s.plan)
}

// Phase 返回当前阶段。
func (s *TftpSession) Phase() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase
}

// Stats 返回发送、确认与重传计数。
func (s *TftpSession) Stats() TftpStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return TftpStats{
		Sent:        s.sent,
		Acked:       s.acked,
		Retransmits: s.retransmits,
		Duplicates:  s.duplicates,
	}
}

// Snapshot 导出阶段、计划与计数。
func (s *TftpSession) Snapshot() (TftpState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return TftpState{
		Version:           snapshotVersion,
		Config:            s.cfg,
		Phase:             s.phase,
		Plan:              clonePlan(s.plan),
		Seq:               s.seq,
		OutstandingSeq:    s.outstandingSeq,
		OutstandingNumber: s.outstandingNumber,
		Attempts:          s.attempts,
		Acked:             s.acked,
		Sent:              s.sent,
		Retransmits:       s.retransmits,
		Duplicates:        s.duplicates,
	}, nil
}

// Restore 从快照恢复阶段、计划与计数。
func (s *TftpSession) Restore(st TftpState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if st.Version != snapshotVersion || st.Config != s.cfg {
		return ErrInvalidInput
	}

	s.phase = st.Phase
	if s.phase == "" {
		s.phase = phaseIdle
	}
	s.plan = clonePlan(st.Plan)
	s.seq = st.Seq
	s.outstandingSeq = st.OutstandingSeq
	s.outstandingNumber = st.OutstandingNumber
	s.oackAttempted = false
	s.hasOutstanding = st.OutstandingSeq != 0
	s.attempts = st.Attempts
	s.acked = st.Acked
	s.sent = st.Sent
	s.retransmits = st.Retransmits
	s.duplicates = st.Duplicates
	return nil
}

func (s *TftpSession) totalBlocks() int {
	if s.cfg.TotalBlocks < 0 {
		return 0
	}
	return s.cfg.TotalBlocks
}

func (s *TftpSession) maxRetries() int {
	if s.cfg.MaxRetries < 0 {
		return 0
	}
	return s.cfg.MaxRetries
}

func clonePlan(plan RequestPlan) RequestPlan {
	plan.Options = cloneOptions(plan.Options)
	return plan
}

func cloneOptions(options map[string]string) map[string]string {
	if options == nil {
		return nil
	}
	cloned := make(map[string]string, len(options))
	for key, value := range options {
		cloned[key] = value
	}
	return cloned
}
