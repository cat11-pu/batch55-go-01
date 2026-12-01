package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrEmptyInstance 表示模板单元的实例段为空。
	ErrEmptyInstance = errors.New("empty template instance")
	// ErrNotFound 表示所有搜索目录都没有命中。
	ErrNotFound = errors.New("unit not found")
	// ErrDuplicateFile 表示同一路径被重复登记。
	ErrDuplicateFile = errors.New("file already registered")
	// ErrUnknownFile 表示要移除的路径没有登记过。
	ErrUnknownFile = errors.New("unknown file")
	// ErrEscapedName 表示名字里的转义序列不完整或不合规。
	ErrEscapedName = errors.New("invalid escaped name")
)

// ResolveConfig 保存搜索目录顺序与轨迹上限。
type ResolveConfig struct {
	SearchDirs []string
	MaxTrace   int
}

// ResolvedUnit 是一次解析命中的结果。
type ResolvedUnit struct {
	UnitName     string
	FilePath     string
	Instance     string
	FromTemplate bool
	Masked       bool
}

// Candidate 是解析过程中探查过的一个候选文件。
type Candidate struct {
	Path     string
	UnitName string
	Exact    bool
	Exists   bool
	Masked   bool
}

// ResolveStats 汇总登记与解析计数。
type ResolveStats struct {
	Files        int
	Resolves     int
	MaskedHits   int
	NotFound     int
	TemplateHits int
}

// UnitNameResolution 负责请求名到磁盘单元文件的名字解析。
type UnitNameResolution struct {
	cfg ResolveConfig
}

// NewUnitNameResolution 创建一个解析器。
func NewUnitNameResolution(cfg ResolveConfig) *UnitNameResolution {
	return &UnitNameResolution{cfg: cfg}
}

// SearchDirs 返回生效的搜索目录顺序。
func (r *UnitNameResolution) SearchDirs() []string { return nil }

// AddUnit 登记一个普通单元文件。
func (r *UnitNameResolution) AddUnit(path string) error { return errNotImplemented }

// AddMask 登记一个指向 /dev/null 的 mask。
func (r *UnitNameResolution) AddMask(path string) error { return errNotImplemented }

// RemoveFile 注销一个已登记路径。
func (r *UnitNameResolution) RemoveFile(path string) error { return errNotImplemented }

// EncodeName 把单元名转换成磁盘文件名。
func (r *UnitNameResolution) EncodeName(name string) (string, error) {
	return "", errNotImplemented
}

// DecodeName 把磁盘文件名还原成单元名。
func (r *UnitNameResolution) DecodeName(name string) (string, error) {
	return "", errNotImplemented
}

// Resolve 解析一个请求名。
func (r *UnitNameResolution) Resolve(request string) (ResolvedUnit, error) {
	return ResolvedUnit{}, errNotImplemented
}

// IsMasked 判断一个请求名最终是否命中 mask。
func (r *UnitNameResolution) IsMasked(request string) (bool, error) {
	return false, errNotImplemented
}

// Trace 返回解析过程中探查过的候选列表。
func (r *UnitNameResolution) Trace(request string) ([]Candidate, error) {
	return nil, errNotImplemented
}

// Files 返回已登记路径的字典序切片。
func (r *UnitNameResolution) Files() []string { return nil }

// Stats 返回当前计数快照。
func (r *UnitNameResolution) Stats() ResolveStats { return ResolveStats{} }
