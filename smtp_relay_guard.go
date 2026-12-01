package task

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	// ErrInvalidInput 表示地址、身份或来源不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoSession 表示会话不存在或已经关闭。
	ErrNoSession = errors.New("no session")
	// ErrBadSequence 表示命令顺序与会话状态不匹配。
	ErrBadSequence = errors.New("bad sequence")
	// ErrInvalidAddress 表示地址带源路由或格式非法。
	ErrInvalidAddress = errors.New("invalid address")
	// ErrSenderNotOwned 表示认证身份不拥有该发件域。
	ErrSenderNotOwned = errors.New("sender domain not owned")
	// ErrRelayDenied 表示外部域收件人不满足中继条件。
	ErrRelayDenied = errors.New("relay denied")
	// ErrSourceQuarantined 表示来源仍在隔离期，不能建立新会话。
	ErrSourceQuarantined = errors.New("source quarantined")
	// ErrTooManyRecipients 表示本事务收件人数量超过上限。
	ErrTooManyRecipients = errors.New("too many recipients")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// 会话所处阶段。
const (
	StateGreeted       = "greeted"
	StateAuthenticated = "authenticated"
	StateMailFrom      = "mail_from"
)

// RelayConfig 是网关的本地域、白名单与探测参数。
type RelayConfig struct {
	LocalDomains   []string
	RelayWhitelist []string
	Delegations    map[string][]string
	MaxRecipients  int
	ProbeWindow    time.Duration
	ProbeLimit     int
	QuarantineFor  time.Duration
}

// SessionInfo 对外展示一个会话的当前阶段。
type SessionInfo struct {
	ID           string
	Source       string
	Helo         string
	State        string
	AuthIdentity string
	Sender       string
	Recipients   []string
	CreatedAt    time.Time
}

// SourceState 是一个来源的探测与隔离状态。
type SourceState struct {
	Source           string
	ProbeCount       int
	QuarantinedUntil time.Time
}

// RelayStats 汇总网关累计计数。
type RelayStats struct {
	Sessions         int
	Hellos           int
	Auths            int
	Mails            int
	LocalDeliveries  int
	RelayAccepted    int
	RelayDenied      int
	SenderRejected   int
	RecipientLimited int
	QuarantineHits   int
}

// RCPTResult 是一次收件人裁决的结论。
type RCPTResult struct {
	Accepted bool
	Local    bool
	Relayed  bool
}

// SessionState 是可导出的单个会话状态。
type SessionState struct {
	ID           string
	Source       string
	Helo         string
	State        string
	AuthIdentity string
	Sender       string
	Recipients   []string
	CreatedAt    time.Time
}

// SourceProbe 是可导出的来源探测记录。
type SourceProbe struct {
	Source           string
	Events           []time.Time
	QuarantinedUntil time.Time
}

// RelayState 是可导出的网关状态。
type RelayState struct {
	Version     int
	Sessions    []SessionState
	Sources     []SourceProbe
	NextSession int
	Stats       RelayStats
}

type relaySession struct {
	id           string
	source       string
	helo         string
	state        string
	authIdentity string
	sender       string
	recipients   []string
	createdAt    time.Time
}

type sourceRecord struct {
	events           []time.Time
	quarantinedUntil time.Time
}

// SmtpRelayGuard 负责会话内中继授权与探测来源隔离。
type SmtpRelayGuard struct {
	mu sync.Mutex

	cfg            RelayConfig
	localDomains   map[string]struct{}
	relayWhitelist map[string]struct{}
	delegations    map[string]map[string]struct{}

	sessions    map[string]*relaySession
	sources     map[string]*sourceRecord
	nextSession int
	stats       RelayStats
}

// NewSmtpRelayGuard 按网关策略创建防护器。
func NewSmtpRelayGuard(cfg RelayConfig) *SmtpRelayGuard {
	g := &SmtpRelayGuard{
		cfg:            cfg,
		localDomains:   make(map[string]struct{}, len(cfg.LocalDomains)),
		relayWhitelist: make(map[string]struct{}, len(cfg.RelayWhitelist)),
		delegations:    make(map[string]map[string]struct{}, len(cfg.Delegations)),
		sessions:       make(map[string]*relaySession),
		sources:        make(map[string]*sourceRecord),
		nextSession:    1,
	}

	for _, domain := range cfg.LocalDomains {
		if domain = normalizeDomain(domain); domain != "" {
			g.localDomains[domain] = struct{}{}
		}
	}
	for _, source := range cfg.RelayWhitelist {
		if source = normalizeSource(source); source != "" {
			g.relayWhitelist[source] = struct{}{}
		}
	}
	for identity, domains := range cfg.Delegations {
		key, _, _, ok := canonicalIdentity(identity)
		if !ok {
			key = strings.ToLower(strings.TrimSpace(identity))
		}
		if key == "" {
			continue
		}
		owned := make(map[string]struct{}, len(domains))
		for _, domain := range domains {
			if domain = normalizeDomain(domain); domain != "" {
				owned[domain] = struct{}{}
			}
		}
		g.delegations[key] = owned
	}

	return g
}

// Greet 建立会话并记录 EHLO 名称。
func (g *SmtpRelayGuard) Greet(source, helo string, now time.Time) (string, error) {
	source = normalizeSource(source)
	helo = strings.TrimSpace(helo)
	if source == "" || helo == "" {
		return "", ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if record := g.sources[source]; record != nil {
		if record.quarantinedUntil.After(now) {
			g.stats.QuarantineHits++
			return "", ErrSourceQuarantined
		}
		if !record.quarantinedUntil.IsZero() {
			record.quarantinedUntil = time.Time{}
		}
		record.prune(now, g.probeWindow())
	}

	id := strconv.Itoa(g.nextSession)
	if g.nextSession < 1 {
		id = "1"
		g.nextSession = 1
	}
	g.nextSession++

	g.sessions[id] = &relaySession{
		id:        id,
		source:    source,
		helo:      helo,
		state:     StateGreeted,
		createdAt: now,
	}
	g.stats.Sessions++
	g.stats.Hellos++
	return id, nil
}

// Hello 处理会话内重复 EHLO。
func (g *SmtpRelayGuard) Hello(session, helo string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	s, ok := g.sessions[session]
	if !ok {
		return ErrNoSession
	}

	helo = strings.TrimSpace(helo)
	if helo == "" {
		return ErrInvalidInput
	}
	if strings.EqualFold(s.helo, helo) {
		return nil
	}

	s.helo = helo
	s.sender = ""
	s.recipients = nil
	if s.authIdentity != "" {
		s.state = StateAuthenticated
	} else {
		s.state = StateGreeted
	}
	g.stats.Hellos++
	return nil
}

// Auth 登记认证身份。
func (g *SmtpRelayGuard) Auth(session, identity string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	s, ok := g.sessions[session]
	if !ok {
		return ErrNoSession
	}

	_, _, domain, ok := canonicalIdentity(identity)
	if !ok || !g.isLocalDomain(domain) {
		return ErrInvalidInput
	}

	if s.authIdentity != "" {
		current, _, _, currentOK := canonicalIdentity(s.authIdentity)
		next, _, _, nextOK := canonicalIdentity(identity)
		if currentOK && nextOK && current == next {
			return nil
		}
		return ErrBadSequence
	}
	if s.state != StateGreeted {
		return ErrBadSequence
	}

	s.authIdentity = identity
	s.state = StateAuthenticated
	g.stats.Auths++
	return nil
}

// MailFrom 设置反向路径并开启新事务。
func (g *SmtpRelayGuard) MailFrom(session, sender string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	s, ok := g.sessions[session]
	if !ok {
		return ErrNoSession
	}

	if sender != "" {
		_, _, domain, ok := canonicalIdentity(sender)
		if !ok {
			return ErrInvalidAddress
		}
		if s.authIdentity != "" && !g.allowedRelay(s.authIdentity, domain) {
			g.stats.SenderRejected++
			return ErrSenderNotOwned
		}
	}

	s.sender = sender
	s.recipients = nil
	s.state = StateMailFrom
	g.stats.Mails++
	return nil
}

// RcptTo 裁决一个收件人。
func (g *SmtpRelayGuard) RcptTo(session, recipient string, now time.Time) (RCPTResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	s, ok := g.sessions[session]
	if !ok {
		return RCPTResult{}, ErrNoSession
	}
	if s.state != StateMailFrom {
		return RCPTResult{}, ErrBadSequence
	}

	_, _, domain, ok := canonicalIdentity(recipient)
	if !ok {
		return RCPTResult{}, ErrInvalidAddress
	}
	if g.cfg.MaxRecipients > 0 && len(s.recipients) >= g.cfg.MaxRecipients {
		g.stats.RecipientLimited++
		return RCPTResult{}, ErrTooManyRecipients
	}

	if g.isLocalDomain(domain) {
		s.recipients = append(s.recipients, recipient)
		g.stats.LocalDeliveries++
		return RCPTResult{Accepted: true, Local: true}, nil
	}

	whitelisted := g.sourceWhitelisted(s.source)
	owned := false
	if s.authIdentity != "" && s.sender != "" {
		_, _, senderDomain, senderOK := canonicalIdentity(s.sender)
		owned = senderOK && g.allowedRelay(s.authIdentity, senderDomain)
	}
	if whitelisted || owned {
		s.recipients = append(s.recipients, recipient)
		g.stats.RelayAccepted++
		return RCPTResult{Accepted: true, Relayed: true}, nil
	}

	g.stats.RelayDenied++
	g.recordDenial(s.source, now)
	return RCPTResult{}, ErrRelayDenied
}

// Reset 清空当前事务并保留认证身份。
func (g *SmtpRelayGuard) Reset(session string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	s, ok := g.sessions[session]
	if !ok {
		return ErrNoSession
	}
	s.sender = ""
	s.recipients = nil
	if s.authIdentity != "" {
		s.state = StateAuthenticated
	} else {
		s.state = StateGreeted
	}
	return nil
}

// Close 关闭会话。
func (g *SmtpRelayGuard) Close(session string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.sessions[session]; !ok {
		return ErrNoSession
	}
	delete(g.sessions, session)
	return nil
}

// SessionInfo 返回会话当前阶段。
func (g *SmtpRelayGuard) SessionInfo(session string) (SessionInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	s, ok := g.sessions[session]
	if !ok {
		return SessionInfo{}, false
	}
	return SessionInfo{
		ID:           s.id,
		Source:       s.source,
		Helo:         s.helo,
		State:        s.state,
		AuthIdentity: s.authIdentity,
		Sender:       s.sender,
		Recipients:   cloneStrings(s.recipients),
		CreatedAt:    s.createdAt,
	}, true
}

// SourceState 返回来源的探测次数与隔离截止时间。
func (g *SmtpRelayGuard) SourceState(source string, now time.Time) SourceState {
	source = normalizeSource(source)

	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.sources[source]
	if record == nil {
		return SourceState{Source: source}
	}
	record.prune(now, g.probeWindow())
	if !record.quarantinedUntil.IsZero() && !record.quarantinedUntil.After(now) {
		record.quarantinedUntil = time.Time{}
	}
	return SourceState{
		Source:           source,
		ProbeCount:       len(record.events),
		QuarantinedUntil: record.quarantinedUntil,
	}
}

// IsLocalDomain 判断域名是否属于本地投递域。
func (g *SmtpRelayGuard) IsLocalDomain(domain string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.isLocalDomain(domain)
}

// AllowedRelay 判断认证身份是否拥有某个发件域。
func (g *SmtpRelayGuard) AllowedRelay(identity, domain string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.allowedRelay(identity, domain)
}

// Stats 返回累计计数。
func (g *SmtpRelayGuard) Stats() RelayStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出会话、来源与计数。
func (g *SmtpRelayGuard) Snapshot() (RelayState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state := RelayState{
		Version:     1,
		NextSession: g.nextSession,
		Stats:       g.stats,
	}

	ids := make([]string, 0, len(g.sessions))
	for id := range g.sessions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return sessionIDLess(ids[i], ids[j])
	})
	state.Sessions = make([]SessionState, 0, len(ids))
	for _, id := range ids {
		s := g.sessions[id]
		state.Sessions = append(state.Sessions, SessionState{
			ID:           s.id,
			Source:       s.source,
			Helo:         s.helo,
			State:        s.state,
			AuthIdentity: s.authIdentity,
			Sender:       s.sender,
			Recipients:   cloneStrings(s.recipients),
			CreatedAt:    s.createdAt,
		})
	}

	sources := make([]string, 0, len(g.sources))
	for source := range g.sources {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	state.Sources = make([]SourceProbe, 0, len(sources))
	for _, source := range sources {
		record := g.sources[source]
		state.Sources = append(state.Sources, SourceProbe{
			Source:           source,
			Events:           cloneTimes(record.events),
			QuarantinedUntil: record.quarantinedUntil,
		})
	}

	return state, nil
}

// Restore 从快照恢复网关状态。
func (g *SmtpRelayGuard) Restore(st RelayState) error {
	if st.Version != 1 {
		return ErrStateVersion
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	sessions := make(map[string]*relaySession, len(st.Sessions))
	nextSession := st.NextSession
	if nextSession < 1 {
		nextSession = 1
	}
	for _, saved := range st.Sessions {
		s := &relaySession{
			id:           saved.ID,
			source:       saved.Source,
			helo:         saved.Helo,
			state:        saved.State,
			authIdentity: saved.AuthIdentity,
			sender:       saved.Sender,
			recipients:   cloneStrings(saved.Recipients),
			createdAt:    saved.CreatedAt,
		}
		sessions[s.id] = s
		if n, err := strconv.Atoi(s.id); err == nil && n >= nextSession {
			nextSession = n + 1
		}
	}

	sources := make(map[string]*sourceRecord, len(st.Sources))
	for _, saved := range st.Sources {
		sources[saved.Source] = &sourceRecord{
			events:           cloneTimes(saved.Events),
			quarantinedUntil: saved.QuarantinedUntil,
		}
	}

	g.sessions = sessions
	g.sources = sources
	g.nextSession = nextSession
	g.stats = st.Stats
	return nil
}

func (g *SmtpRelayGuard) isLocalDomain(domain string) bool {
	_, ok := g.localDomains[normalizeDomain(domain)]
	return ok
}

func (g *SmtpRelayGuard) sourceWhitelisted(source string) bool {
	_, ok := g.relayWhitelist[normalizeSource(source)]
	return ok
}

func (g *SmtpRelayGuard) allowedRelay(identity, domain string) bool {
	key, _, identityDomain, ok := canonicalIdentity(identity)
	if !ok {
		return false
	}
	domain = normalizeDomain(domain)
	if domain == "" {
		return false
	}
	if domain == identityDomain {
		return true
	}
	_, ok = g.delegations[key][domain]
	return ok
}

func (g *SmtpRelayGuard) probeWindow() time.Duration {
	if g.cfg.ProbeWindow < 0 {
		return 0
	}
	return g.cfg.ProbeWindow
}

func (g *SmtpRelayGuard) recordDenial(source string, now time.Time) {
	record := g.sources[source]
	if record == nil {
		record = &sourceRecord{}
		g.sources[source] = record
	}

	record.prune(now, g.probeWindow())
	record.events = append(record.events, now)

	if g.cfg.ProbeLimit <= 0 || g.cfg.QuarantineFor <= 0 {
		return
	}
	if record.quarantinedUntil.After(now) {
		return
	}
	if len(record.events) >= g.cfg.ProbeLimit {
		record.quarantinedUntil = now.Add(g.cfg.QuarantineFor)
	}
}

func (r *sourceRecord) prune(now time.Time, window time.Duration) {
	if len(r.events) == 0 {
		return
	}
	cutoff := now.Add(-window)
	kept := r.events[:0]
	for _, event := range r.events {
		if !event.Before(cutoff) {
			kept = append(kept, event)
		}
	}
	r.events = kept
}

func normalizeDomain(domain string) string {
	return strings.ToLower(strings.TrimSpace(domain))
}

func normalizeSource(source string) string {
	return strings.TrimSpace(source)
}

func canonicalIdentity(identity string) (canonical, local, domain string, ok bool) {
	at := strings.IndexByte(identity, '@')
	if at < 0 || at != strings.LastIndexByte(identity, '@') || at == 0 || at == len(identity)-1 {
		return "", "", "", false
	}
	for _, r := range identity {
		if unicode.IsSpace(r) || strings.ContainsRune("%!<>,", r) {
			return "", "", "", false
		}
	}

	local = identity[:at]
	domain = normalizeDomain(identity[at+1:])
	return strings.ToLower(local) + "@" + domain, local, domain, true
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

func cloneTimes(values []time.Time) []time.Time {
	if values == nil {
		return nil
	}
	return append([]time.Time(nil), values...)
}

func sessionIDLess(left, right string) bool {
	leftN, leftErr := strconv.Atoi(left)
	rightN, rightErr := strconv.Atoi(right)
	if leftErr == nil && rightErr == nil {
		return leftN < rightN
	}
	return left < right
}
