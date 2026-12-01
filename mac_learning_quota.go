package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// MacLearningQuota 负责按端口维护 MAC 学习配额与违规处置。
type MacLearningQuota struct {
	cfg QuotaConfig
}

// NewMacLearningQuota 按默认策略创建学习表。
func NewMacLearningQuota(cfg QuotaConfig) *MacLearningQuota {
	return &MacLearningQuota{cfg: cfg}
}

// SetPortQuota 覆盖某个端口的学习配额。
func (m *MacLearningQuota) SetPortQuota(port string, quota int) error {
	return errNotImplemented
}

// MarkSticky 把某个 MAC 标记为粘滞条目。
func (m *MacLearningQuota) MarkSticky(mac string) error {
	return errNotImplemented
}

// Learn 裁决一帧的源 MAC 是否允许学习。
func (m *MacLearningQuota) Learn(port, mac string, now time.Time) (LearnReport, error) {
	return LearnReport{}, errNotImplemented
}

// Binding 返回某个 MAC 的当前归属。
func (m *MacLearningQuota) Binding(mac string) (Binding, bool) {
	return Binding{}, false
}

// PortState 返回端口的配额与违规状态。
func (m *MacLearningQuota) PortState(port string, now time.Time) PortState {
	return PortState{}
}

// Used 返回端口已占用的学习条目数。
func (m *MacLearningQuota) Used(port string) int {
	return 0
}

// Age 按老化窗口删除动态条目并返回删除数量。
func (m *MacLearningQuota) Age(now time.Time) int {
	return 0
}

// IsDisabled 返回端口当前是否处于禁用期。
func (m *MacLearningQuota) IsDisabled(port string, now time.Time) bool {
	return false
}

// EnablePort 提前解除端口禁用并清零违规计数。
func (m *MacLearningQuota) EnablePort(port string, now time.Time) error {
	return errNotImplemented
}

// Ports 返回学习表中出现过的端口。
func (m *MacLearningQuota) Ports() []string {
	return nil
}

// Stats 返回累计计数。
func (m *MacLearningQuota) Stats() QuotaStats {
	return QuotaStats{}
}

// Snapshot 导出学习表。
func (m *MacLearningQuota) Snapshot() (QuotaState, error) {
	return QuotaState{}, errNotImplemented
}

// Restore 从快照恢复学习表。
func (m *MacLearningQuota) Restore(st QuotaState) error {
	return errNotImplemented
}
