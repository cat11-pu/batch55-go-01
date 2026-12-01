package task

import "errors"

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

var (
	errNotImplemented = errors.New("not implemented")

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

// MlsRangeResolver 维护敏感级别顺序表、类别位图与区间转换规则。
type MlsRangeResolver struct{}

// NewMlsRangeResolver 用低到高排列的级别表与类别上限建解析器。
func NewMlsRangeResolver(levels []string, maxCats int) (*MlsRangeResolver, error) {
	return nil, errNotImplemented
}

// Levels 按低到高返回级别表副本。
func (r *MlsRangeResolver) Levels() []string {
	return nil
}

// Parse 把一个区间标签解析成级别与类别集合。
func (r *MlsRangeResolver) Parse(label string) (MlsRange, error) {
	return MlsRange{}, errNotImplemented
}

// Compare 返回两个区间的支配关系。
func (r *MlsRangeResolver) Compare(a, b string) (string, error) {
	return "", errNotImplemented
}

// Covers 判断外层区间是否覆盖内层区间。
func (r *MlsRangeResolver) Covers(outer, inner string) (bool, error) {
	return false, errNotImplemented
}

// UnionCategories 返回两个类别集合的并集。
func (r *MlsRangeResolver) UnionCategories(a, b []int) []int {
	return nil
}

// IntersectCategories 返回两个类别集合的交集。
func (r *MlsRangeResolver) IntersectCategories(a, b []int) []int {
	return nil
}

// DiffCategories 返回在 a 中但不在 b 中的类别。
func (r *MlsRangeResolver) DiffCategories(a, b []int) []int {
	return nil
}

// AddRule 注册一条转换规则，同键的后注册版本覆盖先注册版本。
func (r *MlsRangeResolver) AddRule(sourceType, targetType, class, rng string) error {
	return errNotImplemented
}

// Rule 返回某个键当前生效的转换规则。
func (r *MlsRangeResolver) Rule(sourceType, targetType, class string) (TransitionRule, bool) {
	return TransitionRule{}, false
}

// RuleHistory 返回某个键的全部历史版本。
func (r *MlsRangeResolver) RuleHistory(sourceType, targetType, class string) []TransitionRule {
	return nil
}

// Resolve 判断某个键的规则能否同时覆盖进程源区间与请求区间。
func (r *MlsRangeResolver) Resolve(sourceType, targetType, class, processRange, requestRange string) (string, bool, error) {
	return "", false, errNotImplemented
}

// Stats 返回级别、规则与判定计数。
func (r *MlsRangeResolver) Stats() MlsRangeStats {
	return MlsRangeStats{}
}

// Snapshot 导出级别表与规则表。
func (r *MlsRangeResolver) Snapshot() MlsRangeSnapshot {
	return MlsRangeSnapshot{}
}

// Restore 从快照重建解析器。
func (r *MlsRangeResolver) Restore(snap MlsRangeSnapshot) error {
	return errNotImplemented
}
