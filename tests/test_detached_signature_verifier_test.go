package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	impl "gsb/batch55-go-vuln-17"
)

var testBase = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func fixedConfig(at time.Time) impl.PolicyConfig {
	return impl.PolicyConfig{Now: func() time.Time { return at }}
}

func testKey(secret string) impl.KeyMaterial {
	return impl.KeyMaterial{
		Secret:     secret,
		Algorithms: []string{"sha256"},
		NotBefore:  testBase.Add(-time.Hour),
		NotAfter:   testBase.Add(time.Hour),
	}
}

func TestRegisterKeyRejectsEmptyMaterial(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", impl.KeyMaterial{Secret: "", Algorithms: []string{"sha256"}}); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("empty secret: want ErrInvalidKey, got %v", err)
	}
	if err := p.RegisterKey("k1", impl.KeyMaterial{Secret: "s"}); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("empty algorithms: want ErrInvalidKey, got %v", err)
	}
}

func TestRegisterKeyRejectsDuplicate(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := p.RegisterKey("k1", testKey("s2")); !errors.Is(err, impl.ErrKeyExists) {
		t.Fatalf("want ErrKeyExists, got %v", err)
	}
}

func TestRegisterKeyRejectsInvalidWindow(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	k := impl.KeyMaterial{
		Secret:     "s1",
		Algorithms: []string{"sha256"},
		NotBefore:  testBase,
		NotAfter:   testBase.Add(-time.Minute),
	}
	if err := p.RegisterKey("k1", k); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("want ErrInvalidWindow, got %v", err)
	}
}

func TestRotateUnknownKey(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.Rotate("ghost", testKey("s2")); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestRetireUnknownKey(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.Retire("ghost"); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestCanonicalizeBasic(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	body := []byte("x")
	got, err := p.Canonicalize(map[string]string{"b": "2", "a": "1"}, body)
	if err != nil {
		t.Fatalf("canonicalize: %v", err)
	}
	sum := sha256.Sum256(body)
	want := "a:1\nb:2\npayload-sha256:" + hex.EncodeToString(sum[:])
	if string(got) != want {
		t.Fatalf("want %q, got %q", want, string(got))
	}
}

func TestSignVerifyValid(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	env, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if env.Kid != "k1" || env.Alg != "sha256" || env.Signature == "" {
		t.Fatalf("unexpected envelope %+v", env)
	}
	v, err := p.Verify(env, body)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !v.Valid || v.Kid != "k1" || v.Generation != 0 || v.Alg != "sha256" {
		t.Fatalf("unexpected verdict %+v", v)
	}
}

func TestVerifyRejectsWrongSignature(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	env, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	env.Signature = strings.Repeat("0", 64)
	if _, err := p.Verify(env, body); !errors.Is(err, impl.ErrSignatureMismatch) {
		t.Fatalf("want ErrSignatureMismatch, got %v", err)
	}
}

func TestVerifyUnknownKid(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	env := impl.Envelope{
		Kid:           "ghost",
		Alg:           "sha256",
		Signature:     "00",
		Headers:       map[string]string{"x-a": "1"},
		SignedHeaders: []string{"x-a"},
	}
	if _, err := p.Verify(env, []byte("payload")); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestVerifyMissingSignedHeader(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	env, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	delete(env.Headers, "x-a")
	if _, err := p.Verify(env, body); !errors.Is(err, impl.ErrMissingHeader) {
		t.Fatalf("want ErrMissingHeader, got %v", err)
	}
}

func TestVerifyExpiredKey(t *testing.T) {
	now := testBase
	p := impl.NewSignaturePolicy(impl.PolicyConfig{Now: func() time.Time { return now }})
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	env, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	now = testBase.Add(2 * time.Hour)
	if _, err := p.Verify(env, body); !errors.Is(err, impl.ErrKeyExpired) {
		t.Fatalf("want ErrKeyExpired, got %v", err)
	}
}

func TestVerifyBatchMixed(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	good, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	bad := good
	bad.Signature = strings.Repeat("f", 64)
	verdicts, err := p.VerifyBatch([]impl.Envelope{good, bad}, body)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(verdicts) != 2 {
		t.Fatalf("want 2 verdicts, got %d", len(verdicts))
	}
	if !verdicts[0].Valid || verdicts[1].Valid || verdicts[1].Reason == "" {
		t.Fatalf("unexpected verdicts %+v", verdicts)
	}
}

func TestVerifyIdempotentAudit(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	env, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := p.Verify(env, body); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	first := len(p.Audit())
	if _, err := p.Verify(env, body); err != nil {
		t.Fatalf("second verify: %v", err)
	}
	if got := len(p.Audit()); got != first {
		t.Fatalf("audit grew from %d to %d", first, got)
	}
	if got := p.Stats().Events; got != first {
		t.Fatalf("events want %d, got %d", first, got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.RegisterKey("k1", testKey("s1")); err != nil {
		t.Fatalf("register: %v", err)
	}
	body := []byte("payload")
	env, err := p.Sign("k1", map[string]string{"x-a": "1"}, []string{"x-a"}, body)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	st, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	restored := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := restored.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	v, err := restored.Verify(env, body)
	if err != nil {
		t.Fatalf("verify after restore: %v", err)
	}
	if !v.Valid || v.Generation != 0 {
		t.Fatalf("unexpected verdict %+v", v)
	}
	if got := restored.Keys(); len(got) != 1 || got[0] != "k1" {
		t.Fatalf("want [k1], got %v", got)
	}
	if got := restored.Stats().Generations; got != 1 {
		t.Fatalf("want 1 generation, got %d", got)
	}
}

func TestRestoreRejectsVersionMismatch(t *testing.T) {
	p := impl.NewSignaturePolicy(fixedConfig(testBase))
	if err := p.Restore(impl.PolicyState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}
