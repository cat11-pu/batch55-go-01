package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

func auditSelfRGBA() TexelFormat {
	return TexelFormat{Name: "audit-rgba8", BlockW: 1, BlockH: 1, BytesPerBlock: 4}
}

func auditSelfBC1() TexelFormat {
	return TexelFormat{Name: "audit-bc1", BlockW: 4, BlockH: 4, BytesPerBlock: 8}
}

func auditSelfPlanar420() TexelFormat {
	return TexelFormat{
		Name:          "audit-planar-420",
		BlockW:        1,
		BlockH:        1,
		BytesPerBlock: 1,
		Planar:        true,
		ChromaBlockW:  2,
		ChromaBlockH:  2,
		ChromaBytes:   4,
	}
}

func auditSelfMustAdd(t *testing.T, tr *TexelTransfer, desc TextureDesc) {
	t.Helper()
	if err := tr.AddTexture(desc); err != nil {
		t.Fatalf("AddTexture(%s): %v", desc.ID, err)
	}
}

func auditSelfSpan(texture string, sub TexelSubresource, x, y, z, w, h, d int) TexelSpan {
	return TexelSpan{
		Texture: texture,
		Sub:     sub,
		X:       x,
		Y:       y,
		Z:       z,
		W:       w,
		H:       h,
		D:       d,
	}
}

func TestAuditSelfRegistrationDefaultsAndDescriptorErrors(t *testing.T) {
	tr := NewTexelTransfer()
	base := TextureDesc{ID: "defaults", Format: auditSelfRGBA(), Width: 16, Height: 8}
	auditSelfMustAdd(t, tr, base)

	got, ok := tr.Texture("defaults")
	if !ok {
		t.Fatal("default texture missing")
	}
	if got.Depth != 1 || got.Layers != 1 {
		t.Fatalf("defaults = depth %d layers %d, want 1/1", got.Depth, got.Layers)
	}

	auditSelfMustAdd(t, tr, TextureDesc{
		ID: "cube-default", Format: auditSelfRGBA(), Width: 16, Height: 16, Cube: true,
	})
	cube, ok := tr.Texture("cube-default")
	if !ok || cube.Layers != 6 || cube.Depth != 1 {
		t.Fatalf("cube normalization = ok %v desc %+v", ok, cube)
	}
	auditSelfMustAdd(t, tr, TextureDesc{
		ID: "cube-explicit", Format: auditSelfRGBA(), Width: 16, Height: 16,
		Cube: true, Depth: 1, Layers: 6,
	})

	invalid := []TextureDesc{
		{ID: "", Format: auditSelfRGBA(), Width: 1, Height: 1},
		{ID: "zero-width", Format: auditSelfRGBA(), Width: 0, Height: 1},
		{ID: "negative-height", Format: auditSelfRGBA(), Width: 1, Height: -1},
		{ID: "negative-depth", Format: auditSelfRGBA(), Width: 1, Height: 1, Depth: -1},
		{ID: "negative-layers", Format: auditSelfRGBA(), Width: 1, Height: 1, Layers: -1},
		{ID: "cube-layers", Format: auditSelfRGBA(), Width: 16, Height: 16, Cube: true, Layers: 4},
		{ID: "cube-depth", Format: auditSelfRGBA(), Width: 16, Height: 16, Cube: true, Depth: 2},
		{ID: "zero-block-w", Format: TexelFormat{BlockW: 0, BlockH: 1, BytesPerBlock: 4}, Width: 1, Height: 1},
		{ID: "zero-block-h", Format: TexelFormat{BlockW: 1, BlockH: 0, BytesPerBlock: 4}, Width: 1, Height: 1},
		{ID: "zero-block-bytes", Format: TexelFormat{BlockW: 1, BlockH: 1, BytesPerBlock: 0}, Width: 1, Height: 1},
		{ID: "planar-chroma", Format: auditSelfPlanar420(), Width: 16, Height: 16},
	}
	invalid[10].Format.ChromaBytes = 0

	for _, desc := range invalid {
		err := tr.AddTexture(desc)
		if !errors.Is(err, ErrInvalidDesc) {
			t.Errorf("AddTexture(%s) error = %v, want ErrInvalidDesc", desc.ID, err)
		}
		if _, exists := tr.Texture(desc.ID); exists && desc.ID != "" {
			t.Errorf("invalid descriptor %s was registered", desc.ID)
		}
	}
}

func TestAuditSelfMipCubeArrayAndVolumeSlices(t *testing.T) {
	tr := NewTexelTransfer()
	auditSelfMustAdd(t, tr, TextureDesc{ID: "bc", Format: auditSelfBC1(), Width: 64, Height: 64, Depth: 8})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "cube", Format: auditSelfRGBA(), Width: 16, Height: 16, Cube: true})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "array", Format: auditSelfRGBA(), Width: 32, Height: 32, Layers: 2})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "volume", Format: auditSelfRGBA(), Width: 8, Height: 8, Depth: 4})

	levels := []struct {
		mip       int
		w, h, d   int
		expectErr error
	}{
		{0, 64, 64, 8, nil},
		{2, 16, 16, 2, nil},
		{6, 1, 1, 1, nil},
		{7, 0, 0, 0, ErrSubresourceRange},
		{-1, 0, 0, 0, ErrSubresourceRange},
	}
	for _, level := range levels {
		w, h, d, err := tr.LevelSize("bc", level.mip)
		if !errors.Is(err, level.expectErr) {
			t.Fatalf("LevelSize bc mip %d: err=%v want %v", level.mip, err, level.expectErr)
		}
		if err == nil && (w != level.w || h != level.h || d != level.d) {
			t.Fatalf("LevelSize bc mip %d = %dx%dx%d, want %dx%dx%d", level.mip, w, h, d, level.w, level.h, level.d)
		}
	}

	validCubeFace := auditSelfSpan("cube", TexelSubresource{Layer: 5, Aspect: AspectColor}, 0, 0, 0, 16, 16, 0)
	if err := tr.ValidateSpan(validCubeFace); err != nil {
		t.Fatalf("cube face 5: %v", err)
	}
	badCubeFace := validCubeFace
	badCubeFace.Sub.Layer = 6
	if err := tr.ValidateSpan(badCubeFace); !errors.Is(err, ErrSubresourceRange) {
		t.Fatalf("cube face 6: got %v want ErrSubresourceRange", err)
	}
	badCubeDepth := validCubeFace
	badCubeDepth.Sub.Depth = 1
	if err := tr.ValidateSpan(badCubeDepth); !errors.Is(err, ErrSubresourceRange) {
		t.Fatalf("cube depth slice 1: got %v want ErrSubresourceRange", err)
	}

	validArrayLayer := auditSelfSpan("array", TexelSubresource{Layer: 1, Aspect: AspectColor}, 0, 0, 0, 4, 4, 0)
	if err := tr.ValidateSpan(validArrayLayer); err != nil {
		t.Fatalf("array layer 1: %v", err)
	}
	arrayDepthAsLayer := validArrayLayer
	arrayDepthAsLayer.Sub.Depth = 1
	if err := tr.ValidateSpan(arrayDepthAsLayer); !errors.Is(err, ErrSubresourceRange) {
		t.Fatalf("array depth field: got %v want ErrSubresourceRange", err)
	}

	validVolumeSlice := auditSelfSpan("volume", TexelSubresource{Depth: 3, Aspect: AspectColor}, 0, 0, 0, 4, 4, 1)
	if err := tr.ValidateSpan(validVolumeSlice); err != nil {
		t.Fatalf("volume depth slice 3: %v", err)
	}
	volumeLayerAsDepth := validVolumeSlice
	volumeLayerAsDepth.Sub.Layer = 1
	if err := tr.ValidateSpan(volumeLayerAsDepth); !errors.Is(err, ErrSubresourceRange) {
		t.Fatalf("volume layer field: got %v want ErrSubresourceRange", err)
	}
	badVolumeSlice := validVolumeSlice
	badVolumeSlice.Sub.Depth = 4
	if err := tr.ValidateSpan(badVolumeSlice); !errors.Is(err, ErrSubresourceRange) {
		t.Fatalf("volume slice 4: got %v want ErrSubresourceRange", err)
	}

	mipOneDepth := auditSelfSpan("volume", TexelSubresource{Mip: 1, Depth: 1, Aspect: AspectColor}, 0, 0, 0, 4, 4, 1)
	if err := tr.ValidateSpan(mipOneDepth); err != nil {
		t.Fatalf("volume mip1 depth slice 1: %v", err)
	}
	mipOneBadDepth := mipOneDepth
	mipOneBadDepth.Sub.Depth = 2
	if err := tr.ValidateSpan(mipOneBadDepth); !errors.Is(err, ErrSubresourceRange) {
		t.Fatalf("volume mip1 slice 2: got %v want ErrSubresourceRange", err)
	}

	boxDepth := auditSelfSpan("volume", TexelSubresource{Aspect: AspectColor}, 0, 0, 3, 4, 4, 1)
	if err := tr.ValidateSpan(boxDepth); err != nil {
		t.Fatalf("volume Z=3 D=1: %v", err)
	}
	boxOutOfDepth := boxDepth
	boxOutOfDepth.Z = 3
	boxOutOfDepth.D = 2
	if err := tr.ValidateSpan(boxOutOfDepth); !errors.Is(err, ErrOutOfBounds) {
		t.Fatalf("volume Z+D overflow: got %v want ErrOutOfBounds", err)
	}
}

func TestAuditSelfCompressedLastLevelsCountWholeBlocks(t *testing.T) {
	tr := NewTexelTransfer()
	auditSelfMustAdd(t, tr, TextureDesc{ID: "bc", Format: auditSelfBC1(), Width: 64, Height: 64})

	cases := []struct {
		name           string
		mip            int
		w, h           int
		wantBlocks     int
		wantBytes      int
		wantValidation error
	}{
		{"mip4 one full block", 4, 4, 4, 1, 8, nil},
		{"mip5 partial 2x2", 5, 2, 2, 1, 8, nil},
		{"mip6 final 1x1", 6, 1, 1, 1, 8, nil},
		{"mip3 four blocks", 3, 8, 8, 4, 32, nil},
		{"mip5 non-edge 1x1", 5, 1, 1, 0, 0, ErrMisalignedExtent},
	}
	for _, tc := range cases {
		span := auditSelfSpan("bc", TexelSubresource{Mip: tc.mip, Aspect: AspectColor}, 0, 0, 0, tc.w, tc.h, 0)
		err := tr.ValidateSpan(span)
		if !errors.Is(err, tc.wantValidation) {
			t.Errorf("%s validation = %v, want %v", tc.name, err, tc.wantValidation)
			continue
		}
		if tc.wantValidation != nil {
			if _, err := tr.SpanBlocks(span); !errors.Is(err, tc.wantValidation) {
				t.Errorf("%s SpanBlocks error = %v", tc.name, err)
			}
			continue
		}
		blocks, err := tr.SpanBlocks(span)
		if err != nil || blocks != tc.wantBlocks {
			t.Errorf("%s blocks = %d err=%v, want %d", tc.name, blocks, err, tc.wantBlocks)
		}
		bytes, err := tr.SpanBytes(span)
		if err != nil || bytes != tc.wantBytes {
			t.Errorf("%s bytes = %d err=%v, want %d", tc.name, bytes, err, tc.wantBytes)
		}
	}

	auditSelfMustAdd(t, tr, TextureDesc{ID: "odd-bc", Format: auditSelfBC1(), Width: 20, Height: 20})
	edgeOdd := auditSelfSpan("odd-bc", TexelSubresource{Mip: 1, Aspect: AspectColor}, 0, 0, 0, 10, 10, 0)
	if err := tr.ValidateSpan(edgeOdd); err != nil {
		t.Fatalf("odd level edge partial should be allowed: %v", err)
	}
	if blocks, _ := tr.SpanBlocks(edgeOdd); blocks != 9 {
		t.Fatalf("odd edge blocks = %d, want 9", blocks)
	}
	if bytes, _ := tr.SpanBytes(edgeOdd); bytes != 72 {
		t.Fatalf("odd edge bytes = %d, want 72", bytes)
	}
	misalignedOffset := auditSelfSpan("odd-bc", TexelSubresource{Mip: 1, Aspect: AspectColor}, 2, 0, 0, 2, 10, 0)
	if err := tr.ValidateSpan(misalignedOffset); !errors.Is(err, ErrMisalignedOffset) {
		t.Fatalf("odd offset alignment = %v want ErrMisalignedOffset", err)
	}
}

func TestAuditSelfPlanarAspectsCountsAndFormat(t *testing.T) {
	tr := NewTexelTransfer()
	planar := auditSelfPlanar420()
	auditSelfMustAdd(t, tr, TextureDesc{ID: "yuv", Format: planar, Width: 16, Height: 16})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "rgba", Format: auditSelfRGBA(), Width: 16, Height: 16})

	luma := auditSelfSpan("yuv", TexelSubresource{Aspect: AspectLuma}, 0, 0, 0, 16, 16, 0)
	if blocks, err := tr.SpanBlocks(luma); err != nil || blocks != 256 {
		t.Fatalf("luma blocks = %d err=%v want 256", blocks, err)
	}
	if bytes, err := tr.SpanBytes(luma); err != nil || bytes != 256 {
		t.Fatalf("luma bytes = %d err=%v want 256", bytes, err)
	}

	chroma := auditSelfSpan("yuv", TexelSubresource{Aspect: AspectChroma}, 0, 0, 0, 8, 8, 0)
	if blocks, err := tr.SpanBlocks(chroma); err != nil || blocks != 16 {
		t.Fatalf("chroma blocks = %d err=%v want 16", blocks, err)
	}
	if bytes, err := tr.SpanBytes(chroma); err != nil || bytes != 64 {
		t.Fatalf("chroma bytes = %d err=%v want 64", bytes, err)
	}

	planarCases := []struct {
		name     string
		span     TexelSpan
		expected error
	}{
		{"planar color aspect", auditSelfSpan("yuv", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 8, 8, 0), ErrAspectMismatch},
		{"nonplanar chroma", auditSelfSpan("rgba", TexelSubresource{Aspect: AspectChroma}, 0, 0, 0, 8, 8, 0), ErrAspectMismatch},
		{"chroma too wide", auditSelfSpan("yuv", TexelSubresource{Aspect: AspectChroma}, 0, 0, 0, 16, 16, 0), ErrOutOfBounds},
		{"chroma offset", auditSelfSpan("yuv", TexelSubresource{Aspect: AspectChroma}, 1, 0, 0, 8, 8, 0), ErrMisalignedOffset},
	}
	for _, tc := range planarCases {
		name, span, expected := tc.name, tc.span, tc.expected
		if err := tr.ValidateSpan(span); !errors.Is(err, expected) {
			t.Errorf("%s: got %v want %v", name, err, expected)
		}
	}

	if err := FormatCompatible(auditSelfRGBA(), TexelFormat{Name: "BGRA8", BlockW: 1, BlockH: 1, BytesPerBlock: 4}); err != nil {
		t.Fatalf("RGBA8/BGRA8 should be compatible: %v", err)
	}
	srgbRGBA := auditSelfRGBA()
	srgbRGBA.SRGB = true
	if err := FormatCompatible(auditSelfRGBA(), srgbRGBA); !errors.Is(err, ErrIncompatibleFormat) {
		t.Fatalf("RGBA8/SRGBA8 = %v want ErrIncompatibleFormat", err)
	}
	otherPlanar := planar
	otherPlanar.Name = "different-planar-name"
	if err := FormatCompatible(planar, otherPlanar); err != nil {
		t.Fatalf("planar geometry only should be compatible: %v", err)
	}
	chromaBytesDiff := planar
	chromaBytesDiff.ChromaBytes = 8
	if err := FormatCompatible(planar, chromaBytesDiff); !errors.Is(err, ErrIncompatibleFormat) {
		t.Fatalf("chroma bytes mismatch = %v", err)
	}
	chromaBlockDiff := planar
	chromaBlockDiff.ChromaBlockW = 4
	if err := FormatCompatible(planar, chromaBlockDiff); !errors.Is(err, ErrIncompatibleFormat) {
		t.Fatalf("chroma block mismatch = %v", err)
	}

	oppositePlane := TexelCopy{Src: luma, Dst: chroma}
	if err := tr.CheckPair(oppositePlane); !errors.Is(err, ErrAspectMismatch) {
		t.Fatalf("luma->chroma pair = %v want ErrAspectMismatch", err)
	}
	auditSelfMustAdd(t, tr, TextureDesc{ID: "yuv2", Format: planar, Width: 16, Height: 16})
	samePlanePair := TexelCopy{
		Src: luma,
		Dst: auditSelfSpan("yuv2", TexelSubresource{Aspect: AspectLuma}, 0, 0, 0, 16, 16, 0),
	}
	if err := tr.CheckPair(samePlanePair); err != nil {
		t.Fatalf("same planar aspect pair: %v", err)
	}
}

func TestAuditSelfPairAliasingBoundaries(t *testing.T) {
	tr := NewTexelTransfer()
	auditSelfMustAdd(t, tr, TextureDesc{ID: "t", Format: auditSelfRGBA(), Width: 64, Height: 64})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "array", Format: auditSelfRGBA(), Width: 32, Height: 32, Layers: 2})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "volume", Format: auditSelfRGBA(), Width: 8, Height: 8, Depth: 4})

	color := TexelSubresource{Aspect: AspectColor}
	tests := []struct {
		name string
		op   TexelCopy
		want error
	}{
		{
			"overlap",
			TexelCopy{
				Src: auditSelfSpan("t", color, 0, 0, 0, 8, 8, 0),
				Dst: auditSelfSpan("t", color, 4, 0, 0, 8, 8, 0),
			},
			ErrOverlap,
		},
		{
			"edge adjacent",
			TexelCopy{
				Src: auditSelfSpan("t", color, 0, 0, 0, 4, 4, 0),
				Dst: auditSelfSpan("t", color, 4, 0, 0, 4, 4, 0),
			},
			nil,
		},
		{
			"different mip",
			TexelCopy{
				Src: auditSelfSpan("t", color, 0, 0, 0, 4, 4, 0),
				Dst: auditSelfSpan("t", TexelSubresource{Mip: 1, Aspect: AspectColor}, 0, 0, 0, 4, 4, 0),
			},
			nil,
		},
		{
			"different array layer",
			TexelCopy{
				Src: auditSelfSpan("array", TexelSubresource{Layer: 0, Aspect: AspectColor}, 0, 0, 0, 4, 4, 0),
				Dst: auditSelfSpan("array", TexelSubresource{Layer: 1, Aspect: AspectColor}, 0, 0, 0, 4, 4, 0),
			},
			nil,
		},
		{
			"different depth subresource",
			TexelCopy{
				Src: auditSelfSpan("volume", TexelSubresource{Depth: 0, Aspect: AspectColor}, 0, 0, 0, 4, 4, 1),
				Dst: auditSelfSpan("volume", TexelSubresource{Depth: 1, Aspect: AspectColor}, 0, 0, 0, 4, 4, 1),
			},
			nil,
		},
		{
			"depth boxes adjacent",
			TexelCopy{
				Src: auditSelfSpan("volume", color, 0, 0, 0, 4, 4, 1),
				Dst: auditSelfSpan("volume", color, 0, 0, 1, 4, 4, 1),
			},
			nil,
		},
		{
			"depth boxes overlap",
			TexelCopy{
				Src: auditSelfSpan("volume", color, 0, 0, 0, 4, 4, 2),
				Dst: auditSelfSpan("volume", color, 0, 0, 1, 4, 4, 2),
			},
			ErrOverlap,
		},
		{
			"different texture",
			TexelCopy{
				Src: auditSelfSpan("t", color, 0, 0, 0, 4, 4, 0),
				Dst: auditSelfSpan("array", color, 0, 0, 0, 4, 4, 0),
			},
			nil,
		},
	}

	for _, tc := range tests {
		err := tr.CheckPair(tc.op)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: CheckPair = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestAuditSelfSubmitRAWHazardAtomicAndBatchScope(t *testing.T) {
	tr := NewTexelTransfer()
	auditSelfMustAdd(t, tr, TextureDesc{ID: "src", Format: auditSelfRGBA(), Width: 256, Height: 256})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "atlas", Format: auditSelfRGBA(), Width: 256, Height: 256})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "out", Format: auditSelfRGBA(), Width: 256, Height: 256})

	previous := TexelCopy{
		Src: auditSelfSpan("src", TexelSubresource{Aspect: AspectColor}, 64, 64, 0, 32, 16, 0),
		Dst: auditSelfSpan("atlas", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
	}
	verdicts, err := tr.Submit([]TexelCopy{previous})
	if err != nil || len(verdicts) != 1 || verdicts[0].DstBytes != 2048 {
		t.Fatalf("previous submit verdicts=%+v err=%v", verdicts, err)
	}
	previousWrites := tr.Writes()
	previousStats := tr.Stats()

	writePair := TexelCopy{
		Src: auditSelfSpan("src", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
		Dst: auditSelfSpan("atlas", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
	}
	readPair := TexelCopy{
		Src: auditSelfSpan("atlas", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
		Dst: auditSelfSpan("out", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
	}
	failedVerdicts, err := tr.Submit([]TexelCopy{writePair, readPair})
	if !errors.Is(err, ErrReadWriteHazard) {
		t.Fatalf("RAW batch error = %v, want ErrReadWriteHazard", err)
	}
	if failedVerdicts != nil {
		t.Fatalf("failed batch returned verdicts: %+v", failedVerdicts)
	}
	if writes := tr.Writes(); !reflect.DeepEqual(writes, previousWrites) {
		t.Fatalf("failed RAW batch changed writes:\nbefore=%+v\nafter =%+v", previousWrites, writes)
	}
	if got := tr.TotalBytes(); got != previousStats.Bytes {
		t.Fatalf("TotalBytes after failed batch = %d, want %d", got, previousStats.Bytes)
	}
	stats := tr.Stats()
	if stats.Copies != previousStats.Copies || stats.Bytes != previousStats.Bytes || stats.Rejected != previousStats.Rejected+1 {
		t.Fatalf("stats after failed batch = %+v; previous=%+v", stats, previousStats)
	}

	fromPreviousWrite := TexelCopy{
		Src: previousWrites[0],
		Dst: auditSelfSpan("out", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
	}
	nextVerdicts, err := tr.Submit([]TexelCopy{fromPreviousWrite})
	if err != nil {
		t.Fatalf("previous-batch write must not be a current hazard: %v", err)
	}
	if len(nextVerdicts) != 1 || nextVerdicts[0].DstBytes != 2048 {
		t.Fatalf("previous-scope submit verdicts=%+v", nextVerdicts)
	}
	stats = tr.Stats()
	if stats.Copies != 2 || stats.Bytes != 4096 || stats.Rejected != 1 {
		t.Fatalf("cumulative stats after success = %+v", stats)
	}
	if writes := tr.Writes(); len(writes) != 1 || writes[0].Texture != "out" {
		t.Fatalf("latest writes = %+v, want only out destination", writes)
	}

	adjacentWrite := TexelCopy{
		Src: auditSelfSpan("src", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
		Dst: auditSelfSpan("atlas", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
	}
	adjacentRead := TexelCopy{
		Src: auditSelfSpan("atlas", TexelSubresource{Aspect: AspectColor}, 32, 0, 0, 32, 16, 0),
		Dst: auditSelfSpan("out", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
	}
	adjacentVerdicts, err := tr.Submit([]TexelCopy{adjacentWrite, adjacentRead})
	if err != nil {
		t.Fatalf("edge-adjacent RAW pair should succeed: %v", err)
	}
	if len(adjacentVerdicts) != 2 || adjacentVerdicts[1].Index != 1 {
		t.Fatalf("adjacent verdicts = %+v", adjacentVerdicts)
	}
	if writes := tr.Writes(); len(writes) != 2 {
		t.Fatalf("successful batch should record both destinations, got %d", len(writes))
	}
}

func TestAuditSelfSubmitHazardRequiresExactSubresource(t *testing.T) {
	variants := []struct {
		name     string
		writeDst TexelSpan
		readSrc  TexelSpan
	}{
		{
			"different mip",
			auditSelfSpan("miptex", TexelSubresource{Mip: 0, Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
			auditSelfSpan("miptex", TexelSubresource{Mip: 1, Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
		},
		{
			"different layer",
			auditSelfSpan("layertex", TexelSubresource{Layer: 0, Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
			auditSelfSpan("layertex", TexelSubresource{Layer: 1, Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
		},
		{
			"different depth slice",
			auditSelfSpan("depthtex", TexelSubresource{Depth: 0, Aspect: AspectColor}, 0, 0, 0, 32, 16, 1),
			auditSelfSpan("depthtex", TexelSubresource{Depth: 1, Aspect: AspectColor}, 0, 0, 0, 32, 16, 1),
		},
	}

	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			tr := NewTexelTransfer()
			auditSelfMustAdd(t, tr, TextureDesc{ID: "src", Format: auditSelfRGBA(), Width: 256, Height: 256})
			auditSelfMustAdd(t, tr, TextureDesc{ID: "miptex", Format: auditSelfRGBA(), Width: 256, Height: 256})
			auditSelfMustAdd(t, tr, TextureDesc{ID: "layertex", Format: auditSelfRGBA(), Width: 64, Height: 64, Layers: 2})
			auditSelfMustAdd(t, tr, TextureDesc{ID: "depthtex", Format: auditSelfRGBA(), Width: 64, Height: 64, Depth: 4})
			auditSelfMustAdd(t, tr, TextureDesc{ID: "out", Format: auditSelfRGBA(), Width: 256, Height: 256})

			write := TexelCopy{
				Src: auditSelfSpan("src", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
				Dst: variant.writeDst,
			}
			read := TexelCopy{
				Src: variant.readSrc,
				Dst: auditSelfSpan("out", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 32, 16, 0),
			}
			if _, err := tr.Submit([]TexelCopy{write, read}); err != nil {
				t.Fatalf("variant %s should not alias: %v", variant.name, err)
			}
		})
	}
}

func TestAuditSelfResetPreservesRegistrationsAndConcurrentUse(t *testing.T) {
	tr := NewTexelTransfer()
	auditSelfMustAdd(t, tr, TextureDesc{ID: "a", Format: auditSelfRGBA(), Width: 128, Height: 128})
	auditSelfMustAdd(t, tr, TextureDesc{ID: "b", Format: auditSelfRGBA(), Width: 128, Height: 128})

	op := TexelCopy{
		Src: auditSelfSpan("a", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 16, 16, 0),
		Dst: auditSelfSpan("b", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 16, 16, 0),
	}
	if _, err := tr.Submit([]TexelCopy{op}); err != nil {
		t.Fatal(err)
	}
	tr.Reset()
	if len(tr.Writes()) != 0 || tr.TotalBytes() != 0 || tr.Stats() != (TexelStats{}) {
		t.Fatalf("reset did not clear records: writes=%d bytes=%d stats=%+v", len(tr.Writes()), tr.TotalBytes(), tr.Stats())
	}
	if _, ok := tr.Texture("a"); !ok {
		t.Fatal("Reset removed texture registration")
	}
	if verdicts, err := tr.Submit([]TexelCopy{op}); err != nil || len(verdicts) != 1 {
		t.Fatalf("submit after reset: verdicts=%+v err=%v", verdicts, err)
	}

	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for iteration := 0; iteration < 100; iteration++ {
				dstX := (iteration % 8) * 16
				concurrentOp := TexelCopy{
					Src: auditSelfSpan("a", TexelSubresource{Aspect: AspectColor}, 0, 0, 0, 16, 16, 0),
					Dst: auditSelfSpan("b", TexelSubresource{Aspect: AspectColor}, dstX, 0, 0, 16, 16, 0),
				}
				if _, err := tr.Submit([]TexelCopy{concurrentOp}); err != nil {
					t.Errorf("concurrent submit worker %d iteration %d: %v", worker, iteration, err)
					return
				}
				_ = tr.Writes()
				_ = tr.TotalBytes()
				_ = tr.Stats()
				_, _ = tr.Texture("b")
			}
		}(worker)
	}
	wg.Wait()

	stats := tr.Stats()
	if stats.Copies != 801 || stats.Bytes != 801*1024 || stats.Rejected != 0 {
		t.Fatalf("concurrent stats = %+v, want copies 801 bytes %d", stats, 801*1024)
	}
}
