package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-05"
)

func equalRunes(got, want []rune) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestRegisterSinkAndLookup(t *testing.T) {
	e := impl.NewEncoder()
	if err := e.RegisterSink("/page/title", impl.HTMLText); err != nil {
		t.Fatalf("register title: %v", err)
	}
	if err := e.RegisterSink("/link/href", impl.URLAttr); err != nil {
		t.Fatalf("register href: %v", err)
	}
	if err := e.RegisterSink("/banner/class", impl.QuotedAttr); err != nil {
		t.Fatalf("register class: %v", err)
	}
	if got := e.ContextOf("/link/href"); got != impl.URLAttr {
		t.Fatalf("want URLAttr, got %v", got)
	}
	if got := e.ContextOf("/not/registered"); got != impl.ContextUnknown {
		t.Fatalf("want ContextUnknown, got %v", got)
	}
	got := e.Sinks()
	want := []string{"/banner/class", "/link/href", "/page/title"}
	if len(got) != len(want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("want %v, got %v", want, got)
		}
	}
}

func TestRegisterSinkRejectsDuplicate(t *testing.T) {
	e := impl.NewEncoder()
	if err := e.RegisterSink("/page/title", impl.HTMLText); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := e.RegisterSink("/page/title", impl.QuotedAttr); !errors.Is(err, impl.ErrSinkConflict) {
		t.Fatalf("want ErrSinkConflict, got %v", err)
	}
}

func TestRegisterSinkRejectsInvalidArgs(t *testing.T) {
	e := impl.NewEncoder()
	if err := e.RegisterSink("", impl.HTMLText); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty path, got %v", err)
	}
	if err := e.RegisterSink("/page/title", impl.ContextUnknown); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for unknown context, got %v", err)
	}
}

func TestEncodeHTMLText(t *testing.T) {
	e := impl.NewEncoder()
	got, err := e.Encode(impl.HTMLText, `a&b<c>d"e'f`)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got.Value != "a&amp;b&lt;c&gt;d&quot;e&#39;f" {
		t.Fatalf("unexpected html text encoding: %q", got.Value)
	}
	if got.Ctx != impl.HTMLText {
		t.Fatalf("want HTMLText tag, got %v", got.Ctx)
	}
}

func TestEncodeQuotedAttr(t *testing.T) {
	e := impl.NewEncoder()
	got, err := e.Encode(impl.QuotedAttr, `a"b'c`)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got.Value != "a&quot;b&#39;c" {
		t.Fatalf("unexpected quoted attr encoding: %q", got.Value)
	}
}

func TestEncodeUnquotedAttrEscapesQuotes(t *testing.T) {
	e := impl.NewEncoder()
	got, err := e.Encode(impl.UnquotedAttr, `a"b'c`)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got.Value != "a&quot;b&#39;c" {
		t.Fatalf("unexpected unquoted attr encoding: %q", got.Value)
	}
}

func TestEncodeURLAttrPercentEncodes(t *testing.T) {
	e := impl.NewEncoder()
	got, err := e.Encode(impl.URLAttr, "https://a.example/p?q=1&r=2 x")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got.Value != "https://a.example/p?q=1%26r=2%20x" {
		t.Fatalf("unexpected url encoding: %q", got.Value)
	}
}

func TestEncodeURLAttrRejectsDangerousScheme(t *testing.T) {
	e := impl.NewEncoder()
	if _, err := e.Encode(impl.URLAttr, "javascript:alert(1)"); !errors.Is(err, impl.ErrDangerousScheme) {
		t.Fatalf("want ErrDangerousScheme, got %v", err)
	}
}

func TestEncodeJsStringEscapesQuotes(t *testing.T) {
	e := impl.NewEncoder()
	got, err := e.Encode(impl.JsString, "a\"b\\c\nd")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got.Value != `a\"b\\c\nd` {
		t.Fatalf("unexpected js string encoding: %q", got.Value)
	}
}

func TestEncodeStyleValue(t *testing.T) {
	e := impl.NewEncoder()
	got, err := e.Encode(impl.StyleValue, "red;}")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got.Value != `red\3b \7d ` {
		t.Fatalf("unexpected style encoding: %q", got.Value)
	}
}

func TestEncodeRejectsUnknownContext(t *testing.T) {
	e := impl.NewEncoder()
	if _, err := e.Encode(impl.ContextUnknown, "x"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestProtocolSchemeAndRelative(t *testing.T) {
	e := impl.NewEncoder()
	scheme, err := e.Protocol("https://a.example/x")
	if err != nil {
		t.Fatalf("protocol: %v", err)
	}
	if scheme != "https" {
		t.Fatalf("want https, got %q", scheme)
	}
	scheme, err = e.Protocol("/relative/path")
	if err != nil {
		t.Fatalf("relative protocol: %v", err)
	}
	if scheme != "" {
		t.Fatalf("want empty scheme for relative url, got %q", scheme)
	}
}

func TestProtocolDataSchemeRules(t *testing.T) {
	e := impl.NewEncoder()
	if _, err := e.Protocol("data:text/html;base64,PHN2Zz48L3N2Zz4="); !errors.Is(err, impl.ErrDangerousScheme) {
		t.Fatalf("want ErrDangerousScheme for data:text/html, got %v", err)
	}
	if _, err := e.Protocol("data:image/png;base64,iVBORw0KGgo="); err != nil {
		t.Fatalf("data:image/png should be allowed, got %v", err)
	}
}

func TestUnsafeListsDangerousRunes(t *testing.T) {
	e := impl.NewEncoder()
	if got := e.Unsafe(impl.URLAttr, "a b c"); !equalRunes(got, []rune{' '}) {
		t.Fatalf("want one space, got %q", string(got))
	}
	if got := e.Unsafe(impl.StyleValue, "a;b;"); !equalRunes(got, []rune{';'}) {
		t.Fatalf("want one semicolon, got %q", string(got))
	}
	if got := e.Unsafe(impl.HTMLText, "plain"); len(got) != 0 {
		t.Fatalf("want empty unsafe list, got %q", string(got))
	}
}

func TestSnapshotRestoreAndStats(t *testing.T) {
	e := impl.NewEncoder()
	if err := e.RegisterSink("/page/title", impl.HTMLText); err != nil {
		t.Fatalf("register: %v", err)
	}
	snap, err := e.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	if err := e.RegisterSink("/link/href", impl.URLAttr); err != nil {
		t.Fatalf("register href: %v", err)
	}
	if _, err := e.Encode(impl.HTMLText, "&"); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if err := e.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := e.ContextOf("/link/href"); got != impl.ContextUnknown {
		t.Fatalf("href must be gone after restore, got %v", got)
	}
	st := e.Stats()
	if st.Encodes != 1 {
		t.Fatalf("want one encode, got %d", st.Encodes)
	}
	if st.Sinks != 1 {
		t.Fatalf("want one sink after restore, got %d", st.Sinks)
	}
}
