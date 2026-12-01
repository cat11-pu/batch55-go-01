package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示来源、主机或证明参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrBadHeader 表示整条候选通告没有一条可用。
	ErrBadHeader = errors.New("bad alt-svc header")
	// ErrUntrustedContext 表示响应上下文不可信，整条通告必须丢弃。
	ErrUntrustedContext = errors.New("untrusted response context")
	// ErrUnknownCandidate 表示没有找到对应的候选。
	ErrUnknownCandidate = errors.New("unknown candidate")
	// ErrProofRejected 表示证书覆盖或解析地址不满足转正条件。
	ErrProofRejected = errors.New("proof rejected")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

// ResponseContext 是接收候选通告时的响应上下文。
type ResponseContext struct {
	Origin        string
	Secure        bool
	Authenticated bool
	Via           bool
}

// Alternative 是一个可用的候选服务地址。
type Alternative struct {
	Protocol string
	Host     string
	Port     int
}

// Proof 是候选主机与解析地址的证明材料。
type Proof struct {
	CandidateHost string
	SANs          []string
	ResolvedIP    string
}

// Candidate 是候选池中的一条记录。
type Candidate struct {
	Origin      string
	Protocol    string
	Host        string
	Port        int
	Persist     bool
	Quarantined bool
	Failures    int
	ExpiresAt   time.Time
}

// ApplyReport 是一次候选通告的处理结果。
type ApplyReport struct {
	Accepted    int
	Quarantined int
	Ignored     int
	Cleared     bool
}

// AltSvcStats 汇总候选准入计数。
type AltSvcStats struct {
	Adverts           int
	Accepted          int
	QuarantinedAdded  int
	Promoted          int
	Cleared           int
	RejectedUntrusted int
	RejectedSyntax    int
	Failures          int
	Selects           int
}

// AltSvcState 是可导出的候选池状态。
type AltSvcState struct {
	Version    int
	Candidates []Candidate
	Stats      AltSvcStats
}

// AltSvcAdmission 负责 Alt-Svc 候选的准入、隔离与选择。
type AltSvcAdmission struct {
}

// NewAltSvcAdmission 创建候选准入池。
func NewAltSvcAdmission() *AltSvcAdmission {
	return &AltSvcAdmission{}
}

// Apply 处理一条候选通告。
func (a *AltSvcAdmission) Apply(ctx ResponseContext, header string, now time.Time) (ApplyReport, error) {
	return ApplyReport{}, errNotImplemented
}

// SubmitProof 提交证书覆盖与解析地址证明，尝试把隔离候选转正。
func (a *AltSvcAdmission) SubmitProof(origin, host string, proof Proof, now time.Time) (bool, error) {
	return false, errNotImplemented
}

// Select 返回当前可选的候选，没有可用候选时回退到原点。
func (a *AltSvcAdmission) Select(origin string, now time.Time) (Alternative, bool) {
	return Alternative{}, false
}

// Candidates 返回某个 origin 的候选列表。
func (a *AltSvcAdmission) Candidates(origin string, now time.Time) []Candidate {
	return nil
}

// Quarantined 返回某个 origin 的隔离候选。
func (a *AltSvcAdmission) Quarantined(origin string, now time.Time) []Candidate {
	return nil
}

// OnFailure 处理一次连接失败，按 persist 标记决定是否保留候选。
func (a *AltSvcAdmission) OnFailure(origin string, now time.Time) (Alternative, bool) {
	return Alternative{}, false
}

// Origins 返回候选池中出现过的 origin。
func (a *AltSvcAdmission) Origins() []string {
	return nil
}

// Stats 返回累计计数。
func (a *AltSvcAdmission) Stats() AltSvcStats {
	return AltSvcStats{}
}

// Snapshot 导出候选池。
func (a *AltSvcAdmission) Snapshot() (AltSvcState, error) {
	return AltSvcState{}, errNotImplemented
}

// Restore 从快照恢复候选池。
func (a *AltSvcAdmission) Restore(st AltSvcState) error {
	return errNotImplemented
}
