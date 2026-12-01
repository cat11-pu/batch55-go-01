package task

import (
	"errors"
	"fmt"
	"html"
	"sort"
	"strings"
	"sync"
	"unicode"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示文档编号为空或快照结构不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidDocument 表示文档根节点为空。
	ErrInvalidDocument = errors.New("invalid document")
	// ErrDuplicateDocument 表示同一文档编号重复装载。
	ErrDuplicateDocument = errors.New("duplicate document")
	// ErrDocumentNotFound 表示文档编号没有装载。
	ErrDocumentNotFound = errors.New("document not found")
	// ErrIDNotFound 表示 id 在文档里不存在。
	ErrIDNotFound = errors.New("id not found")
	// ErrMissingTarget 表示片段引用指向的 id 不存在。
	ErrMissingTarget = errors.New("missing target")
	// ErrNoReport 表示文档还没有做过净化。
	ErrNoReport = errors.New("no report")
)

const (
	// DispositionRejected 表示文档含有不能在清理后放行的可执行向量。
	DispositionRejected = "Rejected"
	// DispositionCleaned 表示危险节点已被移除或剥除，清理后的树安全。
	DispositionCleaned = "Cleaned"
	// DispositionSafe 表示没有发现需要处理的内容。
	DispositionSafe = "Safe"

	defaultMaxDepth = 8
)

// Element 是 SVG 文档树里的一个元素。
type Element struct {
	Name     string
	Attrs    map[string]string
	Children []*Element
}

// Action 是对一个节点的处置动作。
type Action struct {
	Node   string
	Kind   string
	Target string
	Reason string
}

// SanitizeReport 是一次净化的完整结论。
type SanitizeReport struct {
	DocID       string
	Disposition string
	Actions     []Action
	MaxDepth    int
	Cycle       []string
	Truncated   bool
	Nodes       int
	Inert       []string
}

// SanitizerConfig 是净化器配置。
type SanitizerConfig struct {
	MaxDepth int
}

// ShadowDocument 是快照里的文档记录。
type ShadowDocument struct {
	ID   string
	Root *Element
}

// SanitizerStats 汇总装载、净化与处置计数。
type SanitizerStats struct {
	Documents int
	Sanitizes int
	Rejected  int
	Cleaned   int
	Safe      int
	Removed   int
	Stripped  int
	Cycles    int
	Truncated int
}

// SanitizerState 是可持久化的净化状态。
type SanitizerState struct {
	Version int
	Docs    []ShadowDocument
	Reports []SanitizeReport
	Stats   SanitizerStats
}

type documentRecord struct {
	root      *Element
	ids       map[string]*Element
	report    *SanitizeReport
	actions   []Action
	sanitized *Element
	ready     bool
}

// ShadowSanitizer 维护文档索引与影子树净化。
type ShadowSanitizer struct {
	mu    sync.Mutex
	cfg   SanitizerConfig
	docs  map[string]*documentRecord
	order []string
	stats SanitizerStats
}

// NewShadowSanitizer 创建一个空的净化器。
func NewShadowSanitizer(cfg SanitizerConfig) *ShadowSanitizer {
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = defaultMaxDepth
	}
	return &ShadowSanitizer{
		cfg:  cfg,
		docs: make(map[string]*documentRecord),
	}
}

// Load 装载一份 SVG 文档树。
func (s *ShadowSanitizer) Load(docID string, root *Element) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if docID == "" {
		return ErrInvalidInput
	}
	if root == nil {
		return ErrInvalidDocument
	}
	if _, ok := s.docs[docID]; ok {
		return ErrDuplicateDocument
	}

	stored := cloneElement(root)
	ids := make(map[string]*Element)
	indexIDs(stored, ids)
	s.docs[docID] = &documentRecord{root: stored, ids: ids}
	s.order = append(s.order, docID)
	s.stats.Documents = len(s.docs)
	return nil
}

// Documents 返回已装载的文档编号。
func (s *ShadowSanitizer) Documents() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.order) == 0 {
		return nil
	}
	out := make([]string, len(s.order))
	copy(out, s.order)
	return out
}

// Lookup 按 id 在文档里取元素。
func (s *ShadowSanitizer) Lookup(docID, id string) (*Element, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrDocumentNotFound
	}
	el, ok := doc.ids[id]
	if !ok {
		return nil, ErrIDNotFound
	}
	return el, nil
}

// Expand 返回展开后的影子树。
func (s *ShadowSanitizer) Expand(docID string) (*Element, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrDocumentNotFound
	}
	result, err := buildShadow(doc, s.cfg.MaxDepth)
	if err != nil {
		return nil, err
	}
	return result.tree, nil
}

// Sanitize 在展开后的树上判定可执行向量并给出处置。
func (s *ShadowSanitizer) Sanitize(docID string) (SanitizeReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok {
		return SanitizeReport{}, ErrDocumentNotFound
	}

	result, err := buildShadow(doc, s.cfg.MaxDepth)
	if err != nil {
		return SanitizeReport{}, err
	}

	tree, cleanActions, cleanInert, cleanRejected, err := sanitizeShadow(result.tree)
	if err != nil {
		return SanitizeReport{}, err
	}

	actions := make([]Action, 0, len(result.actions)+len(cleanActions))
	actions = append(actions, cloneActions(result.actions)...)
	actions = append(actions, cloneActions(cleanActions)...)
	if len(actions) == 0 {
		actions = nil
	}

	inert := make([]string, 0, len(result.inert)+len(cleanInert))
	inert = append(inert, result.inert...)
	inert = append(inert, cleanInert...)
	if len(inert) == 0 {
		inert = nil
	}

	rejected := result.rejected || cleanRejected
	disposition := DispositionSafe
	if rejected {
		disposition = DispositionRejected
	} else if len(actions) > 0 || len(inert) > 0 {
		disposition = DispositionCleaned
	}

	report := SanitizeReport{
		DocID:       docID,
		Disposition: disposition,
		Actions:     actions,
		MaxDepth:    result.maxDepth,
		Cycle:       cloneStrings(result.cycle),
		Truncated:   result.truncated,
		Nodes:       result.nodes,
		Inert:       inert,
	}

	doc.report = cloneReportPtr(report)
	doc.actions = cloneActions(actions)
	doc.sanitized = tree
	doc.ready = true

	s.stats.Sanitizes++
	switch disposition {
	case DispositionRejected:
		s.stats.Rejected++
	case DispositionCleaned:
		s.stats.Cleaned++
	default:
		s.stats.Safe++
	}
	for _, action := range actions {
		switch action.Kind {
		case "remove-element":
			s.stats.Removed++
		case "strip-attribute":
			s.stats.Stripped++
		}
	}
	s.stats.Stripped += len(inert)
	s.stats.Cycles += result.cycles
	if result.truncated {
		s.stats.Truncated++
	}

	return cloneReport(report), nil
}

// Actions 返回最近一次净化的节点动作。
func (s *ShadowSanitizer) Actions(docID string) []Action {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok || len(doc.actions) == 0 {
		return nil
	}
	return cloneActions(doc.actions)
}

// Disposition 返回最近一次净化的处置。
func (s *ShadowSanitizer) Disposition(docID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok {
		return "", ErrDocumentNotFound
	}
	if doc.report == nil {
		return "", ErrNoReport
	}
	return doc.report.Disposition, nil
}

// CyclePath 返回最近一次净化发现的第一条环路径。
func (s *ShadowSanitizer) CyclePath(docID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok || doc.report == nil {
		return nil
	}
	return cloneStrings(doc.report.Cycle)
}

// Depth 返回最近一次净化的最大展开层数。
func (s *ShadowSanitizer) Depth(docID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok || doc.report == nil {
		return 0
	}
	return doc.report.MaxDepth
}

// Sanitized 返回清理后的影子树。
func (s *ShadowSanitizer) Sanitized(docID string) (*Element, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrDocumentNotFound
	}
	if doc.report == nil {
		return nil, ErrNoReport
	}

	if !doc.ready {
		result, err := buildShadow(doc, s.cfg.MaxDepth)
		if err != nil {
			return nil, err
		}
		tree, _, _, _, err := sanitizeShadow(result.tree)
		if err != nil {
			return nil, err
		}
		doc.sanitized = tree
		doc.ready = true
	}
	return cloneElement(doc.sanitized), nil
}

// Snapshot 导出版本 1 的净化状态。
func (s *ShadowSanitizer) Snapshot() (SanitizerState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := SanitizerState{
		Version: 1,
		Stats:   s.stats,
	}
	if len(s.order) > 0 {
		state.Docs = make([]ShadowDocument, 0, len(s.order))
	}
	for _, docID := range s.order {
		doc := s.docs[docID]
		state.Docs = append(state.Docs, ShadowDocument{
			ID:   docID,
			Root: cloneElement(doc.root),
		})
		if doc.report != nil {
			state.Reports = append(state.Reports, cloneReport(*doc.report))
		}
	}
	return state, nil
}

// Restore 从快照恢复净化状态。
func (s *ShadowSanitizer) Restore(state SanitizerState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if state.Version != 1 {
		return ErrInvalidInput
	}

	docs := make(map[string]*documentRecord, len(state.Docs))
	order := make([]string, 0, len(state.Docs))
	for _, stored := range state.Docs {
		if stored.ID == "" || stored.Root == nil {
			return ErrInvalidInput
		}
		if _, ok := docs[stored.ID]; ok {
			return ErrInvalidInput
		}
		root := cloneElement(stored.Root)
		ids := make(map[string]*Element)
		indexIDs(root, ids)
		docs[stored.ID] = &documentRecord{root: root, ids: ids}
		order = append(order, stored.ID)
	}

	reports := make(map[string]*SanitizeReport, len(state.Reports))
	for _, stored := range state.Reports {
		if stored.DocID == "" {
			return ErrInvalidInput
		}
		if _, ok := docs[stored.DocID]; !ok {
			return ErrInvalidInput
		}
		if _, ok := reports[stored.DocID]; ok {
			return ErrInvalidInput
		}
		report := cloneReport(stored)
		reports[stored.DocID] = &report
	}
	for docID, doc := range docs {
		if report, ok := reports[docID]; ok {
			doc.report = report
			doc.actions = cloneActions(report.Actions)
		}
	}

	s.docs = docs
	s.order = order
	s.stats = state.Stats
	return nil
}

// Stats 返回净化计数。
func (s *ShadowSanitizer) Stats() SanitizerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

type pathPart struct {
	name  string
	index int
}

type nodePath []pathPart

func rootNodePath(name string) nodePath {
	return nodePath{{name: name}}
}

func (p nodePath) child(name string, index int) nodePath {
	out := make(nodePath, len(p), len(p)+1)
	copy(out, p)
	return append(out, pathPart{name: name, index: index})
}

func (p nodePath) renamed(name string) nodePath {
	if len(p) == 0 {
		return rootNodePath(name)
	}
	out := make(nodePath, len(p))
	copy(out, p)
	out[len(out)-1].name = name
	return out
}

func (p nodePath) String() string {
	if len(p) == 0 {
		return ""
	}
	var b strings.Builder
	for i, part := range p {
		b.WriteByte('/')
		b.WriteString(part.name)
		if i > 0 {
			fmt.Fprintf(&b, "[%d]", part.index)
		}
	}
	return b.String()
}

type shadowResult struct {
	tree      *Element
	actions   []Action
	inert     []string
	cycle     []string
	cycles    int
	maxDepth  int
	truncated bool
	rejected  bool
	nodes     int
}

type expander struct {
	ids      map[string]*Element
	maxDepth int
	result   *shadowResult
}

func buildShadow(doc *documentRecord, maxDepth int) (*shadowResult, error) {
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}
	result := &shadowResult{}
	exp := &expander{
		ids:      doc.ids,
		maxDepth: maxDepth,
		result:   result,
	}
	tree, err := exp.renderNode(doc.root, rootNodePath(doc.root.Name), 0, nil)
	if err != nil {
		return nil, err
	}
	result.tree = tree
	result.nodes = countNodes(tree)
	return result, nil
}

func (e *expander) renderNode(node *Element, path nodePath, depth int, stack []string) (*Element, error) {
	if node == nil {
		return nil, nil
	}
	if isDefinition(node.Name) || isRemovedSubtree(node.Name) {
		return cloneElement(node), nil
	}
	if isUse(node.Name) {
		return e.expandUse(node, path, depth, stack)
	}

	if err := e.validateFragmentRefs(node); err != nil {
		return nil, err
	}

	out := cloneElementShallow(node)
	for i, child := range node.Children {
		if child == nil {
			continue
		}
		expanded, err := e.renderNode(child, path.child(child.Name, i+1), depth, stack)
		if err != nil {
			return nil, err
		}
		if expanded != nil {
			out.Children = append(out.Children, expanded)
		}
	}
	return out, nil
}

func (e *expander) expandUse(use *Element, path nodePath, depth int, stack []string) (*Element, error) {
	attrs := cloneAttrs(use.Attrs)
	hrefKey, hrefValue, hasHref := findAttrFold(attrs, "href")
	xlinkKey, xlinkValue, hasXlink := findAttrFold(attrs, "xlink:href")

	if hasHref && hasXlink {
		e.result.inert = append(e.result.inert, "xlink:href")
		delete(attrs, xlinkKey)
	}

	activeKey := ""
	activeValue := ""
	hasActive := false
	switch {
	case hasHref:
		activeKey, activeValue, hasActive = hrefKey, hrefValue, true
	case hasXlink:
		activeKey, activeValue, hasActive = xlinkKey, xlinkValue, true
	}

	if hasActive {
		delete(attrs, activeKey)
		kind, reason := classifyReference(activeValue)
		gPath := path.renamed("g")
		switch kind {
		case referenceExecutable:
			e.result.actions = append(e.result.actions, Action{
				Node:   gPath.String(),
				Kind:   "strip-attribute",
				Target: canonicalAttrName(activeKey),
				Reason: reason,
			})
			e.result.rejected = true
			return elementWith("g", attrs, nil), nil
		case referenceExternal:
			e.result.actions = append(e.result.actions, Action{
				Node:   gPath.String(),
				Kind:   "strip-attribute",
				Target: canonicalAttrName(activeKey),
				Reason: "external-reference",
			})
			return elementWith("g", attrs, nil), nil
		case referenceNone:
			return elementWith("g", attrs, nil), nil
		case referenceFragment:
			targetID := strings.TrimPrefix(strings.TrimSpace(activeValue), "#")
			if targetID == "" {
				return nil, ErrMissingTarget
			}
			target, ok := e.ids[targetID]
			if !ok {
				return nil, ErrMissingTarget
			}

			if cycleStart := indexString(stack, targetID); cycleStart >= 0 {
				cycle := make([]string, 0, len(stack)-cycleStart+1)
				cycle = append(cycle, stack[cycleStart:]...)
				cycle = append(cycle, targetID)
				if len(e.result.cycle) == 0 {
					e.result.cycle = cloneStrings(cycle)
				}
				e.result.cycles++
				e.result.actions = append(e.result.actions, Action{
					Node:   path.String(),
					Kind:   "remove-element",
					Target: "use",
					Reason: "cycle",
				})
				return nil, nil
			}

			nextDepth := depth + 1
			if nextDepth > e.maxDepth {
				e.result.truncated = true
				// Leave the unresolved use in place so the truncation is
				// visible in the shadow tree.
				attrs = cloneAttrs(use.Attrs)
				if hasHref && hasXlink {
					delete(attrs, xlinkKey)
				}
				return elementWith(use.Name, attrs, cloneChildren(use.Children)), nil
			}
			if nextDepth > e.result.maxDepth {
				e.result.maxDepth = nextDepth
			}

			g := elementWith("g", attrs, nil)
			gPath := path.renamed("g")
			nextStack := append(append([]string(nil), stack...), targetID)

			if strings.EqualFold(target.Name, "symbol") {
				for i, child := range target.Children {
					if child == nil {
						continue
					}
					expanded, err := e.renderNode(child, gPath.child(child.Name, i+1), nextDepth, nextStack)
					if err != nil {
						return nil, err
					}
					if expanded != nil {
						g.Children = append(g.Children, expanded)
					}
				}
				return g, nil
			}

			expanded, err := e.renderNode(target, gPath.child(target.Name, 1), nextDepth, nextStack)
			if err != nil {
				return nil, err
			}
			if expanded != nil {
				g.Children = append(g.Children, expanded)
			}
			return g, nil
		}
	}

	return elementWith("g", attrs, nil), nil
}

func (e *expander) validateFragmentRefs(node *Element) error {
	_, hrefValue, hasHref := findAttrFold(node.Attrs, "href")
	_, xlinkValue, hasXlink := findAttrFold(node.Attrs, "xlink:href")

	activeValue := ""
	hasActive := false
	switch {
	case hasHref:
		activeValue, hasActive = hrefValue, true
	case hasXlink:
		activeValue, hasActive = xlinkValue, true
	}
	if !hasActive {
		return nil
	}
	kind, _ := classifyReference(activeValue)
	if kind != referenceFragment {
		return nil
	}
	targetID := strings.TrimPrefix(strings.TrimSpace(activeValue), "#")
	if targetID == "" {
		return ErrMissingTarget
	}
	if _, ok := e.ids[targetID]; !ok {
		return ErrMissingTarget
	}
	return nil
}

type sanitizerTraversal struct {
	actions  []Action
	inert    []string
	rejected bool
}

func sanitizeShadow(root *Element) (*Element, []Action, []string, bool, error) {
	if root == nil {
		return nil, nil, nil, false, nil
	}
	trav := &sanitizerTraversal{}
	tree, err := trav.sanitizeNode(root, rootNodePath(root.Name))
	if err != nil {
		return nil, nil, nil, false, err
	}
	return tree, trav.actions, trav.inert, trav.rejected, nil
}

func (t *sanitizerTraversal) sanitizeNode(node *Element, path nodePath) (*Element, error) {
	if node == nil {
		return nil, nil
	}
	if isDefinition(node.Name) {
		return node, nil
	}

	if strings.EqualFold(node.Name, "script") {
		t.remove(path, node.Name, "script-element")
		return nil, nil
	}
	if strings.EqualFold(node.Name, "foreignObject") {
		t.remove(path, node.Name, "foreign-object")
		return nil, nil
	}
	if isAnimation(node.Name) {
		if target, dangerous := dangerousAnimationTarget(node); dangerous {
			t.actions = append(t.actions, Action{
				Node:   path.String(),
				Kind:   "remove-element",
				Target: target,
				Reason: "animation-target:" + target,
			})
			t.rejected = true
			return nil, nil
		}
	}

	// Attribute order is irrelevant to the verdict, but it must be stable
	// across repeated sanitizations.
	for _, key := range sortedAttrKeys(node.Attrs) {
		if _, ok := node.Attrs[key]; !ok {
			continue
		}
		if strings.HasPrefix(strings.ToLower(key), "on") {
			delete(node.Attrs, key)
			t.actions = append(t.actions, Action{
				Node:   path.String(),
				Kind:   "strip-attribute",
				Target: key,
				Reason: "event-handler",
			})
		}
	}

	hrefKey, hrefValue, hasHref := findAttrFold(node.Attrs, "href")
	xlinkKey, xlinkValue, hasXlink := findAttrFold(node.Attrs, "xlink:href")
	if hasHref && hasXlink {
		t.inert = append(t.inert, "xlink:href")
		delete(node.Attrs, xlinkKey)
		hasXlink = false
		xlinkValue = ""
	}

	activeKey := ""
	activeValue := ""
	hasActive := false
	switch {
	case hasHref:
		activeKey, activeValue, hasActive = hrefKey, hrefValue, true
	case hasXlink:
		activeKey, activeValue, hasActive = xlinkKey, xlinkValue, true
	}
	if hasActive {
		kind, reason := classifyReference(activeValue)
		switch kind {
		case referenceFragment:
			targetID := strings.TrimPrefix(strings.TrimSpace(activeValue), "#")
			if targetID == "" {
				return nil, ErrMissingTarget
			}
		case referenceExecutable:
			delete(node.Attrs, activeKey)
			t.actions = append(t.actions, Action{
				Node:   path.String(),
				Kind:   "strip-attribute",
				Target: canonicalAttrName(activeKey),
				Reason: reason,
			})
			t.rejected = true
		case referenceExternal:
			delete(node.Attrs, activeKey)
			t.actions = append(t.actions, Action{
				Node:   path.String(),
				Kind:   "strip-attribute",
				Target: canonicalAttrName(activeKey),
				Reason: "external-reference",
			})
		}
	}

	outChildren := make([]*Element, 0, len(node.Children))
	for i, child := range node.Children {
		if child == nil {
			continue
		}
		cleaned, err := t.sanitizeNode(child, path.child(child.Name, i+1))
		if err != nil {
			return nil, err
		}
		if cleaned != nil {
			outChildren = append(outChildren, cleaned)
		}
	}
	node.Children = outChildren
	return node, nil
}

func (t *sanitizerTraversal) remove(path nodePath, target, reason string) {
	t.actions = append(t.actions, Action{
		Node:   path.String(),
		Kind:   "remove-element",
		Target: target,
		Reason: reason,
	})
}

type referenceKind int

const (
	referenceNone referenceKind = iota
	referenceFragment
	referenceExternal
	referenceExecutable
)

func classifyReference(raw string) (referenceKind, string) {
	value := strings.TrimSpace(html.UnescapeString(raw))
	if value == "" {
		return referenceNone, ""
	}
	if reason := executableScheme(value); reason != "" {
		return referenceExecutable, reason
	}
	if strings.HasPrefix(value, "#") {
		return referenceFragment, ""
	}
	return referenceExternal, ""
}

func executableScheme(raw string) string {
	value := strings.ToLower(html.UnescapeString(raw))
	value = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == 0xfeff ||
			r == 0x200b || r == 0x200c || r == 0x200d || r == 0x2060 {
			return -1
		}
		return r
	}, value)
	for strings.HasPrefix(value, "url(") {
		value = strings.TrimPrefix(value, "url(")
		value = strings.TrimSuffix(value, ")")
		value = strings.Trim(value, `"'`)
	}
	switch {
	case strings.HasPrefix(value, "javascript:"):
		return "javascript-url"
	case strings.HasPrefix(value, "data:"):
		return "data-url"
	}
	return ""
}

func dangerousAnimationTarget(node *Element) (string, bool) {
	_, value, ok := findAttrFold(node.Attrs, "attributeName")
	if !ok {
		return "", false
	}
	target := strings.ToLower(strings.TrimSpace(value))
	if target == "" {
		return "", false
	}
	if strings.HasPrefix(target, "on") {
		return target, true
	}
	if !isURLAttribute(target) {
		return target, false
	}
	for _, key := range []string{"to", "values"} {
		_, payload, present := findAttrFold(node.Attrs, key)
		if !present {
			continue
		}
		for _, item := range strings.Split(payload, ";") {
			if executableScheme(item) != "" {
				return target, true
			}
		}
	}
	return target, false
}

func isURLAttribute(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "href", "xlink:href", "src", "xlink:src", "data", "action",
		"formaction", "poster", "background", "cite", "longdesc", "usemap",
		"profile", "url":
		return true
	}
	return false
}

func isAnimation(name string) bool {
	return strings.EqualFold(name, "set") || strings.EqualFold(name, "animate")
}

func isUse(name string) bool {
	return strings.EqualFold(name, "use")
}

func isDefinition(name string) bool {
	return strings.EqualFold(name, "symbol") || strings.EqualFold(name, "defs")
}

func isRemovedSubtree(name string) bool {
	return strings.EqualFold(name, "script") || strings.EqualFold(name, "foreignObject")
}

func findAttrFold(attrs map[string]string, wanted string) (string, string, bool) {
	if attrs == nil {
		return "", "", false
	}
	if value, ok := attrs[wanted]; ok {
		return wanted, value, true
	}
	for _, key := range sortedAttrKeys(attrs) {
		if strings.EqualFold(key, wanted) {
			return key, attrs[key], true
		}
	}
	return "", "", false
}

func canonicalAttrName(key string) string {
	if strings.EqualFold(key, "xlink:href") {
		return "xlink:href"
	}
	if strings.EqualFold(key, "href") {
		return "href"
	}
	return key
}

func sortedAttrKeys(attrs map[string]string) []string {
	if len(attrs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(attrs))
	for key := range attrs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func indexString(values []string, wanted string) int {
	for i, value := range values {
		if value == wanted {
			return i
		}
	}
	return -1
}

func countNodes(node *Element) int {
	if node == nil {
		return 0
	}
	count := 1
	for _, child := range node.Children {
		count += countNodes(child)
	}
	return count
}

func indexIDs(node *Element, ids map[string]*Element) {
	if node == nil {
		return
	}
	if id, ok := node.Attrs["id"]; ok && id != "" {
		if _, exists := ids[id]; !exists {
			ids[id] = node
		}
	}
	for _, child := range node.Children {
		indexIDs(child, ids)
	}
}

func elementWith(name string, attrs map[string]string, children []*Element) *Element {
	if attrs == nil {
		attrs = map[string]string{}
	}
	return &Element{Name: name, Attrs: attrs, Children: children}
}

func cloneElement(node *Element) *Element {
	if node == nil {
		return nil
	}
	out := cloneElementShallow(node)
	if len(node.Children) > 0 {
		out.Children = make([]*Element, 0, len(node.Children))
		for _, child := range node.Children {
			out.Children = append(out.Children, cloneElement(child))
		}
	}
	return out
}

func cloneElementShallow(node *Element) *Element {
	if node == nil {
		return nil
	}
	return &Element{
		Name:  node.Name,
		Attrs: cloneAttrs(node.Attrs),
	}
}

func cloneAttrs(attrs map[string]string) map[string]string {
	out := make(map[string]string, len(attrs))
	for key, value := range attrs {
		out[key] = value
	}
	return out
}

func cloneChildren(children []*Element) []*Element {
	if len(children) == 0 {
		return nil
	}
	out := make([]*Element, 0, len(children))
	for _, child := range children {
		out = append(out, cloneElement(child))
	}
	return out
}

func cloneActions(actions []Action) []Action {
	if len(actions) == 0 {
		return nil
	}
	out := make([]Action, len(actions))
	copy(out, actions)
	return out
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func cloneReport(report SanitizeReport) SanitizeReport {
	report.Actions = cloneActions(report.Actions)
	report.Cycle = cloneStrings(report.Cycle)
	report.Inert = cloneStrings(report.Inert)
	return report
}

func cloneReportPtr(report SanitizeReport) *SanitizeReport {
	out := cloneReport(report)
	return &out
}
