package task

import (
	"encoding/binary"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示参数缺失或不合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownConnection 表示连接号没有登记。
	ErrUnknownConnection = errors.New("unknown connection")
	// ErrTooManyConnections 表示连接数已经到上限。
	ErrTooManyConnections = errors.New("too many connections")
	// ErrPipelineFull 表示在途查询达到上限且等待窗口已经用完。
	ErrPipelineFull = errors.New("pipeline full")
	// ErrQueued 表示查询已进入等待队列，尚未占用在途名额。
	ErrQueued = errors.New("query queued")
	// ErrNoFrame 表示连接的发送队列为空。
	ErrNoFrame = errors.New("no queued frame")
	// ErrBadFrame 表示长度前缀或报文结构不成立。
	ErrBadFrame = errors.New("bad frame")
	// ErrQuestionMismatch 表示应答的问题区与查询不一致。
	ErrQuestionMismatch = errors.New("question mismatch")
	// ErrUnknownQuery 表示查询号没有登记。
	ErrUnknownQuery = errors.New("unknown query")
)

// ConnID 是连接号。
type ConnID uint32

// QueryID 是查询号。
type QueryID uint32

// PipelineConfig 是管道配置。
type PipelineConfig struct {
	MaxInflight int
	QueueWait   time.Duration
	IdleTimeout time.Duration
	MaxConns    int
}

// Question 是问题区的一条记录。
type Question struct {
	Name  string
	QType uint16
}

// Query 是一条待发送查询。
type Query struct {
	ID    uint16
	Name  string
	QType uint16
}

// Response 是一条已解析的应答。
type Response struct {
	ID       uint16
	Question Question
	Data     []byte
}

// PipelineStats 汇总管道计数。
type PipelineStats struct {
	Acquired  int
	Sent      int
	Queued    int
	Delivered int
	Cancelled int
	Mismatch  int
	Full      int
	Closed    int
}

// QueryState 是一条查询的可持久化状态。
type QueryState struct {
	QueryID  QueryID
	ID       uint16
	Name     string
	QType    uint16
	SentAt   time.Time
	Deadline time.Time
}

// ConnState 是一条连接的可持久化状态。
type ConnState struct {
	ID           ConnID
	Server       string
	LastActivity time.Time
	Inflight     []QueryState
	Waiting      []QueryState
	Queue        [][]byte
}

// PipelineState 是管道的可持久化状态。
type PipelineState struct {
	Version   int
	Config    PipelineConfig
	Conns     []ConnState
	NextConn  ConnID
	NextQuery QueryID
	Stats     PipelineStats
}

const pipelineStateVersion = 1

type queryRuntime struct {
	id       QueryID
	dnsID    uint16
	name     string
	qtype    uint16
	sentAt   time.Time
	deadline time.Time
	frame    []byte
}

type outboundFrame struct {
	queryID QueryID
	data    []byte
}

type connRuntime struct {
	id           ConnID
	server       string
	lastActivity time.Time
	inflight     map[QueryID]*queryRuntime
	waiting      []*queryRuntime
	outbound     []*outboundFrame
}

// TcpPipeline 为每个上游连接维护发送队列与未完成查询表。
type TcpPipeline struct {
	mu sync.Mutex

	cfg       PipelineConfig
	conns     map[ConnID]*connRuntime
	byServer  map[string]ConnID
	nextConn  ConnID
	nextQuery QueryID
	stats     PipelineStats
}

// NewTcpPipeline 按配置创建管道。
func NewTcpPipeline(cfg PipelineConfig) *TcpPipeline {
	return &TcpPipeline{
		cfg:      cfg,
		conns:    make(map[ConnID]*connRuntime),
		byServer: make(map[string]ConnID),
		nextConn: 1,
	}
}

// Acquire 取得某个上游服务器对应的连接号。
func (p *TcpPipeline) Acquire(server string) (ConnID, error) {
	if strings.TrimSpace(server) == "" {
		return 0, ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if id, ok := p.byServer[server]; ok {
		return id, nil
	}
	if p.cfg.MaxConns <= 0 || len(p.conns) >= p.cfg.MaxConns {
		return 0, ErrTooManyConnections
	}

	id := p.nextConn
	p.nextConn++
	if p.nextConn == 0 {
		p.nextConn = 1
	}
	p.conns[id] = &connRuntime{
		id:       id,
		server:   server,
		inflight: make(map[QueryID]*queryRuntime),
	}
	p.byServer[server] = id
	p.stats.Acquired++
	return id, nil
}

// Release 关闭并摘除一条连接。
func (p *TcpPipeline) Release(conn ConnID) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.conns[conn]
	if !ok {
		return ErrUnknownConnection
	}
	delete(p.conns, conn)
	delete(p.byServer, c.server)
	p.stats.Closed++
	return nil
}

// Send 登记一条查询并把报文压入发送队列。
func (p *TcpPipeline) Send(conn ConnID, q Query, now time.Time) (QueryID, error) {
	if q.ID == 0 || strings.TrimSpace(q.Name) == "" || q.QType == 0 {
		return 0, ErrInvalidInput
	}
	frame, err := encodeQueryFrame(q)
	if err != nil {
		return 0, ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.conns[conn]
	if !ok {
		return 0, ErrUnknownConnection
	}

	if len(c.inflight) >= p.cfg.MaxInflight {
		if !p.canQueueLocked(c, now) {
			p.stats.Full++
			return 0, ErrPipelineFull
		}
		id := p.allocateQueryIDLocked()
		qr := &queryRuntime{
			id:       id,
			dnsID:    q.ID,
			name:     q.Name,
			qtype:    q.QType,
			sentAt:   now,
			deadline: now.Add(p.cfg.QueueWait),
			frame:    frame,
		}
		c.waiting = append(c.waiting, qr)
		c.lastActivity = now
		p.stats.Sent++
		p.stats.Queued++
		return id, ErrQueued
	}

	id := p.allocateQueryIDLocked()
	qr := &queryRuntime{
		id:     id,
		dnsID:  q.ID,
		name:   q.Name,
		qtype:  q.QType,
		sentAt: now,
		frame:  frame,
	}
	c.inflight[id] = qr
	c.outbound = append(c.outbound, &outboundFrame{queryID: id, data: frame})
	c.lastActivity = now
	p.stats.Sent++
	return id, nil
}

// NextFrame 取出发送队列里最前面的一帧。
func (p *TcpPipeline) NextFrame(conn ConnID) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.conns[conn]
	if !ok {
		return nil, ErrUnknownConnection
	}
	if len(c.outbound) == 0 {
		return nil, ErrNoFrame
	}

	f := c.outbound[0]
	c.outbound[0] = nil
	c.outbound = c.outbound[1:]
	return append([]byte(nil), f.data...), nil
}

// OnFrame 解析一帧应答并按查询号交付。
func (p *TcpPipeline) OnFrame(conn ConnID, raw []byte, now time.Time) (Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.conns[conn]
	if !ok {
		return Response{}, ErrUnknownConnection
	}
	c.lastActivity = now

	resp, err := parseDNSFrame(raw)
	if err != nil {
		return Response{}, err
	}

	qr := findInflightByDNSID(c, resp.ID)
	if qr == nil {
		return Response{}, ErrUnknownQuery
	}

	if !questionMatches(qr, resp.Question) {
		delete(c.inflight, qr.id)
		removeOutboundFrame(c, qr.id)
		p.stats.Mismatch++
		p.promoteLocked(c, now)
		return Response{}, ErrQuestionMismatch
	}

	delete(c.inflight, qr.id)
	removeOutboundFrame(c, qr.id)
	p.stats.Delivered++
	p.promoteLocked(c, now)
	return resp, nil
}

// Cancel 撤销一条在途或等待中的查询。
func (p *TcpPipeline) Cancel(conn ConnID, id QueryID) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.conns[conn]
	if !ok {
		return ErrUnknownConnection
	}

	if _, ok := c.inflight[id]; ok {
		delete(c.inflight, id)
		removeOutboundFrame(c, id)
		p.stats.Cancelled++
		p.promoteLocked(c, time.Now())
		return nil
	}

	for i, qr := range c.waiting {
		if qr.id != id {
			continue
		}
		copy(c.waiting[i:], c.waiting[i+1:])
		c.waiting[len(c.waiting)-1] = nil
		c.waiting = c.waiting[:len(c.waiting)-1]
		p.stats.Cancelled++
		p.promoteLocked(c, time.Now())
		return nil
	}

	return ErrUnknownQuery
}

// Reap 关闭空闲且没有在途查询的连接。
func (p *TcpPipeline) Reap(now time.Time) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	closed := 0
	for id, c := range p.conns {
		if len(c.inflight) != 0 || len(c.waiting) != 0 {
			continue
		}
		if now.Sub(c.lastActivity) <= p.cfg.IdleTimeout {
			continue
		}
		delete(p.conns, id)
		delete(p.byServer, c.server)
		closed++
	}
	p.stats.Closed += closed
	return closed
}

// Inflight 返回连接上的在途查询数。
func (p *TcpPipeline) Inflight(conn ConnID) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.conns[conn]
	if !ok {
		return 0
	}
	return len(c.inflight)
}

// Stats 返回累计计数。
func (p *TcpPipeline) Stats() PipelineStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Snapshot 导出管道状态。
func (p *TcpPipeline) Snapshot() (PipelineState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := PipelineState{
		Version:   pipelineStateVersion,
		Config:    p.cfg,
		NextConn:  p.nextConn,
		NextQuery: p.nextQuery,
		Stats:     p.stats,
	}

	ids := make([]ConnID, 0, len(p.conns))
	for id := range p.conns {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	for _, id := range ids {
		c := p.conns[id]
		cs := ConnState{
			ID:           c.id,
			Server:       c.server,
			LastActivity: c.lastActivity,
		}

		queryIDs := make([]QueryID, 0, len(c.inflight))
		for qid := range c.inflight {
			queryIDs = append(queryIDs, qid)
		}
		sort.Slice(queryIDs, func(i, j int) bool { return queryIDs[i] < queryIDs[j] })
		for _, qid := range queryIDs {
			cs.Inflight = append(cs.Inflight, snapshotQuery(c.inflight[qid]))
		}
		for _, qr := range c.waiting {
			cs.Waiting = append(cs.Waiting, snapshotQuery(qr))
		}
		for _, f := range c.outbound {
			cs.Queue = append(cs.Queue, append([]byte(nil), f.data...))
		}
		state.Conns = append(state.Conns, cs)
	}

	return state, nil
}

// Restore 从快照恢复管道状态。
func (p *TcpPipeline) Restore(s PipelineState) error {
	if s.Version != pipelineStateVersion || s.Config != p.cfg {
		return ErrInvalidInput
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	conns := make(map[ConnID]*connRuntime, len(s.Conns))
	byServer := make(map[string]ConnID, len(s.Conns))
	var maxConn ConnID
	var maxQuery QueryID
	if p.cfg.MaxConns <= 0 && len(s.Conns) != 0 {
		return ErrInvalidInput
	}
	if p.cfg.MaxConns > 0 && len(s.Conns) > p.cfg.MaxConns {
		return ErrInvalidInput
	}

	for _, cs := range s.Conns {
		if strings.TrimSpace(cs.Server) == "" {
			return ErrInvalidInput
		}
		if _, exists := conns[cs.ID]; exists {
			return ErrInvalidInput
		}
		if _, exists := byServer[cs.Server]; exists {
			return ErrInvalidInput
		}
		if len(cs.Inflight) > p.cfg.MaxInflight || len(cs.Waiting) > p.cfg.MaxInflight {
			return ErrInvalidInput
		}

		c := &connRuntime{
			id:           cs.ID,
			server:       cs.Server,
			lastActivity: cs.LastActivity,
			inflight:     make(map[QueryID]*queryRuntime, len(cs.Inflight)),
		}
		dnsIDs := make(map[uint16]QueryID, len(cs.Inflight))
		localIDs := make(map[QueryID]struct{}, len(cs.Inflight)+len(cs.Waiting))

		for _, qs := range cs.Inflight {
			qr, err := queryFromState(qs)
			if err != nil {
				return ErrInvalidInput
			}
			if _, exists := localIDs[qr.id]; exists {
				return ErrInvalidInput
			}
			localIDs[qr.id] = struct{}{}
			c.inflight[qr.id] = qr
			if _, exists := dnsIDs[qr.dnsID]; !exists {
				dnsIDs[qr.dnsID] = qr.id
			}
			if qr.id > maxQuery {
				maxQuery = qr.id
			}
		}

		for _, qs := range cs.Waiting {
			qr, err := queryFromState(qs)
			if err != nil {
				return ErrInvalidInput
			}
			if _, exists := localIDs[qr.id]; exists {
				return ErrInvalidInput
			}
			localIDs[qr.id] = struct{}{}
			c.waiting = append(c.waiting, qr)
			if qr.id > maxQuery {
				maxQuery = qr.id
			}
		}

		frameIDs := make(map[QueryID]struct{}, len(cs.Queue))
		for _, raw := range cs.Queue {
			resp, err := parseDNSFrame(raw)
			if err != nil {
				return ErrInvalidInput
			}
			qid, ok := dnsIDs[resp.ID]
			if !ok {
				return ErrInvalidInput
			}
			if !questionMatches(c.inflight[qid], resp.Question) {
				return ErrInvalidInput
			}
			if _, exists := frameIDs[qid]; exists {
				return ErrInvalidInput
			}
			frameIDs[qid] = struct{}{}
			c.outbound = append(c.outbound, &outboundFrame{
				queryID: qid,
				data:    append([]byte(nil), raw...),
			})
		}

		conns[cs.ID] = c
		byServer[cs.Server] = cs.ID
		if cs.ID > maxConn {
			maxConn = cs.ID
		}
	}

	nextConn := s.NextConn
	if nextConn == 0 || nextConn <= maxConn {
		nextConn = maxConn + 1
	}
	nextQuery := s.NextQuery
	if maxQuery != 0 && nextQuery <= maxQuery {
		nextQuery = maxQuery + 1
	}

	p.conns = conns
	p.byServer = byServer
	p.nextConn = nextConn
	p.nextQuery = nextQuery
	p.stats = s.Stats
	return nil
}

func (p *TcpPipeline) allocateQueryIDLocked() QueryID {
	p.nextQuery++
	if p.nextQuery == 0 {
		p.nextQuery = 1
	}
	return p.nextQuery
}

func (p *TcpPipeline) canQueueLocked(c *connRuntime, now time.Time) bool {
	if p.cfg.QueueWait <= 0 || p.cfg.MaxInflight <= 0 {
		return false
	}
	if len(c.waiting) >= p.cfg.MaxInflight {
		return false
	}
	if len(c.waiting) > 0 {
		deadline := c.waiting[0].deadline
		if !deadline.IsZero() && !now.Before(deadline) {
			return false
		}
	}
	return true
}

func (p *TcpPipeline) promoteLocked(c *connRuntime, now time.Time) {
	for len(c.waiting) > 0 && len(c.inflight) < p.cfg.MaxInflight {
		qr := c.waiting[0]
		c.waiting[0] = nil
		c.waiting = c.waiting[1:]
		qr.sentAt = now
		qr.deadline = time.Time{}
		c.inflight[qr.id] = qr
		c.outbound = append(c.outbound, &outboundFrame{
			queryID: qr.id,
			data:    append([]byte(nil), qr.frame...),
		})
	}
}

func removeOutboundFrame(c *connRuntime, id QueryID) {
	if len(c.outbound) == 0 {
		return
	}
	kept := c.outbound[:0]
	for _, f := range c.outbound {
		if f.queryID != id {
			kept = append(kept, f)
		}
	}
	for i := len(kept); i < len(c.outbound); i++ {
		c.outbound[i] = nil
	}
	c.outbound = kept
}

func findInflightByDNSID(c *connRuntime, id uint16) *queryRuntime {
	var found *queryRuntime
	for _, qr := range c.inflight {
		if qr.dnsID != id {
			continue
		}
		if found == nil || qr.id < found.id {
			found = qr
		}
	}
	return found
}

func snapshotQuery(qr *queryRuntime) QueryState {
	return QueryState{
		QueryID:  qr.id,
		ID:       qr.dnsID,
		Name:     qr.name,
		QType:    qr.qtype,
		SentAt:   qr.sentAt,
		Deadline: qr.deadline,
	}
}

func queryFromState(qs QueryState) (*queryRuntime, error) {
	q := Query{ID: qs.ID, Name: qs.Name, QType: qs.QType}
	frame, err := encodeQueryFrame(q)
	if err != nil || qs.QueryID == 0 {
		return nil, ErrInvalidInput
	}
	return &queryRuntime{
		id:       qs.QueryID,
		dnsID:    qs.ID,
		name:     qs.Name,
		qtype:    qs.QType,
		sentAt:   qs.SentAt,
		deadline: qs.Deadline,
		frame:    frame,
	}, nil
}

func encodeQueryFrame(q Query) ([]byte, error) {
	if q.ID == 0 || strings.TrimSpace(q.Name) == "" || q.QType == 0 {
		return nil, ErrInvalidInput
	}

	msg := make([]byte, 12)
	binary.BigEndian.PutUint16(msg[0:2], q.ID)
	binary.BigEndian.PutUint16(msg[2:4], 0x0100)
	binary.BigEndian.PutUint16(msg[4:6], 1)

	if q.Name == "." {
		msg = append(msg, 0)
	} else {
		name := strings.TrimSuffix(q.Name, ".")
		if name == "" {
			return nil, ErrInvalidInput
		}
		wireNameLen := 1
		for _, label := range strings.Split(name, ".") {
			if label == "" || len(label) > 63 {
				return nil, ErrInvalidInput
			}
			wireNameLen += 1 + len(label)
			if wireNameLen > 255 {
				return nil, ErrInvalidInput
			}
			msg = append(msg, byte(len(label)))
			msg = append(msg, label...)
		}
		msg = append(msg, 0)
	}

	msg = append(msg, byte(q.QType>>8), byte(q.QType))
	msg = append(msg, 0, 1)
	if len(msg) > 0xffff {
		return nil, ErrInvalidInput
	}

	frame := make([]byte, 2, len(msg)+2)
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(msg)))
	frame = append(frame, msg...)
	return frame, nil
}

func parseDNSFrame(raw []byte) (Response, error) {
	if len(raw) < 2 {
		return Response{}, ErrBadFrame
	}
	if int(binary.BigEndian.Uint16(raw[0:2])) != len(raw)-2 {
		return Response{}, ErrBadFrame
	}

	msg := raw[2:]
	if len(msg) < 12 {
		return Response{}, ErrBadFrame
	}
	if binary.BigEndian.Uint16(msg[4:6]) != 1 {
		return Response{}, ErrBadFrame
	}

	name, off, err := parseQuestionName(msg, 12)
	if err != nil {
		return Response{}, err
	}
	if off+4 > len(msg) {
		return Response{}, ErrBadFrame
	}

	return Response{
		ID:       binary.BigEndian.Uint16(msg[0:2]),
		Question: Question{Name: name, QType: binary.BigEndian.Uint16(msg[off : off+2])},
		Data:     append([]byte(nil), msg[off+4:]...),
	}, nil
}

func parseQuestionName(msg []byte, off int) (string, int, error) {
	labels := make([]string, 0, 4)
	wireLen := 1

	for {
		if off >= len(msg) {
			return "", 0, ErrBadFrame
		}
		n := int(msg[off])
		off++
		if n == 0 {
			break
		}
		if n > 63 || n > len(msg)-off {
			return "", 0, ErrBadFrame
		}
		wireLen += 1 + n
		if wireLen > 255 {
			return "", 0, ErrBadFrame
		}
		labels = append(labels, string(msg[off:off+n]))
		off += n
	}

	if len(labels) == 0 {
		return ".", off, nil
	}
	return strings.Join(labels, ".") + ".", off, nil
}

func questionMatches(qr *queryRuntime, q Question) bool {
	return qr != nil && qr.qtype == q.QType && canonicalName(qr.name) == canonicalName(q.Name)
}

func canonicalName(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
