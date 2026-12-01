package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示文档编号为空或快照结构不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidDocument 表示文档根节点为空。
	ErrInvalidDocument = errors.New("invalid document")
	// ErrDuplicateDocument 表示同一文档编号重复装载。
	ErrDuplicateDocument = errors.New("duplicate document")
	// ErrDocumentNotFound 表示文档编号没有装载。
	ErrDocumentNotFound = errors.New("document not found")
	// ErrIDNotFound 表示 ID 在文档里不存在。
	ErrIDNotFound = errors.New("id not found")
	// ErrAmbiguousID 表示同一 ID 取值在文档里出现多次。
	ErrAmbiguousID = errors.New("ambiguous id")
	// ErrInvalidPath 表示读取路径格式不合法。
	ErrInvalidPath = errors.New("invalid path")
	// ErrAmbiguousPath 表示读取路径在多个同名兄弟之间无法定位。
	ErrAmbiguousPath = errors.New("ambiguous path")
	// ErrPathNotFound 表示读取路径在文档里找不到对应元素。
	ErrPathNotFound = errors.New("path not found")
	// ErrExternalReference 表示引用指向文档之外的地址。
	ErrExternalReference = errors.New("external reference")
)

const (
	auditStateVersion = 1

	idAttrPlain = "ID"
	idAttrXML   = "xml:id"
	idAttrWSUS  = "wsu:Id"

	algEnvelopedSignature = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algExcC14N            = "http://www.w3.org/2001/10/xml-exc-c14n#"

	codeMissingReference     = "MissingReference"
	codeDuplicateID          = "DuplicateID"
	codeExternalReference    = "ExternalReference"
	codeUnsupportedTransform = "UnsupportedTransform"
	codeOutsideSignedScope   = "OutsideSignedScope"
	codeAmbiguousPath        = "AmbiguousPath"
	codePathNotFound         = "PathNotFound"

	severityHigh     = "high"
	severityMedium   = "medium"
	severityCritical = "critical"

	reasonExternal             = "external"
	reasonMissingReference     = "missing-reference"
	reasonAmbiguousID          = "ambiguous-id"
	reasonUnsupportedTransform = "unsupported-transform"
)

// Element 是文档树里的一个元素。
type Element struct {
	Name     string
	Attrs    map[string]string
	Children []*Element
}

// Reference 是一条签名引用的解析结果。
type Reference struct {
	ID         string
	URI        string
	Transforms []string
	Valid      bool
	Reason     string
	Path       string
}

// Finding 是一条审计发现。
type Finding struct {
	Code     string
	Severity string
	Path     string
	RefID    string
	Covered  bool
	Detail   string
}

// Coverage 是一条读取路径的覆盖结论。
type Coverage struct {
	Path           string
	Covered        bool
	SignedAncestor string
	Node           string
}

// AuditReport 是一次审计的结果。
type AuditReport struct {
	DocID      string
	Digest     string
	References []Reference
	Coverage   []Coverage
	Findings   []Finding
	Uncovered  int
}

// Document 是快照里的文档记录。
type Document struct {
	ID   string
	Root *Element
}

// AuditRecord 是快照里的审计缓存。
type AuditRecord struct {
	DocID    string
	Digest   string
	Reads    []string
	Findings []Finding
}

// AuditState 是可持久化的审计状态。
type AuditState struct {
	Version int
	Docs    []Document
	Audits  []AuditRecord
	Stats   AuditStats
}

// AuditStats 汇总文档、引用、审计与发现计数。
type AuditStats struct {
	Documents  int
	References int
	Audits     int
	Reads      int
	Findings   int
	Rejects    int
}

type idHit struct {
	element   *Element
	attribute string
}

type pathSegment struct {
	name     string
	ordinal  int
	explicit bool
}

type referenceRecord struct {
	reference   Reference
	location    string
	target      *Element
	external    bool
	missing     bool
	ambiguous   bool
	unsupported bool
}

type documentRecord struct {
	id         string
	root       *Element
	digest     string
	nodes      []*Element
	parents    map[*Element]*Element
	paths      map[*Element]string
	idHits     map[string][]idHit
	boundaries map[*Element]string
	references []*referenceRecord
	audit      *AuditRecord
}

// SignatureScopeAudit 维护文档索引与签名覆盖审计。
type SignatureScopeAudit struct {
	mu    sync.Mutex
	docs  map[string]*documentRecord
	order []string
	stats AuditStats
}

// NewSignatureScopeAudit 创建一个空的审计实例。
func NewSignatureScopeAudit() *SignatureScopeAudit {
	return &SignatureScopeAudit{
		docs:  make(map[string]*documentRecord),
		order: make([]string, 0),
	}
}

func (a *SignatureScopeAudit) ensureLocked() {
	if a.docs == nil {
		a.docs = make(map[string]*documentRecord)
	}
	if a.order == nil {
		a.order = make([]string, 0)
	}
}

// Load 装载一份文档树。
func (a *SignatureScopeAudit) Load(docID string, root *Element) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if docID == "" {
		a.stats.Rejects++
		return ErrInvalidInput
	}
	if root == nil {
		a.stats.Rejects++
		return ErrInvalidDocument
	}
	if _, exists := a.docs[docID]; exists {
		a.stats.Rejects++
		return ErrDuplicateDocument
	}

	record := newDocumentRecord(docID, root)
	a.docs[docID] = record
	a.order = append(a.order, docID)
	a.stats.Documents = len(a.order)
	a.stats.References += len(record.references)
	return nil
}

// Documents 返回已装载的文档编号，顺序与装载顺序一致。
func (a *SignatureScopeAudit) Documents() []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return cloneStrings(a.order)
}

// Digest 返回文档的确定性摘要。
func (a *SignatureScopeAudit) Digest(docID string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.docs[docID]
	if !ok {
		a.stats.Rejects++
		return "", fmt.Errorf("%w: %s", ErrDocumentNotFound, docID)
	}
	return record.digest, nil
}

// LookupID 按 ID、xml:id 或 wsu:Id 查找元素。
func (a *SignatureScopeAudit) LookupID(docID, id string) (*Element, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.docs[docID]
	if !ok {
		a.stats.Rejects++
		return nil, fmt.Errorf("%w: %s", ErrDocumentNotFound, docID)
	}
	element, err := lookupIDLocked(record, id)
	if err != nil {
		a.stats.Rejects++
		return nil, err
	}
	return cloneElement(element), nil
}

// References 返回文档里的签名引用解析结果。
func (a *SignatureScopeAudit) References(docID string) ([]Reference, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.docs[docID]
	if !ok {
		a.stats.Rejects++
		return nil, fmt.Errorf("%w: %s", ErrDocumentNotFound, docID)
	}
	return cloneReferences(record.references), nil
}

// Resolve 解析一个引用 URI。
func (a *SignatureScopeAudit) Resolve(docID, uri string) (*Element, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.docs[docID]
	if !ok {
		a.stats.Rejects++
		return nil, fmt.Errorf("%w: %s", ErrDocumentNotFound, docID)
	}
	element, err := resolveURILocked(record, uri)
	if err != nil {
		a.stats.Rejects++
		return nil, err
	}
	return cloneElement(element), nil
}

// Audit 按读取路径给出签名覆盖结论与发现。
func (a *SignatureScopeAudit) Audit(docID string, reads []string) (AuditReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	record, ok := a.docs[docID]
	if !ok {
		a.stats.Rejects++
		return AuditReport{}, fmt.Errorf("%w: %s", ErrDocumentNotFound, docID)
	}

	report := AuditReport{
		DocID:      docID,
		Digest:     record.digest,
		References: cloneReferences(record.references),
		Coverage:   make([]Coverage, 0, len(reads)),
	}
	findings := make([]Finding, 0)

	for _, reference := range record.references {
		appendReferenceFindings(&findings, reference)
	}

	for _, readPath := range reads {
		coverage, _, err := locatePathLocked(record, readPath)
		if err != nil {
			if errors.Is(err, ErrInvalidPath) {
				a.stats.Rejects++
				return AuditReport{}, err
			}

			report.Coverage = append(report.Coverage, coverage)
			report.Uncovered++
			code := codePathNotFound
			if errors.Is(err, ErrAmbiguousPath) {
				code = codeAmbiguousPath
			}
			findings = append(findings, Finding{
				Code:     code,
				Severity: severityHigh,
				Path:     readPath,
				Covered:  false,
				Detail:   err.Error(),
			})
			continue
		}

		report.Coverage = append(report.Coverage, coverage)
		if !coverage.Covered {
			report.Uncovered++
			findings = append(findings, Finding{
				Code:     codeOutsideSignedScope,
				Severity: severityCritical,
				Path:     readPath,
				Covered:  false,
				Detail:   "read path is outside every valid signed subtree",
			})
		}
	}

	findings = dedupeFindings(findings)
	report.Findings = cloneFindings(findings)
	record.audit = &AuditRecord{
		DocID:    docID,
		Digest:   record.digest,
		Reads:    cloneStrings(reads),
		Findings: cloneFindings(findings),
	}

	a.stats.Audits++
	a.stats.Reads += len(reads)
	a.stats.Findings += len(findings)
	return report, nil
}

// Coverage 给出一条读取路径的覆盖结论。
func (a *SignatureScopeAudit) Coverage(docID, path string) (Coverage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.docs[docID]
	if !ok {
		a.stats.Rejects++
		return Coverage{}, errDocNotFound(docID)
	}
	coverage, _, err := locatePathLocked(record, path)
	if err != nil {
		a.stats.Rejects++
		return Coverage{}, err
	}
	return coverage, nil
}

func errDocNotFound(docID string) error {
	return fmt.Errorf("%w: %s", ErrDocumentNotFound, docID)
}

// Findings 返回最近一次审计的发现。
func (a *SignatureScopeAudit) Findings(docID string) []Finding {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, ok := a.docs[docID]
	if !ok || record.audit == nil {
		return []Finding{}
	}
	return cloneFindings(record.audit.Findings)
}

// Snapshot 导出版本 1 的审计状态。
func (a *SignatureScopeAudit) Snapshot() (AuditState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	state := AuditState{
		Version: auditStateVersion,
		Docs:    make([]Document, 0, len(a.order)),
		Audits:  make([]AuditRecord, 0, len(a.order)),
		Stats:   a.stats,
	}
	for _, docID := range a.order {
		record := a.docs[docID]
		state.Docs = append(state.Docs, Document{
			ID:   record.id,
			Root: cloneElement(record.root),
		})
		if record.audit != nil {
			state.Audits = append(state.Audits, AuditRecord{
				DocID:    record.audit.DocID,
				Digest:   record.audit.Digest,
				Reads:    cloneStrings(record.audit.Reads),
				Findings: cloneFindings(record.audit.Findings),
			})
		}
	}
	return state, nil
}

// Restore 从版本 1 快照恢复审计状态；校验失败时不替换当前状态。
func (a *SignatureScopeAudit) Restore(state AuditState) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if state.Version != auditStateVersion {
		a.stats.Rejects++
		return ErrInvalidInput
	}

	nextDocs := make(map[string]*documentRecord, len(state.Docs))
	nextOrder := make([]string, 0, len(state.Docs))
	for _, document := range state.Docs {
		if document.ID == "" || document.Root == nil {
			a.stats.Rejects++
			return ErrInvalidInput
		}
		if _, exists := nextDocs[document.ID]; exists {
			a.stats.Rejects++
			return ErrInvalidInput
		}
		nextDocs[document.ID] = newDocumentRecord(document.ID, document.Root)
		nextOrder = append(nextOrder, document.ID)
	}

	nextAudits := make(map[string]*AuditRecord, len(state.Audits))
	for i := range state.Audits {
		audit := state.Audits[i]
		if _, exists := nextDocs[audit.DocID]; !exists {
			a.stats.Rejects++
			return ErrInvalidInput
		}
		copied := cloneAuditRecord(&audit)
		nextAudits[audit.DocID] = copied
	}
	for docID, audit := range nextAudits {
		nextDocs[docID].audit = audit
	}

	referenceCount := 0
	for _, docID := range nextOrder {
		referenceCount += len(nextDocs[docID].references)
	}

	a.docs = nextDocs
	a.order = nextOrder
	a.stats = state.Stats
	a.stats.Documents = len(nextOrder)
	a.stats.References = referenceCount
	return nil
}

// Stats 返回审计计数。
func (a *SignatureScopeAudit) Stats() AuditStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

func newDocumentRecord(docID string, root *Element) *documentRecord {
	clonedRoot := cloneElement(root)
	record := &documentRecord{
		id:         docID,
		root:       clonedRoot,
		digest:     computeDigest(clonedRoot),
		parents:    make(map[*Element]*Element),
		paths:      make(map[*Element]string),
		idHits:     make(map[string][]idHit),
		boundaries: make(map[*Element]string),
	}
	record.indexTree(clonedRoot)
	record.indexIDs()
	record.references = buildReferences(record)
	return record
}

func (r *documentRecord) indexTree(root *Element) {
	rootPath := "/" + root.Name
	r.nodes = append(r.nodes, root)
	r.paths[root] = rootPath
	r.parents[root] = nil

	var walk func(parent *Element, parentPath string)
	walk = func(parent *Element, parentPath string) {
		sameNameCounts := make(map[string]int)
		for _, child := range parent.Children {
			sameNameCounts[child.Name]++
			ordinal := sameNameCounts[child.Name]
			childPath := parentPath + "/" + pathSegmentName(child.Name, ordinal)
			r.nodes = append(r.nodes, child)
			r.parents[child] = parent
			r.paths[child] = childPath
			walk(child, childPath)
		}
	}
	walk(root, rootPath)
}

func pathSegmentName(name string, ordinal int) string {
	return name + "[" + strconv.Itoa(ordinal) + "]"
}

func (r *documentRecord) indexIDs() {
	for _, element := range r.nodes {
		for _, attribute := range []string{idAttrPlain, idAttrXML, idAttrWSUS} {
			value := element.Attrs[attribute]
			if value == "" {
				continue
			}
			r.idHits[value] = append(r.idHits[value], idHit{
				element:   element,
				attribute: attribute,
			})
		}
	}
}

func lookupIDLocked(record *documentRecord, id string) (*Element, error) {
	hits := record.idHits[id]
	if len(hits) == 0 {
		return nil, ErrIDNotFound
	}

	var uniqueElement *Element
	seen := make(map[*Element]struct{})
	for _, hit := range hits {
		if _, ok := seen[hit.element]; ok {
			continue
		}
		seen[hit.element] = struct{}{}
		if uniqueElement != nil {
			return nil, fmt.Errorf("%w: %q", ErrAmbiguousID, id)
		}
		uniqueElement = hit.element
	}
	return uniqueElement, nil
}

func resolveURILocked(record *documentRecord, uri string) (*Element, error) {
	switch {
	case uri == "":
		return record.root, nil
	case strings.HasPrefix(uri, "#"):
		return lookupIDLocked(record, strings.TrimPrefix(uri, "#"))
	default:
		return nil, ErrExternalReference
	}
}

func buildReferences(record *documentRecord) []*referenceRecord {
	references := make([]*referenceRecord, 0)
	for _, element := range record.nodes {
		if element.Name != "Reference" {
			continue
		}
		uri, hasURI := element.Attrs["URI"]
		if !hasURI {
			continue
		}

		reference := Reference{
			URI:        uri,
			Transforms: make([]string, 0),
		}
		algorithms := collectTransformAlgorithms(element)
		transformOK := true
		for _, algorithm := range algorithms {
			label, supported := transformLabel(algorithm)
			reference.Transforms = append(reference.Transforms, label)
			if !supported {
				transformOK = false
			}
		}

		entry := &referenceRecord{
			reference:   reference,
			location:    record.paths[element],
			unsupported: !transformOK,
		}

		switch {
		case uri == "":
			entry.target = record.root
			reference.Path = record.paths[record.root]
		case strings.HasPrefix(uri, "#"):
			targetID := strings.TrimPrefix(uri, "#")
			reference.ID = targetID
			hits := record.idHits[targetID]
			switch {
			case len(hits) == 0:
				entry.missing = true
				reference.Reason = reasonMissingReference
			case hasMultipleIDElements(hits):
				entry.ambiguous = true
				reference.Reason = reasonAmbiguousID
			default:
				entry.target = hits[0].element
				reference.Path = record.paths[entry.target]
			}
		default:
			entry.external = true
			reference.Reason = reasonExternal
		}

		if entry.unsupported {
			reference.Reason = reasonUnsupportedTransform
		}
		reference.Valid = !entry.external && !entry.missing && !entry.ambiguous && !entry.unsupported

		if reference.Valid && entry.target != nil {
			record.boundaries[entry.target] = record.paths[entry.target]
		}
		entry.reference = reference
		references = append(references, entry)
	}
	return references
}

func hasMultipleIDElements(hits []idHit) bool {
	seen := make(map[*Element]struct{})
	for _, hit := range hits {
		if _, ok := seen[hit.element]; ok {
			continue
		}
		if len(seen) > 0 {
			return true
		}
		seen[hit.element] = struct{}{}
	}
	return false
}

func collectTransformAlgorithms(reference *Element) []string {
	for _, child := range reference.Children {
		if child.Name != "Transforms" {
			continue
		}
		algorithms := make([]string, 0)
		for _, transform := range child.Children {
			if transform.Name == "Transform" {
				algorithms = append(algorithms, transform.Attrs["Algorithm"])
			}
		}
		return algorithms
	}

	algorithms := make([]string, 0)
	for _, child := range reference.Children {
		if child.Name == "Transform" {
			algorithms = append(algorithms, child.Attrs["Algorithm"])
		}
	}
	return algorithms
}

func transformLabel(algorithm string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(algorithm))
	switch {
	case normalized == strings.ToLower(algEnvelopedSignature) ||
		strings.HasSuffix(normalized, "#enveloped-signature") ||
		strings.HasSuffix(normalized, "/enveloped-signature") ||
		normalized == "enveloped-signature" ||
		strings.Contains(normalized, "enveloped-signature"):
		return "enveloped-signature", true
	case normalized == "c14n" || strings.Contains(normalized, "c14n"):
		return "c14n", true
	case strings.Contains(normalized, "xpath") || strings.Contains(normalized, "xmldsig-filter"):
		return "xpath", false
	case strings.Contains(normalized, "base64"):
		return "base64", false
	case strings.Contains(normalized, "xslt"):
		return "xslt", false
	default:
		return algorithm, false
	}
}

func parseReadPath(rawPath string) ([]pathSegment, error) {
	if rawPath == "" || !strings.HasPrefix(rawPath, "/") {
		return nil, ErrInvalidPath
	}
	parts := strings.Split(rawPath, "/")
	segments := make([]pathSegment, 0, len(parts)-1)
	for _, part := range parts[1:] {
		if part == "" {
			return nil, ErrInvalidPath
		}

		name := part
		ordinal := 0
		explicit := false
		if bracket := strings.IndexByte(part, '['); bracket >= 0 {
			if bracket == 0 || !strings.HasSuffix(part, "]") || strings.ContainsAny(part[bracket+1:len(part)-1], "[]") {
				return nil, ErrInvalidPath
			}
			name = part[:bracket]
			ordinalText := part[bracket+1 : len(part)-1]
			parsedOrdinal, err := strconv.Atoi(ordinalText)
			if err != nil {
				return nil, ErrInvalidPath
			}
			ordinal = parsedOrdinal
			explicit = true
		} else if strings.ContainsAny(part, "]") {
			return nil, ErrInvalidPath
		}
		if name == "" || strings.ContainsAny(name, "[]") {
			return nil, ErrInvalidPath
		}
		segments = append(segments, pathSegment{name: name, ordinal: ordinal, explicit: explicit})
	}
	if len(segments) == 0 {
		return nil, ErrInvalidPath
	}
	return segments, nil
}

func locatePathLocked(record *documentRecord, rawPath string) (Coverage, *Element, error) {
	segments, err := parseReadPath(rawPath)
	if err != nil {
		return Coverage{Path: rawPath}, nil, err
	}

	siblings := []*Element{record.root}
	var selected *Element
	for _, segment := range segments {
		matches := make([]*Element, 0)
		for _, candidate := range siblings {
			if candidate.Name == segment.name {
				matches = append(matches, candidate)
			}
		}
		if len(matches) == 0 {
			return Coverage{Path: rawPath}, nil, fmt.Errorf("%w: %s", ErrPathNotFound, rawPath)
		}

		if !segment.explicit {
			if len(matches) > 1 {
				return Coverage{Path: rawPath}, nil, fmt.Errorf("%w: %s", ErrAmbiguousPath, rawPath)
			}
			selected = matches[0]
		} else {
			if segment.ordinal < 1 || segment.ordinal > len(matches) {
				return Coverage{Path: rawPath}, nil, fmt.Errorf("%w: %s", ErrPathNotFound, rawPath)
			}
			selected = matches[segment.ordinal-1]
		}
		siblings = selected.Children
	}

	coverage := Coverage{
		Path:           rawPath,
		Node:           record.paths[selected],
		Covered:        false,
		SignedAncestor: "",
	}
	coverage.Covered, coverage.SignedAncestor = findSignedAncestorLocked(record, selected)
	return coverage, selected, nil
}

func findSignedAncestorLocked(record *documentRecord, node *Element) (bool, string) {
	for current := node; current != nil; current = record.parents[current] {
		if boundaryPath, ok := record.boundaries[current]; ok {
			return true, boundaryPath
		}
	}
	return false, ""
}

func appendReferenceFindings(findings *[]Finding, entry *referenceRecord) {
	reference := entry.reference
	refID := reference.ID
	if refID == "" {
		refID = reference.URI
	}

	if entry.missing {
		*findings = append(*findings, Finding{
			Code:     codeMissingReference,
			Severity: severityHigh,
			Path:     entry.location,
			RefID:    reference.ID,
			Covered:  false,
			Detail:   fmt.Sprintf("reference URI %q does not resolve to an element", reference.URI),
		})
	}
	if entry.ambiguous {
		*findings = append(*findings, Finding{
			Code:     codeDuplicateID,
			Severity: severityHigh,
			Path:     entry.location,
			RefID:    reference.ID,
			Covered:  false,
			Detail:   fmt.Sprintf("ID value %q is declared by more than one element", reference.ID),
		})
	}
	if entry.external {
		*findings = append(*findings, Finding{
			Code:     codeExternalReference,
			Severity: severityMedium,
			Path:     entry.location,
			RefID:    reference.URI,
			Covered:  false,
			Detail:   fmt.Sprintf("reference URI %q points outside the loaded document", reference.URI),
		})
	}
	if entry.unsupported {
		*findings = append(*findings, Finding{
			Code:     codeUnsupportedTransform,
			Severity: severityHigh,
			Path:     entry.location,
			RefID:    refID,
			Covered:  false,
			Detail:   "unsupported transform chain: " + strings.Join(reference.Transforms, ", "),
		})
	}
}

func dedupeFindings(findings []Finding) []Finding {
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		return findings[i].Code < findings[j].Code
	})

	seen := make(map[string]struct{}, len(findings))
	result := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		key := finding.Path + "\x00" + finding.Code
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, finding)
	}
	return result
}

func computeDigest(root *Element) string {
	digest := sha256.New()
	writeDigestElement(digest, root)
	return hex.EncodeToString(digest.Sum(nil))
}

func writeDigestElement(digest hash.Hash, element *Element) {
	writeDigestString(digest, element.Name)

	attributeNames := make([]string, 0, len(element.Attrs))
	for name := range element.Attrs {
		attributeNames = append(attributeNames, name)
	}
	sort.Strings(attributeNames)
	writeDigestString(digest, strconv.Itoa(len(attributeNames)))
	for _, name := range attributeNames {
		writeDigestString(digest, name)
		writeDigestString(digest, element.Attrs[name])
	}

	writeDigestString(digest, strconv.Itoa(len(element.Children)))
	for _, child := range element.Children {
		writeDigestElement(digest, child)
	}
}

func writeDigestString(digest hash.Hash, value string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = digest.Write(length[:])
	_, _ = digest.Write([]byte(value))
}

func cloneElement(element *Element) *Element {
	if element == nil {
		return nil
	}
	clone := &Element{
		Name:     element.Name,
		Attrs:    make(map[string]string, len(element.Attrs)),
		Children: make([]*Element, 0, len(element.Children)),
	}
	for name, value := range element.Attrs {
		clone.Attrs[name] = value
	}
	for _, child := range element.Children {
		clone.Children = append(clone.Children, cloneElement(child))
	}
	return clone
}

func cloneStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string(nil), values...)
}

func cloneFindings(findings []Finding) []Finding {
	if findings == nil {
		return []Finding{}
	}
	clone := make([]Finding, len(findings))
	copy(clone, findings)
	return clone
}

func cloneAuditRecord(record *AuditRecord) *AuditRecord {
	if record == nil {
		return nil
	}
	return &AuditRecord{
		DocID:    record.DocID,
		Digest:   record.Digest,
		Reads:    cloneStrings(record.Reads),
		Findings: cloneFindings(record.Findings),
	}
}

func cloneReferences(records []*referenceRecord) []Reference {
	references := make([]Reference, 0, len(records))
	for _, record := range records {
		reference := record.reference
		reference.Transforms = cloneStrings(record.reference.Transforms)
		references = append(references, reference)
	}
	return references
}
