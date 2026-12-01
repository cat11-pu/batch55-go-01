package task

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	// RelationDom 表示左区间支配右区间。
	RelationDom = "dom"
	// RelationDomBy 表示右区间支配左区间。
	RelationDomBy = "domby"
	// RelationEqual 表示两个区间相同。
	RelationEqual = "eq"
	// RelationIncomp 表示两个区间不可比。
	RelationIncomp = "incomp"
)

const snapshotVersion = 1

var (
	// ErrInvalidInput 表示级别表、类别上限或规则参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidRange 表示区间标签格式不合法。
	ErrInvalidRange = errors.New("invalid range")
	// ErrUnknownLevel 表示敏感级别不在顺序表里。
	ErrUnknownLevel = errors.New("unknown level")
	// ErrUnknownCategory 表示类别编号越界。
	ErrUnknownCategory = errors.New("unknown category")
)

// MlsRange 是一个解析后的敏感区间。
type MlsRange struct {
	Low      string
	High     string
	LowCats  []int
	HighCats []int
}

// TransitionRule 是一条区间转换规则。
type TransitionRule struct {
	SourceType string
	TargetType string
	Class      string
	Range      string
	Version    int
}

// MlsRangeStats 汇总级别表、规则与判定计数。
type MlsRangeStats struct {
	Levels   int
	MaxCats  int
	Compares int
	Resolves int
	Rules    int
}

// MlsRangeSnapshot 是级别表与规则表的可持久化快照。
type MlsRangeSnapshot struct {
	Version int
	Levels  []string
	MaxCats int
	Rules   []TransitionRule
}

type ruleKey struct {
	sourceType string
	targetType string
	class      string
}

// MlsRangeResolver 维护敏感级别顺序表、类别位图与区间转换规则。
//
// 级别表按敏感程度从低到高排列；区间比较先比较两端级别的顺序位次，
// 只有两端级别完全相同时才进一步比较两端类别集合。解析器状态与规则表
// 全部由同一把读写锁保护。
type MlsRangeResolver struct {
	mu       sync.RWMutex
	levels   []string
	index    map[string]int
	maxCats  int
	compares int
	resolves int
	rules    map[ruleKey][]TransitionRule
	ruleLog  []TransitionRule
}

// NewMlsRangeResolver 用低到高排列的级别表与类别上限建解析器。
func NewMlsRangeResolver(levels []string, maxCats int) (*MlsRangeResolver, error) {
	copied, index, err := buildLevelIndex(levels)
	if err != nil {
		return nil, err
	}
	if maxCats <= 0 {
		return nil, ErrInvalidInput
	}
	return &MlsRangeResolver{
		levels:  copied,
		index:   index,
		maxCats: maxCats,
		rules:   make(map[ruleKey][]TransitionRule),
	}, nil
}

func buildLevelIndex(levels []string) ([]string, map[string]int, error) {
	if len(levels) == 0 {
		return nil, nil, ErrInvalidInput
	}
	copied := make([]string, len(levels))
	index := make(map[string]int, len(levels))
	for position, name := range levels {
		if name == "" {
			return nil, nil, ErrInvalidInput
		}
		if _, exists := index[name]; exists {
			return nil, nil, ErrInvalidInput
		}
		copied[position] = name
		index[name] = position
	}
	return copied, index, nil
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneInts(in []int) []int {
	out := make([]int, len(in))
	copy(out, in)
	return out
}

func sortedIntSet(set map[int]struct{}) []int {
	out := make([]int, 0, len(set))
	for category := range set {
		out = append(out, category)
	}
	sort.Ints(out)
	return out
}

// sortedUniqueCats 返回升序去重后的类别集合。
func sortedUniqueCats(categories []int) []int {
	seen := make(map[int]struct{}, len(categories))
	for _, category := range categories {
		seen[category] = struct{}{}
	}
	return sortedIntSet(seen)
}

// Levels 按低到高返回级别表副本。
func (r *MlsRangeResolver) Levels() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneStrings(r.levels)
}

// Parse 把一个区间标签解析成级别与类别集合。
//
// 支持四类写法：sL、sL-sH、sL:c0,c1、sL-sH:c0,c1.c3。
// 单级别标签的类别同时作用于低端与高端；区间标签不带点时类别只作用于
// 高端；带点时点左侧为低端类别段、右侧为高端类别段。
func (r *MlsRangeResolver) Parse(label string) (MlsRange, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return parseLabel(label, r.index, r.maxCats)
}

func parseLabel(label string, levelIndex map[string]int, maxCats int) (MlsRange, error) {
	if label == "" {
		return MlsRange{}, ErrInvalidRange
	}

	levelPart := label
	categoryPart := ""
	hasCategoryPart := false
	if colon := strings.IndexByte(label, ':'); colon >= 0 {
		levelPart = label[:colon]
		categoryPart = label[colon+1:]
		hasCategoryPart = true
		if categoryPart == "" {
			return MlsRange{}, ErrInvalidRange
		}
	}

	lowName, highName, isRange, err := splitLevelPart(levelPart)
	if err != nil {
		return MlsRange{}, err
	}
	if lowName == "" || highName == "" {
		return MlsRange{}, ErrInvalidRange
	}
	lowRank, lowKnown := levelIndex[lowName]
	if !lowKnown {
		return MlsRange{}, ErrUnknownLevel
	}
	highRank, highKnown := levelIndex[highName]
	if !highKnown {
		return MlsRange{}, ErrUnknownLevel
	}
	if lowRank > highRank {
		return MlsRange{}, ErrInvalidRange
	}

	parsed := MlsRange{
		Low:      lowName,
		High:     highName,
		LowCats:  []int{},
		HighCats: []int{},
	}
	if !hasCategoryPart {
		return parsed, nil
	}

	segments := strings.Split(categoryPart, ".")
	switch len(segments) {
	case 1:
		categories, parseErr := parseCategoryList(segments[0], maxCats)
		if parseErr != nil {
			return MlsRange{}, parseErr
		}
		normalized := sortedUniqueCats(categories)
		if isRange {
			// 区间不带点：类别只作用于高端。
			parsed.LowCats = []int{}
			parsed.HighCats = normalized
		} else {
			// 单级别：同一类别集合同时作用于低端与高端。
			parsed.LowCats = normalized
			parsed.HighCats = cloneInts(normalized)
		}
	case 2:
		lowCategories, parseErr := parseCategoryList(segments[0], maxCats)
		if parseErr != nil {
			return MlsRange{}, parseErr
		}
		highCategories, parseErr := parseCategoryList(segments[1], maxCats)
		if parseErr != nil {
			return MlsRange{}, parseErr
		}
		parsed.LowCats = sortedUniqueCats(lowCategories)
		parsed.HighCats = sortedUniqueCats(highCategories)
	default:
		return MlsRange{}, ErrInvalidRange
	}

	return parsed, nil
}

func splitLevelPart(part string) (low string, high string, isRange bool, err error) {
	if strings.IndexByte(part, '-') < 0 {
		return part, part, false, nil
	}
	pieces := strings.Split(part, "-")
	if len(pieces) != 2 {
		return "", "", false, ErrInvalidRange
	}
	return pieces[0], pieces[1], true, nil
}

func parseCategoryList(list string, maxCats int) ([]int, error) {
	if list == "" {
		return nil, ErrInvalidRange
	}
	tokens := strings.Split(list, ",")
	categories := make([]int, 0, len(tokens))
	for _, token := range tokens {
		category, err := parseCategoryToken(token)
		if err != nil {
			return nil, err
		}
		if category >= maxCats {
			return nil, ErrUnknownCategory
		}
		categories = append(categories, category)
	}
	return categories, nil
}

func parseCategoryToken(token string) (int, error) {
	if len(token) < 2 || token[0] != 'c' {
		return 0, ErrInvalidRange
	}
	digits := token[1:]
	for _, ch := range digits {
		if ch < '0' || ch > '9' {
			return 0, ErrInvalidRange
		}
	}
	category, err := strconv.Atoi(digits)
	if err != nil {
		return 0, ErrInvalidRange
	}
	return category, nil
}

// Compare 返回两个区间的支配关系。
//
// 先比较两端敏感级别的顺序位次：a 的低端与高端都不低于 b 时为 dom，
// 都不高于 b 时为 domby；两端级别位次完全相同时再按两端类别集合判定；
// 端点交叉（单侧占优）一律 incomp。
func (r *MlsRangeResolver) Compare(a, b string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.compares++
	left, err := parseLabel(a, r.index, r.maxCats)
	if err != nil {
		return "", err
	}
	right, err := parseLabel(b, r.index, r.maxCats)
	if err != nil {
		return "", err
	}
	return compareParsed(left, right, r.index), nil
}

func compareParsed(a, b MlsRange, levelIndex map[string]int) string {
	aLowRank := levelIndex[a.Low]
	aHighRank := levelIndex[a.High]
	bLowRank := levelIndex[b.Low]
	bHighRank := levelIndex[b.High]

	lowNotLower := aLowRank >= bLowRank
	highNotLower := aHighRank >= bHighRank
	lowNotHigher := aLowRank <= bLowRank
	highNotHigher := aHighRank <= bHighRank

	if lowNotLower && highNotLower {
		if lowNotHigher && highNotHigher {
			return compareEndpointCategories(a, b)
		}
		return RelationDom
	}
	if lowNotHigher && highNotHigher {
		return RelationDomBy
	}
	return RelationIncomp
}

// compareEndpointCategories 仅在两端级别位次都相等时调用。
func compareEndpointCategories(a, b MlsRange) string {
	lowADominates := categorySuperset(a.LowCats, b.LowCats)
	highADominates := categorySuperset(a.HighCats, b.HighCats)
	lowBDominates := categorySuperset(b.LowCats, a.LowCats)
	highBDominates := categorySuperset(b.HighCats, a.HighCats)

	if categorySetsEqual(a.LowCats, b.LowCats) && categorySetsEqual(a.HighCats, b.HighCats) {
		return RelationEqual
	}
	if lowADominates && highADominates {
		return RelationDom
	}
	if lowBDominates && highBDominates {
		return RelationDomBy
	}
	return RelationIncomp
}

// categorySuperset 判断 set 是否包含 subset 中的全部类别。
func categorySuperset(set, subset []int) bool {
	if len(subset) == 0 {
		return true
	}
	members := make(map[int]struct{}, len(set))
	for _, category := range set {
		members[category] = struct{}{}
	}
	for _, category := range subset {
		if _, ok := members[category]; !ok {
			return false
		}
	}
	return true
}

func categorySetsEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	members := make(map[int]struct{}, len(a))
	for _, category := range a {
		members[category] = struct{}{}
	}
	for _, category := range b {
		if _, ok := members[category]; !ok {
			return false
		}
	}
	return true
}

// Covers 判断外层区间是否按区间包含覆盖内层区间：
// outer 低端不高于 inner 低端且 outer 高端不低于 inner 高端。
// 覆盖判定只看敏感级别端点，不比较类别集合。
func (r *MlsRangeResolver) Covers(outer, inner string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	outerRange, err := parseLabel(outer, r.index, r.maxCats)
	if err != nil {
		return false, err
	}
	innerRange, err := parseLabel(inner, r.index, r.maxCats)
	if err != nil {
		return false, err
	}
	return coversParsed(outerRange, innerRange, r.index), nil
}

func coversParsed(outer, inner MlsRange, levelIndex map[string]int) bool {
	return levelIndex[outer.Low] <= levelIndex[inner.Low] &&
		levelIndex[outer.High] >= levelIndex[inner.High]
}

// UnionCategories 返回两个类别集合的升序去重并集。
func (r *MlsRangeResolver) UnionCategories(a, b []int) []int {
	combined := make([]int, 0, len(a)+len(b))
	combined = append(combined, a...)
	combined = append(combined, b...)
	return sortedUniqueCats(combined)
}

// IntersectCategories 返回两个类别集合的升序去重交集。
func (r *MlsRangeResolver) IntersectCategories(a, b []int) []int {
	other := make(map[int]struct{}, len(b))
	for _, category := range b {
		other[category] = struct{}{}
	}
	intersection := make(map[int]struct{})
	for _, category := range a {
		if _, ok := other[category]; ok {
			intersection[category] = struct{}{}
		}
	}
	return sortedIntSet(intersection)
}

// DiffCategories 返回在 a 中但不在 b 中的类别，升序去重。
func (r *MlsRangeResolver) DiffCategories(a, b []int) []int {
	other := make(map[int]struct{}, len(b))
	for _, category := range b {
		other[category] = struct{}{}
	}
	difference := make(map[int]struct{})
	for _, category := range a {
		if _, ok := other[category]; !ok {
			difference[category] = struct{}{}
		}
	}
	return sortedIntSet(difference)
}

// AddRule 注册一条转换规则，同键的后注册版本覆盖先注册版本，
// 但全部版本都保留在历史中。
func (r *MlsRangeResolver) AddRule(sourceType, targetType, class, rng string) error {
	if sourceType == "" || targetType == "" || class == "" {
		return ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rules == nil {
		r.rules = make(map[ruleKey][]TransitionRule)
	}
	if _, err := parseLabel(rng, r.index, r.maxCats); err != nil {
		return err
	}
	key := ruleKey{sourceType: sourceType, targetType: targetType, class: class}
	history := r.rules[key]
	rule := TransitionRule{
		SourceType: sourceType,
		TargetType: targetType,
		Class:      class,
		Range:      rng,
		Version:    len(history) + 1,
	}
	r.rules[key] = append(history, rule)
	r.ruleLog = append(r.ruleLog, rule)
	return nil
}

// Rule 返回某个键当前生效（最新注册）的转换规则。
func (r *MlsRangeResolver) Rule(sourceType, targetType, class string) (TransitionRule, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	history := r.rules[ruleKey{sourceType: sourceType, targetType: targetType, class: class}]
	if len(history) == 0 {
		return TransitionRule{}, false
	}
	return history[len(history)-1], true
}

// RuleHistory 按注册顺序返回某个键的全部规则版本副本。
func (r *MlsRangeResolver) RuleHistory(sourceType, targetType, class string) []TransitionRule {
	r.mu.RLock()
	defer r.mu.RUnlock()
	history := r.rules[ruleKey{sourceType: sourceType, targetType: targetType, class: class}]
	if len(history) == 0 {
		return nil
	}
	return append([]TransitionRule(nil), history...)
}

// Resolve 判断某个键当前生效的规则区间能否同时覆盖进程源区间与请求区间。
// 两个区间都被规则区间包含时返回规则区间与 true；否则返回 false。
func (r *MlsRangeResolver) Resolve(sourceType, targetType, class, processRange, requestRange string) (string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resolves++

	process, err := parseLabel(processRange, r.index, r.maxCats)
	if err != nil {
		return "", false, err
	}
	request, err := parseLabel(requestRange, r.index, r.maxCats)
	if err != nil {
		return "", false, err
	}

	key := ruleKey{sourceType: sourceType, targetType: targetType, class: class}
	history := r.rules[key]
	if len(history) == 0 {
		return "", false, nil
	}
	rule := history[len(history)-1]
	ruleRange, err := parseLabel(rule.Range, r.index, r.maxCats)
	if err != nil {
		return rule.Range, false, err
	}
	coversProcess := coversParsed(ruleRange, process, r.index)
	coversRequest := coversParsed(ruleRange, request, r.index)
	return rule.Range, coversProcess && coversRequest, nil
}

// Stats 返回级别、类别上限、判定计数与规则键数。
func (r *MlsRangeResolver) Stats() MlsRangeStats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return MlsRangeStats{
		Levels:   len(r.levels),
		MaxCats:  r.maxCats,
		Compares: r.compares,
		Resolves: r.resolves,
		Rules:    len(r.rules),
	}
}

// Snapshot 导出固定版本 1 的级别表与全部规则版本（按注册顺序）。
func (r *MlsRangeResolver) Snapshot() MlsRangeSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rules := make([]TransitionRule, len(r.ruleLog))
	copy(rules, r.ruleLog)
	return MlsRangeSnapshot{
		Version: snapshotVersion,
		Levels:  cloneStrings(r.levels),
		MaxCats: r.maxCats,
		Rules:   rules,
	}
}

// Restore 从版本 1 的快照重建级别表与规则表。
//
// 快照版本不符、级别表或任一规则区间非法时返回错误，且当前状态保持不变。
func (r *MlsRangeResolver) Restore(snap MlsRangeSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}
	levels, levelIndex, err := buildLevelIndex(snap.Levels)
	if err != nil {
		return err
	}
	if snap.MaxCats <= 0 {
		return ErrInvalidInput
	}

	rules := make(map[ruleKey][]TransitionRule)
	log := make([]TransitionRule, 0, len(snap.Rules))
	for _, rule := range snap.Rules {
		if rule.SourceType == "" || rule.TargetType == "" || rule.Class == "" {
			return ErrInvalidInput
		}
		if _, parseErr := parseLabel(rule.Range, levelIndex, snap.MaxCats); parseErr != nil {
			return parseErr
		}
		key := ruleKey{sourceType: rule.SourceType, targetType: rule.TargetType, class: rule.Class}
		rules[key] = append(rules[key], rule)
		log = append(log, rule)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.levels = levels
	r.index = levelIndex
	r.maxCats = snap.MaxCats
	r.rules = rules
	r.ruleLog = log
	r.compares = 0
	r.resolves = 0
	return nil
}
