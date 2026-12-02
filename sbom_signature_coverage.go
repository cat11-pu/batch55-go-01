package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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
	mu           sync.Mutex
	cfg          CoverageConfig
	roots        map[string][]string
	rootsOrder   []string
	sbom         []Component
	sbomIndex    map[componentKey]Component
	attestations []Attestation
	seen         map[string]struct{}
	rejected     int
}

type componentKey struct {
	name    string
	version string
}

const (
	stateVersion           = 1
	defaultMaxAttestations = 4096
)

// NewSbomCoverage 创建覆盖核验器。
func NewSbomCoverage(cfg CoverageConfig) *SbomCoverage {
	return &SbomCoverage{
		cfg:       cfg,
		roots:     make(map[string][]string),
		sbomIndex: make(map[componentKey]Component),
		seen:      make(map[string]struct{}),
	}
}

func (s *SbomCoverage) maxAttestations() int {
	if s.cfg.MaxAttestations <= 0 {
		return defaultMaxAttestations
	}
	return s.cfg.MaxAttestations
}

func normalizePredicates(predicates []string) []string {
	set := make(map[string]struct{}, len(predicates))
	out := make([]string, 0, len(predicates))
	for _, p := range predicates {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if _, ok := set[p]; ok {
			continue
		}
		set[p] = struct{}{}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func validDigest(d string) bool {
	if len(d) != 64 {
		return false
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validComponent(c Component) bool {
	return c.Name != "" && c.Version != "" && validDigest(c.Digest)
}

func purlOf(name, version string) string { return name + "@" + version }

// AddRoot 登记受信发行人。
func (s *SbomCoverage) AddRoot(root TrustRoot) error {
	issuer := strings.TrimSpace(root.Issuer)
	predicates := normalizePredicates(root.Predicates)
	if issuer == "" || len(predicates) == 0 {
		return ErrInvalidRoot
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.roots[issuer]; ok {
		return ErrRootExists
	}
	s.roots[issuer] = predicates
	s.rootsOrder = append(s.rootsOrder, issuer)
	return nil
}

// SetSBOM 替换组件清单。
func (s *SbomCoverage) SetSBOM(doc SbomDocument) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := make(map[componentKey]Component, len(doc.Components))
	components := make([]Component, 0, len(doc.Components))
	for _, c := range doc.Components {
		if !validComponent(c) {
			return ErrInvalidComponent
		}
		key := componentKey{name: c.Name, version: c.Version}
		if prev, ok := index[key]; ok {
			if prev.Digest != c.Digest {
				return ErrSbomConflict
			}
			continue
		}
		index[key] = c
		components = append(components, c)
	}
	s.sbom = components
	s.sbomIndex = index
	return nil
}

// Submit 提交一份已验签证明。
func (s *SbomCoverage) Submit(att Attestation) (SubmitResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fail := func(err error) (SubmitResult, error) {
		return SubmitResult{Accepted: false, Rejected: s.rejected, Reason: err}, err
	}
	if strings.TrimSpace(att.ID) == "" {
		return fail(ErrInvalidAttestation)
	}
	if _, ok := s.seen[att.ID]; ok {
		return fail(ErrDuplicateAttestation)
	}
	s.seen[att.ID] = struct{}{}
	predicates, ok := s.roots[strings.TrimSpace(att.Issuer)]
	if !ok {
		s.rejected++
		return fail(ErrUnknownIssuer)
	}
	predicate := strings.ToLower(strings.TrimSpace(att.PredicateType))
	allowed := false
	for _, p := range predicates {
		if p == predicate {
			allowed = true
			break
		}
	}
	if !allowed {
		s.rejected++
		return fail(ErrPredicateNotAllowed)
	}
	if len(att.Subjects) == 0 {
		s.rejected++
		return fail(ErrInvalidSubject)
	}
	for _, sub := range att.Subjects {
		if !validComponent(sub) {
			s.rejected++
			return fail(ErrInvalidSubject)
		}
	}
	if len(s.attestations) >= s.maxAttestations() {
		s.rejected++
		return fail(ErrAttestationLimit)
	}
	s.attestations = append(s.attestations, att)
	return SubmitResult{Accepted: true, Rejected: s.rejected}, nil
}

// subjectDigests 汇总已接受证明中每个组件坐标的摘要集合。
func (s *SbomCoverage) subjectDigests() map[componentKey]map[string]struct{} {
	digests := make(map[componentKey]map[string]struct{})
	for _, att := range s.attestations {
		for _, sub := range att.Subjects {
			key := componentKey{name: sub.Name, version: sub.Version}
			set, ok := digests[key]
			if !ok {
				set = make(map[string]struct{})
				digests[key] = set
			}
			set[sub.Digest] = struct{}{}
		}
	}
	return digests
}

func coverageStatus(digests map[string]struct{}, sbomDigest string) string {
	if len(digests) == 0 {
		return "unsigned"
	}
	if len(digests) == 1 {
		if _, ok := digests[sbomDigest]; ok {
			return "covered"
		}
	}
	return "conflict"
}

// Coverage 返回全部组件的覆盖结论。
func (s *SbomCoverage) Coverage() []ComponentCoverage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.coverageLocked()
}

func (s *SbomCoverage) coverageLocked() []ComponentCoverage {
	digests := s.subjectDigests()
	rows := make([]ComponentCoverage, 0, len(s.sbom))
	for _, c := range s.sbom {
		set := digests[componentKey{name: c.Name, version: c.Version}]
		rows = append(rows, ComponentCoverage{
			Purl:   purlOf(c.Name, c.Version),
			Status: coverageStatus(set, c.Digest),
			Digest: c.Digest,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Purl < rows[j].Purl })
	return rows
}

// Uncovered 返回未覆盖组件的 purl 列表。
func (s *SbomCoverage) Uncovered() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	digests := s.subjectDigests()
	var out []string
	for _, c := range s.sbom {
		set := digests[componentKey{name: c.Name, version: c.Version}]
		if coverageStatus(set, c.Digest) != "covered" {
			out = append(out, purlOf(c.Name, c.Version))
		}
	}
	sort.Strings(out)
	return out
}

// Extras 返回证明里多出清单的组件 purl 列表。
func (s *SbomCoverage) Extras() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.extrasLocked()
}

func (s *SbomCoverage) extrasLocked() []string {
	set := make(map[string]struct{})
	for _, att := range s.attestations {
		for _, sub := range att.Subjects {
			key := componentKey{name: sub.Name, version: sub.Version}
			if _, ok := s.sbomIndex[key]; ok {
				continue
			}
			set[purlOf(sub.Name, sub.Version)] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Explain 返回单个组件的覆盖结论。
func (s *SbomCoverage) Explain(purl string) (ComponentCoverage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := strings.LastIndexByte(purl, '@')
	if idx <= 0 || idx == len(purl)-1 {
		return ComponentCoverage{}, ErrUnknownComponent
	}
	key := componentKey{name: purl[:idx], version: purl[idx+1:]}
	c, ok := s.sbomIndex[key]
	if !ok {
		return ComponentCoverage{}, ErrUnknownComponent
	}
	set := s.subjectDigests()[key]
	return ComponentCoverage{
		Purl:   purlOf(c.Name, c.Version),
		Status: coverageStatus(set, c.Digest),
		Digest: c.Digest,
	}, nil
}

// Snapshot 导出覆盖状态。
func (s *SbomCoverage) Snapshot() (CoverageState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := CoverageState{
		Version:  stateVersion,
		Rejected: s.rejected,
	}
	for _, issuer := range s.rootsOrder {
		predicates := append([]string(nil), s.roots[issuer]...)
		st.Roots = append(st.Roots, TrustRoot{Issuer: issuer, Predicates: predicates})
	}
	st.Sbom = append([]Component(nil), s.sbom...)
	st.Attestations = append([]Attestation(nil), s.attestations...)
	for id := range s.seen {
		st.Seen = append(st.Seen, id)
	}
	sort.Strings(st.Seen)
	return st, nil
}

// Restore 从快照恢复覆盖状态。
func (s *SbomCoverage) Restore(st CoverageState) error {
	if st.Version != stateVersion {
		return ErrStateMismatch
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roots = make(map[string][]string, len(st.Roots))
	s.rootsOrder = s.rootsOrder[:0]
	for _, root := range st.Roots {
		s.roots[root.Issuer] = append([]string(nil), root.Predicates...)
		s.rootsOrder = append(s.rootsOrder, root.Issuer)
	}
	s.sbom = append([]Component(nil), st.Sbom...)
	s.sbomIndex = make(map[componentKey]Component, len(st.Sbom))
	for _, c := range s.sbom {
		s.sbomIndex[componentKey{name: c.Name, version: c.Version}] = c
	}
	s.attestations = append([]Attestation(nil), st.Attestations...)
	s.seen = make(map[string]struct{}, len(st.Seen))
	for _, id := range st.Seen {
		s.seen[id] = struct{}{}
	}
	s.rejected = st.Rejected
	return nil
}

// Stats 返回覆盖汇总。
func (s *SbomCoverage) Stats() CoverageStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := CoverageStats{
		Components: len(s.sbom),
		Extras:     len(s.extrasLocked()),
		Rejected:   s.rejected,
	}
	for _, row := range s.coverageLocked() {
		switch row.Status {
		case "covered":
			stats.Covered++
		case "conflict":
			stats.Conflict++
		default:
			stats.Unsigned++
		}
	}
	return stats
}
