package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const (
	snapshotVersion = 1

	statePending  = "pending"
	stateClaimed  = "claimed"
	stateReady    = "ready"
	stateNegative = "negative"

	reasonTimeout       = "timeout"
	reasonCalloutFailed = "callout-failed"

	defaultDefaultTTL  = 30 * time.Second
	defaultNegativeTTL = time.Minute
)

var (
	// ErrInvalidInput 表示请求字段缺失或越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownKey 表示密钥描述没有对应的待构造记录。
	ErrUnknownKey = errors.New("unknown key")
	// ErrNoAuthority 表示认领没有携带正确的授权密钥。
	ErrNoAuthority = errors.New("no authority")
	// ErrNotClaimed 表示构造尚未被授权者认领。
	ErrNotClaimed = errors.New("not claimed")
	// ErrAlreadyClaimed 表示该密钥的构造已经被认领。
	ErrAlreadyClaimed = errors.New("already claimed")
	// ErrAlreadyComplete 表示该密钥的构造已经完成。
	ErrAlreadyComplete = errors.New("already complete")
	// ErrNegative 表示该密钥处在负向状态的有效期内。
	ErrNegative = errors.New("negative cached")
	// ErrPending 表示构造尚未完成，等待者需要继续等待。
	ErrPending = errors.New("construction pending")
	// ErrUnknownTicket 表示票据不属于该密钥的等待队列。
	ErrUnknownTicket = errors.New("unknown ticket")
)

// BrokerConfig 保存时钟与超时配置。
type BrokerConfig struct {
	Now         func() time.Time
	DefaultTTL  time.Duration
	NegativeTTL time.Duration
}

// KeyRequest 是一次密钥构造请求。
type KeyRequest struct {
	Description string
	Requester   string
	AuthKey     string
	CalloutInfo string
	Timeout     time.Duration
}

// Ticket 是等待者拿到的票据。
type Ticket struct {
	Description string
	Seq         int
}

// Claim 是授权认领后返回的构造上下文。
type Claim struct {
	Description string
	CalloutInfo string
	Deadline    time.Time
}

// KeyState 描述一个密钥的当前状态。
type KeyState struct {
	Description string
	State       string
	Reason      string
	Digest      string
	Waiters     int
	Upcalls     int
	Deadline    time.Time
	ExpiresAt   time.Time
}

// BrokerStats 汇总待构造密钥与等待者计数。
type BrokerStats struct {
	Upcalls      int
	Pending      int
	Claimed      int
	Ready        int
	Negative     int
	Waiters      int
	NegativeHits int
	Expired      int
}

// BrokerEntry 是一条可持久化的待构造密钥记录。
type BrokerEntry struct {
	Description string
	Requester   string
	AuthKey     string
	CalloutInfo string
	State       string
	Reason      string
	Digest      string
	Deadline    time.Time
	ExpiresAt   time.Time
	Waiters     []Ticket
	Upcalls     int
	ClaimedBy   string
}

// BrokerSnapshot 是待构造密钥表的可持久化快照。
type BrokerSnapshot struct {
	Version int
	Entries map[string]BrokerEntry
	Upcalls int
}

// UpcallBroker 归并同一密钥的构造请求并管理授权认领。
type UpcallBroker struct {
	mu sync.Mutex

	now         func() time.Time
	defaultTTL  time.Duration
	negativeTTL time.Duration

	entries            map[string]*BrokerEntry
	upcalls            int
	negativeHits       int
	expiredConversions int
}

// NewUpcallBroker 按配置创建上呼代理。
func NewUpcallBroker(cfg BrokerConfig) *UpcallBroker {
	b := &UpcallBroker{
		now:         cfg.Now,
		defaultTTL:  cfg.DefaultTTL,
		negativeTTL: cfg.NegativeTTL,
		entries:     make(map[string]*BrokerEntry),
	}
	b.applyDefaults()
	return b
}

// applyDefaults 补齐时钟与期限，使零值配置和零值 Broker 也能安全工作。
func (b *UpcallBroker) applyDefaults() {
	if b.now == nil {
		b.now = time.Now
	}
	if b.defaultTTL <= 0 {
		b.defaultTTL = defaultDefaultTTL
	}
	if b.negativeTTL <= 0 {
		b.negativeTTL = defaultNegativeTTL
	}
	if b.entries == nil {
		b.entries = make(map[string]*BrokerEntry)
	}
}

// keyDigest 按“密钥描述 + 一个零字节 + 提交内容”计算 SHA-256，输出小写十六进制。
func keyDigest(description, payload string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(description))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(payload))
	return hex.EncodeToString(h.Sum(nil))
}

// requestDeadline 取本次请求的构造期限，未指定时回落到默认 TTL。
func (b *UpcallBroker) requestDeadline(req KeyRequest, now time.Time) time.Time {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = b.defaultTTL
	}
	return now.Add(timeout)
}

// nextSeq 返回一条记录内下一张票据的序号。
func nextSeq(entry *BrokerEntry) int {
	seq := 0
	for _, ticket := range entry.Waiters {
		if ticket.Seq > seq {
			seq = ticket.Seq
		}
	}
	return seq + 1
}

// Submit 提交一次密钥构造请求；同一描述的并发请求归并到同一次上呼。
func (b *UpcallBroker) Submit(req KeyRequest) (Ticket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	if req.Description == "" || req.Requester == "" || req.AuthKey == "" {
		return Ticket{}, ErrInvalidInput
	}

	if entry, exists := b.entries[req.Description]; exists {
		if entry.State == stateNegative {
			// 负向记录只在有效期内拦截重复提交；记录由 Expire 按期限清理。
			b.negativeHits++
			return Ticket{}, ErrNegative
		}
		ticket := Ticket{Description: req.Description, Seq: nextSeq(entry)}
		entry.Waiters = append(entry.Waiters, ticket)
		return ticket, nil
	}

	now := b.now()
	ticket := Ticket{Description: req.Description, Seq: 1}
	entry := &BrokerEntry{
		Description: req.Description,
		Requester:   req.Requester,
		AuthKey:     req.AuthKey,
		CalloutInfo: req.CalloutInfo,
		State:       statePending,
		Deadline:    b.requestDeadline(req, now),
		Waiters:     []Ticket{ticket},
		Upcalls:     1,
	}
	b.entries[req.Description] = entry
	b.upcalls++
	return ticket, nil
}

// Claim 用授权密钥认领在途构造，返回外部构造所需的 callout 信息与截止时刻。
func (b *UpcallBroker) Claim(description, authKey string) (Claim, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entry, exists := b.entries[description]
	if !exists {
		return Claim{}, ErrUnknownKey
	}
	if authKey == "" || authKey != entry.AuthKey {
		// 授权失败不改动记录，等待者与后续正确认领都不受影响。
		return Claim{}, ErrNoAuthority
	}

	switch entry.State {
	case statePending:
		entry.State = stateClaimed
		entry.ClaimedBy = authKey
		return Claim{
			Description: entry.Description,
			CalloutInfo: entry.CalloutInfo,
			Deadline:    entry.Deadline,
		}, nil
	case stateClaimed:
		return Claim{}, ErrAlreadyClaimed
	case stateReady:
		return Claim{}, ErrAlreadyComplete
	case stateNegative:
		return Claim{}, ErrNegative
	default:
		return Claim{}, ErrInvalidInput
	}
}

// Complete 提交构造结果，计算摘要并把同一份摘要开放给该密钥的全部等待者。
func (b *UpcallBroker) Complete(description, authKey, payload string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entry, exists := b.entries[description]
	if !exists {
		return "", ErrUnknownKey
	}
	if authKey == "" || authKey != entry.AuthKey {
		return "", ErrNoAuthority
	}

	switch entry.State {
	case stateClaimed:
		digest := keyDigest(description, payload)
		entry.Digest = digest
		entry.State = stateReady
		return digest, nil
	case stateReady:
		// 首次完成的写入对所有后续 Wait 可见，重复完成返回同一份摘要。
		return entry.Digest, nil
	case statePending:
		return "", ErrNotClaimed
	case stateNegative:
		return "", ErrNegative
	default:
		return "", ErrNotClaimed
	}
}

// Fail 把已认领的构造失败写成带期限的负向记录。
func (b *UpcallBroker) Fail(description, authKey, reason string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entry, exists := b.entries[description]
	if !exists {
		return ErrUnknownKey
	}
	if authKey == "" || authKey != entry.AuthKey {
		return ErrNoAuthority
	}
	if entry.State != stateClaimed {
		return ErrNotClaimed
	}

	if reason == "" {
		reason = reasonCalloutFailed
	}
	entry.State = stateNegative
	entry.Reason = reason
	entry.ExpiresAt = b.now().Add(b.negativeTTL)
	return nil
}

// Wait 按票据序号取回结果；未完成时返回 ErrPending，不阻塞调用方。
func (b *UpcallBroker) Wait(ticket Ticket) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entry, exists := b.entries[ticket.Description]
	if !exists {
		return "", ErrUnknownKey
	}
	if ticket.Seq < 1 || ticket.Seq > len(entry.Waiters) {
		return "", ErrUnknownTicket
	}

	switch entry.State {
	case stateReady:
		return entry.Digest, nil
	case stateNegative:
		return "", ErrNegative
	case statePending, stateClaimed:
		return "", ErrPending
	default:
		return "", ErrPending
	}
}

// Status 查询一个密钥的当前状态与观测字段。
func (b *UpcallBroker) Status(description string) (KeyState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entry, exists := b.entries[description]
	if !exists {
		return KeyState{}, false
	}
	return KeyState{
		Description: entry.Description,
		State:       entry.State,
		Reason:      entry.Reason,
		Digest:      entry.Digest,
		Waiters:     len(entry.Waiters),
		Upcalls:     entry.Upcalls,
		Deadline:    entry.Deadline,
		ExpiresAt:   entry.ExpiresAt,
	}, true
}

// Expire 把超过截止时刻的在途记录转为 timeout 负向记录，并清理过期负向记录。
// 返回本次新转换为负向的条数。
func (b *UpcallBroker) Expire() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	now := b.now()
	converted := 0

	for description, entry := range b.entries {
		switch entry.State {
		case statePending, stateClaimed:
			if !entry.Deadline.IsZero() && !now.Before(entry.Deadline) {
				entry.State = stateNegative
				entry.Reason = reasonTimeout
				entry.ExpiresAt = now.Add(b.negativeTTL)
				b.expiredConversions++
				converted++
			}
		case stateNegative:
			if !entry.ExpiresAt.IsZero() && !now.Before(entry.ExpiresAt) {
				delete(b.entries, description)
			}
		}
	}
	return converted
}

// UpcallCount 返回累计触发的上呼次数。
func (b *UpcallBroker) UpcallCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()
	return b.upcalls
}

// Waiters 返回某个密钥当前的等待者数量。
func (b *UpcallBroker) Waiters(description string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entry, exists := b.entries[description]
	if !exists {
		return 0
	}
	return len(entry.Waiters)
}

// Stats 汇总上呼总数、状态分布、等待者总数与负向/超时计数。
func (b *UpcallBroker) Stats() BrokerStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	stats := BrokerStats{
		Upcalls:      b.upcalls,
		NegativeHits: b.negativeHits,
		Expired:      b.expiredConversions,
	}
	for _, entry := range b.entries {
		stats.Waiters += len(entry.Waiters)
		switch entry.State {
		case statePending:
			stats.Pending++
		case stateClaimed:
			stats.Claimed++
		case stateReady:
			stats.Ready++
		case stateNegative:
			stats.Negative++
		}
	}
	return stats
}

// Snapshot 导出版本 1 的记录表与累计上呼数，等待者顺序与摘要原样保留。
func (b *UpcallBroker) Snapshot() BrokerSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entries := make(map[string]BrokerEntry, len(b.entries))
	for description, entry := range b.entries {
		copied := *entry
		copied.Waiters = append([]Ticket(nil), entry.Waiters...)
		entries[description] = copied
	}
	return BrokerSnapshot{
		Version: snapshotVersion,
		Entries: entries,
		Upcalls: b.upcalls,
	}
}

// Restore 从版本 1 快照恢复记录表与累计上呼数。
func (b *UpcallBroker) Restore(snap BrokerSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.applyDefaults()

	entries := make(map[string]*BrokerEntry, len(snap.Entries))
	for description, entry := range snap.Entries {
		copied := entry
		copied.Description = description
		copied.Waiters = append([]Ticket(nil), entry.Waiters...)
		entries[description] = &copied
	}

	b.entries = entries
	b.upcalls = snap.Upcalls
	b.negativeHits = 0
	b.expiredConversions = 0
	return nil
}
