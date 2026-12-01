package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-av-12"
)

func configuredLedger(t *testing.T, peak, avg, total int) *impl.ToneMetaLedger {
	t.Helper()
	l := impl.NewToneMetaLedger()
	if err := l.Configure(impl.ToneMaster{PeakNits: peak, AvgNits: avg}, total); err != nil {
		t.Fatalf("configure: %v", err)
	}
	return l
}

func TestConfigureValidatesMaster(t *testing.T) {
	cases := []struct {
		master impl.ToneMaster
		total  int
	}{
		{impl.ToneMaster{PeakNits: 0, AvgNits: 0}, 100},
		{impl.ToneMaster{PeakNits: 600, AvgNits: 0}, 100},
		{impl.ToneMaster{PeakNits: 600, AvgNits: 700}, 100},
		{impl.ToneMaster{PeakNits: 600, AvgNits: 120}, 0},
	}
	for _, c := range cases {
		l := impl.NewToneMetaLedger()
		if err := l.Configure(c.master, c.total); !errors.Is(err, impl.ErrInvalidMaster) {
			t.Fatalf("master %+v total %d: want ErrInvalidMaster, got %v", c.master, c.total, err)
		}
	}
}

func TestMethodsRequireConfigure(t *testing.T) {
	l := impl.NewToneMetaLedger()
	if _, err := l.Declare(impl.ToneDecl{Start: 0, PeakNits: 100, AvgNits: 50}); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("Declare: want ErrNotConfigured, got %v", err)
	}
	if _, err := l.Effective(0); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("Effective: want ErrNotConfigured, got %v", err)
	}
	if err := l.RegisterScene(10); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("RegisterScene: want ErrNotConfigured, got %v", err)
	}
	if _, err := l.IntervalTable(); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("IntervalTable: want ErrNotConfigured, got %v", err)
	}
}

func TestRegisterSceneValidates(t *testing.T) {
	l := configuredLedger(t, 600, 120, 300)
	for _, start := range []int{0, 300, -5} {
		if err := l.RegisterScene(start); !errors.Is(err, impl.ErrInvalidScene) {
			t.Fatalf("RegisterScene(%d): want ErrInvalidScene, got %v", start, err)
		}
	}
	if err := l.RegisterScene(100); err != nil {
		t.Fatalf("first scene: %v", err)
	}
	if err := l.RegisterScene(100); !errors.Is(err, impl.ErrInvalidScene) {
		t.Fatalf("duplicate scene: want ErrInvalidScene, got %v", err)
	}
	if err := l.RegisterScene(50); !errors.Is(err, impl.ErrInvalidScene) {
		t.Fatalf("decreasing scene: want ErrInvalidScene, got %v", err)
	}
	if err := l.RegisterScene(200); err != nil {
		t.Fatalf("second scene: %v", err)
	}
	if got := l.Scenes(); !reflect.DeepEqual(got, []int{0, 100, 200}) {
		t.Fatalf("want scenes [0 100 200], got %v", got)
	}
}

func TestScenesAndSceneAt(t *testing.T) {
	l := configuredLedger(t, 600, 120, 300)
	if err := l.RegisterScene(100); err != nil {
		t.Fatalf("scene 100: %v", err)
	}
	if err := l.RegisterScene(200); err != nil {
		t.Fatalf("scene 200: %v", err)
	}
	scenes := l.Scenes()
	scenes[0] = 999
	if got := l.Scenes(); got[0] != 0 {
		t.Fatalf("Scenes must return a copy, got %v", got)
	}
	cases := []struct{ frame, start, end int }{
		{0, 0, 100},
		{99, 0, 100},
		{100, 100, 200},
		{299, 200, 300},
	}
	for _, c := range cases {
		start, end, err := l.SceneAt(c.frame)
		if err != nil {
			t.Fatalf("SceneAt(%d): %v", c.frame, err)
		}
		if start != c.start || end != c.end {
			t.Fatalf("SceneAt(%d): want [%d,%d), got [%d,%d)", c.frame, c.start, c.end, start, end)
		}
	}
}

func TestSceneAtOutOfRange(t *testing.T) {
	l := configuredLedger(t, 600, 120, 300)
	for _, frame := range []int{-1, 300, 301} {
		if _, _, err := l.SceneAt(frame); !errors.Is(err, impl.ErrFrameOutOfRange) {
			t.Fatalf("SceneAt(%d): want ErrFrameOutOfRange, got %v", frame, err)
		}
	}
}

func TestDeclareValidates(t *testing.T) {
	l := configuredLedger(t, 600, 120, 300)
	bad := []impl.ToneDecl{
		{Start: -1, PeakNits: 500, AvgNits: 100},
		{Start: 300, PeakNits: 500, AvgNits: 100},
		{Start: 10, PeakNits: 0, AvgNits: 100},
		{Start: 10, PeakNits: 500, AvgNits: 0},
	}
	for _, d := range bad {
		if _, err := l.Declare(d); !errors.Is(err, impl.ErrInvalidDecl) {
			t.Fatalf("decl %+v: want ErrInvalidDecl, got %v", d, err)
		}
	}
	if got := l.Stats().Rejected; got != len(bad) {
		t.Fatalf("want %d rejected declarations, got %d", len(bad), got)
	}
}

func TestDeclareAssignsIDs(t *testing.T) {
	l := configuredLedger(t, 600, 120, 300)
	id1, err := l.Declare(impl.ToneDecl{Start: 10, PeakNits: 500, AvgNits: 100})
	if err != nil {
		t.Fatalf("first declare: %v", err)
	}
	id2, err := l.Declare(impl.ToneDecl{Start: 40, PeakNits: 450, AvgNits: 90})
	if err != nil {
		t.Fatalf("second declare: %v", err)
	}
	if id1 != 1 || id2 != 2 {
		t.Fatalf("want ids 1 and 2, got %d and %d", id1, id2)
	}
	decls := l.Declarations()
	if len(decls) != 2 || decls[0].Start != 10 || decls[1].Start != 40 {
		t.Fatalf("unexpected declarations: %+v", decls)
	}
	decls[0].Start = 999
	if got := l.Declarations(); got[0].Start != 10 {
		t.Fatalf("Declarations must return a copy, got %+v", got)
	}
	if got := l.Stats().Declarations; got != 2 {
		t.Fatalf("want 2 declarations counted, got %d", got)
	}
}

func TestEffectiveFallsBackToMaster(t *testing.T) {
	l := configuredLedger(t, 600, 120, 100)
	for _, frame := range []int{0, 50, 99} {
		got, err := l.Effective(frame)
		if err != nil {
			t.Fatalf("Effective(%d): %v", frame, err)
		}
		if got.Frame != frame || got.PeakNits != 600 || got.AvgNits != 120 || got.Source != "master" {
			t.Fatalf("Effective(%d): want 600/120 master, got %+v", frame, got)
		}
	}
}

func TestEffectiveSingleDeclaration(t *testing.T) {
	l := configuredLedger(t, 600, 120, 200)
	if _, err := l.Declare(impl.ToneDecl{Start: 40, PeakNits: 500, AvgNits: 100}); err != nil {
		t.Fatalf("declare: %v", err)
	}
	before, err := l.Effective(39)
	if err != nil {
		t.Fatalf("Effective(39): %v", err)
	}
	if before.PeakNits != 600 || before.AvgNits != 120 || before.Source != "master" {
		t.Fatalf("frame 39 must use master, got %+v", before)
	}
	inside, err := l.Effective(50)
	if err != nil {
		t.Fatalf("Effective(50): %v", err)
	}
	if inside.PeakNits != 500 || inside.AvgNits != 100 || inside.Source != "decl:1" {
		t.Fatalf("frame 50 must use declaration 1, got %+v", inside)
	}
}

func TestEffectiveBoundsAndStats(t *testing.T) {
	l := configuredLedger(t, 600, 120, 100)
	for _, frame := range []int{-1, 100} {
		if _, err := l.Effective(frame); !errors.Is(err, impl.ErrFrameOutOfRange) {
			t.Fatalf("Effective(%d): want ErrFrameOutOfRange, got %v", frame, err)
		}
	}
	if _, err := l.Effective(0); err != nil {
		t.Fatalf("Effective(0): %v", err)
	}
	if _, err := l.Effective(99); err != nil {
		t.Fatalf("Effective(99): %v", err)
	}
	if got := l.Stats().Queries; got != 2 {
		t.Fatalf("want 2 counted queries, got %d", got)
	}
}

func TestIntervalTableStatic(t *testing.T) {
	l := configuredLedger(t, 600, 120, 120)
	table, err := l.IntervalTable()
	if err != nil {
		t.Fatalf("interval table: %v", err)
	}
	if len(table) != 1 {
		t.Fatalf("static timeline must be one interval, got %+v", table)
	}
	if table[0].From != 0 || table[0].To != 120 || table[0].PeakNits != 600 || table[0].AvgNits != 120 || table[0].Source != "master" {
		t.Fatalf("unexpected interval: %+v", table[0])
	}
}

func TestIntervalTableSingleDecl(t *testing.T) {
	l := configuredLedger(t, 600, 120, 120)
	if _, err := l.Declare(impl.ToneDecl{Start: 40, PeakNits: 500, AvgNits: 100}); err != nil {
		t.Fatalf("declare: %v", err)
	}
	table, err := l.IntervalTable()
	if err != nil {
		t.Fatalf("interval table: %v", err)
	}
	if len(table) != 2 {
		t.Fatalf("want 2 intervals, got %+v", table)
	}
	if table[0].From != 0 || table[0].To != 40 || table[0].Source != "master" {
		t.Fatalf("first interval wrong: %+v", table[0])
	}
	if table[1].From != 40 || table[1].To != 120 || table[1].PeakNits != 500 || table[1].AvgNits != 100 || table[1].Source != "decl:1" {
		t.Fatalf("second interval wrong: %+v", table[1])
	}
	for i := 1; i < len(table); i++ {
		if table[i-1].To != table[i].From {
			t.Fatalf("intervals must be seamless: %+v", table)
		}
	}
}

func TestResetKeepsMasterAndScenes(t *testing.T) {
	l := configuredLedger(t, 600, 120, 200)
	if err := l.RegisterScene(100); err != nil {
		t.Fatalf("scene: %v", err)
	}
	if _, err := l.Declare(impl.ToneDecl{Start: 10, PeakNits: 500, AvgNits: 100}); err != nil {
		t.Fatalf("declare: %v", err)
	}
	if err := l.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if len(l.Declarations()) != 0 {
		t.Fatalf("reset must clear declarations, got %+v", l.Declarations())
	}
	if got := l.Scenes(); !reflect.DeepEqual(got, []int{0, 100}) {
		t.Fatalf("reset must keep scenes, got %v", got)
	}
	got, err := l.Effective(150)
	if err != nil {
		t.Fatalf("Effective after reset: %v", err)
	}
	if got.PeakNits != 600 || got.AvgNits != 120 || got.Source != "master" {
		t.Fatalf("reset must fall back to master, got %+v", got)
	}
	id, err := l.Declare(impl.ToneDecl{Start: 20, PeakNits: 480, AvgNits: 96})
	if err != nil {
		t.Fatalf("declare after reset: %v", err)
	}
	if id != 1 {
		t.Fatalf("reset must restart declaration numbering, got %d", id)
	}
}

func TestSnapshotRestore(t *testing.T) {
	l := configuredLedger(t, 600, 120, 200)
	if err := l.RegisterScene(100); err != nil {
		t.Fatalf("scene: %v", err)
	}
	if _, err := l.Declare(impl.ToneDecl{Start: 40, PeakNits: 500, AvgNits: 100}); err != nil {
		t.Fatalf("declare: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 || snap.TotalFrames != 200 {
		t.Fatalf("unexpected snapshot header: %+v", snap)
	}
	next := impl.NewToneMetaLedger()
	if err := next.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if master, ok := next.Master(); !ok || master.PeakNits != 600 || master.AvgNits != 120 {
		t.Fatalf("master not restored: %+v ok=%v", master, ok)
	}
	if next.TotalFrames() != 200 {
		t.Fatalf("total frames not restored, got %d", next.TotalFrames())
	}
	if !reflect.DeepEqual(next.Scenes(), l.Scenes()) || !reflect.DeepEqual(next.Declarations(), l.Declarations()) {
		t.Fatalf("timeline not restored: scenes=%v decls=%v", next.Scenes(), next.Declarations())
	}
	got, err := next.Effective(50)
	if err != nil {
		t.Fatalf("Effective after restore: %v", err)
	}
	if got.PeakNits != 500 || got.AvgNits != 100 || got.Source != "decl:1" {
		t.Fatalf("declaration not restored: %+v", got)
	}
	bad := snap
	bad.Version = 2
	if err := next.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("bad version: want ErrSnapshotMismatch, got %v", err)
	}
	malformed := snap
	malformed.TotalFrames = 0
	if err := next.Restore(malformed); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("malformed snapshot: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestMasterBeforeConfigure(t *testing.T) {
	l := impl.NewToneMetaLedger()
	if _, ok := l.Master(); ok {
		t.Fatal("fresh ledger must report unconfigured")
	}
	if got := l.TotalFrames(); got != 0 {
		t.Fatalf("fresh ledger must have zero frames, got %d", got)
	}
	if err := l.Configure(impl.ToneMaster{PeakNits: 600, AvgNits: 120}, 240); err != nil {
		t.Fatalf("configure: %v", err)
	}
	master, ok := l.Master()
	if !ok || master.PeakNits != 600 || master.AvgNits != 120 {
		t.Fatalf("want configured 600/120, got %+v ok=%v", master, ok)
	}
	if got := l.TotalFrames(); got != 240 {
		t.Fatalf("want 240 frames, got %d", got)
	}
}
