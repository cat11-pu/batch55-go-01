package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrInvalidConfig 表示接收窗口、挑战预算或时间参数不可用。
	ErrInvalidConfig = errors.New("invalid reset guard config")
	// ErrInvalidConnection 表示连接键缺少本地或对端地址。
	ErrInvalidConnection = errors.New("invalid connection key")
	// ErrUnknownConnection 表示连接键没有登记或已经关闭。
	ErrUnknownConnection = errors.New("unknown connection")
	// ErrDuplicateConnection 表示同一连接键被重复登记。
	ErrDuplicateConnection = errors.New("duplicate connection")
	// ErrSnapshotVersion 表示快照版本号不可识别。
	ErrSnapshotVersion = errors.New("unsupported snapshot version")
)

// snapshotVersion 是当前快照格式版本，Restore 只接受该版本。
const snapshotVersion = 1

// InjectionVerdict 是一次离路注入的处置结果。
type InjectionVerdict string

const (
	// VerdictClosed 表示序号精确命中期望值，连接被关闭。
	VerdictClosed InjectionVerdict = "closed"
	// VerdictChallenged 表示只发出挑战应答，连接保持。
	VerdictChallenged InjectionVerdict = "challenged"
	// VerdictDropped 表示报文在窗口外，被静默丢弃。
	VerdictDropped InjectionVerdict = "dropped"
	// VerdictSuppressed 表示挑战预算用尽或重复注入被合并。
	VerdictSuppressed InjectionVerdict = "suppressed"
	// VerdictIgnored 表示连接已关闭，只做记账。
	VerdictIgnored InjectionVerdict = "ignored"
)

// ConnState 是连接在裁决表里的状态。
type ConnState string

const (
	// StateEstablished 表示连接仍处于已建立状态。
	StateEstablished ConnState = "ESTABLISHED"
	// StateClosed 表示连接已经被关闭。
	StateClosed ConnState = "CLOSED"
)

// ConnKey 用本地与对端地址标识一条连接。
type ConnKey struct {
	Local  string
	Remote string
}

// ResetGuardConfig 是裁决器的静态配置。
type ResetGuardConfig struct {
	ReceiveWindow   uint32
	ChallengeBudget int
	WindowMS        int
	CooldownMS      int
	Now             func() time.Time
}

// GuardStats 是全局计数。
type GuardStats struct {
	Opened         int
	Closed         int
	RSTInspected   int
	SYNInspected   int
	ChallengesSent int
	SYNChallenges  int
	Suppressed     int
	Coalesced      int
	Dropped        int
	LateInjections int
}

// PrefixCounters 是按对端地址前缀聚合的计数。
type PrefixCounters struct {
	Injections int
	Challenges int
	Suppressed int
	Dropped    int
	Late       int
}

// ConnSnapshot 是单条连接的可持久化状态。
type ConnSnapshot struct {
	Key          ConnKey
	RCVNxt       uint32
	State        ConnState
	LastInjectMS int64
}

// GuardState 是裁决表的可持久化快照。
type GuardState struct {
	Version     int
	Connections []ConnSnapshot
	Stats       GuardStats
}

// connRecord 是连接表内部条目；窗口用量与冷却截止时间是运行期状态，不进入快照。
type connRecord struct {
	key             ConnKey
	rcvNxt          uint32
	state           ConnState
	lastInjectMS    int64
	winUsed         int
	cooldownUntilMS int64
}

// ResetInjectionGuard 按接收窗口裁决离路 RST 与 SYN。
type ResetInjectionGuard struct {
	cfg      ResetGuardConfig
	mu       sync.Mutex
	conns    map[ConnKey]*connRecord
	prefixes map[string]*PrefixCounters
	stats    GuardStats

	winEpoch int64
	winUsed  int
}

// NewResetInjectionGuard 校验配置并创建裁决器。
func NewResetInjectionGuard(cfg ResetGuardConfig) (*ResetInjectionGuard, error) {
	if cfg.ReceiveWindow == 0 || cfg.ChallengeBudget <= 0 ||
		cfg.WindowMS <= 0 || cfg.CooldownMS <= 0 {
		return nil, ErrInvalidConfig
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &ResetInjectionGuard{
		cfg:      cfg,
		conns:    make(map[ConnKey]*connRecord),
		prefixes: make(map[string]*PrefixCounters),
		winEpoch: -1,
	}, nil
}

// OpenConnection 登记一条已建立连接及其期望序号。
func (g *ResetInjectionGuard) OpenConnection(key ConnKey, rcvNxt uint32) error {
	if key.Local == "" || key.Remote == "" {
		return ErrInvalidConnection
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.conns[key]; exists {
		return ErrDuplicateConnection
	}
	g.conns[key] = &connRecord{
		key:    key,
		rcvNxt: rcvNxt,
		state:  StateEstablished,
	}
	g.stats.Opened++
	return nil
}

// CloseConnection 主动下线一条连接。
func (g *ResetInjectionGuard) CloseConnection(key ConnKey) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.conns[key]
	if !ok || conn.state == StateClosed {
		return ErrUnknownConnection
	}
	conn.state = StateClosed
	g.stats.Closed++
	return nil
}

// AdvanceRCVNxt 在数据被确认后推进期望序号。
func (g *ResetInjectionGuard) AdvanceRCVNxt(key ConnKey, delta uint32) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.conns[key]
	if !ok || conn.state != StateEstablished {
		return ErrUnknownConnection
	}
	conn.rcvNxt += delta
	return nil
}

// InjectRST 裁决一条收到的 RST。
func (g *ResetInjectionGuard) InjectRST(key ConnKey, seq uint32) (InjectionVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.injectLocked(key, seq, true)
}

// InjectSYN 裁决一条收到的 SYN。
func (g *ResetInjectionGuard) InjectSYN(key ConnKey, seq uint32) (InjectionVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.injectLocked(key, seq, false)
}

// ActiveConnections 返回仍处于已建立状态的连接数。
func (g *ResetInjectionGuard) ActiveConnections() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.activeCountLocked()
}

// State 查询一条连接的当前状态。
func (g *ResetInjectionGuard) State(key ConnKey) (ConnState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.conns[key]
	if !ok {
		return "", false
	}
	return conn.state, true
}

// ChallengeBudgetRemaining 返回当前时间窗剩余的挑战额。
func (g *ResetInjectionGuard) ChallengeBudgetRemaining() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rollWindowLocked(g.nowMSLocked())
	remaining := g.cfg.ChallengeBudget - g.winUsed
	if remaining < 0 {
		return 0
	}
	return remaining
}

// Stats 返回全局计数快照。
func (g *ResetInjectionGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// PrefixStats 返回匹配地址前缀的聚合计数。
func (g *ResetInjectionGuard) PrefixStats(prefix string) PrefixCounters {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out PrefixCounters
	for remote, counters := range g.prefixes {
		if !strings.HasPrefix(remote, prefix) {
			continue
		}
		out.Injections += counters.Injections
		out.Challenges += counters.Challenges
		out.Suppressed += counters.Suppressed
		out.Dropped += counters.Dropped
		out.Late += counters.Late
	}
	return out
}

// Snapshot 导出连接表与计数。
func (g *ResetInjectionGuard) Snapshot() (GuardState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	keys := make([]ConnKey, 0, len(g.conns))
	for key := range g.conns {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Local != keys[j].Local {
			return keys[i].Local < keys[j].Local
		}
		return keys[i].Remote < keys[j].Remote
	})
	connections := make([]ConnSnapshot, 0, len(keys))
	for _, key := range keys {
		conn := g.conns[key]
		connections = append(connections, ConnSnapshot{
			Key:          conn.key,
			RCVNxt:       conn.rcvNxt,
			State:        conn.state,
			LastInjectMS: conn.lastInjectMS,
		})
	}
	return GuardState{
		Version:     snapshotVersion,
		Connections: connections,
		Stats:       g.stats,
	}, nil
}

// Restore 用快照整体替换连接表。
func (g *ResetInjectionGuard) Restore(state GuardState) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if state.Version != snapshotVersion {
		return ErrSnapshotVersion
	}
	epoch := windowEpoch(g.nowMSLocked(), g.cfg.WindowMS)
	next := make(map[ConnKey]*connRecord, len(state.Connections))
	for _, snapshot := range state.Connections {
		next[snapshot.Key] = &connRecord{
			key:          snapshot.Key,
			rcvNxt:       snapshot.RCVNxt,
			state:        snapshot.State,
			lastInjectMS: snapshot.LastInjectMS,
		}
	}
	g.conns = next
	g.stats = state.Stats
	g.winEpoch = epoch
	g.winUsed = 0
	return nil
}

// Reset 清空连接表、前缀计数与统计。
func (g *ResetInjectionGuard) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.conns = make(map[ConnKey]*connRecord)
	g.prefixes = make(map[string]*PrefixCounters)
	g.stats = GuardStats{}
	g.winEpoch = -1
	g.winUsed = 0
}

// injectLocked 执行一次裁决；调用方必须持有 g.mu。
func (g *ResetInjectionGuard) injectLocked(key ConnKey, seq uint32, isRST bool) (InjectionVerdict, error) {
	nowMS := g.nowMSLocked()
	g.rollWindowLocked(nowMS)

	conn, ok := g.conns[key]
	if !ok {
		return VerdictDropped, ErrUnknownConnection
	}

	if isRST {
		g.stats.RSTInspected++
	} else {
		g.stats.SYNInspected++
	}
	g.addPrefixLocked(key.Remote, func(counters *PrefixCounters) {
		counters.Injections++
	})
	conn.lastInjectMS = nowMS

	if conn.state == StateClosed {
		g.stats.LateInjections++
		g.addPrefixLocked(key.Remote, func(counters *PrefixCounters) {
			counters.Late++
		})
		return VerdictIgnored, nil
	}

	if isRST && seq == conn.rcvNxt {
		conn.state = StateClosed
		g.stats.Closed++
		return VerdictClosed, nil
	}

	if seq-conn.rcvNxt >= g.cfg.ReceiveWindow {
		g.stats.Dropped++
		g.addPrefixLocked(key.Remote, func(counters *PrefixCounters) {
			counters.Dropped++
		})
		return VerdictDropped, nil
	}

	if conn.cooldownUntilMS > 0 && nowMS < conn.cooldownUntilMS {
		g.stats.Suppressed++
		g.stats.Coalesced++
		g.addPrefixLocked(key.Remote, func(counters *PrefixCounters) {
			counters.Suppressed++
		})
		return VerdictSuppressed, nil
	}

	share := g.cfg.ChallengeBudget / g.activeCountLocked()
	if conn.winUsed >= share || g.winUsed >= g.cfg.ChallengeBudget {
		g.stats.Suppressed++
		g.addPrefixLocked(key.Remote, func(counters *PrefixCounters) {
			counters.Suppressed++
		})
		conn.cooldownUntilMS = nowMS + int64(g.cfg.CooldownMS)
		return VerdictSuppressed, nil
	}

	conn.winUsed++
	g.winUsed++
	if isRST {
		g.stats.ChallengesSent++
	} else {
		g.stats.SYNChallenges++
	}
	g.addPrefixLocked(key.Remote, func(counters *PrefixCounters) {
		counters.Challenges++
	})
	conn.cooldownUntilMS = nowMS + int64(g.cfg.CooldownMS)
	return VerdictChallenged, nil
}

// rollWindowLocked 在跨越固定长度窗口时重算预算，杜绝凭累计值透支。
func (g *ResetInjectionGuard) rollWindowLocked(nowMS int64) {
	epoch := windowEpoch(nowMS, g.cfg.WindowMS)
	if g.winEpoch == epoch {
		return
	}
	g.winEpoch = epoch
	g.winUsed = 0
	for _, conn := range g.conns {
		conn.winUsed = 0
	}
}

func (g *ResetInjectionGuard) activeCountLocked() int {
	active := 0
	for _, conn := range g.conns {
		if conn.state == StateEstablished {
			active++
		}
	}
	return active
}

func (g *ResetInjectionGuard) addPrefixLocked(remote string, mutate func(*PrefixCounters)) {
	counters := g.prefixes[remote]
	if counters == nil {
		counters = &PrefixCounters{}
		g.prefixes[remote] = counters
	}
	mutate(counters)
}

func (g *ResetInjectionGuard) nowMSLocked() int64 {
	return g.cfg.Now().UnixMilli()
}

func windowEpoch(nowMS int64, windowMS int) int64 {
	if windowMS <= 0 {
		return 0
	}
	return nowMS / int64(windowMS)
}
