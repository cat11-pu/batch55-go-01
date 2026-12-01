package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidSize 表示基础级宽高不是正数。
	ErrInvalidSize = errors.New("invalid size")
	// ErrShortBuffer 表示纹素数量与宽乘高不等。
	ErrShortBuffer = errors.New("short buffer")
	// ErrNoLevel 表示请求的级别超出链长。
	ErrNoLevel = errors.New("no such level")
	// ErrOutOfBounds 表示采样坐标不在该级尺寸内。
	ErrOutOfBounds = errors.New("out of bounds")
	// ErrInvalidGamma 表示累加空间取值不认识。
	ErrInvalidGamma = errors.New("invalid gamma mode")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// GammaMode 选择下采样的累加空间。
type GammaMode int

const (
	// GammaLinear 直接在线性亮度上累加。
	GammaLinear GammaMode = iota
	// GammaSRGB 先把编码值解到线性光再累加，最后重新编码。
	GammaSRGB
)

// ChainConfig 是生成链的配置。
type ChainConfig struct {
	Gamma GammaMode
}

// ChainStats 记录累计统计。
type ChainStats struct {
	Builds    int
	Resamples int
	Texels    int
	Levels    int
}

// ChainSnapshot 是整条链的快照。
type ChainSnapshot struct {
	Version int
	Width   int
	Height  int
	Gamma   GammaMode
	Pixels  [][]uint8
	Stats   ChainStats
}

// MipChain 保存第 0 级与逐级下采样结果。
type MipChain struct {
	mu     sync.RWMutex
	gamma  GammaMode
	width  int
	height int
	levels [][]uint8
	sizes  [][2]int
	stats  ChainStats
}

// NewMipChain 用给定配置构造生成链。
func NewMipChain(cfg ChainConfig) *MipChain {
	return &MipChain{gamma: cfg.Gamma}
}

// Build 用第 0 级纹素重建整条链。
func (m *MipChain) Build(width, height int, base []uint8) error { return errNotImplemented }

// Level 返回指定级别的纹素副本。
func (m *MipChain) Level(level int) ([]uint8, error) { return nil, errNotImplemented }

// LevelSize 返回指定级别的宽高。
func (m *MipChain) LevelSize(level int) (int, int, error) { return 0, 0, errNotImplemented }

// SampleLevel 读取指定级别上的单个纹素。
func (m *MipChain) SampleLevel(level, x, y int) (uint8, error) { return 0, errNotImplemented }

// SetGammaMode 切换下采样的累加空间。
func (m *MipChain) SetGammaMode(mode GammaMode) error { return errNotImplemented }

// Gamma 返回当前累加空间。
func (m *MipChain) Gamma() GammaMode { return GammaLinear }

// ChainLength 返回整条链的级数。
func (m *MipChain) ChainLength() int { return 0 }

// BaseSize 返回基础级宽高。
func (m *MipChain) BaseSize() (int, int) { return 0, 0 }

// Stats 返回累计统计。
func (m *MipChain) Stats() ChainStats { return ChainStats{} }

// Snapshot 返回整条链的快照。
func (m *MipChain) Snapshot() ChainSnapshot { return ChainSnapshot{} }

// Restore 用快照替换当前状态。
func (m *MipChain) Restore(snap ChainSnapshot) error { return errNotImplemented }

// Reset 清空链、尺寸与统计。
func (m *MipChain) Reset() {}
