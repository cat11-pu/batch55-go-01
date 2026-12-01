package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示端口、MAC 或配额参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// 学习裁决的分类。
const (
	VerdictAccept        = "accept"
	VerdictQuotaExceeded = "quota_exceeded"
	VerdictMacMove       = "mac_move"
	VerdictPortDisabled  = "port_disabled"
)

const (
	macStateVersion = 1
	defaultAgeAfter = 5 * time.Minute
)

// QuotaConfig 是端口学习表的默认策略。
type QuotaConfig struct {
	DefaultQuota   int
	AgeAfter       time.Duration
	ViolationLimit int
	DisableFor     time.Duration
}

// Binding 是一条 MAC 归属记录。
type Binding struct {
	MAC      string
	Port     string
	Sticky   bool
	LastSeen time.Time
}

// PortState 是一个端口的学习配额与违规状态。
type PortState struct {
	Port          string
	Used          int
	Quota         int
	Violations    int
	DisabledUntil time.Time
}

// LearnReport 是一次学习裁决的结论。
type LearnReport struct {
	Verdict    string
	MAC        string
	Port       string
	Owner      string
	Used       int
	Violations int
}

// QuotaStats 汇总学习表累计计数。
type QuotaStats struct {
	Learns        int
	Moves         int
	QuotaDrops    int
	DisabledDrops int
	Aged          int
	Disabled      int
}

// QuotaState 是可导出的学习表状态。
type QuotaState struct {
	Version       int
	Bindings      []Binding
	Sticky        []string
	Quotas        map[string]int
	Violations    map[string]int
	DisabledUntil map[string]time.Time
	Stats         QuotaStats
}

type bindingRecord struct {
	port      string
	sticky    bool
	firstSeen time.Time
	lastSeen  time.Time
}

type portRecord struct {
	used          int
	violations    int
	disabledUntil time.Time
}

// MacLearningQuota 负责按端口维护 MAC 学习配额与违规处置。
type MacLearningQuota struct {
	mu sync.Mutex

	cfg QuotaConfig

	bindings   map[string]*bindingRecord
	sticky     map[string]struct{}
	portQuotas map[string]int
	ports      map[string]*portRecord
	stats      QuotaStats
}

// NewMacLearningQuota 按默认策略创建学习表。
func NewMacLearningQuota(cfg QuotaConfig) *MacLearningQuota {
	if cfg.AgeAfter <= 0 {
		cfg.AgeAfter = defaultAgeAfter
	}
	return &MacLearningQuota{
		cfg:        cfg,
		bindings:   make(map[string]*bindingRecord),
		sticky:     make(map[string]struct{}),
		portQuotas: make(map[string]int),
		ports:      make(map[string]*portRecord),
	}
}

// SetPortQuota 覆盖某个端口的学习配额。
func (m *MacLearningQuota) SetPortQuota(port string, quota int) error {
	if !validPort(port) || quota <= 0 {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	m.portQuotas[port] = quota
	m.portLocked(port)
	return nil
}

// MarkSticky 把某个 MAC 标记为粘滞条目。
func (m *MacLearningQuota) MarkSticky(mac string) error {
	canonical, ok := canonicalMAC(mac)
	if !ok {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	m.sticky[canonical] = struct{}{}
	if binding := m.bindings[canonical]; binding != nil {
		binding.sticky = true
	}
	return nil
}

// Learn 裁决一帧的源 MAC 是否允许学习。
func (m *MacLearningQuota) Learn(port, mac string, now time.Time) (LearnReport, error) {
	canonical, ok := canonicalMAC(mac)
	if !validPort(port) || !ok {
		return LearnReport{}, ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	state := m.portLocked(port)
	m.settleDisabledLocked(state, now)
	if !state.disabledUntil.IsZero() {
		m.stats.DisabledDrops++
		return LearnReport{
			Verdict:    VerdictPortDisabled,
			MAC:        canonical,
			Port:       port,
			Used:       state.used,
			Violations: state.violations,
		}, nil
	}

	if binding := m.bindings[canonical]; binding != nil {
		if binding.port == port {
			binding.lastSeen = now
			m.stats.Learns++
			return LearnReport{
				Verdict:    VerdictAccept,
				MAC:        canonical,
				Port:       port,
				Owner:      port,
				Used:       state.used,
				Violations: state.violations,
			}, nil
		}

		m.stats.Moves++
		state.violations++
		m.disableIfNeededLocked(state, now)
		return LearnReport{
			Verdict:    VerdictMacMove,
			MAC:        canonical,
			Port:       port,
			Owner:      binding.port,
			Used:       state.used,
			Violations: state.violations,
		}, nil
	}

	if state.used >= m.effectiveQuotaLocked(port) {
		m.stats.QuotaDrops++
		state.violations++
		m.disableIfNeededLocked(state, now)
		return LearnReport{
			Verdict:    VerdictQuotaExceeded,
			MAC:        canonical,
			Port:       port,
			Used:       state.used,
			Violations: state.violations,
		}, nil
	}

	_, sticky := m.sticky[canonical]
	m.bindings[canonical] = &bindingRecord{
		port:      port,
		sticky:    sticky,
		firstSeen: now,
		lastSeen:  now,
	}
	state.used++
	m.stats.Learns++
	return LearnReport{
		Verdict:    VerdictAccept,
		MAC:        canonical,
		Port:       port,
		Owner:      port,
		Used:       state.used,
		Violations: state.violations,
	}, nil
}

// Binding 返回某个 MAC 的当前归属。
func (m *MacLearningQuota) Binding(mac string) (Binding, bool) {
	canonical, ok := canonicalMAC(mac)
	if !ok {
		return Binding{}, false
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	record := m.bindings[canonical]
	if record == nil {
		return Binding{}, false
	}
	_, sticky := m.sticky[canonical]
	return Binding{
		MAC:      canonical,
		Port:     record.port,
		Sticky:   record.sticky || sticky,
		LastSeen: record.lastSeen,
	}, true
}

// PortState 返回端口的配额与违规状态。
func (m *MacLearningQuota) PortState(port string, now time.Time) PortState {
	if !validPort(port) {
		return PortState{}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	record := m.ports[port]
	if record != nil {
		m.settleDisabledLocked(record, now)
	}
	state := PortState{
		Port:  port,
		Quota: m.effectiveQuotaLocked(port),
	}
	if record != nil {
		state.Used = record.used
		state.Violations = record.violations
		state.DisabledUntil = record.disabledUntil
	}
	return state
}

// Used 返回端口已占用的学习条目数。
func (m *MacLearningQuota) Used(port string) int {
	if !validPort(port) {
		return 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	if record := m.ports[port]; record != nil {
		return record.used
	}
	return 0
}

// Age 按老化窗口删除动态条目并返回删除数量。
func (m *MacLearningQuota) Age(now time.Time) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	removed := 0
	for mac, binding := range m.bindings {
		_, sticky := m.sticky[mac]
		if binding.sticky || sticky {
			continue
		}
		if now.Sub(binding.lastSeen) < m.cfg.AgeAfter {
			continue
		}
		delete(m.bindings, mac)
		if state := m.ports[binding.port]; state != nil && state.used > 0 {
			state.used--
		}
		removed++
	}
	m.stats.Aged += removed
	return removed
}

// IsDisabled 返回端口当前是否处于禁用期。
func (m *MacLearningQuota) IsDisabled(port string, now time.Time) bool {
	if !validPort(port) {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	record := m.ports[port]
	if record == nil {
		return false
	}
	m.settleDisabledLocked(record, now)
	return !record.disabledUntil.IsZero()
}

// EnablePort 提前解除端口禁用并清零违规计数。
func (m *MacLearningQuota) EnablePort(port string, now time.Time) error {
	if !validPort(port) {
		return ErrInvalidInput
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	if record := m.ports[port]; record != nil {
		m.settleDisabledLocked(record, now)
		record.disabledUntil = time.Time{}
		record.violations = 0
	}
	return nil
}

// Ports 返回学习表中出现过的端口。
func (m *MacLearningQuota) Ports() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	seen := make(map[string]struct{}, len(m.ports)+len(m.portQuotas))
	for port := range m.ports {
		seen[port] = struct{}{}
	}
	for port := range m.portQuotas {
		seen[port] = struct{}{}
	}
	for _, binding := range m.bindings {
		seen[binding.port] = struct{}{}
	}

	ports := make([]string, 0, len(seen))
	for port := range seen {
		ports = append(ports, port)
	}
	sort.Strings(ports)
	return ports
}

// Stats 返回累计计数。
func (m *MacLearningQuota) Stats() QuotaStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// Snapshot 导出学习表。
func (m *MacLearningQuota) Snapshot() (QuotaState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	state := QuotaState{
		Version:       macStateVersion,
		Bindings:      make([]Binding, 0, len(m.bindings)),
		Sticky:        make([]string, 0, len(m.sticky)),
		Quotas:        make(map[string]int),
		Violations:    make(map[string]int),
		DisabledUntil: make(map[string]time.Time),
		Stats:         m.stats,
	}

	sticky := make(map[string]struct{}, len(m.sticky))
	for mac := range m.sticky {
		sticky[mac] = struct{}{}
	}
	for mac, binding := range m.bindings {
		isSticky := binding.sticky
		if _, ok := sticky[mac]; ok {
			isSticky = true
		} else if isSticky {
			sticky[mac] = struct{}{}
		}
		state.Bindings = append(state.Bindings, Binding{
			MAC:      mac,
			Port:     binding.port,
			Sticky:   isSticky,
			LastSeen: binding.lastSeen,
		})
	}
	sort.Slice(state.Bindings, func(i, j int) bool {
		return state.Bindings[i].MAC < state.Bindings[j].MAC
	})

	for mac := range sticky {
		state.Sticky = append(state.Sticky, mac)
	}
	sort.Strings(state.Sticky)

	ports := make(map[string]struct{}, len(m.ports)+len(m.portQuotas))
	for port := range m.ports {
		ports[port] = struct{}{}
	}
	for port := range m.portQuotas {
		ports[port] = struct{}{}
	}
	for port := range ports {
		state.Quotas[port] = m.effectiveQuotaLocked(port)
	}
	for port, record := range m.ports {
		if record.violations != 0 {
			state.Violations[port] = record.violations
		}
		if !record.disabledUntil.IsZero() {
			state.DisabledUntil[port] = record.disabledUntil
		}
	}

	return state, nil
}

// Restore 从快照恢复学习表。
func (m *MacLearningQuota) Restore(st QuotaState) error {
	if st.Version != macStateVersion {
		return ErrStateVersion
	}

	bindings := make(map[string]*bindingRecord, len(st.Bindings))
	for _, item := range st.Bindings {
		mac, ok := canonicalMAC(item.MAC)
		if !ok || !validPort(item.Port) {
			return ErrInvalidInput
		}
		if _, exists := bindings[mac]; exists {
			return ErrInvalidInput
		}
		bindings[mac] = &bindingRecord{
			port:      item.Port,
			sticky:    item.Sticky,
			firstSeen: item.LastSeen,
			lastSeen:  item.LastSeen,
		}
	}

	sticky := make(map[string]struct{}, len(st.Sticky))
	for _, item := range st.Sticky {
		mac, ok := canonicalMAC(item)
		if !ok {
			return ErrInvalidInput
		}
		sticky[mac] = struct{}{}
	}
	for mac, binding := range bindings {
		if _, ok := sticky[mac]; ok {
			binding.sticky = true
		} else if binding.sticky {
			sticky[mac] = struct{}{}
		}
	}

	portQuotas := make(map[string]int, len(st.Quotas))
	for port, quota := range st.Quotas {
		if !validPort(port) || quota <= 0 {
			return ErrInvalidInput
		}
		portQuotas[port] = quota
	}

	violations := make(map[string]int, len(st.Violations))
	for port, count := range st.Violations {
		if !validPort(port) || count < 0 {
			return ErrInvalidInput
		}
		violations[port] = count
	}

	disabledUntil := make(map[string]time.Time, len(st.DisabledUntil))
	for port, until := range st.DisabledUntil {
		if !validPort(port) {
			return ErrInvalidInput
		}
		disabledUntil[port] = until
	}

	ports := make(map[string]*portRecord, len(portQuotas)+len(bindings))
	portLocked := func(port string) *portRecord {
		record := ports[port]
		if record == nil {
			record = &portRecord{}
			ports[port] = record
		}
		return record
	}
	for port := range portQuotas {
		portLocked(port)
	}
	for _, binding := range bindings {
		portLocked(binding.port).used++
	}
	for port, count := range violations {
		portLocked(port).violations = count
	}
	for port, until := range disabledUntil {
		portLocked(port).disabledUntil = until
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()
	m.bindings = bindings
	m.sticky = sticky
	m.portQuotas = portQuotas
	m.ports = ports
	m.stats = st.Stats
	return nil
}

func (m *MacLearningQuota) ensureInitializedLocked() {
	if m.cfg.AgeAfter <= 0 {
		m.cfg.AgeAfter = defaultAgeAfter
	}
	if m.bindings == nil {
		m.bindings = make(map[string]*bindingRecord)
	}
	if m.sticky == nil {
		m.sticky = make(map[string]struct{})
	}
	if m.portQuotas == nil {
		m.portQuotas = make(map[string]int)
	}
	if m.ports == nil {
		m.ports = make(map[string]*portRecord)
	}
}

func (m *MacLearningQuota) portLocked(port string) *portRecord {
	record := m.ports[port]
	if record == nil {
		record = &portRecord{}
		m.ports[port] = record
	}
	return record
}

func (m *MacLearningQuota) effectiveQuotaLocked(port string) int {
	if quota, ok := m.portQuotas[port]; ok {
		return quota
	}
	return m.cfg.DefaultQuota
}

func (m *MacLearningQuota) settleDisabledLocked(record *portRecord, now time.Time) {
	if record.disabledUntil.IsZero() || now.Before(record.disabledUntil) {
		return
	}
	record.disabledUntil = time.Time{}
	record.violations = 0
}

func (m *MacLearningQuota) disableIfNeededLocked(record *portRecord, now time.Time) {
	if m.cfg.ViolationLimit <= 0 || record.violations < m.cfg.ViolationLimit {
		return
	}
	record.disabledUntil = now.Add(m.cfg.DisableFor)
	m.stats.Disabled++
}

func validPort(port string) bool {
	return strings.TrimSpace(port) != ""
}

func canonicalMAC(mac string) (string, bool) {
	if len(mac) != 17 {
		return "", false
	}

	first := byte(0)
	allZero := true
	for i := 0; i < len(mac); i++ {
		if i%3 == 2 {
			if mac[i] != ':' {
				return "", false
			}
			continue
		}
		value, ok := hexValue(mac[i])
		if !ok {
			return "", false
		}
		if value != 0 {
			allZero = false
		}
		if i < 2 {
			first = first<<4 | value
		}
	}

	if first&1 != 0 || allZero {
		return "", false
	}
	return strings.ToLower(mac), true
}

func hexValue(ch byte) (byte, bool) {
	switch {
	case ch >= '0' && ch <= '9':
		return ch - '0', true
	case ch >= 'a' && ch <= 'f':
		return ch - 'a' + 10, true
	case ch >= 'A' && ch <= 'F':
		return ch - 'A' + 10, true
	default:
		return 0, false
	}
}
