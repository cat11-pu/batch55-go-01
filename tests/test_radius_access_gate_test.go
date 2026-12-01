package task

import (
	"crypto/md5"
	"encoding/binary"
	"errors"
	"testing"

	impl "gsb/batch55-go-auth-01"
)

const testSecret = "s3cr3t"

func testAttribute(typ byte, value []byte) []byte {
	out := []byte{typ, byte(2 + len(value))}
	return append(out, value...)
}

func buildPacket(t *testing.T, code, id byte, auth [16]byte, attrs ...[]byte) []byte {
	t.Helper()
	packet := []byte{code, id, 0, 0}
	packet = append(packet, auth[:]...)
	for _, attribute := range attrs {
		packet = append(packet, attribute...)
	}
	if len(packet) > 0xffff {
		t.Fatalf("packet too long: %d", len(packet))
	}
	binary.BigEndian.PutUint16(packet[2:4], uint16(len(packet)))
	return packet
}

func fixedAuthenticator() [16]byte {
	var auth [16]byte
	for i := range auth {
		auth[i] = byte(i)
	}
	return auth
}

func encodePassword(t *testing.T, secret string, auth [16]byte, password string) []byte {
	t.Helper()
	size := ((len(password) + 15) / 16) * 16
	if size == 0 {
		size = 16
	}
	padded := make([]byte, size)
	copy(padded, password)
	out := make([]byte, 0, size)
	previous := auth[:]
	for i := 0; i < size; i += 16 {
		hash := md5.New()
		hash.Write([]byte(secret))
		hash.Write(previous)
		sum := hash.Sum(nil)
		block := make([]byte, 16)
		for j := 0; j < 16; j++ {
			block[j] = padded[i+j] ^ sum[j]
		}
		out = append(out, block...)
		previous = block
	}
	return out
}

func passwordAttribute(t *testing.T, auth [16]byte, password string) []byte {
	return testAttribute(2, encodePassword(t, testSecret, auth, password))
}

func newGate(t *testing.T) *impl.RadiusAccessGate {
	t.Helper()
	g := impl.NewRadiusAccessGate(impl.GateConfig{Secret: []byte(testSecret)})
	if err := g.RegisterUser("alice", "hunter2", false); err != nil {
		t.Fatalf("register alice: %v", err)
	}
	if err := g.RegisterUser("bob", "otp-pass", true); err != nil {
		t.Fatalf("register bob: %v", err)
	}
	return g
}

func aliceRequest(t *testing.T, id byte, auth [16]byte, password string) []byte {
	return buildPacket(t, 1, id, auth,
		testAttribute(1, []byte("alice")),
		passwordAttribute(t, auth, password),
	)
}

func bobRequest(t *testing.T, id byte, auth [16]byte, state string) []byte {
	attrs := [][]byte{
		testAttribute(1, []byte("bob")),
		passwordAttribute(t, auth, "otp-pass"),
	}
	if state != "" {
		attrs = append(attrs, testAttribute(24, []byte(state)))
	}
	return buildPacket(t, 1, id, auth, attrs...)
}

func responseState(t *testing.T, response []byte) string {
	t.Helper()
	pos := 20
	for pos+2 <= len(response) {
		length := int(response[pos+1])
		if length < 2 || pos+length > len(response) {
			t.Fatalf("bad response attribute at %d", pos)
		}
		if response[pos] == 24 {
			return string(response[pos+2 : pos+length])
		}
		pos += length
	}
	return ""
}

func TestRegisterUserStores(t *testing.T) {
	g := impl.NewRadiusAccessGate(impl.GateConfig{Secret: []byte(testSecret)})
	if err := g.RegisterUser("alice", "hunter2", false); err != nil {
		t.Fatalf("register user: %v", err)
	}
	info, ok := g.User("alice")
	if !ok {
		t.Fatal("alice should be registered")
	}
	if info.UserName != "alice" || info.RequireChallenge {
		t.Fatalf("user info = %+v", info)
	}
	if got := g.Stats().Users; got != 1 {
		t.Fatalf("users = %d, want 1", got)
	}
}

func TestRegisterUserRejectsDuplicate(t *testing.T) {
	g := newGate(t)
	if err := g.RegisterUser("alice", "other", false); !errors.Is(err, impl.ErrDuplicateUser) {
		t.Fatalf("want ErrDuplicateUser, got %v", err)
	}
}

func TestRegisterUserRejectsEmpty(t *testing.T) {
	g := impl.NewRadiusAccessGate(impl.GateConfig{Secret: []byte(testSecret)})
	if err := g.RegisterUser("", "hunter2", false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
	if err := g.RegisterUser("alice", "", false); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty password: want ErrInvalidInput, got %v", err)
	}
}

func TestRemoveUser(t *testing.T) {
	g := newGate(t)
	if err := g.RemoveUser("alice"); err != nil {
		t.Fatalf("remove user: %v", err)
	}
	if _, ok := g.User("alice"); ok {
		t.Fatal("alice should be gone")
	}
	if err := g.RemoveUser("alice"); !errors.Is(err, impl.ErrUnknownUser) {
		t.Fatalf("second remove: want ErrUnknownUser, got %v", err)
	}
}

func TestParseRequestReadsAttributes(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	packet := buildPacket(t, 1, 7, auth,
		testAttribute(1, []byte("alice")),
		passwordAttribute(t, auth, "hunter2"),
		testAttribute(24, []byte("S9")),
	)
	info, err := g.ParseRequest(packet)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if info.Identifier != 7 || info.UserName != "alice" || info.State != "S9" {
		t.Fatalf("request info = %+v", info)
	}
	if !info.HasPassword || !info.HasState || info.HasEAP || info.HasMessageAuthenticator {
		t.Fatalf("attribute flags = %+v", info)
	}
}

func TestParseRequestRejectsMalformed(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	packet := aliceRequest(t, 3, auth, "hunter2")
	if _, err := g.ParseRequest(packet[:10]); !errors.Is(err, impl.ErrMalformedPacket) {
		t.Fatalf("truncated: want ErrMalformedPacket, got %v", err)
	}
	broken := buildPacket(t, 1, 4, auth, []byte{1, 200, 'a'})
	if _, err := g.ParseRequest(broken); !errors.Is(err, impl.ErrMalformedPacket) {
		t.Fatalf("bad attribute length: want ErrMalformedPacket, got %v", err)
	}
}

func TestAuthenticateAcceptsCorrectPassword(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	res, err := g.Authenticate(aliceRequest(t, 7, auth, "hunter2"))
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if res.Code != 2 {
		t.Fatalf("code = %d, want 2", res.Code)
	}
	if res.Stage != "ok" || res.UserName != "alice" || res.Identifier != 7 {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Response) < 20 || res.Response[0] != 2 || res.Response[1] != 7 {
		t.Fatalf("response header = %v", res.Response)
	}
}

func TestAuthenticateRejectsWrongPassword(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	res, err := g.Authenticate(aliceRequest(t, 8, auth, "wrong-pass"))
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if res.Code != 3 {
		t.Fatalf("code = %d, want 3", res.Code)
	}
	if res.Stage != "password" || res.Reason != "bad-password" {
		t.Fatalf("stage/reason = %q/%q", res.Stage, res.Reason)
	}
}

func TestAuthenticateRejectsUnknownUser(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	packet := buildPacket(t, 1, 9, auth,
		testAttribute(1, []byte("carol")),
		passwordAttribute(t, auth, "whatever"),
	)
	res, err := g.Authenticate(packet)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if res.Code != 3 || res.Reason != "unknown-user" {
		t.Fatalf("result = %+v, want code 3 and unknown-user", res)
	}
}

func TestAuthenticateRejectsMissingPassword(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	packet := buildPacket(t, 1, 10, auth, testAttribute(1, []byte("alice")))
	if _, err := g.Authenticate(packet); !errors.Is(err, impl.ErrMissingPassword) {
		t.Fatalf("want ErrMissingPassword, got %v", err)
	}
}

func TestExplainReportsPasswordStage(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	explanation, err := g.Explain(aliceRequest(t, 11, auth, "wrong-pass"))
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if explanation.Stage != "password" || explanation.Reason != "bad-password" {
		t.Fatalf("explanation = %+v", explanation)
	}
}

func TestChallengeFlowIssuesState(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	res, err := g.Authenticate(bobRequest(t, 12, auth, ""))
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if res.Code != 11 {
		t.Fatalf("code = %d, want 11", res.Code)
	}
	state := responseState(t, res.Response)
	if state == "" {
		t.Fatal("challenge response must carry a State")
	}
	if got := g.ActiveStates(); got != 1 {
		t.Fatalf("active states = %d, want 1", got)
	}
}

func TestChallengeFlowCompletes(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	first, err := g.Authenticate(bobRequest(t, 13, auth, ""))
	if err != nil {
		t.Fatalf("first authenticate: %v", err)
	}
	state := responseState(t, first.Response)
	if state == "" {
		t.Fatal("challenge response must carry a State")
	}
	var secondAuth [16]byte
	for i := range secondAuth {
		secondAuth[i] = byte(i) + 1
	}
	res, err := g.Authenticate(bobRequest(t, 14, secondAuth, state))
	if err != nil {
		t.Fatalf("second authenticate: %v", err)
	}
	if res.Code != 2 {
		t.Fatalf("code = %d, want 2", res.Code)
	}
	if got := g.ActiveStates(); got != 0 {
		t.Fatalf("active states = %d, want 0", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	first, err := g.Authenticate(bobRequest(t, 15, auth, ""))
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	state := responseState(t, first.Response)
	snap := g.Snapshot()
	restored := impl.NewRadiusAccessGate(impl.GateConfig{Secret: []byte(testSecret)})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.ActiveStates(); got != 1 {
		t.Fatalf("active states after restore = %d, want 1", got)
	}
	var secondAuth [16]byte
	for i := range secondAuth {
		secondAuth[i] = byte(i) + 2
	}
	res, err := restored.Authenticate(bobRequest(t, 16, secondAuth, state))
	if err != nil {
		t.Fatalf("authenticate after restore: %v", err)
	}
	if res.Code != 2 {
		t.Fatalf("code after restore = %d, want 2", res.Code)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	g := impl.NewRadiusAccessGate(impl.GateConfig{Secret: []byte(testSecret)})
	snap := impl.GateSnapshot{Version: 99}
	if err := g.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
