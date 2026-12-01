package task

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch55-go-vuln-20"
)

const (
	digestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	digestC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

func seeded(t *testing.T) *impl.SbomCoverage {
	t.Helper()
	s := impl.NewSbomCoverage(impl.CoverageConfig{MaxAttestations: 64})
	if err := s.AddRoot(impl.TrustRoot{Issuer: "build", Predicates: []string{"slsa"}}); err != nil {
		t.Fatalf("add root: %v", err)
	}
	return s
}

func TestAddRootValidates(t *testing.T) {
	s := impl.NewSbomCoverage(impl.CoverageConfig{})
	if err := s.AddRoot(impl.TrustRoot{Issuer: "  ", Predicates: []string{"slsa"}}); !errors.Is(err, impl.ErrInvalidRoot) {
		t.Fatalf("empty issuer: want ErrInvalidRoot, got %v", err)
	}
	if err := s.AddRoot(impl.TrustRoot{Issuer: "build"}); !errors.Is(err, impl.ErrInvalidRoot) {
		t.Fatalf("no predicates: want ErrInvalidRoot, got %v", err)
	}
}

func TestAddRootRejectsDuplicate(t *testing.T) {
	s := impl.NewSbomCoverage(impl.CoverageConfig{})
	if err := s.AddRoot(impl.TrustRoot{Issuer: "build", Predicates: []string{"slsa"}}); err != nil {
		t.Fatalf("first root: %v", err)
	}
	if err := s.AddRoot(impl.TrustRoot{Issuer: "build", Predicates: []string{"custom"}}); !errors.Is(err, impl.ErrRootExists) {
		t.Fatalf("duplicate root: want ErrRootExists, got %v", err)
	}
}

func TestAddRootNormalizesPredicates(t *testing.T) {
	s := impl.NewSbomCoverage(impl.CoverageConfig{})
	if err := s.AddRoot(impl.TrustRoot{Issuer: " build ", Predicates: []string{"SLSA", "slsa", " Custom "}}); err != nil {
		t.Fatalf("add root: %v", err)
	}
	st, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(st.Roots) != 1 {
		t.Fatalf("want one root, got %d", len(st.Roots))
	}
	if st.Roots[0].Issuer != "build" {
		t.Fatalf("issuer not trimmed: %q", st.Roots[0].Issuer)
	}
	want := []string{"custom", "slsa"}
	if !reflect.DeepEqual(st.Roots[0].Predicates, want) {
		t.Fatalf("want predicates %v, got %v", want, st.Roots[0].Predicates)
	}
}

func TestSetSbomRejectsBadDigest(t *testing.T) {
	s := impl.NewSbomCoverage(impl.CoverageConfig{})
	bad := []impl.Component{
		{Name: "", Version: "1.0.0", Digest: digestA},
		{Name: "lib-a", Version: "", Digest: digestA},
		{Name: "lib-a", Version: "1.0.0", Digest: "AAA"},
		{Name: "lib-a", Version: "1.0.0", Digest: strings.ToUpper(digestA)},
	}
	for i, c := range bad {
		if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{c}}); !errors.Is(err, impl.ErrInvalidComponent) {
			t.Fatalf("case %d: want ErrInvalidComponent, got %v", i, err)
		}
	}
}

func TestSetSbomRejectsDuplicateConflict(t *testing.T) {
	s := impl.NewSbomCoverage(impl.CoverageConfig{})
	good := impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}
	if err := s.SetSBOM(good); err != nil {
		t.Fatalf("good doc: %v", err)
	}
	dup := impl.SbomDocument{Components: []impl.Component{
		{Name: "lib-a", Version: "1.0.0", Digest: digestA},
		{Name: "lib-a", Version: "1.0.0", Digest: digestB},
	}}
	if err := s.SetSBOM(dup); !errors.Is(err, impl.ErrSbomConflict) {
		t.Fatalf("want ErrSbomConflict, got %v", err)
	}
	if st := s.Stats(); st.Components != 1 {
		t.Fatalf("failed replacement must keep old document, got %d components", st.Components)
	}
}

func TestSetSbomReplacesDocument(t *testing.T) {
	s := impl.NewSbomCoverage(impl.CoverageConfig{})
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}); err != nil {
		t.Fatalf("first doc: %v", err)
	}
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-b", Version: "2.0.0", Digest: digestB}}}); err != nil {
		t.Fatalf("second doc: %v", err)
	}
	cov := s.Coverage()
	if len(cov) != 1 || cov[0].Purl != "lib-b@2.0.0" {
		t.Fatalf("want only lib-b, got %v", cov)
	}
}

func TestSubmitValidatesIdentity(t *testing.T) {
	s := seeded(t)
	if _, err := s.Submit(impl.Attestation{ID: " ", Issuer: "build", PredicateType: "slsa"}); !errors.Is(err, impl.ErrInvalidAttestation) {
		t.Fatalf("empty id: want ErrInvalidAttestation, got %v", err)
	}
	bad := impl.Attestation{ID: "a2", Issuer: "build", PredicateType: "slsa",
		Subjects: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: "xyz"}}}
	if _, err := s.Submit(bad); !errors.Is(err, impl.ErrInvalidSubject) {
		t.Fatalf("bad subject digest: want ErrInvalidSubject, got %v", err)
	}
}

func TestSubmitDuplicateIdempotent(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	att := impl.Attestation{ID: "a1", Issuer: "build", PredicateType: "slsa",
		Subjects: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}
	first, err := s.Submit(att)
	if err != nil || !first.Accepted {
		t.Fatalf("first submit: %+v err=%v", first, err)
	}
	second, err := s.Submit(att)
	if !errors.Is(err, impl.ErrDuplicateAttestation) {
		t.Fatalf("second submit: want ErrDuplicateAttestation, got %v", err)
	}
	if second.Accepted {
		t.Fatal("duplicate must not be accepted")
	}
	st := s.Stats()
	if st.Covered != 1 || st.Rejected != 0 {
		t.Fatalf("duplicate changed stats: %+v", st)
	}
}

func TestCoverageSingleDigestCovered(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	att := impl.Attestation{ID: "a1", Issuer: "build", PredicateType: "slsa",
		Subjects: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}
	if _, err := s.Submit(att); err != nil {
		t.Fatalf("submit: %v", err)
	}
	cov := s.Coverage()
	if len(cov) != 1 || cov[0].Status != "covered" || cov[0].Digest != digestA {
		t.Fatalf("want covered lib-a, got %+v", cov)
	}
	if got := s.Uncovered(); len(got) != 0 {
		t.Fatalf("want no uncovered, got %v", got)
	}
	row, err := s.Explain("lib-a@1.0.0")
	if err != nil || row.Status != "covered" {
		t.Fatalf("explain: %+v err=%v", row, err)
	}
}

func TestCoverageUnsigned(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	cov := s.Coverage()
	if len(cov) != 1 || cov[0].Status != "unsigned" || cov[0].Digest != digestA {
		t.Fatalf("want unsigned lib-a, got %+v", cov)
	}
	if got := s.Uncovered(); !reflect.DeepEqual(got, []string{"lib-a@1.0.0"}) {
		t.Fatalf("want [lib-a@1.0.0], got %v", got)
	}
}

func TestUncoveredSorted(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{
		{Name: "lib-c", Version: "3.0.0", Digest: digestC},
		{Name: "lib-a", Version: "1.0.0", Digest: digestA},
		{Name: "lib-b", Version: "2.0.0", Digest: digestB},
	}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	att := impl.Attestation{ID: "a1", Issuer: "build", PredicateType: "slsa",
		Subjects: []impl.Component{{Name: "lib-b", Version: "2.0.0", Digest: digestB}}}
	if _, err := s.Submit(att); err != nil {
		t.Fatalf("submit: %v", err)
	}
	want := []string{"lib-a@1.0.0", "lib-c@3.0.0"}
	if got := s.Uncovered(); !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestExplainUnknown(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	if _, err := s.Explain("lib-z@9.9.9"); !errors.Is(err, impl.ErrUnknownComponent) {
		t.Fatalf("want ErrUnknownComponent, got %v", err)
	}
}

func TestStatsAggregates(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{
		{Name: "lib-a", Version: "1.0.0", Digest: digestA},
		{Name: "lib-b", Version: "2.0.0", Digest: digestB},
		{Name: "lib-c", Version: "3.0.0", Digest: digestC},
	}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	att := impl.Attestation{ID: "a1", Issuer: "build", PredicateType: "slsa",
		Subjects: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}
	if _, err := s.Submit(att); err != nil {
		t.Fatalf("submit: %v", err)
	}
	st := s.Stats()
	if st.Components != 3 || st.Covered != 1 || st.Unsigned != 2 || st.Conflict != 0 || st.Extras != 0 || st.Rejected != 0 {
		t.Fatalf("unexpected stats %+v", st)
	}
}

func TestSnapshotRestoreAndVersionGuard(t *testing.T) {
	s := seeded(t)
	if err := s.SetSBOM(impl.SbomDocument{Components: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	att := impl.Attestation{ID: "a1", Issuer: "build", PredicateType: "slsa",
		Subjects: []impl.Component{{Name: "lib-a", Version: "1.0.0", Digest: digestA}}}
	if _, err := s.Submit(att); err != nil {
		t.Fatalf("submit: %v", err)
	}
	st, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	other := impl.NewSbomCoverage(impl.CoverageConfig{MaxAttestations: 64})
	if err := other.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(other.Stats(), s.Stats()) {
		t.Fatalf("stats mismatch: %+v vs %+v", other.Stats(), s.Stats())
	}
	if err := other.Restore(impl.CoverageState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}

func TestConcurrentSubmits(t *testing.T) {
	s := seeded(t)
	components := make([]impl.Component, 0, 6)
	for i := 0; i < 6; i++ {
		components = append(components, impl.Component{
			Name:    "lib-" + string(rune('a'+i)),
			Version: "1.0.0",
			Digest:  digestA,
		})
	}
	if err := s.SetSBOM(impl.SbomDocument{Components: components}); err != nil {
		t.Fatalf("sbom: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			att := impl.Attestation{ID: "att-" + string(rune('a'+i)), Issuer: "build", PredicateType: "slsa",
				Subjects: []impl.Component{components[i]}}
			if _, err := s.Submit(att); err != nil {
				t.Errorf("submit %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	st := s.Stats()
	if st.Covered != 6 || st.Unsigned != 0 || st.Rejected != 0 {
		t.Fatalf("unexpected stats %+v", st)
	}
}
