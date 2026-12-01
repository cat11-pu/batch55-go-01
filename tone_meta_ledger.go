package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	// ErrNotConfigured 表示母版与时间轴还没有配置。
	ErrNotConfigured = errors.New("ledger not configured")
	// ErrInvalidMaster 表示母版静态元数据或时间轴长度不合法。
	ErrInvalidMaster = errors.New("invalid master metadata")
	// ErrInvalidScene 表示场景边界不合法。
	ErrInvalidScene = errors.New("invalid scene boundary")
	// ErrSceneLimit 表示场景数量超过上限。
	ErrSceneLimit = errors.New("scene limit reached")
	// ErrInvalidDecl 表示声明内容不合法。
	ErrInvalidDecl = errors.New("invalid declaration")
	// ErrFrameOutOfRange 表示帧号落在时间轴之外。
	ErrFrameOutOfRange = errors.New("frame out of range")
	// ErrSnapshotMismatch 表示快照版本或内容与当前实现不一致。
	ErrSnapshotMismatch = errors.New("snapshot mismatch")
)

// maxScenes 是场景边界列表（含固定的 0 号起点）的数量硬上限。
const maxScenes = 64

const sourceMaster = "master"

// ToneMaster 是静态母版元数据的峰值与平均亮度。
type ToneMaster struct {
	PeakNits int
	AvgNits  int
}

// ToneDecl 是一条动态色调映射声明。
type ToneDecl struct {
	Start    int
	PeakNits int
	AvgNits  int
}

// ToneFrame 是某一帧最终生效的色调映射元数据。
type ToneFrame struct {
	Frame    int
	PeakNits int
	AvgNits  int
	Source   string
}

// ToneInterval 是半开区间 [From, To) 内恒定的生效值。
type ToneInterval struct {
	From     int
	To       int
	PeakNits int
	AvgNits  int
	Source   string
}

// ToneLedgerStats 汇总登记与查询计数。
type ToneLedgerStats struct {
	Declarations int
	Rejected     int
	Queries      int
}

// ToneLedgerSnapshot 是时间轴与声明的可持久化快照。
type ToneLedgerSnapshot struct {
	Version     int
	Master      ToneMaster
	TotalFrames int
	Scenes      []int
	Decls       []ToneDecl
	NextDecl    int
	Stats       ToneLedgerStats
}

// ToneMetaLedger 负责汇总静态母版元数据与场景内声明并逐帧裁定生效值。
type ToneMetaLedger struct {
	mu sync.Mutex

	configured  bool
	master      ToneMaster
	totalFrames int
	scenes      []int
	decls       []ToneDecl
	nextDecl    int
	stats       ToneLedgerStats
}

// NewToneMetaLedger 创建一个尚未配置的元数据账本。
func NewToneMetaLedger() *ToneMetaLedger {
	return &ToneMetaLedger{}
}

// Configure 设置静态母版元数据、时间轴长度并复位场景与声明。
func (l *ToneMetaLedger) Configure(master ToneMaster, totalFrames int) error {
	if !masterValid(master, totalFrames) {
		return ErrInvalidMaster
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.configured = true
	l.master = master
	l.totalFrames = totalFrames
	l.scenes = []int{0}
	l.decls = nil
	l.nextDecl = 1
	l.stats = ToneLedgerStats{}
	return nil
}

func masterValid(master ToneMaster, totalFrames int) bool {
	return totalFrames > 0 &&
		master.PeakNits > 0 &&
		master.AvgNits > 0 &&
		master.AvgNits <= master.PeakNits
}

// Master 返回静态母版元数据以及是否已配置。
func (l *ToneMetaLedger) Master() (ToneMaster, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.master, l.configured
}

// TotalFrames 返回时间轴总帧数。
func (l *ToneMetaLedger) TotalFrames() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.totalFrames
}

// RegisterScene 登记一个场景起始帧。
func (l *ToneMetaLedger) RegisterScene(start int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.configured {
		return ErrNotConfigured
	}
	if start <= 0 || start >= l.totalFrames || start <= l.scenes[len(l.scenes)-1] {
		return ErrInvalidScene
	}
	if len(l.scenes) >= maxScenes {
		return ErrSceneLimit
	}

	l.scenes = append(l.scenes, start)
	return nil
}

// Scenes 返回场景起始帧列表副本。
func (l *ToneMetaLedger) Scenes() []int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]int(nil), l.scenes...)
}

// Declare 登记一条动态声明并返回其编号。
func (l *ToneMetaLedger) Declare(decl ToneDecl) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.configured {
		return 0, ErrNotConfigured
	}
	if !declValid(decl, l.totalFrames) {
		l.stats.Rejected++
		return 0, ErrInvalidDecl
	}

	id := l.nextDecl
	l.nextDecl++
	l.decls = append(l.decls, decl)
	l.stats.Declarations++
	return id, nil
}

func declValid(decl ToneDecl, totalFrames int) bool {
	return decl.Start >= 0 && decl.Start < totalFrames &&
		decl.PeakNits > 0 && decl.AvgNits > 0
}

// Declarations 返回声明列表副本。
func (l *ToneMetaLedger) Declarations() []ToneDecl {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]ToneDecl(nil), l.decls...)
}

// Effective 返回指定帧最终生效的元数据。
func (l *ToneMetaLedger) Effective(frame int) (ToneFrame, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.configured {
		return ToneFrame{}, ErrNotConfigured
	}
	if frame < 0 || frame >= l.totalFrames {
		return ToneFrame{}, ErrFrameOutOfRange
	}

	l.stats.Queries++
	return l.resolveLocked(frame), nil
}

// resolveLocked 裁定 frame 的唯一生效值；调用方必须持有 l.mu。
func (l *ToneMetaLedger) resolveLocked(frame int) ToneFrame {
	best := -1
	for i := range l.decls {
		decl := l.decls[i]
		if decl.Start > frame {
			continue
		}
		_, sceneEnd := l.sceneBoundsLocked(decl.Start)
		if frame >= sceneEnd {
			continue
		}
		// 按登记顺序扫描：起点更晚者接管；起点相同则后登记者（下标更大）胜出。
		if best == -1 || decl.Start >= l.decls[best].Start {
			best = i
		}
	}

	if best == -1 {
		return ToneFrame{
			Frame:    frame,
			PeakNits: l.master.PeakNits,
			AvgNits:  l.master.AvgNits,
			Source:   sourceMaster,
		}
	}

	decl := l.decls[best]
	peak := minInt(decl.PeakNits, l.master.PeakNits)
	avg := minInt(decl.AvgNits, peak)
	return ToneFrame{
		Frame:    frame,
		PeakNits: peak,
		AvgNits:  avg,
		Source:   fmt.Sprintf("decl:%d", best+1),
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// sceneBoundsLocked 返回 frame 所在场景的半开区间 [start, end)；调用方必须持有 l.mu。
func (l *ToneMetaLedger) sceneBoundsLocked(frame int) (start, end int) {
	index := 0
	for i, sceneStart := range l.scenes {
		if sceneStart <= frame {
			index = i
			continue
		}
		break
	}

	start = l.scenes[index]
	end = l.totalFrames
	if index+1 < len(l.scenes) {
		end = l.scenes[index+1]
	}
	return start, end
}

// SceneAt 返回指定帧所在场景的半开区间。
func (l *ToneMetaLedger) SceneAt(frame int) (start, end int, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.configured {
		return 0, 0, ErrNotConfigured
	}
	if frame < 0 || frame >= l.totalFrames {
		return 0, 0, ErrFrameOutOfRange
	}

	start, end = l.sceneBoundsLocked(frame)
	return start, end, nil
}

// IntervalTable 返回无缝覆盖整条时间轴的半开区间表。
func (l *ToneMetaLedger) IntervalTable() ([]ToneInterval, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.configured {
		return nil, ErrNotConfigured
	}

	breakpointSet := make(map[int]struct{}, len(l.scenes)+len(l.decls)+2)
	breakpointSet[0] = struct{}{}
	breakpointSet[l.totalFrames] = struct{}{}
	for _, sceneStart := range l.scenes {
		breakpointSet[sceneStart] = struct{}{}
	}
	for _, decl := range l.decls {
		breakpointSet[decl.Start] = struct{}{}
	}

	breakpoints := make([]int, 0, len(breakpointSet))
	for point := range breakpointSet {
		breakpoints = append(breakpoints, point)
	}
	sort.Ints(breakpoints)

	table := make([]ToneInterval, 0, len(breakpoints)-1)
	for i := 0; i+1 < len(breakpoints); i++ {
		from, to := breakpoints[i], breakpoints[i+1]
		effective := l.resolveLocked(from)
		interval := ToneInterval{
			From:     from,
			To:       to,
			PeakNits: effective.PeakNits,
			AvgNits:  effective.AvgNits,
			Source:   effective.Source,
		}

		if len(table) > 0 {
			last := &table[len(table)-1]
			if last.To == interval.From &&
				last.PeakNits == interval.PeakNits &&
				last.AvgNits == interval.AvgNits &&
				last.Source == interval.Source {
				last.To = interval.To
				continue
			}
		}
		table = append(table, interval)
	}

	return table, nil
}

// Reset 清空声明与登记计数，保留母版与场景，并把声明编号重置为 1。
func (l *ToneMetaLedger) Reset() error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.decls = nil
	l.nextDecl = 1
	l.stats = ToneLedgerStats{}
	return nil
}

// Snapshot 导出母版、场景、声明与计数。
func (l *ToneMetaLedger) Snapshot() ToneLedgerSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	return ToneLedgerSnapshot{
		Version:     1,
		Master:      l.master,
		TotalFrames: l.totalFrames,
		Scenes:      append([]int(nil), l.scenes...),
		Decls:       append([]ToneDecl(nil), l.decls...),
		NextDecl:    l.nextDecl,
		Stats:       l.stats,
	}
}

// Restore 从快照恢复母版、场景与声明；快照必须版本为 1 且自洽。
func (l *ToneMetaLedger) Restore(snap ToneLedgerSnapshot) error {
	if !snapshotSelfConsistent(snap) {
		return ErrSnapshotMismatch
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.configured = true
	l.master = snap.Master
	l.totalFrames = snap.TotalFrames
	l.scenes = append([]int(nil), snap.Scenes...)
	l.decls = append([]ToneDecl(nil), snap.Decls...)
	l.nextDecl = snap.NextDecl
	l.stats = snap.Stats
	return nil
}

// snapshotSelfConsistent 校验快照版本以及母版、时间轴与场景列表的自洽性。
func snapshotSelfConsistent(snap ToneLedgerSnapshot) bool {
	if snap.Version != 1 || !masterValid(snap.Master, snap.TotalFrames) {
		return false
	}
	if len(snap.Scenes) == 0 || len(snap.Scenes) > maxScenes || snap.Scenes[0] != 0 {
		return false
	}
	for i, sceneStart := range snap.Scenes {
		if sceneStart < 0 || sceneStart >= snap.TotalFrames {
			return false
		}
		if i > 0 && sceneStart <= snap.Scenes[i-1] {
			return false
		}
	}
	for _, decl := range snap.Decls {
		if !declValid(decl, snap.TotalFrames) {
			return false
		}
	}
	if snap.NextDecl < 1 || snap.NextDecl != len(snap.Decls)+1 {
		return false
	}
	if snap.Stats.Declarations != len(snap.Decls) ||
		snap.Stats.Rejected < 0 || snap.Stats.Queries < 0 {
		return false
	}
	return true
}

// Stats 返回登记与查询计数。
func (l *ToneMetaLedger) Stats() ToneLedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stats
}
