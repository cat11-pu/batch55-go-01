package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示文档编号为空或快照结构不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidDocument 表示文档根节点为空。
	ErrInvalidDocument = errors.New("invalid document")
	// ErrDuplicateDocument 表示同一文档编号重复装载。
	ErrDuplicateDocument = errors.New("duplicate document")
	// ErrDocumentNotFound 表示文档编号没有装载。
	ErrDocumentNotFound = errors.New("document not found")
	// ErrIDNotFound 表示 ID 在文档里不存在。
	ErrIDNotFound = errors.New("id not found")
	// ErrAmbiguousID 表示同一 ID 取值在文档里出现多次。
	ErrAmbiguousID = errors.New("ambiguous id")
	// ErrInvalidPath 表示读取路径格式不合法。
	ErrInvalidPath = errors.New("invalid path")
	// ErrAmbiguousPath 表示读取路径在多个同名兄弟之间无法定位。
	ErrAmbiguousPath = errors.New("ambiguous path")
	// ErrPathNotFound 表示读取路径在文档里找不到对应元素。
	ErrPathNotFound = errors.New("path not found")
	// ErrExternalReference 表示引用指向文档之外的地址。
	ErrExternalReference = errors.New("external reference")
)

// Element 是文档树里的一个元素。
type Element struct {
	Name     string
	Attrs    map[string]string
	Children []*Element
}

// Reference 是一条签名引用的解析结果。
type Reference struct {
	ID         string
	URI        string
	Transforms []string
	Valid      bool
	Reason     string
	Path       string
}

// Finding 是一条审计发现。
type Finding struct {
	Code     string
	Severity string
	Path     string
	RefID    string
	Covered  bool
	Detail   string
}

// Coverage 是一条读取路径的覆盖结论。
type Coverage struct {
	Path           string
	Covered        bool
	SignedAncestor string
	Node           string
}

// AuditReport 是一次审计的结果。
type AuditReport struct {
	DocID      string
	Digest     string
	References []Reference
	Coverage   []Coverage
	Findings   []Finding
	Uncovered  int
}

// Document 是快照里的文档记录。
type Document struct {
	ID   string
	Root *Element
}

// AuditRecord 是快照里的审计缓存。
type AuditRecord struct {
	DocID    string
	Digest   string
	Reads    []string
	Findings []Finding
}

// AuditState 是可持久化的审计状态。
type AuditState struct {
	Version int
	Docs    []Document
	Audits  []AuditRecord
	Stats   AuditStats
}

// AuditStats 汇总文档、引用、审计与发现计数。
type AuditStats struct {
	Documents  int
	References int
	Audits     int
	Reads      int
	Findings   int
	Rejects    int
}

// SignatureScopeAudit 维护文档索引与签名覆盖审计。
type SignatureScopeAudit struct{}

// NewSignatureScopeAudit 创建一个空的审计实例。
func NewSignatureScopeAudit() *SignatureScopeAudit {
	return &SignatureScopeAudit{}
}

// Load 装载一份文档树。
func (a *SignatureScopeAudit) Load(docID string, root *Element) error {
	return errNotImplemented
}

// Documents 返回已装载的文档编号。
func (a *SignatureScopeAudit) Documents() []string {
	return nil
}

// Digest 返回文档摘要。
func (a *SignatureScopeAudit) Digest(docID string) (string, error) {
	return "", errNotImplemented
}

// LookupID 按 ID 查找元素。
func (a *SignatureScopeAudit) LookupID(docID, id string) (*Element, error) {
	return nil, errNotImplemented
}

// References 返回文档里的签名引用解析结果。
func (a *SignatureScopeAudit) References(docID string) ([]Reference, error) {
	return nil, errNotImplemented
}

// Resolve 解析一个引用 URI。
func (a *SignatureScopeAudit) Resolve(docID, uri string) (*Element, error) {
	return nil, errNotImplemented
}

// Audit 按读取路径给出签名覆盖结论与发现。
func (a *SignatureScopeAudit) Audit(docID string, reads []string) (AuditReport, error) {
	return AuditReport{}, errNotImplemented
}

// Coverage 给出一条读取路径的覆盖结论。
func (a *SignatureScopeAudit) Coverage(docID, path string) (Coverage, error) {
	return Coverage{}, errNotImplemented
}

// Findings 返回最近一次审计的发现。
func (a *SignatureScopeAudit) Findings(docID string) []Finding {
	return nil
}

// Snapshot 导出版本 1 的审计状态。
func (a *SignatureScopeAudit) Snapshot() (AuditState, error) {
	return AuditState{}, errNotImplemented
}

// Restore 从快照恢复审计状态。
func (a *SignatureScopeAudit) Restore(state AuditState) error {
	return errNotImplemented
}

// Stats 返回审计计数。
func (a *SignatureScopeAudit) Stats() AuditStats {
	return AuditStats{}
}
