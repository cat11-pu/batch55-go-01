package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-19"
)

func signedModule(m *impl.ModuleSigEnforce, name, content string) impl.Module {
	return impl.Module{
		Name:         name,
		HeaderAlgo:   "SHA256",
		SigAlgo:      "SHA256",
		Content:      content,
		Digest:       m.ComputeDigest("SHA256", content),
		HasSignature: true,
		SignerKeyID:  "k1",
		SignerSerial: 2,
	}
}

func TestComputeDigest(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := m.ComputeDigest("SHA256", "abc"); got != want {
		t.Fatalf("SHA256(abc) = %q", got)
	}
	if got := m.ComputeDigest("CRC32", "abc"); got != "" {
		t.Fatalf("unsupported algorithm returned %q, want empty", got)
	}
}

func TestAddCertValidation(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("", 1, "SHA256"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty keyid: want ErrInvalidInput, got %v", err)
	}
	if err := m.AddCert("k1", 0, "SHA256"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero serial: want ErrInvalidInput, got %v", err)
	}
	if err := m.AddCert("k1", 1, "CRC32"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad algo: want ErrInvalidInput, got %v", err)
	}
	if err := m.AddCert("k1", 1, "SHA256"); err != nil {
		t.Fatalf("valid cert: %v", err)
	}
	if err := m.AddCert("k1", 1, "SHA256"); !errors.Is(err, impl.ErrDuplicateCert) {
		t.Fatalf("duplicate: want ErrDuplicateCert, got %v", err)
	}
}

func TestLoadValidSignedModule(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	mod := signedModule(m, "good", "module-image-1")
	if err := m.Load(mod); err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := m.Registered(); !reflect.DeepEqual(got, []string{"good"}) {
		t.Fatalf("Registered() = %v", got)
	}
	if got := m.RefCount("good"); got != 1 {
		t.Fatalf("RefCount = %d, want 1", got)
	}
	signer, ok := m.Signer("good")
	if !ok || signer.KeyID != "k1" || signer.Serial != 2 || signer.Algo != "SHA256" {
		t.Fatalf("Signer() = %+v,%v", signer, ok)
	}
}

func TestLoadUnknownKey(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	mod := signedModule(m, "good", "body")
	mod.SignerKeyID = "k9"
	mod.SignerSerial = 9
	if err := m.Load(mod); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestLoadDigestMismatch(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	mod := signedModule(m, "bad", "body")
	mod.Digest = "0000"
	if err := m.Load(mod); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("want ErrDigestMismatch, got %v", err)
	}
}

func TestLoadUnsupportedSigAlgo(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	mod := signedModule(m, "weird", "body")
	mod.SigAlgo = "CRC32"
	mod.HeaderAlgo = "CRC32"
	if err := m.Load(mod); !errors.Is(err, impl.ErrUnsupportedAlgo) {
		t.Fatalf("want ErrUnsupportedAlgo, got %v", err)
	}
}

func TestLoadRevokedExactPair(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	if err := m.Revoke("k1", 2); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	mod := signedModule(m, "bad", "body")
	if err := m.Load(mod); !errors.Is(err, impl.ErrRevoked) {
		t.Fatalf("want ErrRevoked, got %v", err)
	}
}

func TestRevokeUnknownKey(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.Revoke("k9", 1); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestRevokeIsIdempotent(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := m.Revoke("k1", 2); err != nil {
			t.Fatalf("revoke %d: %v", i, err)
		}
	}
	if got := len(m.Revocations()); got != 1 {
		t.Fatalf("Revocations len = %d, want 1", got)
	}
}

func TestLoadDuplicateModule(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	mod := signedModule(m, "good", "body")
	if err := m.Load(mod); err != nil {
		t.Fatalf("first load: %v", err)
	}
	if err := m.Load(mod); !errors.Is(err, impl.ErrDuplicateModule) {
		t.Fatalf("want ErrDuplicateModule, got %v", err)
	}
}

func TestUnloadRemovesModule(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	if err := m.Load(signedModule(m, "good", "body")); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := m.Unload("good"); err != nil {
		t.Fatalf("unload: %v", err)
	}
	if got := m.Registered(); len(got) != 0 {
		t.Fatalf("Registered() = %v after unload", got)
	}
	if got := m.RefCount("good"); got != 0 {
		t.Fatalf("RefCount = %d after unload", got)
	}
	if err := m.Unload("good"); !errors.Is(err, impl.ErrUnknownModule) {
		t.Fatalf("want ErrUnknownModule, got %v", err)
	}
}

func TestModeValidation(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if got := m.Mode(); got != "enforce" {
		t.Fatalf("default mode = %q, want enforce", got)
	}
	if err := m.SetMode("bogus"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if got := m.Mode(); got != "enforce" {
		t.Fatalf("mode changed to %q after rejected set", got)
	}
	if err := m.SetMode("permissive"); err != nil {
		t.Fatalf("set permissive: %v", err)
	}
	if got := m.Mode(); got != "permissive" {
		t.Fatalf("mode = %q, want permissive", got)
	}
}

func TestPermissiveUnsignedTaints(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{Mode: "permissive"})
	if err := m.Load(impl.Module{Name: "vendor"}); err != nil {
		t.Fatalf("load unsigned: %v", err)
	}
	if got := m.RefCount("vendor"); got != 1 {
		t.Fatalf("RefCount = %d, want 1", got)
	}
	found := false
	for _, taint := range m.Taint() {
		if taint == "OUT_OF_TREE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Taint() = %v, want OUT_OF_TREE", m.Taint())
	}
}

func TestEnforceUnsignedRejected(t *testing.T) {
	m := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := m.Load(impl.Module{Name: "vendor"}); !errors.Is(err, impl.ErrNoSignature) {
		t.Fatalf("want ErrNoSignature, got %v", err)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	src := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := src.AddCert("k1", 2, "SHA256"); err != nil {
		t.Fatalf("add cert: %v", err)
	}
	if err := src.Load(signedModule(src, "good", "body")); err != nil {
		t.Fatalf("load: %v", err)
	}
	snap := src.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	dst := impl.NewModuleSigEnforce(impl.EnforceConfig{})
	if err := dst.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := dst.Registered(); !reflect.DeepEqual(got, []string{"good"}) {
		t.Fatalf("restored Registered() = %v", got)
	}
	signer, ok := dst.Signer("good")
	if !ok || signer.KeyID != "k1" || signer.Serial != 2 || signer.Algo != "SHA256" {
		t.Fatalf("restored Signer() = %+v,%v", signer, ok)
	}
	if got := dst.Mode(); got != "enforce" {
		t.Fatalf("restored mode = %q", got)
	}
}
