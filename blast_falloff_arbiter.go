package task

import (
	"errors"
	"math"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示入参为空或超出约定范围。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateBlast 表示爆炸标识重复。
	ErrDuplicateBlast = errors.New("duplicate blast")
	// ErrUnknownBlast 表示爆炸标识没有登记。
	ErrUnknownBlast = errors.New("unknown blast")
	// ErrDuplicateTarget 表示目标已经在本次爆炸里。
	ErrDuplicateTarget = errors.New("duplicate target")
	// ErrUnknownTarget 表示目标不在本次爆炸里。
	ErrUnknownTarget = errors.New("unknown target")
	// ErrAlreadyResolved 表示本次爆炸已经结算过。
	ErrAlreadyResolved = errors.New("already resolved")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// Vec3 是三维坐标。
type Vec3 struct {
	X float64
	Y float64
	Z float64
}

// BlastPlane 是一张无限大的遮挡平面。
type BlastPlane struct {
	Normal Vec3
	Offset float64
}

// TargetSpec 是一次爆炸里的目标包围球。
type TargetSpec struct {
	UnitID string
	Team   string
	Center Vec3
	Radius float64
}

// BlastEntry 是一个目标的结算条目。
type BlastEntry struct {
	UnitID   string
	Team     string
	Distance int64
	Coeff    int
	Occluded bool
	Damage   int64
}

// BlastReport 是一次爆炸的结算报告。
type BlastReport struct {
	BlastID     string
	Affected    int
	Entries     []BlastEntry
	TotalDamage int64
}

// BlastConfig 保存爆炸结算的静态配置。
type BlastConfig struct {
	BaseDamage   int64
	FriendlyFire bool
}

// BlastStats 是累计统计。
type BlastStats struct {
	Blasts   int
	Resolved int
	Targets  int
	Immune   int
}

// BlastState 是可持久化的单次爆炸状态。
type BlastState struct {
	Version  int
	BlastID  string
	Caster   string
	Team     string
	Center   Vec3
	Radius   float64
	Targets  []TargetSpec
	Blockers []BlastPlane
	Resolved bool
	Report   BlastReport
}

// BlastWave 管理范围爆炸的目标、遮挡与结算。
type BlastWave struct {
	mu     sync.Mutex
	cfg    BlastConfig
	blasts map[string]*blast
	immune map[string]bool
	stats  BlastStats
}

type blast struct {
	id       string
	caster   string
	team     string
	center   Vec3
	radius   float64
	targets  map[string]TargetSpec
	blockers []BlastPlane
	resolved bool
	report   BlastReport
}

// NewBlastWave 创建一张空的爆炸表。
func NewBlastWave(cfg BlastConfig) *BlastWave {
	return &BlastWave{
		cfg:    cfg,
		blasts: make(map[string]*blast),
		immune: make(map[string]bool),
	}
}

// RegisterBlast 登记一次爆炸。
func (w *BlastWave) RegisterBlast(blastID, caster, team string, center Vec3, radius float64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if blastID == "" || radius <= 0 || math.IsNaN(radius) || math.IsInf(radius, 0) {
		return ErrInvalidInput
	}
	if _, ok := w.blasts[blastID]; ok {
		return ErrDuplicateBlast
	}
	w.blasts[blastID] = &blast{
		id:      blastID,
		caster:  caster,
		team:    team,
		center:  center,
		radius:  radius,
		targets: make(map[string]TargetSpec),
	}
	w.stats.Blasts++
	return nil
}

// AddTarget 往一次爆炸里加入一个目标包围球。
func (w *BlastWave) AddTarget(blastID, unitID, team string, center Vec3, radius float64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.blasts[blastID]
	if !ok {
		return ErrUnknownBlast
	}
	if b.resolved {
		return ErrAlreadyResolved
	}
	if unitID == "" || radius < 0 || math.IsNaN(radius) || math.IsInf(radius, 0) {
		return ErrInvalidInput
	}
	if _, dup := b.targets[unitID]; dup {
		return ErrDuplicateTarget
	}
	b.targets[unitID] = TargetSpec{UnitID: unitID, Team: team, Center: center, Radius: radius}
	w.stats.Targets++
	return nil
}

// AddBlocker 往一次爆炸里加入一张遮挡平面。
func (w *BlastWave) AddBlocker(blastID string, plane BlastPlane) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.blasts[blastID]
	if !ok {
		return ErrUnknownBlast
	}
	if b.resolved {
		return ErrAlreadyResolved
	}
	b.blockers = append(b.blockers, plane)
	return nil
}

// SetImmune 设置一个单位是否免疫范围伤害。
func (w *BlastWave) SetImmune(unitID string, immune bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.immune[unitID] = immune
	return nil
}

// RemoveTarget 从一次爆炸里移除目标。
func (w *BlastWave) RemoveTarget(blastID, unitID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.blasts[blastID]
	if !ok {
		return ErrUnknownBlast
	}
	if b.resolved {
		return ErrAlreadyResolved
	}
	if _, ok := b.targets[unitID]; !ok {
		return ErrUnknownTarget
	}
	delete(b.targets, unitID)
	w.stats.Targets--
	return nil
}

// Resolve 结算一次爆炸并返回报告。
func (w *BlastWave) Resolve(blastID string) (BlastReport, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.blasts[blastID]
	if !ok {
		return BlastReport{}, ErrUnknownBlast
	}
	if b.resolved {
		return BlastReport{}, ErrAlreadyResolved
	}
	report := BlastReport{BlastID: blastID, Entries: []BlastEntry{}}
	for _, tgt := range b.targets {
		centerDist := vecDist(b.center, tgt.Center)
		if centerDist > b.radius {
			continue
		}
		if !w.cfg.FriendlyFire && tgt.Team == b.team {
			continue
		}
		report.Affected++
		if w.immune[tgt.UnitID] {
			w.stats.Immune++
			continue
		}
		effDist := centerDist - tgt.Radius
		if effDist < 0 {
			effDist = 0
		}
		occluded := false
		if hit, ok := nearestIntersection(b.center, tgt.Center, b.blockers); ok {
			occluded = true
			effDist = hit
		}
		distInt := int64(math.Round(effDist))
		coeff := w.Falloff(distInt)
		damage := w.cfg.BaseDamage * int64(coeff) / 100
		report.Entries = append(report.Entries, BlastEntry{
			UnitID:   tgt.UnitID,
			Team:     tgt.Team,
			Distance: distInt,
			Coeff:    coeff,
			Occluded: occluded,
			Damage:   damage,
		})
		report.TotalDamage += damage
	}
	sort.Slice(report.Entries, func(i, j int) bool {
		return report.Entries[i].UnitID < report.Entries[j].UnitID
	})
	b.resolved = true
	b.report = report
	w.stats.Resolved++
	return report, nil
}

// Falloff 返回给定有效距离的伤害系数百分比。
func (w *BlastWave) Falloff(distance int64) int {
	switch {
	case distance <= 5:
		return 100
	case distance >= 15:
		return 0
	default:
		return 100 - 10*int(distance-5)
	}
}

// Snapshot 导出一次爆炸的目标、遮挡与报告。
func (w *BlastWave) Snapshot(blastID string) (BlastState, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.blasts[blastID]
	if !ok {
		return BlastState{}, ErrUnknownBlast
	}
	st := BlastState{
		Version:  1,
		BlastID:  b.id,
		Caster:   b.caster,
		Team:     b.team,
		Center:   b.center,
		Radius:   b.radius,
		Resolved: b.resolved,
		Report:   b.report,
	}
	for _, tgt := range b.targets {
		st.Targets = append(st.Targets, tgt)
	}
	st.Blockers = append(st.Blockers, b.blockers...)
	if b.resolved {
		st.Report.Entries = append([]BlastEntry(nil), b.report.Entries...)
	}
	return st, nil
}

// Restore 从快照恢复一次爆炸。
func (w *BlastWave) Restore(blastID string, st BlastState) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if st.Version != 1 || st.BlastID != blastID || blastID == "" {
		return ErrInvalidSnapshot
	}
	if st.Radius <= 0 || math.IsNaN(st.Radius) || math.IsInf(st.Radius, 0) {
		return ErrInvalidSnapshot
	}
	seen := make(map[string]bool, len(st.Targets))
	for _, tgt := range st.Targets {
		if tgt.UnitID == "" || tgt.Radius < 0 || math.IsNaN(tgt.Radius) || math.IsInf(tgt.Radius, 0) {
			return ErrInvalidSnapshot
		}
		if seen[tgt.UnitID] {
			return ErrInvalidSnapshot
		}
		seen[tgt.UnitID] = true
	}
	if _, ok := w.blasts[blastID]; ok {
		return ErrDuplicateBlast
	}
	b := &blast{
		id:       blastID,
		caster:   st.Caster,
		team:     st.Team,
		center:   st.Center,
		radius:   st.Radius,
		targets:  make(map[string]TargetSpec, len(st.Targets)),
		blockers: append([]BlastPlane(nil), st.Blockers...),
		resolved: st.Resolved,
		report:   st.Report,
	}
	for _, tgt := range st.Targets {
		b.targets[tgt.UnitID] = tgt
	}
	w.blasts[blastID] = b
	w.stats.Blasts++
	w.stats.Targets += len(st.Targets)
	if st.Resolved {
		w.stats.Resolved++
	}
	return nil
}

// Stats 返回爆炸与结算计数。
func (w *BlastWave) Stats() BlastStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

func vecDist(a, b Vec3) float64 {
	dx := a.X - b.X
	dy := a.Y - b.Y
	dz := a.Z - b.Z
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func vecDot(a, b Vec3) float64 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z
}

// nearestIntersection 返回从爆心指向目标球心的射线与遮挡平面最近的交点距离。
func nearestIntersection(from, to Vec3, planes []BlastPlane) (float64, bool) {
	dir := Vec3{X: to.X - from.X, Y: to.Y - from.Y, Z: to.Z - from.Z}
	dirLen := math.Sqrt(vecDot(dir, dir))
	if dirLen == 0 {
		return 0, false
	}
	best := math.Inf(1)
	found := false
	for _, p := range planes {
		denom := vecDot(p.Normal, dir)
		if denom == 0 {
			continue
		}
		t := (p.Offset - vecDot(p.Normal, from)) / denom
		if t <= 0 {
			continue
		}
		if d := t * dirLen; d < best {
			best = d
			found = true
		}
	}
	return best, found
}
