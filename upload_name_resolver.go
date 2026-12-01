package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示名字、扩展名或快照参数不符合约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrEmptyExt 表示归一之后拿不到扩展名。
	ErrEmptyExt = errors.New("empty extension")
	// ErrExtNotAllowed 表示扩展名不在白名单里。
	ErrExtNotAllowed = errors.New("extension not allowed")
	// ErrTypeMismatch 表示扩展名与头部字节嗅探出的类型不一致。
	ErrTypeMismatch = errors.New("type mismatch")
	// ErrUnsupportedType 表示头部字节认不出真实类型。
	ErrUnsupportedType = errors.New("unsupported type")
)

// NameInfo 是一次名字归一的结果。
type NameInfo struct {
	Original string
	Base     string
	Stream   string
	Stem     string
	Ext      string
	Allowed  bool
}

// NameState 是可持久化的白名单与计数。
type NameState struct {
	Version    int
	Allow      []string
	Resolved   int
	Rejected   int
	Mismatched int
}

// NameStats 汇总解析、拒绝与类型不一致的计数。
type NameStats struct {
	Resolved   int
	Rejected   int
	Mismatched int
	AllowCount int
}

// UploadName 在落盘之前判定上传名字与内容类型。
type UploadName struct {
	allow      map[string]bool
	resolved   int
	rejected   int
	mismatched int
}

// NewResolver 用小写扩展名清单创建解析器。
func NewResolver(allow []string) *UploadName {
	return &UploadName{allow: make(map[string]bool)}
}

// Resolve 归一文件名并核对白名单。
func (u *UploadName) Resolve(name string) (NameInfo, error) {
	return NameInfo{}, errNotImplemented
}

// Ext 只返回归一后的扩展名。
func (u *UploadName) Ext(name string) string {
	return ""
}

// Stem 只返回归一后的主干。
func (u *UploadName) Stem(name string) string {
	return ""
}

// Sniff 按头部字节嗅探真实类型。
func (u *UploadName) Sniff(head []byte) (string, error) {
	return "", errNotImplemented
}

// CrossCheck 把名字的扩展名与头部字节的类型合起来判定。
func (u *UploadName) CrossCheck(name string, head []byte) error {
	return errNotImplemented
}

// Allow 追加一条白名单扩展名。
func (u *UploadName) Allow(ext string) error {
	return errNotImplemented
}

// Snapshot 导出白名单与计数。
func (u *UploadName) Snapshot() (NameState, error) {
	return NameState{}, errNotImplemented
}

// Restore 从快照恢复白名单与计数。
func (u *UploadName) Restore(s NameState) error {
	return errNotImplemented
}

// Stats 返回解析、拒绝与不一致的计数。
func (u *UploadName) Stats() NameStats {
	return NameStats{}
}
