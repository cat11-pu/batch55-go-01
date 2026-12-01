package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-vuln-19"
)

func baseConfig() impl.CacheConfig {
	return impl.CacheConfig{
		AllowedMethods:  []string{"GET"},
		CacheableStatus: []int{200},
		SharedAllowed:   true,
		MaxSamples:      64,
	}
}

func TestSetKeyFieldsNormalizesAndSorts(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if err := c.SetKeyFields([]string{" X-Tenant ", "accept-language", "x-tenant"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	st, err := c.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	want := []string{"accept-language", "x-tenant"}
	if !reflect.DeepEqual(st.KeyFields, want) {
		t.Fatalf("want %v, got %v", want, st.KeyFields)
	}
}

func TestSetKeyFieldsRejectsBlankAndBad(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if err := c.SetKeyFields([]string{"  "}); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("blank field: want ErrInvalidField, got %v", err)
	}
	if err := c.SetKeyFields([]string{"bad field!"}); !errors.Is(err, impl.ErrInvalidField) {
		t.Fatalf("bad chars: want ErrInvalidField, got %v", err)
	}
}

func TestKeyForStableAcrossHeaderOrder(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if err := c.SetKeyFields([]string{"accept-language", "x-tenant"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	a := impl.RequestMeta{Method: "GET", Path: "/p", Query: "a=1",
		Headers: map[string]string{"X-Tenant": "t1", "Accept-Language": "en"}}
	b := impl.RequestMeta{Method: "get", Path: "/p", Query: "a=1",
		Headers: map[string]string{"accept-language": "en", "x-tenant": "t1"}}
	ka, err := c.KeyFor(a)
	if err != nil {
		t.Fatalf("key a: %v", err)
	}
	kb, err := c.KeyFor(b)
	if err != nil {
		t.Fatalf("key b: %v", err)
	}
	if ka != "GET /p?a=1|accept-language=en;x-tenant=t1" {
		t.Fatalf("unexpected key %q", ka)
	}
	if ka != kb {
		t.Fatalf("key not stable: %q vs %q", ka, kb)
	}
}

func TestKeyForRejectsIncompleteRequest(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if _, err := c.KeyFor(impl.RequestMeta{Path: "/p"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("missing method: want ErrInvalidRequest, got %v", err)
	}
	if _, err := c.KeyFor(impl.RequestMeta{Method: "GET"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("missing path: want ErrInvalidRequest, got %v", err)
	}
}

func TestAssessRejectsInvalidExchange(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	bad := impl.Exchange{Request: impl.RequestMeta{Method: "GET", Path: "/p"}, Status: 0}
	if err := c.AddExchange(bad); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("status 0: want ErrInvalidRequest, got %v", err)
	}
	empty := impl.Exchange{Request: impl.RequestMeta{Method: "", Path: "/p"}, Status: 200}
	if _, err := c.Assess(empty); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty method: want ErrInvalidRequest, got %v", err)
	}
}

func TestAssessRejectsDisallowedMethod(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	ex := impl.Exchange{Request: impl.RequestMeta{Method: "PUT", Path: "/p"}, Status: 200}
	a, err := c.Assess(ex)
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if a.Cacheable {
		t.Fatal("PUT must not be cacheable")
	}
	if !errors.Is(a.Reason, impl.ErrMethodNotAllowed) {
		t.Fatalf("want ErrMethodNotAllowed, got %v", a.Reason)
	}
}

func TestAssessRejectsUncacheableStatus(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	ex := impl.Exchange{Request: impl.RequestMeta{Method: "GET", Path: "/p"}, Status: 503}
	a, err := c.Assess(ex)
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if a.Cacheable {
		t.Fatal("503 must not be cacheable")
	}
	if !errors.Is(a.Reason, impl.ErrStatusNotCacheable) {
		t.Fatalf("want ErrStatusNotCacheable, got %v", a.Reason)
	}
}

func TestAssessRejectsPrivateDirective(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	for _, cc := range []string{"private, max-age=60", "no-store"} {
		ex := impl.Exchange{
			Request: impl.RequestMeta{Method: "GET", Path: "/p"},
			Status:  200,
			Headers: map[string]string{"Cache-Control": cc},
		}
		a, err := c.Assess(ex)
		if err != nil {
			t.Fatalf("assess %q: %v", cc, err)
		}
		if a.Cacheable || !errors.Is(a.Reason, impl.ErrPrivateDirective) {
			t.Fatalf("%q: cacheable=%v reason=%v", cc, a.Cacheable, a.Reason)
		}
	}
}

func TestAssessCacheableBuildsKey(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if err := c.SetKeyFields([]string{"accept-language"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	ex := impl.Exchange{
		Request: impl.RequestMeta{Method: "GET", Path: "/p",
			Headers: map[string]string{"Accept-Language": "en"}},
		Status: 200,
	}
	a, err := c.Assess(ex)
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if !a.Cacheable || a.Reason != nil {
		t.Fatalf("want cacheable, got %+v", a)
	}
	if a.Key != "GET /p|accept-language=en" {
		t.Fatalf("unexpected key %q", a.Key)
	}
	if a.Risk != 0 {
		t.Fatalf("want risk 0, got %d", a.Risk)
	}
}

func TestUnkeyedInputsFromDependsOn(t *testing.T) {
	cfg := baseConfig()
	cfg.AttackerControlled = []string{"X-Tenant"}
	c := impl.NewCacheCoverage(cfg)
	if err := c.SetKeyFields([]string{"accept-language"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	ex := impl.Exchange{
		Request: impl.RequestMeta{Method: "GET", Path: "/p",
			Headers: map[string]string{"Accept-Language": "en", "X-Tenant": "t1"}},
		Status:    200,
		DependsOn: []string{"accept-language", "X-Tenant", "user-agent"},
	}
	got := c.UnkeyedInputs(ex)
	want := []string{"user-agent", "x-tenant"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	a, err := c.Assess(ex)
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if a.Risk != 4 {
		t.Fatalf("want risk 4, got %d", a.Risk)
	}
}

func TestRiskScoreWeightsAndCap(t *testing.T) {
	cfg := baseConfig()
	cfg.AttackerControlled = []string{"x-a", "x-b", "x-c", "x-d", "x-e"}
	c := impl.NewCacheCoverage(cfg)
	a := impl.Assessment{Cacheable: true, Unkeyed: []string{"x-a", "x-b", "x-c", "x-d", "x-e", "x-f"}}
	if got := c.RiskScore(a); got != 10 {
		t.Fatalf("want capped risk 10, got %d", got)
	}
	off := impl.Assessment{Cacheable: false, Unkeyed: []string{"x-a"}}
	if got := c.RiskScore(off); got != 0 {
		t.Fatalf("uncacheable risk must be 0, got %d", got)
	}
	ex := impl.Exchange{
		Request:   impl.RequestMeta{Method: "PUT", Path: "/p"},
		Status:    200,
		DependsOn: []string{"x-tenant"},
	}
	if got := c.UnkeyedInputs(ex); len(got) != 0 {
		t.Fatalf("uncacheable exchange must yield no unkeyed inputs, got %v", got)
	}
}

func TestAddExchangeEnforcesSampleLimit(t *testing.T) {
	cfg := baseConfig()
	cfg.MaxSamples = 2
	c := impl.NewCacheCoverage(cfg)
	ex := impl.Exchange{Request: impl.RequestMeta{Method: "GET", Path: "/p"}, Status: 200}
	if err := c.AddExchange(ex); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := c.AddExchange(ex); err != nil {
		t.Fatalf("second: %v", err)
	}
	if err := c.AddExchange(ex); !errors.Is(err, impl.ErrSampleLimit) {
		t.Fatalf("third: want ErrSampleLimit, got %v", err)
	}
	if st := c.Stats(); st.Exchanges != 2 {
		t.Fatalf("want 2 exchanges, got %d", st.Exchanges)
	}
}

func TestStatsAggregatesExchanges(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if err := c.SetKeyFields([]string{"x-tenant"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	add := func(tenant string, status int) {
		ex := impl.Exchange{
			Request: impl.RequestMeta{Method: "GET", Path: "/p",
				Headers: map[string]string{"X-Tenant": tenant}},
			Status: status,
		}
		if err := c.AddExchange(ex); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	add("t1", 200)
	add("t2", 200)
	add("t1", 500)
	st := c.Stats()
	if st.Exchanges != 3 || st.Keys != 2 || st.Cacheable != 2 || st.Uncacheable != 1 {
		t.Fatalf("unexpected stats %+v", st)
	}
}

func TestSnapshotRestoreAndVersionGuard(t *testing.T) {
	c := impl.NewCacheCoverage(baseConfig())
	if err := c.SetKeyFields([]string{"x-tenant"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	ex := impl.Exchange{Request: impl.RequestMeta{Method: "GET", Path: "/p",
		Headers: map[string]string{"X-Tenant": "t1"}}, Status: 200}
	if err := c.AddExchange(ex); err != nil {
		t.Fatalf("add: %v", err)
	}
	st, err := c.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if st.Version != 1 {
		t.Fatalf("want version 1, got %d", st.Version)
	}
	other := impl.NewCacheCoverage(baseConfig())
	if err := other.Restore(st); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(other.Stats(), c.Stats()) {
		t.Fatalf("stats mismatch after restore: %+v vs %+v", other.Stats(), c.Stats())
	}
	if err := other.Restore(impl.CoverageState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
}

func TestConcurrentAddExchangesCounted(t *testing.T) {
	c := impl.NewCacheCoverage(impl.CacheConfig{
		AllowedMethods:  []string{"GET"},
		CacheableStatus: []int{200},
		SharedAllowed:   true,
		MaxSamples:      128,
	})
	if err := c.SetKeyFields([]string{"x-tenant"}); err != nil {
		t.Fatalf("set fields: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ex := impl.Exchange{
				Request: impl.RequestMeta{Method: "GET", Path: "/p",
					Headers: map[string]string{"X-Tenant": string(rune('a' + i%8))}},
				Status: 200,
			}
			if err := c.AddExchange(ex); err != nil {
				t.Errorf("add %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	st := c.Stats()
	if st.Exchanges != 32 || st.Keys != 8 {
		t.Fatalf("want 32 exchanges and 8 keys, got %+v", st)
	}
}
