package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch55-go-gfx-14"
)

func near(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func paletteWithBones(t *testing.T, cfg impl.PaletteConfig) *impl.BonePalette {
	t.Helper()
	p := impl.NewBonePalette(cfg)
	if err := p.SetBones([]impl.Bone{{ID: "A"}, {ID: "B"}, {ID: "C"}}); err != nil {
		t.Fatalf("set bones: %v", err)
	}
	return p
}

func TestSetBonesValidation(t *testing.T) {
	p := impl.NewBonePalette(impl.PaletteConfig{})
	if err := p.SetBones(nil); !errors.Is(err, impl.ErrInvalidBone) {
		t.Fatalf("empty table: want ErrInvalidBone, got %v", err)
	}
	if err := p.SetBones([]impl.Bone{{ID: ""}}); !errors.Is(err, impl.ErrInvalidBone) {
		t.Fatalf("empty id: want ErrInvalidBone, got %v", err)
	}
	if err := p.SetBones([]impl.Bone{{ID: "A"}, {ID: "A"}}); !errors.Is(err, impl.ErrDuplicateBone) {
		t.Fatalf("duplicate id: want ErrDuplicateBone, got %v", err)
	}
	if err := p.SetBones([]impl.Bone{{ID: "A"}, {ID: "B"}, {ID: "C"}}); err != nil {
		t.Fatalf("valid table: %v", err)
	}
	if got := p.Bones(); !reflect.DeepEqual(got, []string{"A", "B", "C"}) {
		t.Fatalf("bones = %v, want [A B C]", got)
	}
}

func TestSetInfluencesValidatesVertexID(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	if err := p.SetInfluences("", []impl.Influence{{Bone: "A", Weight: 1}}); !errors.Is(err, impl.ErrInvalidVertex) {
		t.Fatalf("want ErrInvalidVertex, got %v", err)
	}
}

func TestSetInfluencesRejectsUnknownBone(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	if err := p.SetInfluences("v", []impl.Influence{{Bone: "Z", Weight: 1}}); !errors.Is(err, impl.ErrUnknownBone) {
		t.Fatalf("want ErrUnknownBone, got %v", err)
	}
}

func TestSetInfluencesRejectsNegativeWeight(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	if err := p.SetInfluences("v", []impl.Influence{{Bone: "A", Weight: -0.1}}); !errors.Is(err, impl.ErrInvalidWeight) {
		t.Fatalf("want ErrInvalidWeight, got %v", err)
	}
}

func TestSetInfluencesRejectsDuplicateBone(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	err := p.SetInfluences("v", []impl.Influence{{Bone: "A", Weight: 0.5}, {Bone: "A", Weight: 0.5}})
	if !errors.Is(err, impl.ErrDuplicateInfluence) {
		t.Fatalf("want ErrDuplicateInfluence, got %v", err)
	}
}

func TestPackWithExactlyMaxInfluences(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{MaxInfluences: 3})
	if err := p.SetInfluences("v", []impl.Influence{
		{Bone: "A", Weight: 0.5},
		{Bone: "B", Weight: 0.3},
		{Bone: "C", Weight: 0.2},
	}); err != nil {
		t.Fatalf("set influences: %v", err)
	}
	if err := p.Pack("v"); err != nil {
		t.Fatalf("pack: %v", err)
	}
	if err := p.FrameCommit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	got, ok := p.Packed("v")
	if !ok {
		t.Fatal("packed record missing after commit")
	}
	if !reflect.DeepEqual(got.Bones, []string{"A", "B", "C"}) {
		t.Fatalf("bones = %v, want [A B C]", got.Bones)
	}
	want := []float64{0.5, 0.3, 0.2}
	for i, w := range want {
		if !near(got.Weights[i], w) {
			t.Fatalf("weight %d = %v, want %v", i, got.Weights[i], w)
		}
	}
}

func TestPackWithFewerInfluences(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{MaxInfluences: 4})
	if err := p.SetInfluences("v", []impl.Influence{
		{Bone: "A", Weight: 0.7},
		{Bone: "B", Weight: 0.3},
	}); err != nil {
		t.Fatalf("set influences: %v", err)
	}
	if err := p.Pack("v"); err != nil {
		t.Fatalf("pack: %v", err)
	}
	if err := p.FrameCommit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	got, ok := p.Packed("v")
	if !ok {
		t.Fatal("packed record missing")
	}
	if len(got.Bones) != 2 || len(got.Weights) != 2 {
		t.Fatalf("record = %+v, want two influences", got)
	}
	if !near(got.Weights[0], 0.7) || !near(got.Weights[1], 0.3) {
		t.Fatalf("weights = %v, want [0.7 0.3]", got.Weights)
	}
}

func TestPackRequiresInfluences(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	if err := p.Pack("ghost"); !errors.Is(err, impl.ErrNoInfluences) {
		t.Fatalf("want ErrNoInfluences, got %v", err)
	}
}

func TestConfigDefaults(t *testing.T) {
	p := impl.NewBonePalette(impl.PaletteConfig{})
	cfg := p.Config()
	if cfg.MaxInfluences != 4 || cfg.Stride != 12 || cfg.Capacity != 1024 {
		t.Fatalf("config = %+v, want 4/12/1024", cfg)
	}
	q := impl.NewBonePalette(impl.PaletteConfig{MaxInfluences: 2, Stride: 8, Capacity: 16})
	if got := q.Config(); got.MaxInfluences != 2 || got.Stride != 8 || got.Capacity != 16 {
		t.Fatalf("explicit config = %+v, want 2/8/16", got)
	}
}

func TestFrameCommitMakesSlotsVisible(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{MaxInfluences: 2})
	if err := p.SetInfluences("v", []impl.Influence{{Bone: "A", Weight: 0.6}, {Bone: "B", Weight: 0.4}}); err != nil {
		t.Fatalf("set influences: %v", err)
	}
	if err := p.Pack("v"); err != nil {
		t.Fatalf("pack: %v", err)
	}
	if err := p.FrameCommit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	slot, err := p.PaletteIndex("v")
	if err != nil {
		t.Fatalf("palette index: %v", err)
	}
	if slot != 0 {
		t.Fatalf("slot = %d, want 0", slot)
	}
	if got := p.Frame(); got != 1 {
		t.Fatalf("frame = %d, want 1", got)
	}
}

func TestPaletteIndexUnknownVertex(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	if _, err := p.PaletteIndex("never"); !errors.Is(err, impl.ErrUnknownVertex) {
		t.Fatalf("want ErrUnknownVertex, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{MaxInfluences: 2})
	for _, id := range []string{"v1", "v2"} {
		if err := p.SetInfluences(id, []impl.Influence{{Bone: "A", Weight: 0.5}, {Bone: "B", Weight: 0.5}}); err != nil {
			t.Fatalf("set influences %s: %v", id, err)
		}
		if err := p.Pack(id); err != nil {
			t.Fatalf("pack %s: %v", id, err)
		}
	}
	if err := p.FrameCommit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	st := p.Stats()
	if st.Vertices != 2 || st.Packed != 2 || st.Commits != 1 || st.Frame != 1 {
		t.Fatalf("stats = %+v, want vertices 2 packed 2 commits 1 frame 1", st)
	}
}

func TestSnapshotRestore(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{MaxInfluences: 2})
	if err := p.SetInfluences("v", []impl.Influence{{Bone: "A", Weight: 0.6}, {Bone: "B", Weight: 0.4}}); err != nil {
		t.Fatalf("set influences: %v", err)
	}
	if err := p.Pack("v"); err != nil {
		t.Fatalf("pack: %v", err)
	}
	if err := p.FrameCommit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	snap := p.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	p.Reset()
	if _, ok := p.Packed("v"); ok {
		t.Fatal("reset should clear packed records")
	}
	if err := p.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	slot, err := p.PaletteIndex("v")
	if err != nil || slot != 0 {
		t.Fatalf("slot after restore = %d err=%v, want 0", slot, err)
	}
	if got := p.Frame(); got != 1 {
		t.Fatalf("frame after restore = %d, want 1", got)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	p := impl.NewBonePalette(impl.PaletteConfig{})
	snap := impl.PaletteSnapshot{Version: 3, Config: impl.PaletteConfig{MaxInfluences: 2, Stride: 12, Capacity: 8}, Bones: []string{"A"}}
	if err := p.Restore(snap); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
	if got := len(p.Bones()); got != 0 {
		t.Fatalf("bones after rejected restore = %d, want 0", got)
	}
}

func TestNormalizeSumsToOne(t *testing.T) {
	p := paletteWithBones(t, impl.PaletteConfig{})
	got, err := p.Normalize([]impl.Influence{{Bone: "A", Weight: 0.4}, {Bone: "B", Weight: 0.6}})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("normalize returned %d influences, want 2", len(got))
	}
	if got[0].Bone != "B" || !near(got[0].Weight, 0.6) {
		t.Fatalf("first = %+v, want B with 0.6", got[0])
	}
	if got[1].Bone != "A" || !near(got[1].Weight, 0.4) {
		t.Fatalf("second = %+v, want A with 0.4", got[1])
	}
	sum := got[0].Weight + got[1].Weight
	if !near(sum, 1) {
		t.Fatalf("normalized sum = %v, want 1", sum)
	}
}
