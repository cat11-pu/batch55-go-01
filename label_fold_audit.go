package task

import (
	"errors"
	"strings"
	"sync"
)

var (
	// ErrUnknownStage 表示阶段名不在配置里。
	ErrUnknownStage = errors.New("unknown stage")
	// ErrInvalidEntry 表示黑名单条目的类型或模式不合法。
	ErrInvalidEntry = errors.New("invalid deny entry")
	// ErrEmptyLabel 表示待检查标签为空。
	ErrEmptyLabel = errors.New("empty label")
	// ErrFoldBudget 表示折叠后的展开长度超过上限。
	ErrFoldBudget = errors.New("fold budget exceeded")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state version mismatch")
)

// 四个折叠阶段的名字。
const (
	StageMarks    = "marks"
	StageWidth    = "width"
	StageLower    = "lower"
	StageSkeleton = "skeleton"
)

// StageConfig 是一个阶段的开关。
type StageConfig struct {
	Name    string
	Enabled bool
}

// FoldConfig 是折叠流水线的配置。
type FoldConfig struct {
	MaxExpanded int
	Stages      []StageConfig
}

// DenyEntry 是一条黑名单条目。
type DenyEntry struct {
	Pattern string
	Kind    string
}

// StageResult 是一个阶段的输入输出与是否变化。
type StageResult struct {
	Stage   string
	In      string
	Out     string
	Changed bool
}

// FoldTrace 是一次完整折叠的全部阶段结果。
type FoldTrace struct {
	Skeleton string
	Stages   []StageResult
	Rejected bool
}

// Verdict 是一次黑名单检查结论。
type Verdict struct {
	Hit      bool
	Pattern  string
	Kind     string
	Stage    string
	Skeleton string
}

// FoldState 是可持久化的折叠配置快照。
type FoldState struct {
	Version     int
	MaxExpanded int
	Stages      []StageConfig
	Denylist    []DenyEntry
}

// FoldStats 汇总折叠与检查计数。
type FoldStats struct {
	Folds    int
	Checks   int
	Hits     int
	Rejected int
}

// FoldAudit 按阶段折叠账号标签并比对黑名单。
type FoldAudit struct {
	mu sync.RWMutex

	maxExpanded int
	stages      []StageConfig
	denylist    []DenyEntry
	stats       FoldStats
}

var defaultStages = []StageConfig{
	{Name: StageMarks, Enabled: true},
	{Name: StageWidth, Enabled: true},
	{Name: StageLower, Enabled: true},
	{Name: StageSkeleton, Enabled: true},
}

// NewFoldAudit 创建折叠审计器。
func NewFoldAudit(cfg FoldConfig) *FoldAudit {
	return &FoldAudit{
		maxExpanded: cfg.MaxExpanded,
		stages:      normalizeStages(cfg.Stages, true),
		denylist:    []DenyEntry{},
	}
}

// LoadDenylist 整体替换黑名单条目。
func (a *FoldAudit) LoadDenylist(entries []DenyEntry) error {
	normalized, err := normalizeDenylist(entries)
	if err != nil {
		return err
	}

	a.mu.Lock()
	a.denylist = normalized
	a.mu.Unlock()
	return nil
}

// Fold 执行一次折叠流水线。
func (a *FoldAudit) Fold(label string) FoldTrace {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.stats.Folds++
	return a.foldLocked(label)
}

// Check 折叠标签并比对黑名单。
func (a *FoldAudit) Check(label string) (Verdict, error) {
	if label == "" {
		return Verdict{}, ErrEmptyLabel
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.stats.Checks++
	trace := a.foldLocked(label)
	verdict := Verdict{Skeleton: trace.Skeleton}
	if trace.Rejected {
		a.stats.Rejected++
		return verdict, ErrFoldBudget
	}

	for _, entry := range a.denylist {
		if denyMatches(entry, trace.Skeleton) {
			verdict.Hit = true
			verdict.Pattern = entry.Pattern
			verdict.Kind = entry.Kind
			verdict.Stage = lastChangedStage(trace.Stages)
			a.stats.Hits++
			return verdict, nil
		}
	}

	return verdict, nil
}

// Explain 返回发生变化的阶段结果。
func (a *FoldAudit) Explain(label string) []StageResult {
	a.mu.RLock()
	defer a.mu.RUnlock()

	trace := a.foldLocked(label)
	changed := make([]StageResult, 0, len(trace.Stages))
	for _, result := range trace.Stages {
		if result.Changed {
			changed = append(changed, result)
		}
	}
	return changed
}

// SetStage 切换一个阶段的开关。
func (a *FoldAudit) SetStage(name string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	for i := range a.stages {
		if a.stages[i].Name == name {
			a.stages[i].Enabled = enabled
			return nil
		}
	}
	return ErrUnknownStage
}

// StageOrder 返回配置里的阶段顺序。
func (a *FoldAudit) StageOrder() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()

	order := make([]string, len(a.stages))
	for i, stage := range a.stages {
		order[i] = stage.Name
	}
	return order
}

// Snapshot 导出配置与黑名单。
func (a *FoldAudit) Snapshot() (FoldState, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	stages := make([]StageConfig, len(a.stages))
	copy(stages, a.stages)
	denylist := make([]DenyEntry, len(a.denylist))
	copy(denylist, a.denylist)

	return FoldState{
		Version:     1,
		MaxExpanded: a.maxExpanded,
		Stages:      stages,
		Denylist:    denylist,
	}, nil
}

// Restore 从快照恢复配置与黑名单。
func (a *FoldAudit) Restore(s FoldState) error {
	if s.Version != 1 {
		return ErrStateMismatch
	}

	stages := normalizeStages(s.Stages, false)
	denylist, err := normalizeDenylist(s.Denylist)
	if err != nil {
		return err
	}

	a.mu.Lock()
	a.maxExpanded = s.MaxExpanded
	a.stages = stages
	a.denylist = denylist
	a.mu.Unlock()
	return nil
}

// Stats 返回折叠与检查计数。
func (a *FoldAudit) Stats() FoldStats {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.stats
}

// Reset 只清空计数，保留配置与黑名单。
func (a *FoldAudit) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stats = FoldStats{}
}

func (a *FoldAudit) foldLocked(label string) FoldTrace {
	current := label
	results := make([]StageResult, 0, len(a.stages))

	for _, stage := range a.stages {
		if !stage.Enabled {
			continue
		}
		next := foldStage(stage.Name, current)
		results = append(results, StageResult{
			Stage:   stage.Name,
			In:      current,
			Out:     next,
			Changed: next != current,
		})
		current = next
	}

	return FoldTrace{
		Skeleton: current,
		Stages:   results,
		Rejected: a.maxExpanded > 0 && len(current) > a.maxExpanded,
	}
}

func foldStage(name, value string) string {
	switch name {
	case StageMarks:
		return removeCombiningMarks(value)
	case StageWidth:
		return foldWidth(value)
	case StageLower:
		return strings.ToLower(value)
	case StageSkeleton:
		return foldSkeleton(value)
	default:
		return value
	}
}

func removeCombiningMarks(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if r >= '\u0300' && r <= '\u036f' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func foldWidth(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch {
		case r == '\u3000':
			b.WriteByte(' ')
		case r >= '\uff01' && r <= '\uff5e':
			b.WriteRune(r - 0xfee0)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func foldSkeleton(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if replacement, ok := skeletonMap[r]; ok {
			b.WriteRune(replacement)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func lastChangedStage(stages []StageResult) string {
	last := ""
	for _, result := range stages {
		if result.Changed {
			last = result.Stage
		}
	}
	return last
}

func denyMatches(entry DenyEntry, skeleton string) bool {
	switch entry.Kind {
	case "exact":
		return skeleton == entry.Pattern
	case "prefix":
		return strings.HasPrefix(skeleton, entry.Pattern)
	case "suffix":
		return strings.HasSuffix(skeleton, entry.Pattern)
	default:
		return false
	}
}

func normalizeStages(stages []StageConfig, useDefaults bool) []StageConfig {
	if len(stages) == 0 && useDefaults {
		return append([]StageConfig(nil), defaultStages...)
	}

	normalized := make([]StageConfig, 0, len(stages))
	seen := make(map[string]bool, len(stages))
	for _, stage := range stages {
		if !knownStage(stage.Name) || seen[stage.Name] {
			continue
		}
		seen[stage.Name] = true
		normalized = append(normalized, stage)
	}
	return normalized
}

func knownStage(name string) bool {
	switch name {
	case StageMarks, StageWidth, StageLower, StageSkeleton:
		return true
	default:
		return false
	}
}

func normalizeDenylist(entries []DenyEntry) ([]DenyEntry, error) {
	normalized := make([]DenyEntry, 0, len(entries))
	for _, entry := range entries {
		kind := entry.Kind
		if kind == "" {
			kind = "exact"
		}
		if entry.Pattern == "" || (kind != "exact" && kind != "prefix" && kind != "suffix") {
			return nil, ErrInvalidEntry
		}
		normalized = append(normalized, DenyEntry{Pattern: entry.Pattern, Kind: kind})
	}
	return normalized, nil
}

// skeletonMap 只折同形字符，不改 ASCII 字母的大小写；大小写由 lower 阶段负责。
var skeletonMap = map[rune]rune{
	'\u00d8': 'O', '\u00f8': 'o',
	'\u0110': 'D', '\u0111': 'd',
	'\u0126': 'H', '\u0127': 'h',
	'\u0131': 'i',
	'\u0141': 'L', '\u0142': 'l',
	'\u0166': 'T', '\u0167': 't',
	'\u017F': 's',
	'\u0180': 'b', '\u0188': 'c', '\u018c': 'd',
	'\u0192': 'f', '\u0197': 'I', '\u0199': 'k',
	'\u019A': 'l', '\u019B': 'l', '\u019D': 'N',
	'\u019E': 'n', '\u01A5': 'p', '\u01AB': 't',
	'\u01AD': 't', '\u01B4': 'y', '\u01B6': 'z',
	'\u0251': 'a', '\u0257': 'd', '\u0259': 'e',
	'\u025B': 'e', '\u0261': 'g', '\u026A': 'I',
	'\u026B': 'l', '\u026D': 'l', '\u026F': 'm',
	'\u0271': 'm', '\u0274': 'N', '\u0280': 'R',
	'\u0281': 'R', '\u0288': 't', '\u0289': 'u',
	'\u028A': 'u', '\u028B': 'v', '\u028C': 'v',
	'\u0290': 'z', '\u0291': 'z',
	'\u037E': ';',
	'\u0391': 'A', '\u0392': 'B', '\u0395': 'E',
	'\u0396': 'Z', '\u0397': 'H', '\u0399': 'I',
	'\u039A': 'K', '\u039C': 'M', '\u039D': 'N',
	'\u039F': 'O', '\u03A1': 'P', '\u03A4': 'T',
	'\u03A5': 'Y', '\u03A7': 'X',
	'\u03B1': 'a', '\u03B2': 'b', '\u03B5': 'e',
	'\u03B7': 'n', '\u03B9': 'i', '\u03BA': 'k',
	'\u03BC': 'u', '\u03BD': 'v', '\u03BF': 'o',
	'\u03C1': 'p', '\u03C4': 't', '\u03C5': 'u',
	'\u03C7': 'x', '\u03C9': 'w', '\u03F2': 'c',
	'\u03F3': 'j',
	'\u0405': 'S', '\u0455': 's',
	'\u0406': 'I', '\u0456': 'i',
	'\u0408': 'J', '\u0458': 'j',
	'\u0410': 'A', '\u0430': 'a',
	'\u0412': 'B', '\u0432': 'b',
	'\u0415': 'E', '\u0435': 'e',
	'\u0417': '3', '\u0437': '3',
	'\u041A': 'K', '\u043A': 'k',
	'\u041C': 'M', '\u043C': 'm',
	'\u041D': 'H', '\u043D': 'h',
	'\u041E': 'O', '\u043E': 'o',
	'\u0420': 'P', '\u0440': 'p',
	'\u0421': 'C', '\u0441': 'c',
	'\u0422': 'T', '\u0442': 't',
	'\u0423': 'Y', '\u0443': 'y',
	'\u0425': 'X', '\u0445': 'x',
	'\u3007': 'o',
	'\u2010': '-', '\u2011': '-', '\u2012': '-',
	'\u2013': '-', '\u2014': '-', '\u2212': '-',
	'\u2018': '\'', '\u2019': '\'',
	'\u201C': '"', '\u201D': '"',
}
