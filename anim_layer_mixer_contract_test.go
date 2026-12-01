package task

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func gfx06Cfg() AnimConfig {
	return AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100}
}

func gfx06BaseBone(bone string, at int64, x float64) LayerSpec {
	return LayerSpec{
		Kind: "base",
		Keys: []BoneKey{{Bone: bone, Time: at, Value: Channel{X: x}}},
	}
}

func TestGfx06InvalidConfigReturnsInvalidInput(t *testing.T) {
	badConfigs := []AnimConfig{
		{LoopMillis: 0, ChannelMin: -10, ChannelMax: 10},
		{LoopMillis: -1, ChannelMin: -10, ChannelMax: 10},
		{LoopMillis: 1000, ChannelMin: 10, ChannelMax: 10},
		{LoopMillis: 1000, ChannelMin: 10, ChannelMax: 0},
	}
	for i, cfg := range badConfigs {
		a := NewAnimLayer(cfg)
		pose, err := a.Sample(Pose{}, 0)
		if !errors.Is(err, ErrInvalidInput) || pose != nil {
			t.Fatalf("cfg %d: Sample want ErrInvalidInput + nil pose, got pose=%v err=%v", i, pose, err)
		}
		state, err := a.Snapshot()
		if !errors.Is(err, ErrInvalidInput) || !reflect.DeepEqual(state, AnimState{}) {
			t.Fatalf("cfg %d: Snapshot want ErrInvalidInput + zero state, got %+v err=%v", i, state, err)
		}
	}
}

func TestGfx06KeyframeValidationMatrix(t *testing.T) {
	a := NewAnimLayer(gfx06Cfg())
	if err := a.AddLayer("base", gfx06BaseBone("b", 0, 1)); err != nil {
		t.Fatalf("add base: %v", err)
	}
	bad := [][]BoneKey{
		{{Bone: "b", Time: 10, Value: Channel{}}, {Bone: "b", Time: 10, Value: Channel{}}},
		{{Bone: "b", Time: 400}, {Bone: "b", Time: 100}},
		{{Bone: "b", Time: 1001}},
		{{Bone: "b", Time: -1}},
	}
	for i, keys := range bad {
		err := a.AddLayer("bad", LayerSpec{Kind: "add", Op: "add", Weight: 1, Keys: keys})
		if !errors.Is(err, ErrBadKeyframes) {
			t.Fatalf("bad key set %d: want ErrBadKeyframes, got %v", i, err)
		}
	}
	// 闭区间边界 t=0 与 t=LoopMillis 合法。
	if err := a.AddLayer("edge", LayerSpec{
		Kind: "add", Op: "add", Weight: 1,
		Keys: []BoneKey{{Bone: "b", Time: 0}, {Bone: "b", Time: 1000}},
	}); err != nil {
		t.Fatalf("boundary keyframes should be accepted: %v", err)
	}
}

func TestGfx06MaskDedupOrderAndEmpty(t *testing.T) {
	a := NewAnimLayer(gfx06Cfg())
	if err := a.AddLayer("base", gfx06BaseBone("b1", 0, 10)); err != nil {
		t.Fatal(err)
	}
	if err := a.AddLayer("hit", LayerSpec{
		Kind: "add", Op: "add", Weight: 1,
		Keys: []BoneKey{{Bone: "b1", Time: 0, Value: Channel{X: 5}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetMask("hit", []string{"b2", "b3", "b2"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	wantMask := []string{"b2", "b3"}
	if got := st.Layers[1].Mask; !reflect.DeepEqual(got, wantMask) {
		t.Fatalf("mask dedup order want %v got %v", wantMask, got)
	}
	// 掩码只含 b2/b3，层内只有 b1 键轨，因此 b1 属于掩码外骨骼，保持基础值。
	pose, err := a.Sample(Pose{}, 0)
	if err != nil || pose["b1"].X != 10 {
		t.Fatalf("masked-out bone want 10, got %v err=%v", pose["b1"], err)
	}
	if err := a.SetMask("hit", []string{}); err != nil {
		t.Fatal(err)
	}
	emptyPose, err := a.Sample(Pose{}, 0)
	if err != nil || emptyPose["b1"].X != 10 {
		t.Fatalf("empty mask should silence layer, got %v err=%v", emptyPose["b1"], err)
	}
}

func TestGfx06LoopWrapInterpolationGolden(t *testing.T) {
	a := NewAnimLayer(gfx06Cfg())
	if err := a.AddLayer("base", LayerSpec{Kind: "base", Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: 0, Y: 0, Z: 0, W: 1}},
		{Bone: "LeftArm", Time: 400, Value: Channel{X: 8, Y: -4, Z: 2, W: 1}},
	}}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		now                        int64
		wantX, wantY, wantZ, wantW float64
	}{
		{700, 4, -2, 1, 1},
		{850, 2, -1, 0.5, 1},
		{950, 0.6666666666666666, -0.3333333333333333, 0.16666666666666666, 1},
	}
	for _, tc := range cases {
		pose, err := a.Sample(Pose{}, tc.now)
		if err != nil {
			t.Fatalf("now=%d: %v", tc.now, err)
		}
		got := pose["LeftArm"]
		if !gfx06Approx(got.X, tc.wantX) || !gfx06Approx(got.Y, tc.wantY) ||
			!gfx06Approx(got.Z, tc.wantZ) || !gfx06Approx(got.W, tc.wantW) {
			t.Fatalf("now=%d want %+v got %+v", tc.now,
				Channel{X: tc.wantX, Y: tc.wantY, Z: tc.wantZ, W: tc.wantW}, got)
		}
	}
	end, err := a.Sample(Pose{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	zero, err := a.Sample(Pose{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	first := Channel{X: 0, Y: 0, Z: 0, W: 1}
	if end["LeftArm"] != first || zero["LeftArm"] != first {
		t.Fatalf("loop point must return first key exactly: end=%+v zero=%+v", end["LeftArm"], zero["LeftArm"])
	}

	torso := NewAnimLayer(gfx06Cfg())
	if err := torso.AddLayer("base", LayerSpec{Kind: "base", Keys: []BoneKey{
		{Bone: "Torso", Time: 100, Value: Channel{X: 0}},
		{Bone: "Torso", Time: 600, Value: Channel{X: 10}},
	}}); err != nil {
		t.Fatal(err)
	}
	for now, want := range map[int64]float64{0: 2, 50: 1, 100: 0, 800: 6} {
		pose, err := torso.Sample(Pose{}, now)
		if err != nil {
			t.Fatal(err)
		}
		if pose["Torso"].X != want {
			t.Fatalf("Torso wrap t=%d want X=%v got %v", now, want, pose["Torso"].X)
		}
	}
}

func TestGfx06SingleClampAfterAllLayers(t *testing.T) {
	cfg := AnimConfig{LoopMillis: 1000, ChannelMin: -10, ChannelMax: 10}
	a := NewAnimLayer(cfg)
	if err := a.AddLayer("base", LayerSpec{Kind: "base", Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: 9, Y: -9, Z: 9, W: -9}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.AddLayer("add_1", LayerSpec{Kind: "add", Op: "add", Weight: 1, Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: 6, Y: -6, Z: 6, W: -6}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetMask("add_1", []string{"LeftArm"}); err != nil {
		t.Fatal(err)
	}
	if err := a.AddLayer("add_2", LayerSpec{Kind: "add", Op: "add", Weight: 1, Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: -6, Y: 6, Z: -12, W: 12}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetMask("add_2", []string{"LeftArm"}); err != nil {
		t.Fatal(err)
	}
	pose, err := a.Sample(Pose{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := Channel{X: 9, Y: -9, Z: 3, W: -3}
	if pose["LeftArm"] != want {
		t.Fatalf("unified clamp path want %+v got %+v (per-layer clamp would give {4,-4,-2,2})", want, pose["LeftArm"])
	}
}

func TestGfx06SnapshotJSONRoundTripAndOrder(t *testing.T) {
	cfg := AnimConfig{LoopMillis: 1000, ChannelMin: -100, ChannelMax: 100}
	a := NewAnimLayer(cfg)
	mustGfx06Add(t, a, "base_run", LayerSpec{Kind: "base", Weight: 1, Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: 1, Y: 2, Z: 3, W: 1}},
		{Bone: "Chest", Time: 0, Value: Channel{X: 0, Y: 1, Z: 0, W: 1}},
	}})
	mustGfx06Add(t, a, "hit_a", LayerSpec{Kind: "add", Op: "add", Weight: 0.3, Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: 2}},
		{Bone: "Chest", Time: 0, Value: Channel{X: 1, Y: 1}},
	}})
	if err := a.SetMask("hit_a", []string{"LeftArm", "LeftArm", "Chest"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetWeight("hit_a", 0.9); err != nil {
		t.Fatal(err)
	}
	mustGfx06Add(t, a, "hit_b", LayerSpec{Kind: "add", Op: "override", Weight: 0.6, Keys: []BoneKey{
		{Bone: "LeftArm", Time: 0, Value: Channel{X: 20, W: 1}},
	}})
	if err := a.SetMask("hit_b", []string{"LeftArm"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetWeight("hit_b", 0.25); err != nil {
		t.Fatal(err)
	}

	bind := Pose{"BindBone": Channel{X: 2, Y: 3, Z: 4, W: 1}}
	before, err := a.Sample(bind, 0)
	if err != nil {
		t.Fatal(err)
	}
	st, err := a.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"base_run", "hit_a", "hit_b"}
	if len(st.Layers) != len(wantOrder) {
		t.Fatalf("layers len want %d got %d", len(wantOrder), len(st.Layers))
	}
	for i, name := range wantOrder {
		if st.Layers[i].Name != name {
			t.Fatalf("order[%d] want %s got %s", i, name, st.Layers[i].Name)
		}
	}
	if st.Layers[1].Weight != 0.9 || !reflect.DeepEqual(st.Layers[1].Mask, []string{"LeftArm", "Chest"}) {
		t.Fatalf("hit_a snapshot wrong: %+v", st.Layers[1])
	}
	if st.Layers[2].Weight != 0.25 || st.Layers[2].Spec.Op != "override" {
		t.Fatalf("hit_b snapshot wrong: %+v", st.Layers[2])
	}

	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var viaJSON AnimState
	if err := json.Unmarshal(data, &viaJSON); err != nil {
		t.Fatal(err)
	}
	restored := NewAnimLayer(cfg)
	if err := restored.Restore(viaJSON); err != nil {
		t.Fatalf("restore JSON state: %v", err)
	}
	after, err := restored.Sample(bind, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("JSON round-trip pose mismatch:\nbefore=%+v\nafter=%+v", before, after)
	}
	reSnapshot, err := restored.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for i := range st.Layers {
		if reSnapshot.Layers[i].Name != st.Layers[i].Name ||
			reSnapshot.Layers[i].Weight != st.Layers[i].Weight ||
			!reflect.DeepEqual(reSnapshot.Layers[i].Mask, st.Layers[i].Mask) {
			t.Fatalf("restored layer[%d] mismatch: %+v vs %+v", i, reSnapshot.Layers[i], st.Layers[i])
		}
	}

	if err := restored.Restore(AnimState{Version: 2}); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("v2 restore want ErrInvalidState got %v", err)
	}
	afterGuard, err := restored.Sample(bind, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterGuard, after) {
		t.Fatal("rejected restore must leave instance unchanged")
	}
}

func TestGfx06StatsCounts(t *testing.T) {
	a := NewAnimLayer(gfx06Cfg())
	if st := a.Stats(); st.Layers != 0 || st.Samples != 0 || st.Bones != 0 {
		t.Fatalf("empty stats want zeros got %+v", st)
	}
	mustGfx06Add(t, a, "base", LayerSpec{Kind: "base", Keys: []BoneKey{
		{Bone: "b1", Time: 0}, {Bone: "b2", Time: 0}, {Bone: "b1", Time: 100},
	}})
	mustGfx06Add(t, a, "add", LayerSpec{Kind: "add", Op: "add", Weight: 0.5})
	if _, err := a.Sample(Pose{}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Sample(Pose{}, 10); err != nil {
		t.Fatal(err)
	}
	st := a.Stats()
	if st.Layers != 2 || st.Samples != 2 || st.Bones != 2 {
		t.Fatalf("stats want {Layers:2 Samples:2 Bones:2} got %+v", st)
	}
}

func TestGfx06ConcurrentAccessIsSerialized(t *testing.T) {
	a := NewAnimLayer(gfx06Cfg())
	mustGfx06Add(t, a, "base", gfx06BaseBone("b1", 0, 1))
	mustGfx06Add(t, a, "glow", LayerSpec{Kind: "add", Op: "add", Weight: 0.5, Keys: []BoneKey{
		{Bone: "b1", Time: 0, Value: Channel{X: 2}},
	}})
	var samples int64
	var errors int64
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for round := 0; round < 100; round++ {
				if _, err := a.Sample(Pose{}, int64((id*100+round)%1000)); err != nil {
					atomic.AddInt64(&errors, 1)
				} else {
					atomic.AddInt64(&samples, 1)
				}
				if round%4 == 0 {
					if err := a.SetWeight("glow", float64(round%3)*0.25); err != nil {
						atomic.AddInt64(&errors, 1)
					}
				}
				if round%6 == 0 {
					_ = a.Stats()
				}
				if round%9 == 0 {
					if _, err := a.Snapshot(); err != nil {
						atomic.AddInt64(&errors, 1)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	if errors != 0 || samples != 800 {
		t.Fatalf("concurrency samples=%d errors=%d", samples, errors)
	}
	if st := a.Stats(); st.Samples != 800 || st.Layers != 2 {
		t.Fatalf("post-stress stats %+v", st)
	}
}

func mustGfx06Add(t *testing.T, a *AnimLayer, name string, spec LayerSpec) {
	t.Helper()
	if err := a.AddLayer(name, spec); err != nil {
		t.Fatalf("AddLayer(%s): %v", name, err)
	}
}

func gfx06Approx(got, want float64) bool {
	return math.Abs(got-want) <= 1e-12
}
