package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-gfx-06"
)

func testConfig() impl.AnimConfig {
	return impl.AnimConfig{LoopMillis: 1000, ChannelMin: -10, ChannelMax: 10}
}

func testBase(bone string, at int64, x float64) impl.LayerSpec {
	return impl.LayerSpec{
		Kind: "base",
		Keys: []impl.BoneKey{{Bone: bone, Time: at, Value: impl.Channel{X: x}}},
	}
}

func TestSampleWithoutBaseReturnsNoBase(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if _, err := a.Sample(impl.Pose{}, 0); !errors.Is(err, impl.ErrNoBaseLayer) {
		t.Fatalf("want ErrNoBaseLayer, got %v", err)
	}
}

func TestAddLayerRejectsDuplicateName(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	spec := testBase("b1", 0, 1)
	if err := a.AddLayer("base", spec); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := a.AddLayer("base", spec); !errors.Is(err, impl.ErrDuplicateLayer) {
		t.Fatalf("want ErrDuplicateLayer, got %v", err)
	}
}

func TestAddAddLayerBeforeBaseFails(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	spec := impl.LayerSpec{Kind: "add", Op: "add", Weight: 0.5}
	if err := a.AddLayer("glow", spec); !errors.Is(err, impl.ErrNoBaseLayer) {
		t.Fatalf("want ErrNoBaseLayer, got %v", err)
	}
}

func TestSecondBaseRejected(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 1)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := a.AddLayer("base2", testBase("b1", 0, 2)); !errors.Is(err, impl.ErrDuplicateBase) {
		t.Fatalf("want ErrDuplicateBase, got %v", err)
	}
}

func TestInvalidKindRejected(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("mix", impl.LayerSpec{Kind: "mix"}); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("want ErrInvalidKind, got %v", err)
	}
	if err := a.AddLayer("base", testBase("b1", 0, 1)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	badOp := impl.LayerSpec{Kind: "add", Op: "blend", Weight: 0.5}
	if err := a.AddLayer("glow", badOp); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("want ErrInvalidKind for op, got %v", err)
	}
}

func TestSetWeightRejectsOutOfRange(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 1)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := a.AddLayer("glow", impl.LayerSpec{Kind: "add", Op: "add", Weight: 0.5}); err != nil {
		t.Fatalf("add glow: %v", err)
	}
	if err := a.SetWeight("glow", 1.5); !errors.Is(err, impl.ErrInvalidWeight) {
		t.Fatalf("want ErrInvalidWeight, got %v", err)
	}
	if err := a.SetWeight("ghost", 0.5); !errors.Is(err, impl.ErrUnknownLayer) {
		t.Fatalf("want ErrUnknownLayer, got %v", err)
	}
}

func TestSetMaskOnBaseRejected(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 1)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := a.SetMask("base", []string{"b1"}); !errors.Is(err, impl.ErrMaskOnBase) {
		t.Fatalf("want ErrMaskOnBase, got %v", err)
	}
}

func TestSampleAppliesOverrideWeight(t *testing.T) {
	cfg := testConfig()
	cfg.ChannelMax = 100
	a := impl.NewAnimLayer(cfg)
	if err := a.AddLayer("base", testBase("b1", 0, 10)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	over := impl.LayerSpec{
		Kind:   "add",
		Op:     "override",
		Weight: 0.5,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 20}}},
	}
	if err := a.AddLayer("over", over); err != nil {
		t.Fatalf("add over: %v", err)
	}
	if err := a.SetMask("over", []string{"b1"}); err != nil {
		t.Fatalf("set mask: %v", err)
	}
	pose, err := a.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	if got := pose["b1"].X; got != 15 {
		t.Fatalf("want 15, got %v", got)
	}
}

func TestSampleAddsWeightedDelta(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 4)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	add := impl.LayerSpec{
		Kind:   "add",
		Op:     "add",
		Weight: 0.5,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 6}}},
	}
	if err := a.AddLayer("delta", add); err != nil {
		t.Fatalf("add delta: %v", err)
	}
	if err := a.SetMask("delta", []string{"b1"}); err != nil {
		t.Fatalf("set mask: %v", err)
	}
	pose, err := a.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	if got := pose["b1"].X; got != 7 {
		t.Fatalf("want 7, got %v", got)
	}
}

func TestSampleClampsToChannelMax(t *testing.T) {
	cfg := testConfig()
	cfg.ChannelMax = 12
	a := impl.NewAnimLayer(cfg)
	if err := a.AddLayer("base", testBase("b1", 0, 10)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	add := impl.LayerSpec{
		Kind:   "add",
		Op:     "add",
		Weight: 1,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 6}}},
	}
	if err := a.AddLayer("delta", add); err != nil {
		t.Fatalf("add delta: %v", err)
	}
	if err := a.SetMask("delta", []string{"b1"}); err != nil {
		t.Fatalf("set mask: %v", err)
	}
	pose, err := a.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	if got := pose["b1"].X; got != 12 {
		t.Fatalf("want 12, got %v", got)
	}
}

func TestSampleRejectsNegativeTime(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 1)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if _, err := a.Sample(impl.Pose{}, -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestLayerOrderAffectsResult(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 0)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	first := impl.LayerSpec{
		Kind:   "add",
		Op:     "override",
		Weight: 1,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 100}}},
	}
	second := impl.LayerSpec{
		Kind:   "add",
		Op:     "override",
		Weight: 1,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 7}}},
	}
	if err := a.AddLayer("first", first); err != nil {
		t.Fatalf("add first: %v", err)
	}
	if err := a.AddLayer("second", second); err != nil {
		t.Fatalf("add second: %v", err)
	}
	if err := a.SetMask("first", []string{"b1"}); err != nil {
		t.Fatalf("mask first: %v", err)
	}
	if err := a.SetMask("second", []string{"b1"}); err != nil {
		t.Fatalf("mask second: %v", err)
	}
	pose, err := a.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	if got := pose["b1"].X; got != 7 {
		t.Fatalf("want 7, got %v", got)
	}
}

func TestBasePoseReturnsBaseOnly(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	base := impl.LayerSpec{
		Kind: "base",
		Keys: []impl.BoneKey{
			{Bone: "b1", Time: 0, Value: impl.Channel{X: 10}},
			{Bone: "b2", Time: 0, Value: impl.Channel{X: 3}},
		},
	}
	if err := a.AddLayer("base", base); err != nil {
		t.Fatalf("add base: %v", err)
	}
	add := impl.LayerSpec{
		Kind:   "add",
		Op:     "override",
		Weight: 1,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 99}}},
	}
	if err := a.AddLayer("over", add); err != nil {
		t.Fatalf("add over: %v", err)
	}
	if err := a.SetMask("over", []string{"b1"}); err != nil {
		t.Fatalf("set mask: %v", err)
	}
	pose := a.BasePose()
	if pose["b1"].X != 10 || pose["b2"].X != 3 {
		t.Fatalf("want b1=10 b2=3, got %v", pose)
	}
}

func TestRemoveLayerRules(t *testing.T) {
	a := impl.NewAnimLayer(testConfig())
	if err := a.AddLayer("base", testBase("b1", 0, 10)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	if err := a.AddLayer("glow", impl.LayerSpec{Kind: "add", Op: "add", Weight: 0.5}); err != nil {
		t.Fatalf("add glow: %v", err)
	}
	if err := a.RemoveLayer("ghost"); !errors.Is(err, impl.ErrUnknownLayer) {
		t.Fatalf("want ErrUnknownLayer, got %v", err)
	}
	if err := a.RemoveLayer("base"); !errors.Is(err, impl.ErrBaseRequired) {
		t.Fatalf("want ErrBaseRequired, got %v", err)
	}
	if err := a.RemoveLayer("glow"); err != nil {
		t.Fatalf("remove glow: %v", err)
	}
	pose, err := a.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	if got := pose["b1"].X; got != 10 {
		t.Fatalf("want 10, got %v", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	cfg := testConfig()
	cfg.ChannelMax = 100
	a := impl.NewAnimLayer(cfg)
	if err := a.AddLayer("base", testBase("b1", 0, 10)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	over := impl.LayerSpec{
		Kind:   "add",
		Op:     "override",
		Weight: 0.25,
		Keys:   []impl.BoneKey{{Bone: "b1", Time: 0, Value: impl.Channel{X: 20}}},
	}
	if err := a.AddLayer("over", over); err != nil {
		t.Fatalf("add over: %v", err)
	}
	if err := a.SetMask("over", []string{"b1"}); err != nil {
		t.Fatalf("set mask: %v", err)
	}
	before, err := a.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample before: %v", err)
	}
	st, err := a.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewAnimLayer(cfg)
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	after, err := restored.Sample(impl.Pose{}, 0)
	if err != nil {
		t.Fatalf("sample after: %v", err)
	}
	if before["b1"].X != after["b1"].X {
		t.Fatalf("want %v, got %v", before["b1"].X, after["b1"].X)
	}
	if err := restored.Restore(impl.AnimState{Version: 2}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}
