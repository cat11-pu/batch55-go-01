package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示参数为空、上下文未知或数值越界。
	ErrInvalidInput = errors.New("invalid input")
	// ErrSinkConflict 表示同一个输出点被登记了两次。
	ErrSinkConflict = errors.New("sink conflict")
	// ErrContextMismatch 表示编码结果被拿到别的输出上下文里复用。
	ErrContextMismatch = errors.New("context mismatch")
	// ErrDangerousScheme 表示 URL 协议在拒绝名单里。
	ErrDangerousScheme = errors.New("dangerous scheme")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state mismatch")
)

// Context 是输出点的落点上下文。
type Context int

const (
	// ContextUnknown 表示没有登记过的落点。
	ContextUnknown Context = iota
	// HTMLText 是元素之间的纯文本。
	HTMLText
	// QuotedAttr 是带引号的属性值。
	QuotedAttr
	// UnquotedAttr 是不带引号的属性值。
	UnquotedAttr
	// URLAttr 是 href、src 这类取 URL 的属性值。
	URLAttr
	// JsString 是脚本里的字符串字面量。
	JsString
	// StyleValue 是样式表或 style 属性里的值。
	StyleValue
)

// Encoded 是带上下文标记的编码结果。
type Encoded struct {
	Value string
	Ctx   Context
}

// EncoderState 是可以跨重启保存的登记表快照。
type EncoderState struct {
	Version int
	Sinks   map[string]Context
}

// EncoderStats 汇总编码与拒绝计数。
type EncoderStats struct {
	Encodes int
	Denials int
	Sinks   int
}

// SinkEncoder 按落点上下文编码输出值。
type SinkEncoder struct {
	sinks map[string]Context
	stats EncoderStats
}

// NewEncoder 创建一个空的编码器。
func NewEncoder() *SinkEncoder { return &SinkEncoder{} }

// RegisterSink 登记一个输出点及其上下文。
func (e *SinkEncoder) RegisterSink(path string, ctx Context) error { return errNotImplemented }

// Sinks 返回已登记的输出点路径，按字典序。
func (e *SinkEncoder) Sinks() []string { return nil }

// ContextOf 返回输出点登记的上下文。
func (e *SinkEncoder) ContextOf(path string) Context { return ContextUnknown }

// Encode 按上下文编码一个值。
func (e *SinkEncoder) Encode(ctx Context, v string) (Encoded, error) {
	return Encoded{}, errNotImplemented
}

// Check 校验编码结果是否属于给定上下文。
func (e *SinkEncoder) Check(enc Encoded, ctx Context) error { return errNotImplemented }

// Protocol 返回 URL 的小写协议名并拦截危险协议。
func (e *SinkEncoder) Protocol(rawURL string) (string, error) { return "", errNotImplemented }

// Unsafe 按首次出现顺序列出该上下文下尚未编码的危险字符。
func (e *SinkEncoder) Unsafe(ctx Context, v string) []rune { return nil }

// Snapshot 返回登记表快照。
func (e *SinkEncoder) Snapshot() (EncoderState, error) { return EncoderState{}, errNotImplemented }

// Restore 从快照恢复登记表。
func (e *SinkEncoder) Restore(state EncoderState) error { return errNotImplemented }

// Stats 返回累计计数。
func (e *SinkEncoder) Stats() EncoderStats { return EncoderStats{} }
