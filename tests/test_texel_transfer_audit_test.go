package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-gfx-13"
)

func rgba8() impl.TexelFormat {
	return impl.TexelFormat{Name: "rgba8", BlockW: 1, BlockH: 1, BytesPerBlock: 4}
}

func bc1() impl.TexelFormat {
	return impl.TexelFormat{Name: "bc1", BlockW: 4, BlockH: 4, BytesPerBlock: 8}
}

func newTransfer(t *testing.T) *impl.TexelTransfer {
	t.Helper()
	tr := impl.NewTexelTransfer()
	if tr == nil {
		t.Fatal("new transfer returned nil")
	}
	return tr
}

func mustAdd(t *testing.T, tr *impl.TexelTransfer, desc impl.TextureDesc) {
	t.Helper()
	if err := tr.AddTexture(desc); err != nil {
		t.Fatalf("add texture %s: %v", desc.ID, err)
	}
}

func TestAddTextureValidatesDescription(t *testing.T) {
	tr := newTransfer(t)
	if err := tr.AddTexture(impl.TextureDesc{ID: "zero", Format: rgba8(), Width: 0, Height: 16}); !errors.Is(err, impl.ErrInvalidDesc) {
		t.Fatalf("zero width: want ErrInvalidDesc, got %v", err)
	}
	if err := tr.AddTexture(impl.TextureDesc{ID: "cube", Format: rgba8(), Width: 16, Height: 16, Cube: true, Layers: 4}); !errors.Is(err, impl.ErrInvalidDesc) {
		t.Fatalf("cube with 4 layers: want ErrInvalidDesc, got %v", err)
	}
	mustAdd(t, tr, impl.TextureDesc{ID: "ok", Format: rgba8(), Width: 16, Height: 16})
	if _, ok := tr.Texture("ok"); !ok {
		t.Fatal("registered texture should be found")
	}
}

func TestLevelSizeHalvesAndClampsToOne(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: rgba8(), Width: 64, Height: 64, Depth: 8})
	cases := []struct {
		mip     int
		w, h, d int
	}{
		{0, 64, 64, 8},
		{2, 16, 16, 2},
		{6, 1, 1, 1},
	}
	for _, c := range cases {
		w, h, d, err := tr.LevelSize("t", c.mip)
		if err != nil {
			t.Fatalf("mip %d: %v", c.mip, err)
		}
		if w != c.w || h != c.h || d != c.d {
			t.Fatalf("mip %d: want %dx%dx%d, got %dx%dx%d", c.mip, c.w, c.h, c.d, w, h, d)
		}
	}
}

func TestLevelSizeRejectsMipBeyondChain(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: rgba8(), Width: 64, Height: 64})
	if _, _, _, err := tr.LevelSize("t", 7); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("want ErrSubresourceRange, got %v", err)
	}
}

func TestSpanBlocksAndBytesForPlainFormat(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: rgba8(), Width: 256, Height: 256})
	span := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 64, H: 32}
	blocks, err := tr.SpanBlocks(span)
	if err != nil {
		t.Fatalf("span blocks: %v", err)
	}
	if blocks != 2048 {
		t.Fatalf("want 2048 blocks, got %d", blocks)
	}
	bytes, err := tr.SpanBytes(span)
	if err != nil {
		t.Fatalf("span bytes: %v", err)
	}
	if bytes != 8192 {
		t.Fatalf("want 8192 bytes, got %d", bytes)
	}
}

func TestSpanRejectsEmptyExtent(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: rgba8(), Width: 256, Height: 256})
	zeroWidth := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, H: 8}
	if err := tr.ValidateSpan(zeroWidth); !errors.Is(err, impl.ErrEmptyExtent) {
		t.Fatalf("zero width: want ErrEmptyExtent, got %v", err)
	}
	zeroHeight := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 8}
	if err := tr.ValidateSpan(zeroHeight); !errors.Is(err, impl.ErrEmptyExtent) {
		t.Fatalf("zero height: want ErrEmptyExtent, got %v", err)
	}
}

func TestSpanRejectsMisalignedOffset(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: bc1(), Width: 64, Height: 64})
	span := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Mip: 4, Aspect: impl.AspectColor}, X: 2, W: 2, H: 2}
	if err := tr.ValidateSpan(span); !errors.Is(err, impl.ErrMisalignedOffset) {
		t.Fatalf("want ErrMisalignedOffset, got %v", err)
	}
}

func TestSpanRejectsPartialBlockExtent(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: bc1(), Width: 64, Height: 64})
	span := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Mip: 4, Aspect: impl.AspectColor}, W: 2, H: 2}
	if err := tr.ValidateSpan(span); !errors.Is(err, impl.ErrMisalignedExtent) {
		t.Fatalf("want ErrMisalignedExtent, got %v", err)
	}
}

func TestSpanRejectsOutOfBounds(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: rgba8(), Width: 256, Height: 256})
	span := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, X: 250, W: 10, H: 10}
	if err := tr.ValidateSpan(span); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("want ErrOutOfBounds, got %v", err)
	}
	wide := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 300, H: 1}
	if err := tr.ValidateSpan(wide); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("wide span: want ErrOutOfBounds, got %v", err)
	}
}

func TestSpanRejectsLayerOutOfRange(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "arr", Format: rgba8(), Width: 32, Height: 32, Layers: 2})
	span := impl.TexelSpan{Texture: "arr", Sub: impl.TexelSubresource{Layer: 2, Aspect: impl.AspectColor}, W: 4, H: 4}
	if err := tr.ValidateSpan(span); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("want ErrSubresourceRange, got %v", err)
	}
}

func TestSpanRejectsDepthSliceOutOfRange(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "flat", Format: rgba8(), Width: 32, Height: 32})
	span := impl.TexelSpan{Texture: "flat", Sub: impl.TexelSubresource{Depth: 1, Aspect: impl.AspectColor}, W: 4, H: 4}
	if err := tr.ValidateSpan(span); !errors.Is(err, impl.ErrSubresourceRange) {
		t.Fatalf("want ErrSubresourceRange, got %v", err)
	}
}

func TestSpanCountsWholeBlockCopy(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "t", Format: bc1(), Width: 64, Height: 64})
	full := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Mip: 4, Aspect: impl.AspectColor}, W: 4, H: 4}
	blocks, err := tr.SpanBlocks(full)
	if err != nil || blocks != 1 {
		t.Fatalf("mip4 full block: want 1 block, got %d err=%v", blocks, err)
	}
	bytes, err := tr.SpanBytes(full)
	if err != nil || bytes != 8 {
		t.Fatalf("mip4 full block: want 8 bytes, got %d err=%v", bytes, err)
	}
	bigger := impl.TexelSpan{Texture: "t", Sub: impl.TexelSubresource{Mip: 3, Aspect: impl.AspectColor}, W: 8, H: 8}
	blocks, err = tr.SpanBlocks(bigger)
	if err != nil || blocks != 4 {
		t.Fatalf("mip3 8x8: want 4 blocks, got %d err=%v", blocks, err)
	}
}

func TestSubmitRecordsVerdictsInOrder(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "src", Format: rgba8(), Width: 256, Height: 256})
	mustAdd(t, tr, impl.TextureDesc{ID: "dst", Format: rgba8(), Width: 256, Height: 256})
	op := impl.TexelCopy{
		Src: impl.TexelSpan{Texture: "src", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 64, H: 64},
		Dst: impl.TexelSpan{Texture: "dst", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 64, H: 64},
	}
	second := op
	second.Dst.X = 128
	verdicts, err := tr.Submit([]impl.TexelCopy{op, second})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(verdicts) != 2 {
		t.Fatalf("want 2 verdicts, got %d", len(verdicts))
	}
	if verdicts[0].Index != 0 || verdicts[1].Index != 1 {
		t.Fatalf("verdict indexes: %+v", verdicts)
	}
	if verdicts[0].DstBlocks != 4096 || verdicts[0].DstBytes != 16384 {
		t.Fatalf("verdict 0: want 4096 blocks 16384 bytes, got %+v", verdicts[0])
	}
}

func TestSubmitRejectsBatchWithoutRecording(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "src", Format: rgba8(), Width: 256, Height: 256})
	mustAdd(t, tr, impl.TextureDesc{ID: "dst", Format: rgba8(), Width: 256, Height: 256})
	good := impl.TexelCopy{
		Src: impl.TexelSpan{Texture: "src", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 64, H: 64},
		Dst: impl.TexelSpan{Texture: "dst", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 64, H: 64},
	}
	bad := good
	bad.Dst.X = 240
	if _, err := tr.Submit([]impl.TexelCopy{good, bad}); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("want ErrOutOfBounds, got %v", err)
	}
	if got := len(tr.Writes()); got != 0 {
		t.Fatalf("failed batch should record no writes, got %d", got)
	}
	if got := tr.TotalBytes(); got != 0 {
		t.Fatalf("failed batch should add no bytes, got %d", got)
	}
}

func TestWritesReportDestinationSpans(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "src", Format: rgba8(), Width: 256, Height: 256})
	mustAdd(t, tr, impl.TextureDesc{ID: "dst", Format: rgba8(), Width: 256, Height: 256})
	op := impl.TexelCopy{
		Src: impl.TexelSpan{Texture: "src", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, W: 32, H: 16},
		Dst: impl.TexelSpan{Texture: "dst", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, X: 64, Y: 8, W: 32, H: 16},
	}
	if _, err := tr.Submit([]impl.TexelCopy{op}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	writes := tr.Writes()
	if len(writes) != 1 {
		t.Fatalf("want 1 recorded write, got %d", len(writes))
	}
	w := writes[0]
	if w.Texture != "dst" || w.X != 64 || w.Y != 8 || w.W != 32 || w.H != 16 {
		t.Fatalf("write span mismatch: %+v", w)
	}
}

func TestTotalsAccumulateAcrossSubmits(t *testing.T) {
	tr := newTransfer(t)
	mustAdd(t, tr, impl.TextureDesc{ID: "src", Format: rgba8(), Width: 256, Height: 256})
	mustAdd(t, tr, impl.TextureDesc{ID: "dst", Format: rgba8(), Width: 256, Height: 256})
	makeOp := func(dx int) impl.TexelCopy {
		return impl.TexelCopy{
			Src: impl.TexelSpan{Texture: "src", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, X: 64, W: 64, H: 64},
			Dst: impl.TexelSpan{Texture: "dst", Sub: impl.TexelSubresource{Aspect: impl.AspectColor}, X: dx, W: 64, H: 64},
		}
	}
	if _, err := tr.Submit([]impl.TexelCopy{makeOp(0), makeOp(128)}); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	if got := tr.TotalBytes(); got != 32768 {
		t.Fatalf("want 32768 bytes, got %d", got)
	}
	stats := tr.Stats()
	if stats.Copies != 2 || stats.Bytes != 32768 || stats.Rejected != 0 {
		t.Fatalf("stats mismatch: %+v", stats)
	}
	if _, err := tr.Submit([]impl.TexelCopy{makeOp(0)}); err != nil {
		t.Fatalf("second submit: %v", err)
	}
	if got := len(tr.Writes()); got != 1 {
		t.Fatalf("writes should describe the latest batch, got %d", got)
	}
	if got := tr.TotalBytes(); got != 49152 {
		t.Fatalf("want 49152 bytes after second submit, got %d", got)
	}
}
