package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch55-go-gfx-09"
)

func blendSpec(op, srcFactor, dstFactor string) impl.BlendSpec {
	return impl.BlendSpec{SrcFactor: srcFactor, DstFactor: dstFactor, Op: op, WriteMask: 0xF}
}

func closeTo(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}

func TestValidateUnknownFactor(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	spec := blendSpec("add", "src2_color", "one")
	if err := b.ValidateState(spec); !errors.Is(err, impl.ErrUnknownFactor) {
		t.Fatalf("want ErrUnknownFactor, got %v", err)
	}
}

func TestValidateUnknownOp(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	spec := blendSpec("mul", "one", "zero")
	if err := b.ValidateState(spec); !errors.Is(err, impl.ErrUnknownOp) {
		t.Fatalf("want ErrUnknownOp, got %v", err)
	}
}

func TestValidateEmptyMask(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	spec := blendSpec("add", "one", "zero")
	spec.WriteMask = 0
	if err := b.ValidateState(spec); !errors.Is(err, impl.ErrEmptyWriteMask) {
		t.Fatalf("want ErrEmptyWriteMask, got %v", err)
	}
}

func TestValidateAcceptsCommon(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	cases := []impl.BlendSpec{
		blendSpec("add", "one", "zero"),
		blendSpec("add", "one", "one_minus_src_alpha"),
		blendSpec("add", "src_alpha", "one"),
	}
	for i, spec := range cases {
		if err := b.ValidateState(spec); err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
	}
}

func TestBlendPixelAdd(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("add", "one", "one"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	out, err := b.BlendPixel(plan, impl.Pixel{R: 0.2, G: 0.2, B: 0.2, A: 1}, impl.Pixel{R: 0.5, G: 0.5, B: 0.5, A: 1})
	if err != nil {
		t.Fatalf("blend: %v", err)
	}
	if !closeTo(out.R, 0.7) || !closeTo(out.G, 0.7) {
		t.Fatalf("want 0.7 in R/G, got %+v", out)
	}
}

func TestBlendPixelSub(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("sub", "one", "one"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	out, err := b.BlendPixel(plan, impl.Pixel{R: 0.8, A: 1}, impl.Pixel{R: 0.5, A: 1})
	if err != nil {
		t.Fatalf("blend: %v", err)
	}
	if !closeTo(out.R, 0.3) {
		t.Fatalf("want 0.3, got %v", out.R)
	}
}

func TestBlendPixelRevSub(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("rev_sub", "one", "one"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	out, err := b.BlendPixel(plan, impl.Pixel{R: 0.5, A: 1}, impl.Pixel{R: 0.8, A: 1})
	if err != nil {
		t.Fatalf("blend: %v", err)
	}
	if !closeTo(out.R, 0.3) {
		t.Fatalf("want 0.3, got %v", out.R)
	}
}

func TestBlendPixelClamps(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("add", "one", "one"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	out, err := b.BlendPixel(plan, impl.Pixel{R: 0.9, A: 1}, impl.Pixel{R: 0.9, A: 1})
	if err != nil {
		t.Fatalf("blend: %v", err)
	}
	if out.R != 1 {
		t.Fatalf("want 1, got %v", out.R)
	}
}

func TestBlendPixelMin(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("min", "one", "one"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	out, err := b.BlendPixel(plan, impl.Pixel{R: 0.3, A: 1}, impl.Pixel{R: 0.7, A: 1})
	if err != nil {
		t.Fatalf("blend: %v", err)
	}
	if !closeTo(out.R, 0.3) {
		t.Fatalf("want 0.3, got %v", out.R)
	}
}

func TestResolveCachesPlan(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	spec := blendSpec("add", "one", "one_minus_src_alpha")
	first, err := b.ResolveBlend(spec)
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	second, err := b.ResolveBlend(spec)
	if err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if !b.PlanEqual(first, second) {
		t.Fatalf("want equal plans, got %+v and %+v", first, second)
	}
	stats := b.CacheStats()
	if stats.Size != 1 || stats.Hits != 1 {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}
}

func TestResolveDistinctSpecs(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	first, err := b.ResolveBlend(blendSpec("add", "one", "zero"))
	if err != nil {
		t.Fatalf("resolve add: %v", err)
	}
	second, err := b.ResolveBlend(blendSpec("sub", "one", "zero"))
	if err != nil {
		t.Fatalf("resolve sub: %v", err)
	}
	if b.PlanEqual(first, second) {
		t.Fatalf("want different plans, got %+v", first)
	}
	stats := b.CacheStats()
	if stats.Size != 2 || stats.Hits != 0 {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}
}

func TestCacheLimitEviction(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{CacheLimit: 2})
	for _, op := range []string{"add", "sub", "min"} {
		if _, err := b.ResolveBlend(blendSpec(op, "one", "zero")); err != nil {
			t.Fatalf("resolve %s: %v", op, err)
		}
	}
	stats := b.CacheStats()
	if stats.Size != 2 || stats.Evictions != 1 {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}
}

func TestBlendRectLengthMismatch(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("add", "one", "zero"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	src := []impl.Pixel{{R: 0.1, A: 1}, {R: 0.2, A: 1}}
	dst := []impl.Pixel{{R: 0.3, A: 1}}
	if _, err := b.BlendRect(plan, src, dst); !errors.Is(err, impl.ErrLengthMismatch) {
		t.Fatalf("want ErrLengthMismatch, got %v", err)
	}
}

func TestBlendRectApplies(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{})
	plan, err := b.ResolveBlend(blendSpec("add", "one", "zero"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	src := []impl.Pixel{{R: 0.1, G: 0.2, A: 1}, {R: 0.4, G: 0.5, A: 1}}
	dst := []impl.Pixel{{R: 0.9, G: 0.9, A: 1}, {R: 0.9, G: 0.9, A: 1}}
	out, err := b.BlendRect(plan, src, dst)
	if err != nil {
		t.Fatalf("blend rect: %v", err)
	}
	if len(out) != 2 || !closeTo(out[0].R, 0.1) || !closeTo(out[1].G, 0.5) {
		t.Fatalf("unexpected output: %+v", out)
	}
}

func TestSnapshotRestore(t *testing.T) {
	b := impl.NewBlendEquation(impl.BlendConfig{CacheLimit: 4})
	spec := blendSpec("add", "src_alpha", "one_minus_src_alpha")
	if _, err := b.ResolveBlend(spec); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	st, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewBlendEquation(impl.BlendConfig{})
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.CacheStats().Size; got != 1 {
		t.Fatalf("want cache size 1, got %d", got)
	}
	if _, err := restored.ResolveBlend(spec); err != nil {
		t.Fatalf("resolve after restore: %v", err)
	}
	if got := restored.CacheStats().Hits; got != 1 {
		t.Fatalf("want 1 hit, got %d", got)
	}
	if err := restored.Restore(impl.BlendState{Version: 2}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}
