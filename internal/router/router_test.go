package router

import "testing"

func build(t testing.TB, patterns ...string) *Router[string] {
	t.Helper()
	r := New[string]()
	for _, p := range patterns {
		if err := r.Insert(p, p); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestLookup(t *testing.T) {
	r := build(t, "/", "/api", "/api/orders", "/api/users/")
	cases := []struct {
		path    string
		want    string
		wantLen int
		ok      bool
	}{
		{"/api/orders", "/api/orders", 11, true},
		{"/api/orders/42", "/api/orders", 11, true},
		{"/api/orders/", "/api/orders", 11, true},
		{"/api/ordersX", "/api", 4, true},           // segment boundary: not the orders route
		{"/api/users/7/x", "/api/users/", 10, true}, // registered as "/api/users/" (value is the raw pattern)
		{"/api/other", "/api", 4, true},
		{"/api", "/api", 4, true},
		{"/health", "/", 0, true}, // falls back to root route
		{"/", "/", 0, true},
	}
	for _, c := range cases {
		got, n, ok := r.Lookup(c.path)
		if ok != c.ok || got != c.want || n != c.wantLen {
			t.Errorf("Lookup(%q) = (%q, %d, %v), want (%q, %d, %v)", c.path, got, n, ok, c.want, c.wantLen, c.ok)
		}
	}
}

func TestNoRootMeansNotFound(t *testing.T) {
	r := build(t, "/api")
	if _, _, ok := r.Lookup("/other"); ok {
		t.Fatal("expected no match without a root route")
	}
}

func TestInsertErrors(t *testing.T) {
	r := New[int]()
	if err := r.Insert("api", 1); err == nil {
		t.Error("pattern without leading slash accepted")
	}
	if err := r.Insert("/a//b", 1); err == nil {
		t.Error("empty segment accepted")
	}
	if err := r.Insert("/a", 1); err != nil {
		t.Fatal(err)
	}
	if err := r.Insert("/a/", 2); err == nil {
		t.Error("duplicate (after normalisation) accepted")
	}
}

func TestLookupDoesNotAllocate(t *testing.T) {
	r := build(t, "/api/orders", "/api/users")
	if n := testing.AllocsPerRun(1000, func() { r.Lookup("/api/orders/42/items") }); n != 0 {
		t.Fatalf("Lookup allocated %v times", n)
	}
}

func BenchmarkLookup(b *testing.B) {
	r := build(b, "/", "/api/orders", "/api/users", "/api/products", "/static", "/v2/payments/refunds")
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			r.Lookup("/api/orders/12345/items")
		}
	})
}
