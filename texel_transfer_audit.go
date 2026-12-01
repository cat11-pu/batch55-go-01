package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidDesc 表示纹理描述不合法。
	ErrInvalidDesc = errors.New("invalid texture description")
	// ErrUnknownTexture 表示纹理编号没有登记。
	ErrUnknownTexture = errors.New("unknown texture")
	// ErrSubresourceRange 表示 mip、层或深度片越界。
	ErrSubresourceRange = errors.New("subresource out of range")
	// ErrAspectMismatch 表示平面方向不匹配。
	ErrAspectMismatch = errors.New("aspect mismatch")
	// ErrEmptyExtent 表示拷贝范围有空维度。
	ErrEmptyExtent = errors.New("empty extent")
	// ErrMisalignedOffset 表示偏移没有按块对齐。
	ErrMisalignedOffset = errors.New("misaligned offset")
	// ErrMisalignedExtent 表示范围没有按块对齐。
	ErrMisalignedExtent = errors.New("misaligned extent")
	// ErrOutOfBounds 表示范围超出该级尺寸。
	ErrOutOfBounds = errors.New("out of bounds")
	// ErrIncompatibleFormat 表示源与目标的块几何或 sRGB 标记不一致。
	ErrIncompatibleFormat = errors.New("incompatible format")
	// ErrOverlap 表示同一次拷贝的源与目标范围相交。
	ErrOverlap = errors.New("source overlaps destination")
	// ErrReadWriteHazard 表示后一条拷贝读了前一条写过的范围。
	ErrReadWriteHazard = errors.New("read after write hazard")
)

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
	textures map[string]TextureDesc
}

// NewTexelTransfer 创建一个空的纹理校验器。
func NewTexelTransfer() *TexelTransfer {
	return &TexelTransfer{}
}

// AddTexture 登记或替换一张纹理描述。
func (t *TexelTransfer) AddTexture(desc TextureDesc) error {
	return errNotImplemented
}

// Texture 返回已登记的纹理描述。
func (t *TexelTransfer) Texture(id string) (TextureDesc, bool) {
	return TextureDesc{}, false
}

// LevelSize 返回某一级的宽、高与深度片数。
func (t *TexelTransfer) LevelSize(texture string, mip int) (int, int, int, error) {
	return 0, 0, 0, errNotImplemented
}

// ValidateSpan 校验一个拷贝范围。
func (t *TexelTransfer) ValidateSpan(span TexelSpan) error {
	return errNotImplemented
}

// SpanBlocks 返回范围覆盖的块数。
func (t *TexelTransfer) SpanBlocks(span TexelSpan) (int, error) {
	return 0, errNotImplemented
}

// SpanBytes 返回范围的字节数。
func (t *TexelTransfer) SpanBytes(span TexelSpan) (int, error) {
	return 0, errNotImplemented
}

// FormatCompatible 比较两个格式的块几何、sRGB 标记与平面块。
func FormatCompatible(src, dst TexelFormat) error {
	return errNotImplemented
}

// CheckPair 校验一条拷贝的格式、平面与自身重叠。
func (t *TexelTransfer) CheckPair(op TexelCopy) error {
	return errNotImplemented
}

// Submit 按顺序校验并记录一批拷贝。
func (t *TexelTransfer) Submit(copies []TexelCopy) ([]CopyVerdict, error) {
	return nil, errNotImplemented
}

// Writes 返回最近一次成功提交写入的目标范围。
func (t *TexelTransfer) Writes() []TexelSpan {
	return nil
}

// TotalBytes 返回累计写入字节数。
func (t *TexelTransfer) TotalBytes() int {
	return 0
}

// Stats 返回累计计数。
func (t *TexelTransfer) Stats() TexelStats {
	return TexelStats{}
}

// Reset 清空写入记录与计数，保留纹理登记。
func (t *TexelTransfer) Reset() {}
