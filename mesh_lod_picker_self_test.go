package task

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
)

func lodSelfCamera() Camera {
	return Camera{Position: [3]float64{}, FOVY: math.Pi / 2, Viewport: 100}
}

func lodSelfLevels() []LodLevel {
	return []LodLevel{{Error: 0.01}, {Error: 0.1}, {Error: 1}}
}

func lodSelfReady(t *testing.T, cfg LodConfig) *LodChoice {
	t.Helper()
	c := NewLodChoice(cfg)
	if err := c.SetLods(lodSelfLevels()); err != nil {
		t.Fatalf("SetLods: %v", err)
	}
	if err := c.SetCamera(lodSelfCamera()); err != nil {
		t.Fatalf("SetCamera: %v", err)
	}
	return c
}

func lodSelfClose(t *testing.T, got, want float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
		t.Fatalf("float = %.12g, want %.12g", got, want)
	}
}

func TestLodChoiceSelfDefaults(t *testing.T) {
	c := NewLodChoice(LodConfig{})
	up, down := c.Hysteresis()
	if up != 0.12 || down != 0.03 {
		t.Fatalf("default bands = %v/%v, want 0.12/0.03", up, down)
	}
	snap := c.Snapshot()
	if snap.Version != 1 || snap.MaxErrorPixels != 1 || snap.MinDistance != 1e-6 {
		t.Fatalf("default snapshot thresholds = v%d B=%v minD=%v", snap.Version, snap.MaxErrorPixels, snap.MinDistance)
	}

	custom := NewLodChoice(LodConfig{MaxErrorPixels: 2.5, MinDistance: 0.001, UpBand: 0.2, DownBand: 0.05})
	if up, down := custom.Hysteresis(); up != 0.2 || down != 0.05 {
		t.Fatalf("custom bands = %v/%v", up, down)
	}
	cs := custom.Snapshot()
	if cs.MaxErrorPixels != 2.5 || cs.MinDistance != 0.001 {
		t.Fatalf("custom thresholds = %v/%v", cs.MaxErrorPixels, cs.MinDistance)
	}
}

func TestLodChoiceSelfFirstPickBoundaryTable(t *testing.T) {
	focal := 50.0
	cases := []struct {
		d    float64
		want int
	}{
		{0.4, 0},  // s0 = 1.25 > budget：连 0 级都超，停 0
		{0.5, 0},  // s0 = 1.0 恰好等于预算
		{1.0, 0},  // 近档：s = [0.5, 5, 50]
		{4.99, 0}, // s1 ≈ 1.002 > 1
		{5.0, 1},  // 0/1 边界：s1 = 1.0
		{49.9, 1}, // s2 ≈ 1.002 > 1
		{50.0, 2}, // 1/2 边界：s2 = 1.0
		{1000, 2}, // 远档：全部远低于预算
	}
	for _, tc := range cases {
		c := lodSelfReady(t, LodConfig{})
		id := fmt.Sprintf("d-%v", tc.d)
		got, err := c.Select(id, [3]float64{0, 0, tc.d}, 0)
		if err != nil {
			t.Fatalf("d=%v Select: %v", tc.d, err)
		}
		if got != tc.want {
			t.Fatalf("d=%v level = %d, want %d", tc.d, got, tc.want)
		}
		level, ok := c.Current(id)
		if !ok || level != tc.want {
			t.Fatalf("d=%v Current = %d/%v", tc.d, level, ok)
		}
		wantSE := lodSelfLevels()[tc.want].Error * focal / tc.d
		gotSE := c.Snapshot().States[id].ScreenError
		lodSelfClose(t, gotSE, wantSE)
	}
}

func TestLodChoiceSelfRepeatSelectIsIdempotent(t *testing.T) {
	distances := []float64{0.4, 0.5, 1, 5, 10, 47, 50, 51.5, 1000}
	for _, d := range distances {
		c := lodSelfReady(t, LodConfig{})
		id := fmt.Sprintf("repeat-%v", d)
		first, err := c.Select(id, [3]float64{0, 0, d}, 0)
		if err != nil {
			t.Fatalf("d=%v first: %v", d, err)
		}
		for i := 0; i < 12; i++ {
			got, err := c.Select(id, [3]float64{0, 0, d}, 0)
			if err != nil {
				t.Fatalf("d=%v repeat %d: %v", d, i, err)
			}
			if got != first {
				t.Fatalf("d=%v repeat %d level = %d, first = %d (not idempotent)", d, i, got, first)
			}
		}
		st := c.Stats()
		if st.Selects != 13 {
			t.Fatalf("d=%v Selects = %d, want 13", d, st.Selects)
		}
		if st.Switches != 0 {
			t.Fatalf("d=%v Switches = %d, want 0 on repeated identical input", d, st.Switches)
		}
	}
}

func TestLodChoiceSelfHysteresisProbeMoves(t *testing.T) {
	cases := []struct {
		seed int
		d    float64
		want int
		move bool
		desc string
	}{
		{2, 45.0, 2, false, "approach boundary 1|2: s2=1.111 < 1.12 hold coarse"},
		{2, 44.0, 1, true, "approach boundary 1|2: s2=1.136 > 1.12 step finer"},
		{1, 4.5, 1, false, "approach boundary 0|1: s1=1.111 < 1.12 hold"},
		{1, 4.4, 0, true, "approach boundary 0|1: s1=1.136 > 1.12 step finest"},
		{0, 5.1, 0, false, "recede boundary 0|1: target s1=0.980 >= 0.97 hold fine"},
		{0, 5.2, 1, true, "recede boundary 0|1: target s1=0.962 < 0.97 step coarse"},
		{1, 51.0, 1, false, "recede boundary 1|2: target s2=0.980 >= 0.97 hold"},
		{1, 52.0, 2, true, "recede boundary 1|2: target s2=0.962 < 0.97 step coarsest"},
		{2, 50.0, 2, false, "exact budget equality stays (strict thresholds)"},
		{0, 5.0, 0, false, "forced fine at nominal boundary does not jump to budget pick"},
	}
	for _, tc := range cases {
		c := lodSelfReady(t, LodConfig{})
		id := "probe"
		if err := c.ForceLevel(id, tc.seed); err != nil {
			t.Fatalf("%s: force seed: %v", tc.desc, err)
		}
		before := c.Stats().Switches
		got, err := c.Select(id, [3]float64{0, 0, tc.d}, 0)
		if err != nil {
			t.Fatalf("%s: select: %v", tc.desc, err)
		}
		if got != tc.want {
			t.Fatalf("%s: level = %d, want %d", tc.desc, got, tc.want)
		}
		delta := c.Stats().Switches - before
		wantDelta := 0
		if tc.move {
			wantDelta = 1
		}
		if delta != wantDelta {
			t.Fatalf("%s: switch delta = %d, want %d", tc.desc, delta, wantDelta)
		}
	}
}

func TestLodChoiceSelfPushSweepsNeverChatterOrSkip(t *testing.T) {
	t.Run("approach far to near", func(t *testing.T) {
		c := lodSelfReady(t, LodConfig{})
		id := "approach"
		first, err := c.Select(id, [3]float64{0, 0, 1000}, 0)
		if err != nil || first != 2 {
			t.Fatalf("start = %d err=%v, want 2", first, err)
		}
		levels := []int{first}
		for k := 1; k <= 420; k++ {
			d := 1000 * math.Pow(0.98, float64(k))
			got, err := c.Select(id, [3]float64{0, 0, d}, 0)
			if err != nil {
				t.Fatalf("k=%d d=%v: %v", k, d, err)
			}
			prev := levels[len(levels)-1]
			if got != prev && got != prev-1 {
				t.Fatalf("approach step %d -> %d at d=%v (must move at most one finer)", prev, got, d)
			}
			levels = append(levels, got)
		}
		if levels[len(levels)-1] != 0 {
			t.Fatalf("approach end = %d, want 0", levels[len(levels)-1])
		}
		seen1To0, seen2To1 := false, false
		changes := 0
		for i := 1; i < len(levels); i++ {
			if levels[i] != levels[i-1] {
				changes++
				if levels[i-1] == 2 && levels[i] == 1 {
					seen2To1 = true
				}
				if levels[i-1] == 1 && levels[i] == 0 {
					seen1To0 = true
				}
			}
		}
		if !seen2To1 || !seen1To0 {
			t.Fatalf("missing transitions 2->1=%v 1->0=%v", seen2To1, seen1To0)
		}
		if c.Stats().Switches != changes {
			t.Fatalf("Switches = %d, observed changes = %d", c.Stats().Switches, changes)
		}
	})

	t.Run("recede near to far", func(t *testing.T) {
		c := lodSelfReady(t, LodConfig{})
		id := "recede"
		first, err := c.Select(id, [3]float64{0, 0, 0.3}, 0)
		if err != nil || first != 0 {
			t.Fatalf("start = %d err=%v, want 0", first, err)
		}
		levels := []int{first}
		for k := 1; k <= 460; k++ {
			d := 0.3 * math.Pow(1.02, float64(k))
			got, err := c.Select(id, [3]float64{0, 0, d}, 0)
			if err != nil {
				t.Fatalf("k=%d d=%v: %v", k, d, err)
			}
			prev := levels[len(levels)-1]
			if got != prev && got != prev+1 {
				t.Fatalf("recede step %d -> %d at d=%v (must move at most one coarser)", prev, got, d)
			}
			levels = append(levels, got)
		}
		if levels[len(levels)-1] != 2 {
			t.Fatalf("recede end = %d, want 2", levels[len(levels)-1])
		}
		seen0To1, seen1To2 := false, false
		changes := 0
		for i := 1; i < len(levels); i++ {
			if levels[i] != levels[i-1] {
				changes++
				if levels[i-1] == 0 && levels[i] == 1 {
					seen0To1 = true
				}
				if levels[i-1] == 1 && levels[i] == 2 {
					seen1To2 = true
				}
			}
		}
		if !seen0To1 || !seen1To2 {
			t.Fatalf("missing transitions 0->1=%v 1->2=%v", seen0To1, seen1To2)
		}
		if c.Stats().Switches != changes {
			t.Fatalf("Switches = %d, observed changes = %d", c.Stats().Switches, changes)
		}
	})
}

func TestLodChoiceSelfClampCounts(t *testing.T) {
	c := lodSelfReady(t, LodConfig{MinDistance: 0.01})
	got, err := c.Select("inside", [3]float64{0, 0, 0}, 5)
	if err != nil || got != 0 {
		t.Fatalf("inside sphere: level=%d err=%v, want 0", got, err)
	}
	if st := c.Stats(); st.Clamped != 1 || st.Selects != 1 {
		t.Fatalf("stats after clamp = %+v", st)
	}
	lodSelfClose(t, c.Snapshot().States["inside"].ScreenError, 50.0)

	if _, err := c.Select("touch", [3]float64{0, 0, 3}, 3); err != nil { // raw == 0
		t.Fatal(err)
	}
	if _, err := c.Select("deep", [3]float64{0, 0, 1}, 10); err != nil { // raw = -9
		t.Fatal(err)
	}
	if st := c.Stats(); st.Clamped != 3 {
		t.Fatalf("Clamped = %d, want 3", st.Clamped)
	}

	dflt := lodSelfReady(t, LodConfig{})
	if _, err := dflt.Select("m", [3]float64{0, 0, 0}, 1); err != nil {
		t.Fatal(err)
	}
	st := dflt.Stats()
	if st.Clamped != 1 {
		t.Fatalf("default floor Clamped = %d, want 1", st.Clamped)
	}
	se := dflt.Snapshot().States["m"].ScreenError
	if math.IsNaN(se) || math.IsInf(se, 0) || se <= 0 {
		t.Fatalf("default clamp screen error = %v, want finite positive", se)
	}

	normal := lodSelfReady(t, LodConfig{})
	if _, err := normal.Select("tiny", [3]float64{0, 0, 1e-8}, 0); err != nil {
		t.Fatal(err)
	}
	if st := normal.Stats(); st.Clamped != 0 {
		t.Fatalf("positive tiny distance must not clamp, Clamped=%d", st.Clamped)
	}
	if se := normal.Snapshot().States["tiny"].ScreenError; math.IsNaN(se) {
		t.Fatal("screen error became NaN")
	}
}

func TestLodChoiceSelfForceStatsAndValidation(t *testing.T) {
	empty := NewLodChoice(LodConfig{})
	if err := empty.ForceLevel("m", 0); !errors.Is(err, ErrInvalidLevel) {
		t.Fatalf("force without lods: %v", err)
	}
	if empty.Stats().Forced != 0 {
		t.Fatal("failed force must not count")
	}

	c := lodSelfReady(t, LodConfig{})
	for _, bad := range []int{-1, 3, 9} {
		if err := c.ForceLevel("m", bad); !errors.Is(err, ErrInvalidLevel) {
			t.Fatalf("force %d: %v", bad, err)
		}
	}
	if c.Stats().Forced != 0 {
		t.Fatal("invalid forces counted")
	}
	if err := c.ForceLevel("m", 2); err != nil {
		t.Fatal(err)
	}
	if err := c.ForceLevel("m", 2); err != nil {
		t.Fatal(err)
	}
	if lvl, ok := c.Current("m"); !ok || lvl != 2 {
		t.Fatalf("current after force = %d/%v", lvl, ok)
	}
	st := c.Stats()
	if st.Forced != 2 || st.Switches != 0 {
		t.Fatalf("stats = %+v, want Forced=2 Switches=0", st)
	}
}

func TestLodChoiceSelfUpdatesPreserveState(t *testing.T) {
	c := lodSelfReady(t, LodConfig{})
	if _, err := c.Select("m", [3]float64{0, 0, 1}, 0); err != nil {
		t.Fatal(err)
	}

	if err := c.SetLods([]LodLevel{{Error: 0.02}, {Error: 0.2}, {Error: 2}}); err != nil {
		t.Fatal(err)
	}
	if lvl, ok := c.Current("m"); !ok || lvl != 0 {
		t.Fatalf("state lost after SetLods: %d/%v", lvl, ok)
	}

	newCam := Camera{Position: [3]float64{1, 2, 3}, FOVY: math.Pi / 3, Viewport: 720}
	if err := c.SetCamera(newCam); err != nil {
		t.Fatal(err)
	}
	if got := c.Camera(); got != newCam {
		t.Fatalf("camera = %+v, want %+v", got, newCam)
	}
	if lvl, ok := c.Current("m"); !ok || lvl != 0 {
		t.Fatalf("state lost after SetCamera: %d/%v", lvl, ok)
	}

	if err := c.SetLods([]LodLevel{{Error: 1}, {Error: 0.2}}); !errors.Is(err, ErrInvalidLod) {
		t.Fatalf("bad SetLods = %v", err)
	}
	if got := c.Lods(); len(got) != 3 || got[0].Error != 0.02 {
		t.Fatalf("levels changed after rejected SetLods: %+v", got)
	}
	if err := c.SetCamera(Camera{FOVY: 0, Viewport: 100}); !errors.Is(err, ErrInvalidCamera) {
		t.Fatalf("bad SetCamera = %v", err)
	}
	if got := c.Camera(); got.Viewport != 720 {
		t.Fatalf("camera changed after rejected SetCamera: %+v", got)
	}
	if err := c.SetHysteresis(1, 0.1); !errors.Is(err, ErrInvalidHysteresis) {
		t.Fatalf("bad hysteresis = %v", err)
	}
	if up, down := c.Hysteresis(); up != 0.12 || down != 0.03 {
		t.Fatalf("bands changed after rejected set: %v/%v", up, down)
	}
	if err := c.SetHysteresis(0, 0); err != nil {
		t.Fatalf("zero bands should be accepted: %v", err)
	}
	if up, down := c.Hysteresis(); up != 0 || down != 0 {
		t.Fatalf("zero bands getter = %v/%v", up, down)
	}
}

func TestLodChoiceSelfErrorPathsWriteNothing(t *testing.T) {
	c := NewLodChoice(LodConfig{})
	if err := c.SetLods(lodSelfLevels()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("m", [3]float64{0, 0, 1}, 0); !errors.Is(err, ErrInvalidCamera) {
		t.Fatalf("no camera: %v", err)
	}
	if _, ok := c.Current("m"); ok {
		t.Fatal("state written on camera error")
	}
	if c.Stats().Selects != 0 {
		t.Fatal("Selects counted on failed Select")
	}

	c2 := NewLodChoice(LodConfig{})
	if err := c2.SetCamera(lodSelfCamera()); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Select("m", [3]float64{0, 0, 1}, 0); !errors.Is(err, ErrNoLods) {
		t.Fatalf("no lods: %v", err)
	}
	if _, ok := c2.Current("m"); ok {
		t.Fatal("state written on lods error")
	}
}

func TestLodChoiceSelfSnapshotRoundTripAndReject(t *testing.T) {
	c := lodSelfReady(t, LodConfig{})
	if _, err := c.Select("a", [3]float64{0, 0, 1}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("a", [3]float64{0, 0, 5.2}, 0); err != nil { // 0->1
		t.Fatal(err)
	}
	if err := c.ForceLevel("b", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("c", [3]float64{0, 0, 50}, 0); err != nil {
		t.Fatal(err)
	}
	good := c.Snapshot()
	if good.Version != 1 || len(good.States) != 3 {
		t.Fatalf("snapshot = v%d states=%d", good.Version, len(good.States))
	}

	mutated := c.Snapshot()
	mutated.Levels[0].Error = 999
	mutated.States["a"] = ViewState{}
	mutated.Stats.Selects = 999
	if got := c.Lods()[0].Error; got != 0.01 {
		t.Fatalf("snapshot aliases internal levels: %v", got)
	}
	if c.Stats().Selects == 999 {
		t.Fatal("snapshot stats alias internal stats")
	}

	c.Reset()
	if _, ok := c.Current("a"); ok {
		t.Fatal("reset did not clear states")
	}
	if c.Stats() != (LodStats{}) {
		t.Fatalf("stats not reset: %+v", c.Stats())
	}
	if len(c.Lods()) != 3 {
		t.Fatal("Reset must keep levels")
	}
	if got := c.Camera(); got.Viewport != 100 {
		t.Fatal("Reset must keep camera")
	}
	if up, down := c.Hysteresis(); up != 0.12 || down != 0.03 {
		t.Fatalf("Reset must keep bands: %v/%v", up, down)
	}

	if err := c.Restore(good); err != nil {
		t.Fatalf("restore good snapshot: %v", err)
	}
	if lvl, ok := c.Current("a"); !ok || lvl != 1 {
		t.Fatalf("restored a = %d/%v want 1", lvl, ok)
	}
	if lvl, ok := c.Current("b"); !ok || lvl != 1 {
		t.Fatalf("restored b = %d/%v want 1", lvl, ok)
	}
	if lvl, ok := c.Current("c"); !ok || lvl != 2 {
		t.Fatalf("restored c = %d/%v want 2", lvl, ok)
	}
	if got := c.Snapshot(); got.Stats != good.Stats {
		t.Fatalf("stats after restore = %+v, want %+v", got.Stats, good.Stats)
	}
	if got := c.Lods(); len(got) != 3 || got[2].Error != 1 {
		t.Fatalf("levels after restore = %+v", got)
	}

	base := lodSelfReady(t, LodConfig{})
	if _, err := base.Select("keep", [3]float64{0, 0, 1}, 0); err != nil {
		t.Fatal(err)
	}
	valid := base.Snapshot()
	badVariants := map[string]LodSnapshot{
		"version":        func() LodSnapshot { s := valid; s.Version = 2; return s }(),
		"bad fov":        func() LodSnapshot { s := valid; s.Camera.FOVY = 0; return s }(),
		"bad viewport":   func() LodSnapshot { s := valid; s.Camera.Viewport = 0; return s }(),
		"empty levels":   func() LodSnapshot { s := valid; s.Levels = nil; return s }(),
		"descending":     func() LodSnapshot { s := valid; s.Levels = []LodLevel{{Error: 1}, {Error: 0.2}}; return s }(),
		"negative error": func() LodSnapshot { s := valid; s.Levels = []LodLevel{{Error: 0.1}, {Error: -0.2}}; return s }(),
		"zero budget":    func() LodSnapshot { s := valid; s.MaxErrorPixels = 0; return s }(),
		"negative minD":  func() LodSnapshot { s := valid; s.MinDistance = -1; return s }(),
		"up band one":    func() LodSnapshot { s := valid; s.UpBand = 1; return s }(),
		"down band big":  func() LodSnapshot { s := valid; s.DownBand = 1.5; return s }(),
		"negative stat":  func() LodSnapshot { s := valid; s.Stats.Selects = -1; return s }(),
		"level oob": func() LodSnapshot {
			s := valid
			s.States = map[string]ViewState{"keep": {Level: 9, ScreenError: 1, Has: true}}
			return s
		}(),
		"has false": func() LodSnapshot {
			s := valid
			s.States = map[string]ViewState{"keep": {Level: 0, Has: false}}
			return s
		}(),
		"nan error": func() LodSnapshot {
			s := valid
			s.States = map[string]ViewState{"keep": {Level: 0, ScreenError: math.NaN(), Has: true}}
			return s
		}(),
	}
	for name, bad := range badVariants {
		victim := lodSelfReady(t, LodConfig{})
		if _, err := victim.Select("keep", [3]float64{0, 0, 1}, 0); err != nil {
			t.Fatal(err)
		}
		if err := victim.Restore(bad); !errors.Is(err, ErrInvalidSnapshot) {
			t.Fatalf("variant %s: want ErrInvalidSnapshot, got %v", name, err)
		}
		if lvl, ok := victim.Current("keep"); !ok || lvl != 0 {
			t.Fatalf("variant %s mutated state after reject: %d/%v", name, lvl, ok)
		}
		if len(victim.Lods()) != 3 {
			t.Fatalf("variant %s mutated levels after reject", name)
		}
		if victim.Stats().Selects != 1 {
			t.Fatalf("variant %s mutated stats after reject: %+v", name, victim.Stats())
		}
	}
}

func TestLodChoiceSelfConcurrentRace(t *testing.T) {
	c := lodSelfReady(t, LodConfig{})
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(goroutine int) {
			defer wg.Done()
			id := fmt.Sprintf("mesh-%d", goroutine%4)
			for i := 0; i < 200; i++ {
				d := 1.0 + float64(i%100)*0.5
				_, _ = c.Select(id, [3]float64{0, 0, d}, 0)
				_, _ = c.Current(id)
				_ = c.Stats()
				_ = c.Snapshot()
				if i%50 == 0 {
					_ = c.ForceLevel(id, i%3)
				}
				if i%97 == 0 {
					_ = c.SetHysteresis(0.1, 0.05)
				}
				if i%131 == 0 {
					c.Reset()
				}
			}
		}(g)
	}
	wg.Wait()
}
