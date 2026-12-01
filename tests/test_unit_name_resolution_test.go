package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-01"
)

func TestAddUnitRejectsDuplicatePath(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	p := "/etc/systemd/system/app.service"
	if err := r.AddUnit(p); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if err := r.AddUnit(p); !errors.Is(err, impl.ErrDuplicateFile) {
		t.Fatalf("want ErrDuplicateFile, got %v", err)
	}
}

func TestRemoveUnknownFileRejected(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if err := r.RemoveFile("/run/systemd/system/ghost.service"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("want ErrUnknownFile, got %v", err)
	}
}

func TestFilesReturnsSortedPaths(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	paths := []string{
		"/usr/lib/systemd/system/c.service",
		"/etc/systemd/system/a.service",
		"/run/systemd/system/b.service",
	}
	for _, p := range paths {
		if err := r.AddUnit(p); err != nil {
			t.Fatalf("add %s: %v", p, err)
		}
	}
	want := []string{
		"/etc/systemd/system/a.service",
		"/run/systemd/system/b.service",
		"/usr/lib/systemd/system/c.service",
	}
	if got := r.Files(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Files() = %v, want %v", got, want)
	}
}

func TestEncodeNameHandlesSpaceAndSlash(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	got, err := r.EncodeName("a b.service")
	if err != nil {
		t.Fatalf("encode space: %v", err)
	}
	if got != `a\x20b.service` {
		t.Fatalf("encoded space name = %q", got)
	}
	got, err = r.EncodeName("a/b.service")
	if err != nil {
		t.Fatalf("encode slash: %v", err)
	}
	if got != "a-b.service" {
		t.Fatalf("encoded slash name = %q", got)
	}
}

func TestDecodeNameRestoresSpace(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	got, err := r.DecodeName(`a\x20b.service`)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got != "a b.service" {
		t.Fatalf("decoded name = %q", got)
	}
}

func TestDecodeNameRejectsShortEscape(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if _, err := r.DecodeName(`a\x2.service`); !errors.Is(err, impl.ErrEscapedName) {
		t.Fatalf("want ErrEscapedName, got %v", err)
	}
}

func TestResolveExactFile(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	p := "/etc/systemd/system/app.service"
	if err := r.AddUnit(p); err != nil {
		t.Fatalf("add: %v", err)
	}
	got, err := r.Resolve("app.service")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.FilePath != p || got.Masked || got.FromTemplate {
		t.Fatalf("unexpected resolution: %+v", got)
	}
}

func TestResolveTemplateExpansion(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	p := "/usr/lib/systemd/system/app@.service"
	if err := r.AddUnit(p); err != nil {
		t.Fatalf("add: %v", err)
	}
	got, err := r.Resolve("app@blue.service")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !got.FromTemplate || got.Instance != "blue" || got.FilePath != p {
		t.Fatalf("unexpected template resolution: %+v", got)
	}
}

func TestResolveEmptyInstanceRejected(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if err := r.AddUnit("/etc/systemd/system/app@.service"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := r.Resolve("app@.service"); !errors.Is(err, impl.ErrEmptyInstance) {
		t.Fatalf("want ErrEmptyInstance, got %v", err)
	}
}

func TestResolveUnknownUnitCountsMiss(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if _, err := r.Resolve("missing.service"); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if got := r.Stats().NotFound; got != 1 {
		t.Fatalf("NotFound = %d, want 1", got)
	}
}

func TestMaskedUnitReported(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	p := "/etc/systemd/system/app.service"
	if err := r.AddMask(p); err != nil {
		t.Fatalf("mask: %v", err)
	}
	got, err := r.Resolve("app.service")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !got.Masked || got.FilePath != p {
		t.Fatalf("unexpected masked resolution: %+v", got)
	}
	if got := r.Stats().MaskedHits; got != 1 {
		t.Fatalf("MaskedHits = %d, want 1", got)
	}
}

func TestIsMaskedFalseForRegularUnit(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if err := r.AddUnit("/etc/systemd/system/app.service"); err != nil {
		t.Fatalf("add: %v", err)
	}
	masked, err := r.IsMasked("app.service")
	if err != nil {
		t.Fatalf("is masked: %v", err)
	}
	if masked {
		t.Fatalf("regular unit reported as masked")
	}
}

func TestTraceStopsAtFirstHit(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	p := "/etc/systemd/system/app.service"
	if err := r.AddUnit(p); err != nil {
		t.Fatalf("add: %v", err)
	}
	cands, err := r.Trace("app.service")
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	if len(cands) != 1 {
		t.Fatalf("trace length = %d, want 1", len(cands))
	}
	if cands[0].Path != p || !cands[0].Exact || !cands[0].Exists {
		t.Fatalf("unexpected candidate: %+v", cands[0])
	}
}

func TestStatsCountsTemplateHits(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if err := r.AddUnit("/etc/systemd/system/one.service"); err != nil {
		t.Fatalf("add one: %v", err)
	}
	if err := r.AddUnit("/usr/lib/systemd/system/app@.service"); err != nil {
		t.Fatalf("add template: %v", err)
	}
	if _, err := r.Resolve("one.service"); err != nil {
		t.Fatalf("resolve one: %v", err)
	}
	if _, err := r.Resolve("app@blue.service"); err != nil {
		t.Fatalf("resolve template: %v", err)
	}
	stats := r.Stats()
	if stats.Resolves != 2 || stats.TemplateHits != 1 || stats.Files != 2 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestAddUnitRejectsPathOutsideSearchDirs(t *testing.T) {
	r := impl.NewUnitNameResolution(impl.ResolveConfig{})
	if err := r.AddUnit("/tmp/app.service"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
