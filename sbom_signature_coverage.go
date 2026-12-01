package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidRoot 表示受信发行人为空或没有允许的证明类型。
	ErrInvalidRoot = errors.New("invalid trust root")
	// ErrRootExists 表示同一发行人已经登记过。
	ErrRootExists = errors.New("trust root already registered")
	// ErrInvalidComponent 表示组件名、版本为空或摘要不是 64 位小写十六进制。
	ErrInvalidComponent = errors.New("invalid component")
	// ErrSbomConflict 表示同一组件在清单里写成了两个不同摘要。
	ErrSbomConflict = errors.New("sbom component digest conflict")
	// ErrInvalidAttestation 表示证明编号或字段缺失。
	ErrInvalidAttestation = errors.New("invalid attestation")
	// ErrDuplicateAttestation 表示同一编号的证明已经提交过。
	ErrDuplicateAttestation = errors.New("duplicate attestation")
	// ErrUnknownIssuer 表示证明的发行人未登记。
	ErrUnknownIssuer = errors.New("unknown attestation issuer")
	// ErrPredicateNotAllowed 表示证明类型不在该发行人的允许集合内。
	ErrPredicateNotAllowed = errors.New("predicate type not allowed")
	// ErrInvalidSubject 表示证明的 subject 缺名字、版本或摘要不合法。
	ErrInvalidSubject = errors.New("invalid attestation subject")
	// ErrAttestationLimit 表示已接受的证明达到容量上限。
	ErrAttestationLimit = errors.New("attestation limit reached")
	// ErrUnknownComponent 表示清单里没有该组件。
	ErrUnknownComponent = errors.New("unknown component")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// CoverageConfig 是覆盖核验的容量配置。
type CoverageConfig struct {
	MaxAttestations int
}

// TrustRoot 是一条受信发行人及其允许的证明类型。
type TrustRoot struct {
	Issuer     string
	Predicates []string
}

// Component 是带摘要的组件坐标。
type Component struct {
	Name    string
	Version string
	Digest  string
}

// SbomDocument 是一份组件清单。
type SbomDocument struct {
	Components []Component
}

// Attestation 是一份已验签的证明。
type Attestation struct {
	ID            string
	Issuer        string
	PredicateType string
	Subjects      []Component
}

// SubmitResult 是一次证明提交的结果。
type SubmitResult struct {
	Accepted bool
	Rejected int
	Reason   error
}

// ComponentCoverage 是单个组件的覆盖结论。
type ComponentCoverage struct {
	Purl   string
	Status string
	Digest string
}

// CoverageState 是可持久化的覆盖状态。
type CoverageState struct {
	Version      int
	Roots        []TrustRoot
	Sbom         []Component
	Attestations []Attestation
	Seen         []string
	Rejected     int
}

// CoverageStats 汇总组件覆盖与拒绝数。
type CoverageStats struct {
	Components int
	Covered    int
	Conflict   int
	Unsigned   int
	Extras     int
	Rejected   int
}

// SbomCoverage 按已验签证明核对组件覆盖。
type SbomCoverage struct {
	cfg CoverageConfig
}

// NewSbomCoverage 创建覆盖核验器。
func NewSbomCoverage(cfg CoverageConfig) *SbomCoverage { return &SbomCoverage{cfg: cfg} }

// AddRoot 登记受信发行人。
func (s *SbomCoverage) AddRoot(root TrustRoot) error { return errNotImplemented }

// SetSBOM 替换组件清单。
func (s *SbomCoverage) SetSBOM(doc SbomDocument) error { return errNotImplemented }

// Submit 提交一份已验签证明。
func (s *SbomCoverage) Submit(att Attestation) (SubmitResult, error) {
	return SubmitResult{}, errNotImplemented
}

// Coverage 返回全部组件的覆盖结论。
func (s *SbomCoverage) Coverage() []ComponentCoverage { return nil }

// Uncovered 返回未覆盖组件的 purl 列表。
func (s *SbomCoverage) Uncovered() []string { return nil }

// Extras 返回证明里多出清单的组件 purl 列表。
func (s *SbomCoverage) Extras() []string { return nil }

// Explain 返回单个组件的覆盖结论。
func (s *SbomCoverage) Explain(purl string) (ComponentCoverage, error) {
	return ComponentCoverage{}, errNotImplemented
}

// Snapshot 导出覆盖状态。
func (s *SbomCoverage) Snapshot() (CoverageState, error) { return CoverageState{}, errNotImplemented }

// Restore 从快照恢复覆盖状态。
func (s *SbomCoverage) Restore(st CoverageState) error { return errNotImplemented }

// Stats 返回覆盖汇总。
func (s *SbomCoverage) Stats() CoverageStats { return CoverageStats{} }
