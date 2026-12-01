package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-12"
)

func standardCamera() impl.Camera {
	return impl.Camera{Position: [3]float64{0, 0, 0}, FOVY: math.Pi / 2, Viewport: 100}
}

func standardLods() []impl.LodLevel {
	return []impl.LodLevel{{Error: 0.01}, {Error: 0.1}, {Error: 1}}
}

func readyChoice(t *testing.T) *impl.LodChoice {
	t.Helper()
	c := impl.NewLodChoice(impl.LodConfig{})
	if err := c.SetLods(standardLods()); err != nil {
		t.Fatalf("set lods: %v", err)
	}
	if err := c.SetCamera(standardCamera()); err != nil {
		t.Fatalf("set camera: %v", err)
	}
	return c
}

func TestSetLodsRejectsOutOfOrder(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	if err := c.SetLods([]impl.LodLevel{{Error: 0.5}, {Error: 0.2}}); !errors.Is(err, impl.ErrInvalidLod) {
		t.Fatalf("descending errors: want ErrInvalidLod, got %v", err)
	}
	if err := c.SetLods([]impl.LodLevel{{Error: 0.1}, {Error: 0.1}}); err != nil {
		t.Fatalf("equal errors should be accepted, got %v", err)
	}
	if got := len(c.Lods()); got != 2 {
		t.Fatalf("levels after accepted set = %d, want 2", got)
	}
}

func TestSetLodsRejectsNegativeError(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	if err := c.SetLods([]impl.LodLevel{{Error: 0.1}, {Error: -0.2}}); !errors.Is(err, impl.ErrInvalidLod) {
		t.Fatalf("want ErrInvalidLod, got %v", err)
	}
}

func TestSetLodsRejectsEmpty(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	if err := c.SetLods(nil); !errors.Is(err, impl.ErrInvalidLod) {
		t.Fatalf("want ErrInvalidLod for empty list, got %v", err)
	}
}

func TestSetCameraValidation(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	bad := []impl.Camera{
		{Position: [3]float64{}, FOVY: 0, Viewport: 100},
		{Position: [3]float64{}, FOVY: math.Pi, Viewport: 100},
		{Position: [3]float64{}, FOVY: math.Pi / 3, Viewport: 0},
	}
	for i, cam := range bad {
		if err := c.SetCamera(cam); !errors.Is(err, impl.ErrInvalidCamera) {
			t.Fatalf("camera %d: want ErrInvalidCamera, got %v", i, err)
		}
	}
	good := impl.Camera{Position: [3]float64{1, 2, 3}, FOVY: math.Pi / 3, Viewport: 720}
	if err := c.SetCamera(good); err != nil {
		t.Fatalf("valid camera: %v", err)
	}
	if got := c.Camera(); got.Position != good.Position || got.Viewport != good.Viewport {
		t.Fatalf("camera = %+v, want %+v", got, good)
	}
}

func TestSelectRequiresCamera(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	if err := c.SetLods(standardLods()); err != nil {
		t.Fatalf("set lods: %v", err)
	}
	if _, err := c.Select("mesh", [3]float64{0, 0, 10}, 0); !errors.Is(err, impl.ErrInvalidCamera) {
		t.Fatalf("want ErrInvalidCamera, got %v", err)
	}
}

func TestSelectNearPicksFinest(t *testing.T) {
	c := readyChoice(t)
	level, err := c.Select("mesh", [3]float64{0, 0, 1}, 0)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if level != 0 {
		t.Fatalf("near select = %d, want 0", level)
	}
}

func TestSelectFarPicksCoarsest(t *testing.T) {
	c := readyChoice(t)
	level, err := c.Select("mesh", [3]float64{0, 0, 1000}, 0)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if level != 2 {
		t.Fatalf("far select = %d, want 2", level)
	}
}

func TestCurrentBeforeSelect(t *testing.T) {
	c := readyChoice(t)
	if _, ok := c.Current("mesh"); ok {
		t.Fatal("current level should be absent before the first select")
	}
}

func TestCurrentAfterSelect(t *testing.T) {
	c := readyChoice(t)
	if _, err := c.Select("mesh", [3]float64{0, 0, 1}, 0); err != nil {
		t.Fatalf("select: %v", err)
	}
	level, ok := c.Current("mesh")
	if !ok || level != 0 {
		t.Fatalf("current = %d ok=%v, want 0/true", level, ok)
	}
}

func TestForceLevelValidation(t *testing.T) {
	c := readyChoice(t)
	for _, bad := range []int{-1, 3, 9} {
		if err := c.ForceLevel("mesh", bad); !errors.Is(err, impl.ErrInvalidLevel) {
			t.Fatalf("level %d: want ErrInvalidLevel, got %v", bad, err)
		}
	}
	if err := c.ForceLevel("mesh", 1); err != nil {
		t.Fatalf("force level 1: %v", err)
	}
	if level, ok := c.Current("mesh"); !ok || level != 1 {
		t.Fatalf("current after force = %d ok=%v, want 1/true", level, ok)
	}
}

func TestHysteresisConfigAndGetter(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{UpBand: 0.2, DownBand: 0.05})
	up, down := c.Hysteresis()
	if up != 0.2 || down != 0.05 {
		t.Fatalf("hysteresis = %v/%v, want 0.2/0.05", up, down)
	}
	d := impl.NewLodChoice(impl.LodConfig{})
	up, down = d.Hysteresis()
	if up <= 0 || down <= 0 || up >= 1 || down >= 1 {
		t.Fatalf("default hysteresis = %v/%v, want positive bands below 1", up, down)
	}
	if up <= down {
		t.Fatalf("default bands = %v/%v, want the upward band wider", up, down)
	}
}

func TestSetHysteresisValidation(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	for _, tc := range [][2]float64{{-0.1, 0.03}, {0.1, -0.1}, {0.1, 1}, {1.5, 0.1}} {
		if err := c.SetHysteresis(tc[0], tc[1]); !errors.Is(err, impl.ErrInvalidHysteresis) {
			t.Fatalf("bands %v: want ErrInvalidHysteresis, got %v", tc, err)
		}
	}
	if err := c.SetHysteresis(0.25, 0.02); err != nil {
		t.Fatalf("valid bands: %v", err)
	}
	up, down := c.Hysteresis()
	if up != 0.25 || down != 0.02 {
		t.Fatalf("hysteresis = %v/%v, want 0.25/0.02", up, down)
	}
}

func TestStatsCountsSelects(t *testing.T) {
	c := readyChoice(t)
	for i := 0; i < 3; i++ {
		if _, err := c.Select(string(rune('a'+i)), [3]float64{0, 0, 1}, 0); err != nil {
			t.Fatalf("select %d: %v", i, err)
		}
	}
	if got := c.Stats().Selects; got != 3 {
		t.Fatalf("selects = %d, want 3", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := readyChoice(t)
	if _, err := c.Select("mesh", [3]float64{0, 0, 1}, 0); err != nil {
		t.Fatalf("select: %v", err)
	}
	snap := c.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	c.Reset()
	if _, ok := c.Current("mesh"); ok {
		t.Fatal("current should be cleared by reset")
	}
	if err := c.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	level, ok := c.Current("mesh")
	if !ok || level != 0 {
		t.Fatalf("current after restore = %d ok=%v, want 0/true", level, ok)
	}
	if len(c.Lods()) != 3 {
		t.Fatalf("levels after restore = %d, want 3", len(c.Lods()))
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	c := impl.NewLodChoice(impl.LodConfig{})
	snap := impl.LodSnapshot{Version: 7, Levels: standardLods(), Camera: standardCamera(), MaxErrorPixels: 1}
	if err := c.Restore(snap); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
	if got := len(c.Lods()); got != 0 {
		t.Fatalf("levels after rejected restore = %d, want 0", got)
	}
}
