package task

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-auth-01"
)

func TestDeliverableChecklist(t *testing.T) {
	secret := []byte(testSecret)
	auth := fixedAuthenticator()

	// 1. 链式口令还原的相邻块（两块密文）
	password := "correct horse battery" // 21 字节 -> 2 块
	ciphertext := encodePassword(t, testSecret, auth, password)
	b1 := md5.Sum(append(append([]byte{}, secret...), auth[:]...))
	c1 := ciphertext[0:16]
	b2 := md5.Sum(append(append([]byte{}, secret...), c1...))
	c2 := ciphertext[16:32]
	p1 := make([]byte, 16)
	p2 := make([]byte, 16)
	for j := 0; j < 16; j++ {
		p1[j] = c1[j] ^ b1[j]
		p2[j] = c2[j] ^ b2[j]
	}
	recovered := string(bytes.TrimRight(append(p1, p2...), "\x00"))
	fmt.Printf("[chain] b1=MD5(secret|RA)=%s c1=%s p1=%q\n", hex.EncodeToString(b1[:]), hex.EncodeToString(c1), p1)
	fmt.Printf("[chain] b2=MD5(secret|c1)=%s c2=%s p2=%q\n", hex.EncodeToString(b2[:]), hex.EncodeToString(c2), p2)
	fmt.Printf("[chain] recovered=%q match=%v\n", recovered, recovered == password)

	// 2. Message-Authenticator 置零后的 HMAC-MD5
	g := newGate(t)
	zeroedMA := testAttribute(80, make([]byte, 16))
	packet := buildPacket(t, 1, 42, auth,
		testAttribute(1, []byte("alice")),
		passwordAttribute(t, auth, "hunter2"),
		testAttribute(79, []byte{1, 1, 0, 4}),
		zeroedMA,
	)
	mac := hmac.New(md5.New, secret)
	mac.Write(packet)
	expected := mac.Sum(nil)
	for i := 0; i < 16; i++ {
		packet[len(packet)-16+i] = expected[i]
	}
	res, err := g.Authenticate(packet)
	fmt.Printf("[hmac] zeroed-packet HMAC-MD5=%s authenticate: code=%d stage=%s err=%v\n",
		hex.EncodeToString(expected), res.Code, res.Stage, err)

	// 3. State 首次与重传响应逐字节比对
	first, err := g.Authenticate(bobRequest(t, 77, auth, ""))
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	replay, err := g.Authenticate(bobRequest(t, 77, auth, ""))
	if err != nil {
		t.Fatalf("retransmit: %v", err)
	}
	fmt.Printf("[state] first  (%d bytes)=%x\n", len(first.Response), first.Response)
	fmt.Printf("[state] replay (%d bytes)=%x\n", len(replay.Response), replay.Response)
	fmt.Printf("[state] identical=%v cached=%v state=%s\n",
		bytes.Equal(first.Response, replay.Response), replay.Cached, responseState(t, first.Response))
}

func TestConcurrentStateConsumedOnce(t *testing.T) {
	g := newGate(t)
	auth := fixedAuthenticator()
	first, err := g.Authenticate(bobRequest(t, 90, auth, ""))
	if err != nil {
		t.Fatalf("challenge: %v", err)
	}
	state := responseState(t, first.Response)
	var secondAuth [16]byte
	for i := range secondAuth {
		secondAuth[i] = byte(i) + 9
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	replayed := 0
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func(id byte) {
			defer wg.Done()
			a := secondAuth
			a[15] = id // 每个并发请求独立的 (Identifier, Authenticator)
			_, err := g.Authenticate(bobRequest(t, 100+id, a, state))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				accepted++
			} else if err == impl.ErrStateReplayed {
				replayed++
			}
		}(byte(worker))
	}
	wg.Wait()
	fmt.Printf("[race] accepted=%d replayed=%d\n", accepted, replayed)
	if accepted != 1 || replayed != 15 {
		t.Fatalf("accepted=%d replayed=%d, want 1/15", accepted, replayed)
	}
}
