package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-03"
)

func svgEl(name string, attrs map[string]string, kids ...*impl.Element) *impl.Element {
	if attrs == nil {
		attrs = map[string]string{}
	}
	return &impl.Element{Name: name, Attrs: attrs, Children: kids}
}

func firstChild(n *impl.Element, name string) *impl.Element {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func countNamed(n *impl.Element, name string) int {
	if n == nil {
		return 0
	}
	total := 0
	if n.Name == name {
		total++
	}
	for _, c := range n.Children {
		total += countNamed(c, name)
	}
	return total
}

func hasAction(report impl.SanitizeReport, kind, target, reason string) bool {
	for _, a := range report.Actions {
		if a.Kind == kind && a.Target == target && a.Reason == reason {
			return true
		}
	}
	return false
}

func iconDocWith(kids ...*impl.Element) *impl.Element {
	return svgEl("svg", nil, kids...)
}

func TestLoadRejectsInvalidDocument(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	if err := s.Load("d1", nil); !errors.Is(err, impl.ErrInvalidDocument) {
		t.Fatalf("nil root: want ErrInvalidDocument, got %v", err)
	}
	if err := s.Load("", iconDocWith()); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
}

func TestLoadRejectsDuplicateDocument(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(svgEl("rect", map[string]string{"id": "r1"}))
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := s.Load("d1", doc); !errors.Is(err, impl.ErrDuplicateDocument) {
		t.Fatalf("duplicate: want ErrDuplicateDocument, got %v", err)
	}
	docs := s.Documents()
	if len(docs) != 1 || docs[0] != "d1" {
		t.Fatalf("documents = %v, want [d1]", docs)
	}
}

func TestLookupResolvesIndexedID(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("symbol", map[string]string{"id": "sym1"}, svgEl("rect", map[string]string{"id": "r1"})),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	el, err := s.Lookup("d1", "sym1")
	if err != nil {
		t.Fatalf("lookup sym1: %v", err)
	}
	if el == nil || el.Name != "symbol" {
		t.Fatalf("element = %+v, want symbol", el)
	}
	if _, err := s.Lookup("d1", "ghost"); !errors.Is(err, impl.ErrIDNotFound) {
		t.Fatalf("missing id: want ErrIDNotFound, got %v", err)
	}
	if _, err := s.Lookup("nope", "sym1"); !errors.Is(err, impl.ErrDocumentNotFound) {
		t.Fatalf("missing doc: want ErrDocumentNotFound, got %v", err)
	}
}

func TestExpandReplacesUseWithClonedGroup(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"id": "u1", "href": "#sym1", "x": "4"}),
		svgEl("symbol", map[string]string{"id": "sym1"}, svgEl("rect", map[string]string{"width": "10"})),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	tree, err := s.Expand("d1")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if tree == nil || len(tree.Children) != 2 {
		t.Fatalf("expanded children = %+v", tree)
	}
	g := tree.Children[0]
	if g.Name != "g" {
		t.Fatalf("first child = %q, want g", g.Name)
	}
	if g.Attrs["id"] != "u1" || g.Attrs["x"] != "4" {
		t.Fatalf("group attrs = %v", g.Attrs)
	}
	if _, ok := g.Attrs["href"]; ok {
		t.Fatalf("group still carries href: %v", g.Attrs)
	}
	if len(g.Children) != 1 || g.Children[0].Name != "rect" {
		t.Fatalf("group children = %+v", g.Children)
	}
}

func TestExpandRejectsMissingTarget(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(svgEl("use", map[string]string{"href": "#ghost"}))
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := s.Expand("d1"); !errors.Is(err, impl.ErrMissingTarget) {
		t.Fatalf("missing target: want ErrMissingTarget, got %v", err)
	}
}

func TestSanitizeRemovesScriptElement(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"},
			svgEl("rect", map[string]string{"id": "r1"}, svgEl("script", nil)),
		),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionCleaned {
		t.Fatalf("disposition = %q, want Cleaned", report.Disposition)
	}
	if !hasAction(report, "remove-element", "script", "script-element") {
		t.Fatalf("actions = %+v, want script-element", report.Actions)
	}
	tree, err := s.Sanitized("d1")
	if err != nil {
		t.Fatalf("sanitized: %v", err)
	}
	g := firstChild(tree, "g")
	if g == nil || countNamed(g, "script") != 0 {
		t.Fatalf("expanded group still has script: %+v", g)
	}
}

func TestSanitizeStripsEventHandlerAttribute(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"},
			svgEl("rect", map[string]string{"id": "r1", "onload": "alert(1)"}),
		),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionCleaned {
		t.Fatalf("disposition = %q, want Cleaned", report.Disposition)
	}
	if !hasAction(report, "strip-attribute", "onload", "event-handler") {
		t.Fatalf("actions = %+v, want event-handler", report.Actions)
	}
	tree, err := s.Sanitized("d1")
	if err != nil {
		t.Fatalf("sanitized: %v", err)
	}
	g := firstChild(tree, "g")
	rect := firstChild(g, "rect")
	if rect == nil {
		t.Fatalf("group has no rect: %+v", g)
	}
	if _, ok := rect.Attrs["onload"]; ok {
		t.Fatalf("rect still carries onload: %v", rect.Attrs)
	}
}

func TestSanitizeRemovesForeignObject(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"},
			svgEl("foreignObject", nil, svgEl("div", nil)),
		),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionCleaned {
		t.Fatalf("disposition = %q, want Cleaned", report.Disposition)
	}
	if !hasAction(report, "remove-element", "foreignObject", "foreign-object") {
		t.Fatalf("actions = %+v, want foreign-object", report.Actions)
	}
}

func TestSanitizeStripsExternalReference(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(svgEl("use", map[string]string{"href": "https://evil.example/x.svg"}))
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionCleaned {
		t.Fatalf("disposition = %q, want Cleaned", report.Disposition)
	}
	if !hasAction(report, "strip-attribute", "href", "external-reference") {
		t.Fatalf("actions = %+v, want external-reference", report.Actions)
	}
	tree, err := s.Sanitized("d1")
	if err != nil {
		t.Fatalf("sanitized: %v", err)
	}
	g := firstChild(tree, "g")
	if g == nil || len(g.Attrs) != 0 {
		t.Fatalf("group attrs = %+v, want empty", g)
	}
}

func TestSanitizeRejectsJavascriptURL(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(svgEl("image", map[string]string{"href": "javascript:alert(1)"}))
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionRejected {
		t.Fatalf("disposition = %q, want Rejected", report.Disposition)
	}
	if !hasAction(report, "strip-attribute", "href", "javascript-url") {
		t.Fatalf("actions = %+v, want javascript-url", report.Actions)
	}
}

func TestSanitizeRejectsDataURL(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(svgEl("image", map[string]string{"href": "data:text/html;base64,PHNjcmlwdD4="}))
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionRejected {
		t.Fatalf("disposition = %q, want Rejected", report.Disposition)
	}
	if !hasAction(report, "strip-attribute", "href", "data-url") {
		t.Fatalf("actions = %+v, want data-url", report.Actions)
	}
}

func TestSanitizeSafeDocument(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"}, svgEl("rect", map[string]string{"fill": "red"})),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if report.Disposition != impl.DispositionSafe {
		t.Fatalf("disposition = %q, want Safe", report.Disposition)
	}
	if len(report.Actions) != 0 {
		t.Fatalf("actions = %+v, want none", report.Actions)
	}
}

func TestSanitizeIsIdempotent(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"}, svgEl("script", nil)),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	first, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("first sanitize: %v", err)
	}
	second, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("second sanitize: %v", err)
	}
	if first.Disposition != second.Disposition || len(first.Actions) != len(second.Actions) {
		t.Fatalf("first = %+v, second = %+v", first, second)
	}
	if stats := s.Stats(); stats.Sanitizes != 2 || stats.Cleaned != 2 {
		t.Fatalf("stats = %+v, want two cleaned sanitizes", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"}, svgEl("script", nil)),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := s.Sanitize("d1")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	docs := restored.Documents()
	if len(docs) != 1 || docs[0] != "d1" {
		t.Fatalf("documents = %v", docs)
	}
	got, err := restored.Disposition("d1")
	if err != nil || got != report.Disposition {
		t.Fatalf("restored disposition = %q err=%v, want %q", got, err, report.Disposition)
	}
	if len(restored.Actions("d1")) != len(report.Actions) {
		t.Fatalf("restored actions = %+v", restored.Actions("d1"))
	}
	if err := restored.Restore(impl.SanitizerState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.SanitizerState{
		Version: 1,
		Docs: []impl.ShadowDocument{
			{ID: "x", Root: svgEl("svg", nil)},
			{ID: "x", Root: svgEl("svg", nil)},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate docs: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	s := impl.NewShadowSanitizer(impl.SanitizerConfig{})
	doc := iconDocWith(
		svgEl("use", map[string]string{"href": "#sym1"}),
		svgEl("symbol", map[string]string{"id": "sym1"}, svgEl("script", nil)),
	)
	if err := s.Load("d1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := s.Sanitize("d1"); err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	stats := s.Stats()
	if stats.Documents != 1 || stats.Sanitizes != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Cleaned != 1 || stats.Rejected != 0 || stats.Safe != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Removed < 1 || stats.Stripped != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}
