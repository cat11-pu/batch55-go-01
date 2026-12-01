package task

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"
)

const snapshotVersion = 1

var (
	// ErrInvalidInput 表示参数缺失或配置不可用。
	ErrInvalidInput = errors.New("invalid input")
	// ErrTicketUnknown 表示该来源没有待兑换票据。
	ErrTicketUnknown = errors.New("ticket unknown")
	// ErrTicketUsed 表示票据已经兑换过。
	ErrTicketUsed = errors.New("ticket already redeemed")
	// ErrTicketExpired 表示票据已过有效期。
	ErrTicketExpired = errors.New("ticket expired")
	// ErrTicketMismatch 表示票据与登记的票据不一致。
	ErrTicketMismatch = errors.New("ticket mismatch")
	// ErrPortMismatch 表示兑换端口与票据绑定端口不一致。
	ErrPortMismatch = errors.New("port mismatch")
)

// KnockConfig 是一组敲门规则。
type KnockConfig struct {
	Sequence    []int
	StepWindow  time.Duration
	TotalWindow time.Duration
	MaxFailures int
	BanDuration time.Duration
	TicketTTL   time.Duration
}

// KnockResult 是一次敲门的结果。
type KnockResult struct {
	Accepted bool
	Complete bool
	Reset    bool
	Banned   bool
	Ignored  bool
	Progress int
	Ticket   string
}

// KnockStats 汇总敲门计数。
type KnockStats struct {
	Knocks   int
	Failures int
	Bans     int
	Tickets  int
	Redeemed int
	Rejected int
}

// KnockEntry 是单个来源的可持久化状态。
type KnockEntry struct {
	Src          string
	Cursor       int
	FirstSeen    time.Time
	LastSeen     time.Time
	Failures     int
	BannedUntil  time.Time
	Ticket       string
	TicketPort   int
	TicketExpiry time.Time
	Redeemed     bool
	Issued       bool
}

// KnockState 是门禁的可持久化状态。
type KnockState struct {
	Version  int
	Config   KnockConfig
	Entries  []KnockEntry
	Knocks   int
	Failures int
	Bans     int
	Tickets  int
	Redeemed int
	Rejected int
}

// KnockGate 按来源维护敲门进度与票据。
type KnockGate struct {
	mu      sync.Mutex
	cfg     KnockConfig
	entries map[string]*KnockEntry
	stats   KnockStats
}

// NewKnockGate 按规则创建敲门门禁。
func NewKnockGate(cfg KnockConfig) *KnockGate {
	cfg.Sequence = append([]int(nil), cfg.Sequence...)
	return &KnockGate{
		cfg:     cfg,
		entries: make(map[string]*KnockEntry),
	}
}

// validateSequence 校验序列非空、端口为正且不重复。
func validateSequence(sequence []int) error {
	if len(sequence) == 0 {
		return fmt.Errorf("%w: sequence must not be empty", ErrInvalidInput)
	}
	seen := make(map[int]struct{}, len(sequence))
	for _, port := range sequence {
		if port <= 0 {
			return fmt.Errorf("%w: sequence port %d must be positive", ErrInvalidInput, port)
		}
		if _, duplicated := seen[port]; duplicated {
			return fmt.Errorf("%w: sequence port %d is duplicated", ErrInvalidInput, port)
		}
		seen[port] = struct{}{}
	}
	return nil
}

// newTicketToken 生成不可预测的一次性票据内容。
func newTicketToken() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("ticket-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}

// banActive 判断给定时刻封禁是否仍在有效期内（到达截止时刻即视为已解封）。
func banActive(entry *KnockEntry, now time.Time) bool {
	return !entry.BannedUntil.IsZero() && now.Before(entry.BannedUntil)
}

// ticketLive 判断票据是否仍可兑换：已签发、未兑换且未过期。
func ticketLive(entry *KnockEntry, now time.Time) bool {
	return entry.Issued && entry.Ticket != "" && !entry.Redeemed && now.Before(entry.TicketExpiry)
}

// Configure 替换敲门序列。
func (g *KnockGate) Configure(sequence []int) error {
	if err := validateSequence(sequence); err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.cfg.Sequence = append([]int(nil), sequence...)
	// 重新配置后所有来源的进度、票据及按来源累计的临时状态一律作废。
	g.entries = make(map[string]*KnockEntry)
	return nil
}

// Knock 记录一次敲门并返回进度。
func (g *KnockGate) Knock(src string, port int, now time.Time) (KnockResult, error) {
	if src == "" || port <= 0 {
		return KnockResult{}, fmt.Errorf("%w: src=%q port=%d", ErrInvalidInput, src, port)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if len(g.cfg.Sequence) == 0 {
		return KnockResult{}, fmt.Errorf("%w: knock sequence is not configured", ErrInvalidInput)
	}

	g.stats.Knocks++

	entry := g.entries[src]
	if entry == nil {
		entry = &KnockEntry{Src: src}
		g.entries[src] = entry
	}

	// 封禁期内的敲门直接丢弃：不推进进度、不增加失败次数。
	if banActive(entry, now) {
		return KnockResult{Banned: true, Progress: entry.Cursor}, nil
	}

	// 封禁已过期：该来源冷却结束，从零重新计数。
	if !entry.BannedUntil.IsZero() {
		entry.BannedUntil = time.Time{}
		if !entry.Issued {
			entry.Cursor = 0
			entry.Failures = 0
			entry.FirstSeen = time.Time{}
			entry.LastSeen = time.Time{}
		}
	}

	// 序列完整命中后序列即作废，后续敲门只返回 Ignored。
	if entry.Issued {
		return KnockResult{Ignored: true, Progress: entry.Cursor}, nil
	}

	// 两个窗口同时生效：任一超时都丢弃已命中前缀并累计失败。
	if entry.Cursor > 0 {
		stepTimedOut := now.Sub(entry.LastSeen) > g.cfg.StepWindow
		totalTimedOut := now.Sub(entry.FirstSeen) > g.cfg.TotalWindow
		if stepTimedOut || totalTimedOut {
			return g.recordFailure(entry, now), nil
		}
	}

	// 逐位命中；错位的那一次敲门本身不推进游标。
	if port != g.cfg.Sequence[entry.Cursor] {
		return g.recordFailure(entry, now), nil
	}

	entry.Cursor++
	if entry.Cursor == 1 {
		entry.FirstSeen = now
	}
	entry.LastSeen = now

	if entry.Cursor < len(g.cfg.Sequence) {
		return KnockResult{Accepted: true, Progress: entry.Cursor}, nil
	}

	ticket := newTicketToken()
	entry.Issued = true
	entry.Ticket = ticket
	entry.TicketPort = port
	entry.TicketExpiry = now.Add(g.cfg.TicketTTL)
	g.stats.Tickets++

	return KnockResult{
		Accepted: true,
		Complete: true,
		Progress: entry.Cursor,
		Ticket:   ticket,
	}, nil
}

// recordFailure 处理一次错位或窗口超时：游标归零、累计失败，
// 达到 MaxFailures 时立即封禁并在结果上标记 Banned。调用方须持有 g.mu。
func (g *KnockGate) recordFailure(entry *KnockEntry, now time.Time) KnockResult {
	entry.Cursor = 0
	entry.FirstSeen = time.Time{}
	entry.LastSeen = time.Time{}
	entry.Failures++
	g.stats.Failures++

	result := KnockResult{Reset: true, Progress: 0}
	if g.cfg.MaxFailures > 0 && entry.Failures >= g.cfg.MaxFailures {
		entry.BannedUntil = now.Add(g.cfg.BanDuration)
		entry.Cursor = 0
		g.stats.Bans++
		result.Banned = true
	}
	return result
}

// Progress 返回某个来源当前的进度游标。
func (g *KnockGate) Progress(src string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if entry := g.entries[src]; entry != nil {
		return entry.Cursor
	}
	return 0
}

// Ticket 返回某个来源当前可用的票据。
func (g *KnockGate) Ticket(src string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry := g.entries[src]
	if entry == nil || !entry.Issued || entry.Redeemed || entry.Ticket == "" {
		return "", false
	}
	return entry.Ticket, true
}

// Redeem 兑换一张票据。
func (g *KnockGate) Redeem(src string, ticket string, port int, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	entry := g.entries[src]
	if entry == nil || !entry.Issued || entry.Ticket == "" {
		return fmt.Errorf("%w: source %q has no ticket", ErrTicketUnknown, src)
	}
	if ticket != entry.Ticket {
		return fmt.Errorf("%w: ticket content does not match the issued ticket", ErrTicketMismatch)
	}
	if entry.Redeemed {
		return fmt.Errorf("%w: ticket has already been redeemed", ErrTicketUsed)
	}
	if port != entry.TicketPort {
		return fmt.Errorf("%w: ticket is bound to port %d, got %d", ErrPortMismatch, entry.TicketPort, port)
	}
	if !now.Before(entry.TicketExpiry) {
		return fmt.Errorf("%w: ticket expired at %s", ErrTicketExpired, entry.TicketExpiry.Format(time.RFC3339))
	}

	// 只有全部核对通过才置为已用，兑换失败不消耗票据。
	entry.Redeemed = true
	g.stats.Redeemed++
	return nil
}

// Ban 立即封禁某个来源。
func (g *KnockGate) Ban(src string, now time.Time) error {
	if src == "" {
		return fmt.Errorf("%w: empty source", ErrInvalidInput)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	entry := g.entries[src]
	if entry == nil {
		entry = &KnockEntry{Src: src}
		g.entries[src] = entry
	}
	entry.BannedUntil = now.Add(g.cfg.BanDuration)
	entry.Cursor = 0
	g.stats.Bans++
	return nil
}

// Expire 清理已经失效的来源状态。
func (g *KnockGate) Expire(now time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	removed := 0
	for src, entry := range g.entries {
		if banActive(entry, now) || ticketLive(entry, now) {
			continue
		}
		delete(g.entries, src)
		removed++
	}
	return removed
}

// Stats 返回累计计数。
func (g *KnockGate) Stats() KnockStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出门禁状态。
func (g *KnockGate) Snapshot() (KnockState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cfg := g.cfg
	cfg.Sequence = append([]int(nil), g.cfg.Sequence...)

	entries := make([]KnockEntry, 0, len(g.entries))
	for _, entry := range g.entries {
		entries = append(entries, *entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Src < entries[j].Src
	})

	return KnockState{
		Version:  snapshotVersion,
		Config:   cfg,
		Entries:  entries,
		Knocks:   g.stats.Knocks,
		Failures: g.stats.Failures,
		Bans:     g.stats.Bans,
		Tickets:  g.stats.Tickets,
		Redeemed: g.stats.Redeemed,
		Rejected: g.stats.Rejected,
	}, nil
}

// Restore 从快照恢复门禁状态。
func (g *KnockGate) Restore(s KnockState) error {
	if s.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrInvalidInput, s.Version)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if !reflect.DeepEqual(s.Config, g.cfg) {
		return fmt.Errorf("%w: snapshot config does not match the gate config", ErrInvalidInput)
	}

	entries := make(map[string]*KnockEntry, len(s.Entries))
	for i := range s.Entries {
		entry := s.Entries[i]
		entries[entry.Src] = &entry
	}

	g.entries = entries
	g.stats = KnockStats{
		Knocks:   s.Knocks,
		Failures: s.Failures,
		Bans:     s.Bans,
		Tickets:  s.Tickets,
		Redeemed: s.Redeemed,
		Rejected: s.Rejected,
	}
	return nil
}
