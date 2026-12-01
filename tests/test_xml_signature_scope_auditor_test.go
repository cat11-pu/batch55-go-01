package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-01"
)

const (
	algEnveloped = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algC14N      = "http://www.w3.org/2001/10/xml-exc-c14n#"
)

func e(name string, attrs map[string]string, kids ...*impl.Element) *impl.Element {
	if attrs == nil {
		attrs = map[string]string{}
	}
	return &impl.Element{Name: name, Attrs: attrs, Children: kids}
}

func signedDoc(targetID string, extra ...*impl.Element) *impl.Element {
	assertion := e("Assertion", map[string]string{"ID": targetID},
		e("AttributeStatement", map[string]string{"ID": "st1"},
			e("Role", nil),
		),
	)
	sig := e("Signature", nil,
		e("SignedInfo", nil,
			e("Reference", map[string]string{"URI": "#" + targetID},
				e("Transforms", nil,
					e("Transform", map[string]string{"Algorithm": algEnveloped}),
				),
			),
		),
	)
	kids := []*impl.Element{assertion, sig}
	kids = append(kids, extra...)
	return e("Response", nil, kids...)
}

func TestLoadRejectsNilRoot(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", nil); !errors.Is(err, impl.ErrInvalidDocument) {
		t.Fatalf("nil root: want ErrInvalidDocument, got %v", err)
	}
	if err := a.Load("", e("Response", nil)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty id: want ErrInvalidInput, got %v", err)
	}
}

func TestLoadRejectsDuplicateDocument(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := a.Load("doc1", signedDoc("a2")); !errors.Is(err, impl.ErrDuplicateDocument) {
		t.Fatalf("duplicate: want ErrDuplicateDocument, got %v", err)
	}
	if got := a.Documents(); len(got) != 1 || got[0] != "doc1" {
		t.Fatalf("documents = %v", got)
	}
}

func TestDigestStableAcrossReload(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	b := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load a: %v", err)
	}
	if err := b.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load b: %v", err)
	}
	first, err := a.Digest("doc1")
	if err != nil {
		t.Fatalf("digest a: %v", err)
	}
	second, err := b.Digest("doc1")
	if err != nil {
		t.Fatalf("digest b: %v", err)
	}
	if first == "" || first != second {
		t.Fatalf("digests = %q, %q", first, second)
	}
	if _, err := a.Digest("ghost"); !errors.Is(err, impl.ErrDocumentNotFound) {
		t.Fatalf("missing doc: want ErrDocumentNotFound, got %v", err)
	}
}

func TestLookupIDPlainAttribute(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load: %v", err)
	}
	el, err := a.LookupID("doc1", "a1")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if el == nil || el.Name != "Assertion" {
		t.Fatalf("element = %+v, want Assertion", el)
	}
}

func TestLookupIDMissing(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := a.LookupID("doc1", "nope"); !errors.Is(err, impl.ErrIDNotFound) {
		t.Fatalf("missing id: want ErrIDNotFound, got %v", err)
	}
}

func TestReferencesFragmentValid(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load: %v", err)
	}
	refs, err := a.References("doc1")
	if err != nil {
		t.Fatalf("references: %v", err)
	}
	if len(refs) != 1 {
		t.Fatalf("refs = %d, want 1", len(refs))
	}
	if refs[0].URI != "#a1" || !refs[0].Valid {
		t.Fatalf("ref = %+v", refs[0])
	}
	if len(refs[0].Transforms) != 1 || refs[0].Transforms[0] != "enveloped-signature" {
		t.Fatalf("transforms = %v", refs[0].Transforms)
	}
}

func TestReferencesWholeDocument(t *testing.T) {
	root := e("Response", nil,
		e("Signature", nil,
			e("SignedInfo", nil,
				e("Reference", map[string]string{"URI": ""}),
			),
		),
	)
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", root); err != nil {
		t.Fatalf("load: %v", err)
	}
	refs, err := a.References("doc1")
	if err != nil {
		t.Fatalf("references: %v", err)
	}
	if len(refs) != 1 || !refs[0].Valid || refs[0].URI != "" {
		t.Fatalf("refs = %+v", refs)
	}
}

func TestReferencesExternalInvalid(t *testing.T) {
	root := e("Response", nil,
		e("Signature", nil,
			e("SignedInfo", nil,
				e("Reference", map[string]string{"URI": "https://evil.example/x.xml"}),
			),
		),
	)
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", root); err != nil {
		t.Fatalf("load: %v", err)
	}
	refs, err := a.References("doc1")
	if err != nil {
		t.Fatalf("references: %v", err)
	}
	if len(refs) != 1 || refs[0].Valid || refs[0].Reason != "external" {
		t.Fatalf("refs = %+v", refs)
	}
}

func TestReferencesEnvelopedC14NValid(t *testing.T) {
	root := e("Response", nil,
		e("Assertion", map[string]string{"ID": "a1"}),
		e("Signature", nil,
			e("SignedInfo", nil,
				e("Reference", map[string]string{"URI": "#a1"},
					e("Transforms", nil,
						e("Transform", map[string]string{"Algorithm": algEnveloped}),
						e("Transform", map[string]string{"Algorithm": algC14N}),
					),
				),
			),
		),
	)
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", root); err != nil {
		t.Fatalf("load: %v", err)
	}
	refs, err := a.References("doc1")
	if err != nil {
		t.Fatalf("references: %v", err)
	}
	if len(refs) != 1 || !refs[0].Valid {
		t.Fatalf("refs = %+v", refs)
	}
	want := []string{"enveloped-signature", "c14n"}
	if !reflect.DeepEqual(refs[0].Transforms, want) {
		t.Fatalf("transforms = %v, want %v", refs[0].Transforms, want)
	}
}

func TestCoverageInsideSignedSubtree(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load: %v", err)
	}
	cov, err := a.Coverage("doc1", "/Response/Assertion[1]")
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if !cov.Covered {
		t.Fatalf("coverage = %+v, want covered", cov)
	}
	if cov.Node != "/Response/Assertion[1]" || cov.SignedAncestor != "/Response/Assertion[1]" {
		t.Fatalf("coverage = %+v", cov)
	}
}

func TestCoverageOutsideSignedSubtree(t *testing.T) {
	doc := signedDoc("a1", e("Metadata", map[string]string{"ID": "m1"}, e("Secret", map[string]string{"ID": "s1"})))
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	cov, err := a.Coverage("doc1", "/Response/Metadata[1]/Secret[1]")
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if cov.Covered || cov.SignedAncestor != "" {
		t.Fatalf("coverage = %+v, want uncovered", cov)
	}
	if _, err := a.Coverage("doc1", "Response/Metadata"); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("relative path: want ErrInvalidPath, got %v", err)
	}
}

func TestAuditReportsOutsideScope(t *testing.T) {
	doc := signedDoc("a1", e("Metadata", map[string]string{"ID": "m1"}, e("Secret", map[string]string{"ID": "s1"})))
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := a.Audit("doc1", []string{"/Response/Metadata[1]/Secret[1]"})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if report.Uncovered != 1 {
		t.Fatalf("uncovered = %d, want 1", report.Uncovered)
	}
	found := false
	for _, f := range report.Findings {
		if f.Code == "OutsideSignedScope" && f.Severity == "critical" && !f.Covered {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings = %+v, want OutsideSignedScope critical", report.Findings)
	}
	if len(report.Coverage) != 1 || report.Coverage[0].Covered {
		t.Fatalf("coverage = %+v", report.Coverage)
	}
}

func TestAuditMissingReference(t *testing.T) {
	root := e("Response", nil,
		e("Signature", nil,
			e("SignedInfo", nil,
				e("Reference", map[string]string{"URI": "#ghost"}),
			),
		),
	)
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", root); err != nil {
		t.Fatalf("load: %v", err)
	}
	report, err := a.Audit("doc1", nil)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if len(report.References) != 1 || report.References[0].Valid {
		t.Fatalf("references = %+v", report.References)
	}
	found := false
	for _, f := range report.Findings {
		if f.Code == "MissingReference" && f.Severity == "high" {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings = %+v, want MissingReference", report.Findings)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", signedDoc("a1")); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := a.Audit("doc1", []string{"/Response/Assertion[1]"}); err != nil {
		t.Fatalf("audit: %v", err)
	}
	snap, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := impl.NewSignatureScopeAudit()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Documents(); len(got) != 1 || got[0] != "doc1" {
		t.Fatalf("documents = %v", got)
	}
	digestA, _ := a.Digest("doc1")
	digestB, _ := restored.Digest("doc1")
	if digestA != digestB {
		t.Fatalf("digests = %q, %q", digestA, digestB)
	}
	if got := restored.Findings("doc1"); len(got) != len(a.Findings("doc1")) {
		t.Fatalf("findings = %+v", got)
	}
	if err := restored.Restore(impl.AuditState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.AuditState{
		Version: 1,
		Docs: []impl.Document{
			{ID: "x", Root: e("A", nil)},
			{ID: "x", Root: e("B", nil)},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate docs: want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	doc := signedDoc("a1", e("Metadata", map[string]string{"ID": "m1"}, e("Secret", map[string]string{"ID": "s1"})))
	a := impl.NewSignatureScopeAudit()
	if err := a.Load("doc1", doc); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := a.References("doc1"); err != nil {
		t.Fatalf("references: %v", err)
	}
	if _, err := a.Audit("doc1", []string{"/Response/Assertion[1]", "/Response/Metadata[1]/Secret[1]"}); err != nil {
		t.Fatalf("audit: %v", err)
	}
	stats := a.Stats()
	if stats.Documents != 1 || stats.References < 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Audits != 1 || stats.Reads != 2 || stats.Findings < 1 {
		t.Fatalf("stats = %+v", stats)
	}
}
