package wmclient

// Benchmarks use the hermetic stub server (stub_test.go). Profile with:
//
//	go test -run x -bench . -benchmem -cpuprofile cpu.out -memprofile mem.out ./scientiamobile/wmclient/

import (
	"fmt"
	"net/http"
	"testing"
)

const benchDistinct = 1000

func benchUAs() []string {
	uas := make([]string, benchDistinct)
	for i := range uas {
		uas[i] = fmt.Sprintf("Mozilla/5.0 (Linux; Android 14; SM-S9%03dB) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.6099.%d Mobile Safari/537.36", i, i)
	}
	return uas
}

func benchHeaders(uas []string) []map[string]string {
	hs := make([]map[string]string, len(uas))
	for i, ua := range uas {
		hs[i] = map[string]string{
			"User-Agent":         ua,
			"Sec-CH-UA":          `"Chromium";v="120", "Google Chrome";v="120", "Not?A_Brand";v="99"`,
			"Sec-CH-UA-Mobile":   "?1",
			"Sec-CH-UA-Platform": `"Android"`,
			"Sec-CH-UA-Model":    fmt.Sprintf(`"SM-S9%03dB"`, i),
			"Accept-Encoding":    "gzip, deflate, br",
		}
	}
	return hs
}

func newBenchClient(b *testing.B, cacheSize int) *WmClient {
	c, _ := newStubClient(b)
	if cacheSize > 0 {
		c.SetCacheSize(cacheSize)
	}
	c.SetRequestedCapabilities([]string{"brand_name", "model_name", "is_smartphone", "form_factor"})
	return c
}

func BenchmarkLookupUserAgentCacheHit(b *testing.B) {
	c := newBenchClient(b, 10*benchDistinct)
	uas := benchUAs()
	for _, ua := range uas {
		if _, err := c.LookupUserAgent(ua); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = c.LookupUserAgent(uas[i%benchDistinct])
	}
}

func BenchmarkLookupUserAgentCacheHitParallel(b *testing.B) {
	c := newBenchClient(b, 10*benchDistinct)
	uas := benchUAs()
	for _, ua := range uas {
		if _, err := c.LookupUserAgent(ua); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			_, _ = c.LookupUserAgent(uas[i%benchDistinct])
			i++
		}
	})
}

func BenchmarkLookupHeadersCacheHit(b *testing.B) {
	c := newBenchClient(b, 10*benchDistinct)
	hs := benchHeaders(benchUAs())
	for _, h := range hs {
		if _, err := c.LookupHeaders(h); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = c.LookupHeaders(hs[i%benchDistinct])
	}
}

func BenchmarkLookupRequestCacheHit(b *testing.B) {
	c := newBenchClient(b, 10*benchDistinct)
	hs := benchHeaders(benchUAs())
	reqs := make([]http.Request, len(hs))
	for i, h := range hs {
		r, _ := http.NewRequest("GET", "http://example.com", nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		reqs[i] = *r
		if _, err := c.LookupRequest(reqs[i]); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = c.LookupRequest(reqs[i%benchDistinct])
	}
}

func BenchmarkLookupUserAgentNoCache(b *testing.B) {
	c := newBenchClient(b, 0)
	uas := benchUAs()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.LookupUserAgent(uas[i%benchDistinct]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLookupHeadersNoCache(b *testing.B) {
	c := newBenchClient(b, 0)
	hs := benchHeaders(benchUAs())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.LookupHeaders(hs[i%benchDistinct]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCacheKey(b *testing.B) {
	c := newBenchClient(b, 0)
	hs := benchHeaders(benchUAs())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = c.getUserAgentCacheKey(hs[i%benchDistinct])
	}
}
