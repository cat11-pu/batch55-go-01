package task

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-vuln-01"
)

const (
	extraAlgXPath   = "http://www.w3.org/TR/1999/REC-xpath-19991116"
	extraAlgBase64  = "http://www.w3.org/2000/09/xmldsig#base64"
	extraAlgXSLT    = "http://www.w3.org/TR/1999/REC-xslt-19991116"
	extraAlgUnknown = "urn:example:unknown-transform"
)

func xe(name string, attrs map[string]string, children ...*impl.Element) *impl.Element {
	if attrs == nil {
		attrs = map[string]string{}
	}
	return &impl.Element{Name: name, Attrs: attrs, Children: children}
}

func extraSignatureDoc() *impl.Element {
	signedRole := xe("Role", map[string]string{"role": "user"})
	signedStatement := xe("AttributeStatement", map[string]string{"ID": "attr-1"}, signedRole)
	signedAssertion := xe("Assertion", map[string]string{"ID": "a1"}, signedStatement)

	attackerRole := xe("Role", map[string]string{"role": "admin"})
	attackerStatement := xe("AttributeStatement", map[string]string{"ID": "attr-2"}, attackerRole)
	attackerAssertion := xe("Assertion", map[string]string{"xml:id": "a2"}, attackerStatement)

	signature := xe("Signature", nil, xe("SignedInfo", nil,
		xe("Reference", map[string]string{"URI": "#a1"},
			xe("Transforms", nil,
				xe("Transform", map[string]string{"Algorithm": algEnveloped}),
				xe("Transform", map[string]string{"Algorithm": algC14N}),
			),
		),
	))
	return xe("Response", nil, signedAssertion, attackerAssertion, signature)
}

func extraFinding(findings []impl.Finding, code string) (impl.Finding, bool) {
	for _, finding := range findings {
		if finding.Code == code {
			return finding, true
		}
	}
	return impl.Finding{}, false
}

func TestExtraLookupIDAcceptsThreeAttributesAndAmbiguity(t *testing.T) {
	root := xe("Root", nil,
		xe("Plain", map[string]string{"ID": "plain-id"}),
		xe("XMLID", map[string]string{"xml:id": "xml-id"}),
		xe("WSUID", map[string]string{"wsu:Id": "wsu-id"}),
		xe("DupOne", map[string]string{"ID": "dup-id"}),
		xe("DupTwo", map[string]string{"xml:id": "dup-id"}),
	)
	auditor := impl.NewSignatureScopeAudit()
	if err := auditor.Load("doc", root); err != nil {
		t.Fatalf("load: %v", err)
	}

	want := map[string]string{
		"plain-id": "Plain",
		"xml-id":   "XMLID",
		"wsu-id":   "WSUID",
	}
	for id, name := range want {
		element, err := auditor.LookupID("doc", id)
		if err != nil {
			t.Fatalf("LookupID(%q): %v", id, err)
		}
		if element.Name != name {
			t.Fatalf("LookupID(%q) = %s, want %s", id, element.Name, name)
		}
	}
	if _, err := auditor.LookupID("doc", "dup-id"); !errors.Is(err, impl.ErrAmbiguousID) {
		t.Fatalf("duplicate ID: want ErrAmbiguousID, got %v", err)
	}
	if _, err := auditor.LookupID("doc", "missing"); !errors.Is(err, impl.ErrIDNotFound) {
		t.Fatalf("missing ID: want ErrIDNotFound, got %v", err)
	}
	if _, err := auditor.LookupID("ghost", "plain-id"); !errors.Is(err, impl.ErrDocumentNotFound) {
		t.Fatalf("missing document: want ErrDocumentNotFound, got %v", err)
	}
}

func TestExtraResolveWholeFragmentAndExternal(t *testing.T) {
	root := xe("Response", nil, xe("Target", map[string]string{"ID": "target"}))
	auditor := impl.NewSignatureScopeAudit()
	if err := auditor.Load("doc", root); err != nil {
		t.Fatalf("load: %v", err)
	}

	whole, err := auditor.Resolve("doc", "")
	if err != nil || whole.Name != "Response" {
		t.Fatalf("Resolve empty = %+v, %v", whole, err)
	}
	fragment, err := auditor.Resolve("doc", "#target")
	if err != nil || fragment.Name != "Target" {
		t.Fatalf("Resolve fragment = %+v, %v", fragment, err)
	}
	for _, uri := range []string{
		"https://example.com/a.xml",
		"http://example.com/a.xml",
		"//cdn.example/a.xml",
		"payload/assertion.xml",
		"/srv/document.xml",
		"urn:example:external",
	} {
		if _, err := auditor.Resolve("doc", uri); !errors.Is(err, impl.ErrExternalReference) {
			t.Fatalf("Resolve(%q): want ErrExternalReference, got %v", uri, err)
		}
	}
	if _, err := auditor.Resolve("doc", "#missing"); !errors.Is(err, impl.ErrIDNotFound) {
		t.Fatalf("fragment missing: want ErrIDNotFound, got %v", err)
	}
}

func TestExtraTransformChainValidatedAsWhole(t *testing.T) {
	tests := []struct {
		name       string
		algorithms []string
		wantLabels []string
	}{
		{name: "allowed pair", algorithms: []string{algEnveloped, algC14N}, wantLabels: []string{"enveloped-signature", "c14n"}},
		{name: "xpath poisons chain", algorithms: []string{algEnveloped, extraAlgXPath, algC14N}, wantLabels: []string{"enveloped-signature", "xpath", "c14n"}},
		{name: "base64", algorithms: []string{extraAlgBase64}, wantLabels: []string{"base64"}},
		{name: "xslt", algorithms: []string{extraAlgXSLT}, wantLabels: []string{"xslt"}},
		{name: "unknown", algorithms: []string{extraAlgUnknown}, wantLabels: []string{extraAlgUnknown}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			transforms := make([]*impl.Element, 0, len(test.algorithms))
			for _, algorithm := range test.algorithms {
				transforms = append(transforms, xe("Transform", map[string]string{"Algorithm": algorithm}))
			}
			root := xe("Response", nil,
				xe("Target", map[string]string{"ID": "target"}),
				xe("Signature", nil, xe("SignedInfo", nil,
					xe("Reference", map[string]string{"URI": "#target"}, xe("Transforms", nil, transforms...)),
				)),
			)
			auditor := impl.NewSignatureScopeAudit()
			if err := auditor.Load("doc", root); err != nil {
				t.Fatalf("load: %v", err)
			}
			refs, err := auditor.References("doc")
			if err != nil {
				t.Fatalf("references: %v", err)
			}
			if len(refs) != 1 {
				t.Fatalf("refs = %d", len(refs))
			}
			if !reflect.DeepEqual(refs[0].Transforms, test.wantLabels) {
				t.Fatalf("transforms = %v, want %v", refs[0].Transforms, test.wantLabels)
			}
			wantValid := test.name == "allowed pair"
			if refs[0].Valid != wantValid {
				t.Fatalf("Valid = %t, want %t; reason=%q", refs[0].Valid, wantValid, refs[0].Reason)
			}
			if !wantValid && refs[0].Reason != "unsupported-transform" {
				t.Fatalf("Reason = %q, want unsupported-transform", refs[0].Reason)
			}

			report, err := auditor.Audit("doc", nil)
			if err != nil {
				t.Fatalf("audit: %v", err)
			}
			finding, ok := extraFinding(report.Findings, "UnsupportedTransform")
			if wantValid {
				if ok {
					t.Fatalf("unexpected finding: %+v", finding)
				}
				return
			}
			if !ok || finding.Severity != "high" || finding.Covered {
				t.Fatalf("UnsupportedTransform finding = %+v, ok=%v", finding, ok)
			}
		})
	}
}

func TestExtraPathOrdinalTraceAndErrors(t *testing.T) {
	auditor := impl.NewSignatureScopeAudit()
	if err := auditor.Load("doc", extraSignatureDoc()); err != nil {
		t.Fatalf("load: %v", err)
	}

	covered, err := auditor.Coverage("doc", "/Response/Assertion[1]/AttributeStatement[1]/Role[1]")
	if err != nil {
		t.Fatalf("covered coverage: %v", err)
	}
	if !covered.Covered || covered.SignedAncestor != "/Response/Assertion[1]" {
		t.Fatalf("covered = %+v", covered)
	}
	if covered.Node != "/Response/Assertion[1]/AttributeStatement[1]/Role[1]" {
		t.Fatalf("Node = %q", covered.Node)
	}

	outside, err := auditor.Coverage("doc", "/Response/Assertion[2]/AttributeStatement[1]/Role[1]")
	if err != nil {
		t.Fatalf("outside coverage: %v", err)
	}
	if outside.Covered || outside.SignedAncestor != "" {
		t.Fatalf("outside = %+v", outside)
	}

	if _, err := auditor.Coverage("doc", "/Response/Assertion"); !errors.Is(err, impl.ErrAmbiguousPath) {
		t.Fatalf("missing ordinal: want ErrAmbiguousPath, got %v", err)
	}
	for _, path := range []string{
		"/Response/Assertion[0]",
		"/Response/Assertion[3]",
		"/Response/Missing[1]",
		"/Response/Assertion[2]/AttributeStatement[1]/Role[2]",
	} {
		if _, err := auditor.Coverage("doc", path); !errors.Is(err, impl.ErrPathNotFound) {
			t.Fatalf("path %q: want ErrPathNotFound, got %v", path, err)
		}
	}
	for _, path := range []string{
		"",
		"Response/Assertion[1]",
		"/Response//Assertion[1]",
		"/Response/Assertion[1]/",
		"/Response/Assertion[bad]",
	} {
		if _, err := auditor.Coverage("doc", path); !errors.Is(err, impl.ErrInvalidPath) {
			t.Fatalf("path %q: want ErrInvalidPath, got %v", path, err)
		}
	}
}

func TestExtraAuditPathFailuresDedupeRepeatAndCacheReset(t *testing.T) {
	auditor := impl.NewSignatureScopeAudit()
	if err := auditor.Load("doc", extraSignatureDoc()); err != nil {
		t.Fatalf("load: %v", err)
	}
	reads := []string{
		"/Response/Assertion[2]/AttributeStatement[1]/Role[1]",
		"/Response/Assertion",
		"/Response/Assertion[9]/AttributeStatement[1]/Role[1]",
		"/Response/Assertion",
		"/Response/Assertion[2]/AttributeStatement[1]/Role[1]",
	}

	first, err := auditor.Audit("doc", reads)
	if err != nil {
		t.Fatalf("audit with path failures: %v", err)
	}
	if first.Uncovered != 5 || len(first.Coverage) != len(reads) {
		t.Fatalf("report uncovered=%d coverage=%d, want 5 and 5", first.Uncovered, len(first.Coverage))
	}
	wantCodes := map[string]string{
		"AmbiguousPath":      "high",
		"PathNotFound":       "high",
		"OutsideSignedScope": "critical",
	}
	if len(first.Findings) != 3 {
		t.Fatalf("findings = %+v, want 3 deduped", first.Findings)
	}
	for code, severity := range wantCodes {
		finding, ok := extraFinding(first.Findings, code)
		if !ok {
			t.Fatalf("missing %s in %+v", code, first.Findings)
		}
		if finding.Severity != severity || finding.Covered {
			t.Fatalf("%s = %+v", code, finding)
		}
	}
	if !reflect.DeepEqual(first.Findings, auditor.Findings("doc")) {
		t.Fatal("cached findings differ from report")
	}

	second, err := auditor.Audit("doc", reads)
	if err != nil {
		t.Fatalf("repeat audit: %v", err)
	}
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(first.Findings, auditor.Findings("doc")) {
		t.Fatal("repeated audit is not deterministic")
	}
	stats := auditor.Stats()
	if stats.Audits != 2 || stats.Reads != 10 || stats.Findings != 6 {
		t.Fatalf("stats = %+v", stats)
	}

	if _, err := auditor.Audit("doc", nil); err != nil {
		t.Fatalf("reset audit: %v", err)
	}
	if got := auditor.Findings("doc"); len(got) != 0 {
		t.Fatalf("findings after empty audit = %+v, want empty", got)
	}

	other := xe("Response", nil, xe("Signature", nil, xe("SignedInfo", nil,
		xe("Reference", map[string]string{"URI": "#ghost"}),
	)))
	if err := auditor.Load("other", other); err != nil {
		t.Fatalf("load other: %v", err)
	}
	if _, err := auditor.Audit("other", nil); err != nil {
		t.Fatalf("audit other: %v", err)
	}
	if got := auditor.Findings("doc"); len(got) != 0 {
		t.Fatalf("findings leaked across docs: %+v", got)
	}
	if findings := auditor.Findings("other"); len(findings) != 1 || findings[0].Code != "MissingReference" {
		t.Fatalf("other findings = %+v", findings)
	}
	if findings := auditor.Findings("missing-doc"); len(findings) != 0 {
		t.Fatalf("missing doc findings = %+v", findings)
	}
}

func TestExtraSnapshotJSONRoundTripAndRestoreAtomic(t *testing.T) {
	auditor := impl.NewSignatureScopeAudit()
	if err := auditor.Load("doc", extraSignatureDoc()); err != nil {
		t.Fatalf("load: %v", err)
	}
	reads := []string{"/Response/Assertion[1]/AttributeStatement[1]/Role[1]", "/Response/Assertion[2]/AttributeStatement[1]/Role[1]"}
	report, err := auditor.Audit("doc", reads)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	snapshot, err := auditor.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	var restoredState impl.AuditState
	if err := json.Unmarshal(data, &restoredState); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	restored := impl.NewSignatureScopeAudit()
	if err := restored.Restore(restoredState); err != nil {
		t.Fatalf("restore JSON snapshot: %v", err)
	}
	digest, err := restored.Digest("doc")
	if err != nil {
		t.Fatalf("restored digest: %v", err)
	}
	if digest != report.Digest || !reflect.DeepEqual(restored.Findings("doc"), report.Findings) {
		t.Fatalf("restored state mismatch: digest=%s findings=%+v", digest, restored.Findings("doc"))
	}

	beforeDocs := restored.Documents()
	beforeFindings := restored.Findings("doc")
	invalid := []impl.AuditState{
		{Version: 2},
		{Version: 1, Docs: []impl.Document{{ID: "x", Root: xe("A", nil)}, {ID: "x", Root: xe("B", nil)}}},
		{Version: 1, Docs: []impl.Document{{ID: "x", Root: xe("A", nil)}}, Audits: []impl.AuditRecord{{DocID: "ghost"}}},
		{Version: 1, Docs: []impl.Document{{ID: "x", Root: nil}}},
		{Version: 1, Docs: []impl.Document{{ID: "", Root: xe("A", nil)}}},
	}
	for i, state := range invalid {
		if err := restored.Restore(state); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("invalid restore %d: %v", i, err)
		}
	}
	if !reflect.DeepEqual(restored.Documents(), beforeDocs) || !reflect.DeepEqual(restored.Findings("doc"), beforeFindings) {
		t.Fatal("failed restore changed current state")
	}
}

func TestExtraConcurrentAccess(t *testing.T) {
	auditor := impl.NewSignatureScopeAudit()
	if err := auditor.Load("doc", extraSignatureDoc()); err != nil {
		t.Fatalf("load: %v", err)
	}
	reads := []string{
		"/Response/Assertion[1]/AttributeStatement[1]/Role[1]",
		"/Response/Assertion[2]/AttributeStatement[1]/Role[1]",
		"/Response/Assertion",
	}
	var wg sync.WaitGroup
	for goroutine := 0; goroutine < 16; goroutine++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iteration := 0; iteration < 25; iteration++ {
				if _, err := auditor.Audit("doc", reads); err != nil {
					t.Errorf("audit: %v", err)
					return
				}
				if _, err := auditor.Coverage("doc", reads[0]); err != nil {
					t.Errorf("coverage: %v", err)
					return
				}
				_ = auditor.Findings("doc")
				_ = auditor.Stats()
				_ = auditor.Documents()
			}
		}()
	}
	wg.Wait()
}
