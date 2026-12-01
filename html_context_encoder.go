package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

var (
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

// snapshotVersion 是 Snapshot 写出的状态格式版本。
const snapshotVersion = 1

// hexUpperDigits 用于 URL 的大写十六进制百分号编码。
const hexUpperDigits = "0123456789ABCDEF"

// hexLowerDigits 用于样式值的小写十六进制码位转义。
const hexLowerDigits = "0123456789abcdef"

// SinkEncoder 按落点上下文编码输出值。
type SinkEncoder struct {
	mu    sync.RWMutex
	sinks map[string]Context
	stats EncoderStats
}

// NewEncoder 创建一个空的编码器。
func NewEncoder() *SinkEncoder {
	return &SinkEncoder{sinks: make(map[string]Context)}
}

// validContext 报告 ctx 是否是可登记、可编码的具体落点上下文。
func validContext(ctx Context) bool {
	return ctx >= HTMLText && ctx <= StyleValue
}

// RegisterSink 登记一个输出点及其上下文。
func (e *SinkEncoder) RegisterSink(path string, ctx Context) error {
	if path == "" {
		return ErrInvalidInput
	}
	if !validContext(ctx) {
		return ErrInvalidInput
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sinks == nil {
		e.sinks = make(map[string]Context)
	}
	if _, exists := e.sinks[path]; exists {
		return ErrSinkConflict
	}
	e.sinks[path] = ctx
	return nil
}

// Sinks 返回已登记的输出点路径，按字典序。
func (e *SinkEncoder) Sinks() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	paths := make([]string, 0, len(e.sinks))
	for path := range e.sinks {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// ContextOf 返回输出点登记的上下文。
func (e *SinkEncoder) ContextOf(path string) Context {
	e.mu.RLock()
	defer e.mu.RUnlock()

	ctx, ok := e.sinks[path]
	if !ok {
		return ContextUnknown
	}
	return ctx
}

// Encode 按上下文编码一个值。
func (e *SinkEncoder) Encode(ctx Context, v string) (Encoded, error) {
	if !validContext(ctx) {
		e.countDenial()
		return Encoded{}, ErrInvalidInput
	}
	if ctx == URLAttr {
		if _, err := e.Protocol(v); err != nil {
			e.countDenial()
			return Encoded{}, err
		}
	}

	value := encodeForContext(ctx, v)
	e.countEncode()
	return Encoded{Value: value, Ctx: ctx}, nil
}

// Check 校验编码结果是否属于给定上下文。
func (e *SinkEncoder) Check(enc Encoded, ctx Context) error {
	if enc.Ctx != ctx {
		e.countDenial()
		return ErrContextMismatch
	}
	return nil
}

// Protocol 返回 URL 的小写协议名并拦截危险协议。
func (e *SinkEncoder) Protocol(rawURL string) (string, error) {
	lower := strings.ToLower(trimLeadingJunk(rawURL))
	colon := strings.IndexByte(lower, ':')
	if colon < 0 {
		return "", nil
	}

	scheme := lower[:colon]
	switch scheme {
	case "javascript", "vbscript":
		return scheme, ErrDangerousScheme
	case "data":
		mediaType := lower[colon+1:]
		if cut := strings.IndexAny(mediaType, ";,"); cut >= 0 {
			mediaType = mediaType[:cut]
		}
		if strings.HasPrefix(mediaType, "text/html") {
			return scheme, ErrDangerousScheme
		}
		return scheme, nil
	default:
		return scheme, nil
	}
}

// Unsafe 按首次出现顺序列出该上下文下尚未编码的危险字符。
func (e *SinkEncoder) Unsafe(ctx Context, v string) []rune {
	if !validContext(ctx) {
		return nil
	}

	seen := make(map[rune]struct{})
	dangerous := make([]rune, 0)
	for _, r := range v {
		if !isDangerous(ctx, r) {
			continue
		}
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		dangerous = append(dangerous, r)
	}
	return dangerous
}

// Snapshot 返回登记表快照。
func (e *SinkEncoder) Snapshot() (EncoderState, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	sinks := make(map[string]Context, len(e.sinks))
	for path, ctx := range e.sinks {
		sinks[path] = ctx
	}
	return EncoderState{Version: snapshotVersion, Sinks: sinks}, nil
}

// Restore 从快照恢复登记表。
func (e *SinkEncoder) Restore(state EncoderState) error {
	if state.Version != snapshotVersion {
		return ErrStateMismatch
	}

	sinks := make(map[string]Context, len(state.Sinks))
	for path, ctx := range state.Sinks {
		sinks[path] = ctx
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.sinks = sinks
	return nil
}

// Stats 返回累计计数。
func (e *SinkEncoder) Stats() EncoderStats {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return EncoderStats{
		Encodes: e.stats.Encodes,
		Denials: e.stats.Denials,
		Sinks:   len(e.sinks),
	}
}

func (e *SinkEncoder) countEncode() {
	e.mu.Lock()
	e.stats.Encodes++
	e.mu.Unlock()
}

func (e *SinkEncoder) countDenial() {
	e.mu.Lock()
	e.stats.Denials++
	e.mu.Unlock()
}

// trimLeadingJunk 剥掉前导空白与控制字符，绕过协议名前缀混淆。
func trimLeadingJunk(s string) string {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			break
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			i += size
			continue
		}
		break
	}
	return s[i:]
}

// encodeForContext 按落点上下文选择字符表。
func encodeForContext(ctx Context, v string) string {
	switch ctx {
	case HTMLText, QuotedAttr:
		return encodeHTMLEntities(v)
	case UnquotedAttr:
		return encodeUnquotedAttr(v)
	case URLAttr:
		return encodeURLPercent(v)
	case JsString:
		return encodeJsString(v)
	case StyleValue:
		return encodeStyleValue(v)
	default:
		return v
	}
}

// encodeHTMLEntities 是 HTML 文本与带引号属性共用的实体表。
func encodeHTMLEntities(v string) string {
	var b strings.Builder
	b.Grow(len(v))
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// unquotedEntities 在共用实体表之外，把会拆散无引号属性的字符换成数字实体。
var unquotedEntities = map[byte]string{
	'&':  "&amp;",
	'<':  "&lt;",
	'>':  "&gt;",
	'"':  "&quot;",
	'\'': "&#39;",
	' ':  "&#32;",
	'\t': "&#9;",
	'\n': "&#10;",
	'\r': "&#13;",
	'=':  "&#61;",
	'`':  "&#96;",
}

// encodeUnquotedAttr 编码不带引号的属性值。
func encodeUnquotedAttr(v string) string {
	var b strings.Builder
	b.Grow(len(v))
	for i := 0; i < len(v); i++ {
		if replacement, ok := unquotedEntities[v[i]]; ok {
			b.WriteString(replacement)
		} else {
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// isURLKeepByte 报告 URL 中原样保留的字节。
func isURLKeepByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z':
		return true
	case c >= 'A' && c <= 'Z':
		return true
	case c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '-', '_', '.', '~', ':', '/', '?', '=':
		return true
	}
	return false
}

// encodeURLPercent 对非保留字节逐字节做大写十六进制百分号编码。
func encodeURLPercent(v string) string {
	var b strings.Builder
	b.Grow(len(v))
	for i := 0; i < len(v); i++ {
		c := v[i]
		if isURLKeepByte(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexUpperDigits[c>>4])
		b.WriteByte(hexUpperDigits[c&0x0f])
	}
	return b.String()
}

// encodeJsString 编码脚本字符串字面量。
func encodeJsString(v string) string {
	var b strings.Builder
	b.Grow(len(v))
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '"':
			b.WriteString(`\"`)
		case '\'':
			b.WriteString(`\'`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '<':
			b.WriteString(`\u003c`)
		case '>':
			b.WriteString(`\u003e`)
		case '&':
			b.WriteString(`\u0026`)
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// isStyleKeepRune 报告样式值中允许原样保留的码位。
func isStyleKeepRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z':
		return true
	case r >= 'A' && r <= 'Z':
		return true
	case r >= '0' && r <= '9':
		return true
	}
	switch r {
	case '-', '_', '.':
		return true
	}
	return false
}

// appendLowerHexCodepoint 把码位写成不带填充的小写十六进制。
func appendLowerHexCodepoint(b *strings.Builder, r rune) {
	var digits [8]byte
	n := 0
	for r > 0 {
		digits[n] = hexLowerDigits[r&0x0f]
		n++
		r >>= 4
	}
	if n == 0 {
		b.WriteByte('0')
		return
	}
	for i := n - 1; i >= 0; i-- {
		b.WriteByte(digits[i])
	}
}

// encodeStyleValue 编码样式值：白名单外的码位写成 CSS 反斜杠转义。
func encodeStyleValue(v string) string {
	var b strings.Builder
	b.Grow(len(v))
	for _, r := range v {
		if isStyleKeepRune(r) {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('\\')
		appendLowerHexCodepoint(&b, r)
		b.WriteByte(' ')
	}
	return b.String()
}

// isDangerous 报告某个码位在指定上下文下是否会被编码器改写。
func isDangerous(ctx Context, r rune) bool {
	switch ctx {
	case HTMLText, QuotedAttr:
		switch r {
		case '&', '<', '>', '"', '\'':
			return true
		}
	case UnquotedAttr:
		switch r {
		case '&', '<', '>', '"', '\'', ' ', '\t', '\n', '\r', '=', '`':
			return true
		}
	case URLAttr:
		if r < utf8.RuneSelf {
			return !isURLKeepByte(byte(r))
		}
		return true
	case JsString:
		switch r {
		case '"', '\'', '\\', '\n', '\r', '\t', '<', '>', '&':
			return true
		}
	case StyleValue:
		return !isStyleKeepRune(r)
	}
	return false
}
