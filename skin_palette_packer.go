package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

const (
	defaultMaxInfluences = 4
	defaultStride        = 12
	defaultCapacity      = 1024
	snapshotVersion      = 1
	weightEpsilon        = 1e-9
)

var (
	// ErrInvalidBone 表示骨骼表为空或含空编号。
	ErrInvalidBone = errors.New("invalid bone")
	// ErrDuplicateBone 表示骨骼编号重复登记。
	ErrDuplicateBone = errors.New("duplicate bone")
	// ErrInvalidVertex 表示顶点编号为空。
	ErrInvalidVertex = errors.New("invalid vertex")
	// ErrUnknownBone 表示影响引用了未登记的骨骼。
	ErrUnknownBone = errors.New("unknown bone")
	// ErrInvalidWeight 表示影响权重为负或不是有限数值。
	ErrInvalidWeight = errors.New("invalid weight")
	// ErrDuplicateInfluence 表示同一顶点重复引用同一骨骼。
	ErrDuplicateInfluence = errors.New("duplicate influence")
	// ErrNoInfluences 表示顶点还没有登记影响。
	ErrNoInfluences = errors.New("no influences")
	// ErrUnknownVertex 表示顶点从未登记过已生效槽位。
	ErrUnknownVertex = errors.New("unknown vertex")
	// ErrCapacity 表示顶点数超过调色板容量。
	ErrCapacity = errors.New("palette capacity exceeded")
	// ErrInvalidSnapshot 表示快照版本或字段不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Bone 是一根可参与蒙皮的骨骼。
type Bone struct {
	ID string
}

// Influence 是一路骨骼影响。
type Influence struct {
	Bone   string
	Weight float64
}

// PaletteConfig 是调色板配置，非正值取默认。
type PaletteConfig struct {
	MaxInfluences int
	Stride        int
	Capacity      int
}

// PackedVertex 是一个顶点打包后的槽位记录。
type PackedVertex struct {
	Bones   []string
	Weights []float64
	Base    int
}

// PaletteStats 记录累计统计。
type PaletteStats struct {
	Vertices int
	Packed   int
	Commits  int
	Frame    int
	Dropped  int
}

// PaletteSnapshot 是调色板的完整快照。
type PaletteSnapshot struct {
	Version int
	Config  PaletteConfig
	Bones   []string
	Pending map[string]PackedVertex
	Live    map[string]PackedVertex
	Frame   int
	Stats   PaletteStats
}

// BonePalette 保存骨骼表、两层打包结果与槽位分配。
type BonePalette struct {
	mu         sync.Mutex
	config     PaletteConfig
	bones      []string
	boneSet    map[string]bool
	influences map[string][]Influence
	pending    map[string]PackedVertex
	live       map[string]PackedVertex
	slots      map[string]int
	nextSlot   int
	frame      int
	stats      PaletteStats
}

// NewBonePalette 用给定配置构造调色板。
func NewBonePalette(cfg PaletteConfig) *BonePalette {
	cfg = normalizeConfig(cfg)
	return &BonePalette{
		config:     cfg,
		boneSet:    make(map[string]bool),
		influences: make(map[string][]Influence),
		pending:    make(map[string]PackedVertex),
		live:       make(map[string]PackedVertex),
		slots:      make(map[string]int),
	}
}

func normalizeConfig(cfg PaletteConfig) PaletteConfig {
	if cfg.MaxInfluences <= 0 {
		cfg.MaxInfluences = defaultMaxInfluences
	}
	if cfg.Stride <= 0 {
		cfg.Stride = defaultStride
	}
	if cfg.Capacity <= 0 {
		cfg.Capacity = defaultCapacity
	}
	return cfg
}

// SetBones 登记骨骼表。
func (p *BonePalette) SetBones(bones []Bone) error {
	ids, known, err := buildBoneTable(bones)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitializedLocked()
	p.bones = ids
	p.boneSet = known
	return nil
}

// Bones 返回当前骨骼编号。
func (p *BonePalette) Bones() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneStrings(p.bones)
}

// Config 返回生效后的配置。
func (p *BonePalette) Config() PaletteConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.config.MaxInfluences <= 0 || p.config.Stride <= 0 || p.config.Capacity <= 0 {
		p.config = normalizeConfig(p.config)
	}
	return p.config
}

// SetInfluences 登记一个顶点的骨骼影响。
func (p *BonePalette) SetInfluences(vertexID string, influences []Influence) error {
	if vertexID == "" {
		return ErrInvalidVertex
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitializedLocked()
	if err := validateInfluences(influences, p.boneSet); err != nil {
		return err
	}

	if _, exists := p.influences[vertexID]; !exists {
		p.stats.Vertices++
	}
	p.influences[vertexID] = cloneInfluences(influences)
	return nil
}

// Pack 把一个顶点的影响裁剪、归一后写入待提交层。
func (p *BonePalette) Pack(vertexID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitializedLocked()

	raw, registered := p.influences[vertexID]
	if !registered || len(raw) == 0 {
		return ErrNoInfluences
	}

	limit := p.config.MaxInfluences
	if limit <= 0 {
		limit = defaultMaxInfluences
	}

	ranked := sortInfluences(raw)
	keptCount := len(ranked)
	if keptCount > limit {
		keptCount = limit
	}
	kept := ranked[:keptCount]
	dropped := len(ranked) - keptCount
	normalized := normalizeInfluences(kept)

	base, hasBase := p.slots[vertexID]
	if !hasBase {
		if existing, ok := p.live[vertexID]; ok && existing.Base >= 0 {
			base = existing.Base
			hasBase = true
		} else if existing, ok := p.pending[vertexID]; ok && existing.Base >= 0 {
			base = existing.Base
			hasBase = true
		}
	}
	if !hasBase {
		if p.nextSlot < 0 || p.nextSlot >= p.config.Capacity {
			return ErrCapacity
		}
		base = p.nextSlot
	}

	record := PackedVertex{
		Bones:   make([]string, len(normalized)),
		Weights: make([]float64, len(normalized)),
		Base:    base,
	}
	for i, influence := range normalized {
		record.Bones[i] = influence.Bone
		record.Weights[i] = influence.Weight
	}

	if !hasBase {
		p.slots[vertexID] = base
		p.nextSlot = base + 1
	}
	p.pending[vertexID] = record
	p.stats.Packed++
	p.stats.Dropped += dropped
	return nil
}

// Packed 返回一个顶点已生效的槽位记录。
func (p *BonePalette) Packed(vertexID string) (PackedVertex, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, ok := p.live[vertexID]
	if !ok {
		return PackedVertex{}, false
	}
	return clonePacked(record), true
}

// PaletteIndex 返回一个顶点已生效槽位的起始下标。
func (p *BonePalette) PaletteIndex(vertexID string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, ok := p.live[vertexID]
	if !ok {
		return 0, ErrUnknownVertex
	}
	return record.Base, nil
}

// Normalize 校验并归一给定的一组影响，不裁剪路数。
func (p *BonePalette) Normalize(influences []Influence) ([]Influence, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitializedLocked()

	if err := validateInfluences(influences, p.boneSet); err != nil {
		return nil, err
	}
	ranked := sortInfluences(influences)
	return normalizeInfluences(ranked), nil
}

// FrameCommit 把待提交层整体换到已生效层。
func (p *BonePalette) FrameCommit() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitializedLocked()

	for vertexID, record := range p.pending {
		p.live[vertexID] = clonePacked(record)
	}
	p.pending = make(map[string]PackedVertex, len(p.pending))
	p.frame++
	p.stats.Commits++
	p.stats.Frame = p.frame
	return nil
}

// Frame 返回当前帧号。
func (p *BonePalette) Frame() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frame
}

// Stats 返回累计统计。
func (p *BonePalette) Stats() PaletteStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.statsWithFrameLocked()
}

// Snapshot 返回调色板的完整快照。
func (p *BonePalette) Snapshot() PaletteSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitializedLocked()

	return PaletteSnapshot{
		Version: snapshotVersion,
		Config:  p.config,
		Bones:   cloneStrings(p.bones),
		Pending: clonePackedMap(p.pending),
		Live:    clonePackedMap(p.live),
		Frame:   p.frame,
		Stats:   p.statsWithFrameLocked(),
	}
}

// Restore 用快照替换当前状态。
func (p *BonePalette) Restore(snapshot PaletteSnapshot) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	cfg := normalizeConfig(snapshot.Config)
	slots, nextSlot, err := validateSnapshotLocked(snapshot, cfg)
	if err != nil {
		return err
	}

	bones := cloneStrings(snapshot.Bones)
	boneSet := make(map[string]bool, len(bones))
	for _, boneID := range bones {
		boneSet[boneID] = true
	}

	p.config = cfg
	p.bones = bones
	p.boneSet = boneSet
	p.influences = make(map[string][]Influence)
	p.pending = clonePackedMap(snapshot.Pending)
	p.live = clonePackedMap(snapshot.Live)
	p.slots = slots
	p.nextSlot = nextSlot
	p.frame = snapshot.Frame
	p.stats = snapshot.Stats
	p.stats.Frame = p.frame
	return nil
}

// Reset 清空骨骼之外的运行状态。
func (p *BonePalette) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.influences = make(map[string][]Influence)
	p.pending = make(map[string]PackedVertex)
	p.live = make(map[string]PackedVertex)
	p.slots = make(map[string]int)
	p.nextSlot = 0
	p.frame = 0
	p.stats = PaletteStats{}
}

func (p *BonePalette) ensureInitializedLocked() {
	if p.config.MaxInfluences <= 0 || p.config.Stride <= 0 || p.config.Capacity <= 0 {
		p.config = normalizeConfig(p.config)
	}
	if p.boneSet == nil {
		p.boneSet = make(map[string]bool)
	}
	if p.influences == nil {
		p.influences = make(map[string][]Influence)
	}
	if p.pending == nil {
		p.pending = make(map[string]PackedVertex)
	}
	if p.live == nil {
		p.live = make(map[string]PackedVertex)
	}
	if p.slots == nil {
		p.slots = make(map[string]int)
	}
}

func (p *BonePalette) statsWithFrameLocked() PaletteStats {
	stats := p.stats
	stats.Frame = p.frame
	return stats
}

func buildBoneTable(bones []Bone) ([]string, map[string]bool, error) {
	if len(bones) == 0 {
		return nil, nil, ErrInvalidBone
	}

	ids := make([]string, 0, len(bones))
	known := make(map[string]bool, len(bones))
	for _, bone := range bones {
		if bone.ID == "" {
			return nil, nil, ErrInvalidBone
		}
		if known[bone.ID] {
			return nil, nil, ErrDuplicateBone
		}
		known[bone.ID] = true
		ids = append(ids, bone.ID)
	}
	return ids, known, nil
}

func validateInfluences(influences []Influence, knownBones map[string]bool) error {
	seen := make(map[string]struct{}, len(influences))
	for _, influence := range influences {
		if !isFiniteWeight(influence.Weight) || influence.Weight < 0 {
			return ErrInvalidWeight
		}
		if !knownBones[influence.Bone] {
			return ErrUnknownBone
		}
		if _, duplicate := seen[influence.Bone]; duplicate {
			return ErrDuplicateInfluence
		}
		seen[influence.Bone] = struct{}{}
	}
	return nil
}

func isFiniteWeight(weight float64) bool {
	return !math.IsNaN(weight) && !math.IsInf(weight, 0)
}

func sortInfluences(influences []Influence) []Influence {
	sorted := cloneInfluences(influences)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Weight != sorted[j].Weight {
			return sorted[i].Weight > sorted[j].Weight
		}
		return sorted[i].Bone < sorted[j].Bone
	})
	return sorted
}

func normalizeInfluences(influences []Influence) []Influence {
	normalized := make([]Influence, len(influences))
	if len(influences) == 0 {
		return normalized
	}

	var total float64
	for _, influence := range influences {
		total += influence.Weight
	}
	if total == 0 || math.IsNaN(total) {
		equalWeight := 1 / float64(len(influences))
		for i, influence := range influences {
			normalized[i] = Influence{Bone: influence.Bone, Weight: equalWeight}
		}
		return normalized
	}

	for i, influence := range influences {
		weight := influence.Weight / total
		if weight == 0 {
			weight = 0
		}
		normalized[i] = Influence{Bone: influence.Bone, Weight: weight}
	}
	return normalized
}

func validateSnapshotLocked(snapshot PaletteSnapshot, cfg PaletteConfig) (map[string]int, int, error) {
	if snapshot.Version != snapshotVersion {
		return nil, 0, ErrInvalidSnapshot
	}

	knownBones := make(map[string]bool, len(snapshot.Bones))
	for _, boneID := range snapshot.Bones {
		if boneID == "" || knownBones[boneID] {
			return nil, 0, ErrInvalidSnapshot
		}
		knownBones[boneID] = true
	}

	bases := make(map[string]int)
	maxBase := -1
	if err := validateSnapshotLayer(snapshot.Pending, knownBones, cfg, bases, &maxBase); err != nil {
		return nil, 0, err
	}
	if err := validateSnapshotLayer(snapshot.Live, knownBones, cfg, bases, &maxBase); err != nil {
		return nil, 0, err
	}

	nextSlot := 0
	if maxBase >= 0 {
		nextSlot = maxBase + 1
	}
	return bases, nextSlot, nil
}

func validateSnapshotLayer(layer map[string]PackedVertex, knownBones map[string]bool, cfg PaletteConfig, bases map[string]int, maxBase *int) error {
	baseOwners := make(map[int]string, len(layer))
	for vertexID, record := range layer {
		if vertexID == "" {
			return ErrInvalidSnapshot
		}
		if record.Base < 0 || record.Base >= cfg.Capacity {
			return ErrInvalidSnapshot
		}
		if owner, occupied := baseOwners[record.Base]; occupied && owner != vertexID {
			return ErrInvalidSnapshot
		}
		baseOwners[record.Base] = vertexID

		if len(record.Bones) == 0 || len(record.Bones) != len(record.Weights) {
			return ErrInvalidSnapshot
		}
		var weightSum float64
		for i, boneID := range record.Bones {
			if boneID == "" || !knownBones[boneID] {
				return ErrInvalidSnapshot
			}
			weight := record.Weights[i]
			if !isFiniteWeight(weight) || weight < 0 {
				return ErrInvalidSnapshot
			}
			weightSum += weight
		}
		if math.Abs(weightSum-1) > weightEpsilon {
			return ErrInvalidSnapshot
		}

		if previousBase, exists := bases[vertexID]; exists && previousBase != record.Base {
			return ErrInvalidSnapshot
		}
		bases[vertexID] = record.Base
		if record.Base > *maxBase {
			*maxBase = record.Base
		}
	}
	return nil
}

func cloneStrings(values []string) []string {
	return append(make([]string, 0, len(values)), values...)
}

func cloneInfluences(influences []Influence) []Influence {
	return append(make([]Influence, 0, len(influences)), influences...)
}

func clonePacked(record PackedVertex) PackedVertex {
	return PackedVertex{
		Bones:   cloneStrings(record.Bones),
		Weights: append(make([]float64, 0, len(record.Weights)), record.Weights...),
		Base:    record.Base,
	}
}

func clonePackedMap(records map[string]PackedVertex) map[string]PackedVertex {
	cloned := make(map[string]PackedVertex, len(records))
	for vertexID, record := range records {
		cloned[vertexID] = clonePacked(record)
	}
	return cloned
}
