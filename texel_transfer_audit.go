package task

import (
	"errors"
	"sync"
)

// ErrInvalidDesc 表示纹理描述不合法。
var ErrInvalidDesc = errors.New("invalid texture description")

// ErrUnknownTexture 表示纹理编号没有登记。
var ErrUnknownTexture = errors.New("unknown texture")

// ErrSubresourceRange 表示 mip、层或深度片越界。
var ErrSubresourceRange = errors.New("subresource out of range")

// ErrAspectMismatch 表示平面方向不匹配。
var ErrAspectMismatch = errors.New("aspect mismatch")

// ErrEmptyExtent 表示拷贝范围有空维度。
var ErrEmptyExtent = errors.New("empty extent")

// ErrMisalignedOffset 表示偏移没有按块对齐。
var ErrMisalignedOffset = errors.New("misaligned offset")

// ErrMisalignedExtent 表示范围没有按块对齐。
var ErrMisalignedExtent = errors.New("misaligned extent")

// ErrOutOfBounds 表示范围超出该级尺寸。
var ErrOutOfBounds = errors.New("out of bounds")

// ErrIncompatibleFormat 表示源与目标的块几何或 sRGB 标记不一致。
var ErrIncompatibleFormat = errors.New("incompatible format")

// ErrOverlap 表示同一次拷贝的源与目标范围相交。
var ErrOverlap = errors.New("source overlaps destination")

// ErrReadWriteHazard 表示后一条拷贝读了前一条写过的范围。
var ErrReadWriteHazard = errors.New("read after write hazard")

// PlaneAspect 是子资源的平面方向。
type PlaneAspect int

// 平面方向枚举。
const (
	AspectColor PlaneAspect = iota
	AspectLuma
	AspectChroma
)

// TexelFormat 是纹素格式的块几何与色彩空间标记。
type TexelFormat struct {
	Name          string
	BlockW        int
	BlockH        int
	BytesPerBlock int
	SRGB          bool
	Planar        bool
	ChromaBlockW  int
	ChromaBlockH  int
	ChromaBytes   int
}

// TextureDesc 是一张纹理的尺寸与格式。
type TextureDesc struct {
	ID     string
	Format TexelFormat
	Width  int
	Height int
	Depth  int
	Layers int
	Cube   bool
}

// TexelSubresource 定位 mip、层、深度片与平面。
type TexelSubresource struct {
	Mip    int
	Layer  int
	Depth  int
	Aspect PlaneAspect
}

// TexelSpan 是一个三维拷贝范围。
type TexelSpan struct {
	Texture string
	Sub     TexelSubresource
	X       int
	Y       int
	Z       int
	W       int
	H       int
	D       int
}

// TexelCopy 是一条源到目标的拷贝。
type TexelCopy struct {
	Src TexelSpan
	Dst TexelSpan
}

// CopyVerdict 是一条拷贝的块数与字节数结算。
type CopyVerdict struct {
	Index     int
	SrcBlocks int
	DstBlocks int
	SrcBytes  int
	DstBytes  int
}

// TexelStats 是累计计数。
type TexelStats struct {
	Copies   int
	Bytes    int
	Rejected int
}

// TexelTransfer 管理纹理登记、拷贝范围校验与写后读别名裁决。
type TexelTransfer struct {
	mu       sync.RWMutex
	textures map[string]TextureDesc
	writes   []TexelSpan
	stats    TexelStats
}

// NewTexelTransfer 创建一个空的纹理校验器。
func NewTexelTransfer() *TexelTransfer {
	return &TexelTransfer{textures: make(map[string]TextureDesc)}
}

// AddTexture 登记或替换一张纹理描述。
func (t *TexelTransfer) AddTexture(desc TextureDesc) error {
	normalized, err := normalizeTextureDesc(desc)
	if err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.textures[normalized.ID] = normalized
	return nil
}

// Texture 返回已登记的纹理描述。
func (t *TexelTransfer) Texture(id string) (TextureDesc, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	desc, ok := t.textures[id]
	return desc, ok
}

// LevelSize 返回某一级的宽、高与深度片数。
func (t *TexelTransfer) LevelSize(texture string, mip int) (int, int, int, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	desc, ok := t.textures[texture]
	if !ok {
		return 0, 0, 0, ErrUnknownTexture
	}
	if mip < 0 || mip >= mipChainLength(desc) {
		return 0, 0, 0, ErrSubresourceRange
	}
	width, height, depth := levelDimensions(desc, mip)
	return width, height, depth, nil
}

// ValidateSpan 校验一个拷贝范围。
func (t *TexelTransfer) ValidateSpan(span TexelSpan) error {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, err := t.inspectSpanLocked(span)
	return err
}

// SpanBlocks 返回范围覆盖的块数。
func (t *TexelTransfer) SpanBlocks(span TexelSpan) (int, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	info, err := t.inspectSpanLocked(span)
	if err != nil {
		return 0, err
	}
	return info.blocks, nil
}

// SpanBytes 返回范围的字节数。
func (t *TexelTransfer) SpanBytes(span TexelSpan) (int, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	info, err := t.inspectSpanLocked(span)
	if err != nil {
		return 0, err
	}
	return info.bytes, nil
}

// FormatCompatible 比较两个格式的块几何、sRGB 标记与平面块。
func FormatCompatible(src, dst TexelFormat) error {
	if src.BlockW != dst.BlockW ||
		src.BlockH != dst.BlockH ||
		src.BytesPerBlock != dst.BytesPerBlock ||
		src.SRGB != dst.SRGB {
		return ErrIncompatibleFormat
	}
	if src.Planar || dst.Planar {
		if src.ChromaBlockW != dst.ChromaBlockW ||
			src.ChromaBlockH != dst.ChromaBlockH ||
			src.ChromaBytes != dst.ChromaBytes {
			return ErrIncompatibleFormat
		}
	}
	return nil
}

// CheckPair 校验一条拷贝的格式、平面与自身重叠。
func (t *TexelTransfer) CheckPair(op TexelCopy) error {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.checkPairLocked(op)
}

// Submit 按顺序校验并记录一批拷贝。
func (t *TexelTransfer) Submit(copies []TexelCopy) ([]CopyVerdict, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	verdicts := make([]CopyVerdict, 0, len(copies))
	nextWrites := make([]TexelSpan, 0, len(copies))
	pendingWrites := make([]TexelSpan, 0, len(copies))
	batchBytes := 0

	for index, op := range copies {
		srcInfo, dstInfo, err := t.validateCopyLocked(op)
		if err != nil {
			t.stats.Rejected++
			return nil, err
		}

		for _, previousWrite := range pendingWrites {
			if spansAlias(previousWrite, op.Src) && rangesOverlap(previousWrite, op.Src) {
				t.stats.Rejected++
				return nil, ErrReadWriteHazard
			}
		}

		verdicts = append(verdicts, CopyVerdict{
			Index:     index,
			SrcBlocks: srcInfo.blocks,
			DstBlocks: dstInfo.blocks,
			SrcBytes:  srcInfo.bytes,
			DstBytes:  dstInfo.bytes,
		})
		nextWrites = append(nextWrites, op.Dst)
		pendingWrites = append(pendingWrites, op.Dst)
		batchBytes += dstInfo.bytes
	}

	t.writes = nextWrites
	t.stats.Copies += len(copies)
	t.stats.Bytes += batchBytes
	return verdicts, nil
}

// Writes 返回最近一次成功提交写入的目标范围副本。
func (t *TexelTransfer) Writes() []TexelSpan {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return append([]TexelSpan(nil), t.writes...)
}

// TotalBytes 返回累计写入字节数。
func (t *TexelTransfer) TotalBytes() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.stats.Bytes
}

// Stats 返回累计计数。
func (t *TexelTransfer) Stats() TexelStats {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.stats
}

// Reset 清空写入记录与计数，保留纹理登记。
func (t *TexelTransfer) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.writes = nil
	t.stats = TexelStats{}
}

type resolvedSpan struct {
	desc   TextureDesc
	blocks int
	bytes  int
}

func normalizeTextureDesc(desc TextureDesc) (TextureDesc, error) {
	if desc.ID == "" || desc.Width <= 0 || desc.Height <= 0 {
		return TextureDesc{}, ErrInvalidDesc
	}
	if desc.Depth < 0 || desc.Layers < 0 {
		return TextureDesc{}, ErrInvalidDesc
	}

	if desc.Cube {
		if (desc.Depth != 0 && desc.Depth != 1) || (desc.Layers != 0 && desc.Layers != 6) {
			return TextureDesc{}, ErrInvalidDesc
		}
		desc.Depth = 1
		desc.Layers = 6
	} else {
		if desc.Depth == 0 {
			desc.Depth = 1
		}
		if desc.Layers == 0 {
			desc.Layers = 1
		}
	}

	format := desc.Format
	if format.BlockW <= 0 || format.BlockH <= 0 || format.BytesPerBlock <= 0 {
		return TextureDesc{}, ErrInvalidDesc
	}
	if format.Planar && (format.ChromaBlockW <= 0 || format.ChromaBlockH <= 0 || format.ChromaBytes <= 0) {
		return TextureDesc{}, ErrInvalidDesc
	}

	return desc, nil
}

func mipChainLength(desc TextureDesc) int {
	length := 1
	width, height, depth := desc.Width, desc.Height, desc.Depth
	for width > 1 || height > 1 || depth > 1 {
		width >>= 1
		height >>= 1
		depth >>= 1
		length++
	}
	return length
}

func levelDimensions(desc TextureDesc, mip int) (int, int, int) {
	return maxInt(1, desc.Width>>mip),
		maxInt(1, desc.Height>>mip),
		maxInt(1, desc.Depth>>mip)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func ceilDiv(value, divisor int) int {
	return (value + divisor - 1) / divisor
}

func effectiveDepth(span TexelSpan) int {
	if span.D <= 0 {
		return 1
	}
	return span.D
}

func spansAlias(a, b TexelSpan) bool {
	return a.Texture == b.Texture && a.Sub == b.Sub
}

func rangesOverlap(a, b TexelSpan) bool {
	return axisOverlap(a.X, a.W, b.X, b.W) &&
		axisOverlap(a.Y, a.H, b.Y, b.H) &&
		axisOverlap(a.Z, effectiveDepth(a), b.Z, effectiveDepth(b))
}

func axisOverlap(startA, lengthA, startB, lengthB int) bool {
	return startA < startB+lengthB && startB < startA+lengthA
}

func (t *TexelTransfer) checkPairLocked(op TexelCopy) error {
	_, _, err := t.validateCopyLocked(op)
	return err
}

func (t *TexelTransfer) validateCopyLocked(op TexelCopy) (resolvedSpan, resolvedSpan, error) {
	srcInfo, err := t.inspectSpanLocked(op.Src)
	if err != nil {
		return resolvedSpan{}, resolvedSpan{}, err
	}
	dstInfo, err := t.inspectSpanLocked(op.Dst)
	if err != nil {
		return resolvedSpan{}, resolvedSpan{}, err
	}
	if op.Src.Sub.Aspect != op.Dst.Sub.Aspect {
		return resolvedSpan{}, resolvedSpan{}, ErrAspectMismatch
	}
	if err := FormatCompatible(srcInfo.desc.Format, dstInfo.desc.Format); err != nil {
		return resolvedSpan{}, resolvedSpan{}, err
	}
	if spansAlias(op.Src, op.Dst) && rangesOverlap(op.Src, op.Dst) {
		return resolvedSpan{}, resolvedSpan{}, ErrOverlap
	}
	return srcInfo, dstInfo, nil
}

func (t *TexelTransfer) inspectSpanLocked(span TexelSpan) (resolvedSpan, error) {
	desc, ok := t.textures[span.Texture]
	if !ok {
		return resolvedSpan{}, ErrUnknownTexture
	}

	if span.Sub.Mip < 0 || span.Sub.Mip >= mipChainLength(desc) {
		return resolvedSpan{}, ErrSubresourceRange
	}
	if span.Sub.Layer < 0 || span.Sub.Layer >= desc.Layers {
		return resolvedSpan{}, ErrSubresourceRange
	}

	levelW, levelH, levelD := levelDimensions(desc, span.Sub.Mip)
	if span.Sub.Depth < 0 || span.Sub.Depth >= levelD {
		return resolvedSpan{}, ErrSubresourceRange
	}

	format := desc.Format
	planeW, planeH := levelW, levelH
	blockW, blockH, blockBytes := format.BlockW, format.BlockH, format.BytesPerBlock

	switch {
	case format.Planar && (span.Sub.Aspect == AspectLuma || span.Sub.Aspect == AspectChroma):
		if span.Sub.Aspect == AspectChroma {
			planeW = maxInt(1, levelW/2)
			planeH = maxInt(1, levelH/2)
			blockW = format.ChromaBlockW
			blockH = format.ChromaBlockH
			blockBytes = format.ChromaBytes
		}
	case !format.Planar && span.Sub.Aspect == AspectColor:
	default:
		return resolvedSpan{}, ErrAspectMismatch
	}

	if span.W <= 0 || span.H <= 0 || span.D < 0 {
		return resolvedSpan{}, ErrEmptyExtent
	}
	depth := effectiveDepth(span)

	if span.X%blockW != 0 || span.Y%blockH != 0 {
		return resolvedSpan{}, ErrMisalignedOffset
	}
	if span.X < 0 || span.Y < 0 || span.Z < 0 ||
		span.X+span.W > planeW ||
		span.Y+span.H > planeH ||
		span.Z+depth > levelD {
		return resolvedSpan{}, ErrOutOfBounds
	}

	if span.W%blockW != 0 && span.X+span.W != planeW {
		return resolvedSpan{}, ErrMisalignedExtent
	}
	if span.H%blockH != 0 && span.Y+span.H != planeH {
		return resolvedSpan{}, ErrMisalignedExtent
	}

	blocks := ceilDiv(span.W, blockW) * ceilDiv(span.H, blockH) * depth
	return resolvedSpan{
		desc:   desc,
		blocks: blocks,
		bytes:  blocks * blockBytes,
	}, nil
}
