package task

import (
	"sync"
	"testing"

	impl "gsb/batch55-go-game-17"
)

// TestSameInstantMultiHitLedger 复算同一时刻多段群体伤害命中时的逐层吸收清单，
// 并验证到期时刻恰好等于当前时刻的层不会被提前清掉。
func TestSameInstantMultiHitLedger(t *testing.T) {
	s := impl.NewShieldLayers(impl.ShieldConfig{MaxLayers: 4})
	if err := s.Register("boss"); err != nil {
		t.Fatalf("register boss: %v", err)
	}
	now := int64(100)
	layers := []struct {
		source   string
		amount   int64
		expireAt int64
	}{
		{"ice", 30, 100},
		{"holy", 50, 200},
		{"fire", 100, 300},
	}
	for _, item := range layers {
		if err := s.Add("boss", item.source, item.amount, item.expireAt, now); err != nil {
			t.Fatalf("add %s: %v", item.source, err)
		}
	}

	// 第一段伤害 40：ice 同秒到期仍参与结算，ice 扣完移除，余量 10 由 holy 承担。
	first, err := s.Absorb("boss", 40, now)
	if err != nil {
		t.Fatalf("first absorb: %v", err)
	}
	wantConsumed := []impl.LayerConsume{{Source: "ice", Amount: 30}, {Source: "holy", Amount: 10}}
	assertConsumed(t, "hit-1", wantConsumed, first.Consumed)
	if first.Absorbed != 40 || first.Overflow != 0 {
		t.Fatalf("hit-1 want absorbed 40 overflow 0, got %+v", first)
	}
	if got := s.Layers("boss"); len(got) != 2 || got[0].Source != "holy" || got[0].Amount != 40 || got[1].Source != "fire" || got[1].Amount != 100 {
		t.Fatalf("hit-1 layers: %+v", got)
	}

	// 第二段伤害 120：holy 余量 40 扣完，fire 承担 80 后剩 20，无溢出。
	second, err := s.Absorb("boss", 120, now)
	if err != nil {
		t.Fatalf("second absorb: %v", err)
	}
	wantConsumed = []impl.LayerConsume{{Source: "holy", Amount: 40}, {Source: "fire", Amount: 80}}
	assertConsumed(t, "hit-2", wantConsumed, second.Consumed)
	if second.Absorbed != 120 || second.Overflow != 0 {
		t.Fatalf("hit-2 want absorbed 120 overflow 0, got %+v", second)
	}
	if got := s.Layers("boss"); len(got) != 1 || got[0].Source != "fire" || got[0].Amount != 20 {
		t.Fatalf("hit-2 layers: %+v", got)
	}

	// 第三段伤害 60：fire 仅剩 20 全扣，40 点穿透到血条。
	third, err := s.Absorb("boss", 60, now)
	if err != nil {
		t.Fatalf("third absorb: %v", err)
	}
	wantConsumed = []impl.LayerConsume{{Source: "fire", Amount: 20}}
	assertConsumed(t, "hit-3", wantConsumed, third.Consumed)
	if third.Absorbed != 20 || third.Overflow != 40 {
		t.Fatalf("hit-3 want absorbed 20 overflow 40, got %+v", third)
	}
	if got := s.Remaining("boss"); got != 0 {
		t.Fatalf("remaining: want 0, got %d", got)
	}

	stats := s.Stats()
	if stats.Targets != 1 || stats.Layers != 0 || stats.TotalAbsorbed != 180 {
		t.Fatalf("stats: %+v", stats)
	}
}

// TestConcurrentAbsorbConservesAmount 验证同一目标并发受击时，
// 总吸收量加总溢出恒等于初始护盾余量，不会出现两层共吃同一份伤害。
func TestConcurrentAbsorbConservesAmount(t *testing.T) {
	s := impl.NewShieldLayers(impl.ShieldConfig{MaxLayers: 16})
	if err := s.Register("t1"); err != nil {
		t.Fatalf("register: %v", err)
	}
	const initial = int64(1000)
	if err := s.Add("t1", "a", initial, 1000, 0); err != nil {
		t.Fatalf("add: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var absorbed, overflow int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				res, err := s.Absorb("t1", 7, 0)
				if err != nil {
					t.Errorf("absorb: %v", err)
					return
				}
				mu.Lock()
				absorbed += res.Absorbed
				overflow += res.Overflow
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if absorbed+overflow != 8*25*7 {
		t.Fatalf("amount not conserved: absorbed %d overflow %d", absorbed, overflow)
	}
	if absorbed != initial || overflow != 8*25*7-initial {
		t.Fatalf("want absorbed %d overflow %d, got %d/%d", initial, 8*25*7-initial, absorbed, overflow)
	}
	if got := s.Remaining("t1"); got != 0 {
		t.Fatalf("remaining: want 0, got %d", got)
	}
}

func assertConsumed(t *testing.T, label string, want, got []impl.LayerConsume) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s consumed: want %+v, got %+v", label, want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s consumed[%d]: want %+v, got %+v", label, i, want[i], got[i])
		}
	}
}
