package wmclient

// Tests in this file use the hermetic stub server (stub_test.go). They do not
// need a running WURFL Microservice instance.

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const testUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"

// --- enumeration calls -------------------------------------------------------

func TestStubEnumerationsOk(t *testing.T) {
	c, _ := newStubClient(t)

	makes, err := c.GetAllDeviceMakes()
	require.NoError(t, err)
	require.Equal(t, []string{"Apple", "Samsung"}, makes)

	devs, err := c.GetAllDevicesForMake("Apple")
	require.NoError(t, err)
	require.Len(t, devs, 2)

	_, err = c.GetAllDevicesForMake("NoSuchBrand")
	require.Error(t, err)

	oses, err := c.GetAllOSes()
	require.NoError(t, err)
	require.Equal(t, []string{"Android", "iOS"}, oses)

	vers, err := c.GetAllVersionsForOS("Android")
	require.NoError(t, err)
	require.Equal(t, []string{"11.0"}, vers) // empty versions are removed

	_, err = c.GetAllVersionsForOS("NoSuchOS")
	require.Error(t, err)
}

func TestStubEnumerationsReportDownloadFailure(t *testing.T) {
	c, s := newStubClient(t)
	s.setFault(epMakes, http.StatusInternalServerError, "")
	s.setFault(epOSes, http.StatusInternalServerError, "")

	makes, err := c.GetAllDeviceMakes()
	require.Error(t, err)
	require.Nil(t, makes)

	_, err = c.GetAllDevicesForMake("Apple")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "does not exist")

	oses, err := c.GetAllOSes()
	require.Error(t, err)
	require.Nil(t, oses)

	_, err = c.GetAllVersionsForOS("Android")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "does not exist")

	// After the server recovers, the data loads normally.
	s.clearFault(epMakes)
	s.clearFault(epOSes)
	makes, err = c.GetAllDeviceMakes()
	require.NoError(t, err)
	require.NotEmpty(t, makes)
	oses, err = c.GetAllOSes()
	require.NoError(t, err)
	require.NotEmpty(t, oses)
}

func TestStubGetAllDeviceMakesReturnsIndependentSlice(t *testing.T) {
	c, _ := newStubClient(t)
	makes, err := c.GetAllDeviceMakes()
	require.NoError(t, err)
	makes[0] = "CHANGED"

	makes2, err := c.GetAllDeviceMakes()
	require.NoError(t, err)
	require.Equal(t, "Apple", makes2[0])
}

// --- lifecycle ---------------------------------------------------------------

func requireClosed(t *testing.T, err error) {
	t.Helper()
	require.True(t, errors.Is(err, ErrClientClosed), "expected ErrClientClosed, got %v", err)
}

func TestStubUseAfterDestroyConnection(t *testing.T) {
	c, _ := newStubClient(t)
	c.DestroyConnection()

	require.NotPanics(t, func() {
		_, err := c.LookupUserAgent(testUA)
		requireClosed(t, err)
		_, err = c.LookupHeaders(map[string]string{"User-Agent": testUA})
		requireClosed(t, err)
		req, _ := http.NewRequest("GET", "http://example.com", nil)
		req.Header.Set("User-Agent", testUA)
		_, err = c.LookupRequest(*req)
		requireClosed(t, err)
		_, err = c.LookupDeviceID("stub_device")
		requireClosed(t, err)
		_, err = c.GetInfo()
		requireClosed(t, err)
		_, err = c.GetAllDeviceMakes()
		requireClosed(t, err)
		_, err = c.GetAllDevicesForMake("Apple")
		requireClosed(t, err)
		_, err = c.GetAllOSes()
		requireClosed(t, err)
		_, err = c.GetAllVersionsForOS("Android")
		requireClosed(t, err)
	})

	// Calling it twice is harmless.
	require.NotPanics(t, c.DestroyConnection)
}

// --- HTTP status and base URI ------------------------------------------------

func TestStubHTTPErrorStatusIsReported(t *testing.T) {
	c, s := newStubClient(t)
	s.setFault(epUA, http.StatusBadGateway, "<html><body>Bad Gateway</body></html>")

	_, err := c.LookupUserAgent(testUA)
	require.Error(t, err)
	require.Contains(t, err.Error(), "502")

	s.setFault(epInfo, http.StatusNotFound, "")
	_, err = c.GetInfo()
	require.Error(t, err)
	require.Contains(t, err.Error(), "404")
}

func TestStubBaseURI(t *testing.T) {
	for _, base := range []string{"wm", "/wm", "wm/", "/wm/"} {
		t.Run(base, func(t *testing.T) {
			s := newStubServer(t, "/wm")
			host, port := s.hostPort(t)
			c, err := Create("http", host, port, base)
			require.NoError(t, err)

			d, err := c.LookupUserAgent(testUA)
			require.NoError(t, err)
			require.Equal(t, "stub_device", d.Capabilities["wurfl_id"])
		})
	}
}

// --- capability setters (current behaviour is kept and documented) -----------

func TestStubSetterBehaviourWithInvalidNames(t *testing.T) {
	c, _ := newStubClient(t)

	caps := c.loadRequestedCaps

	c.SetRequestedCapabilities([]string{"brand_name", "is_smartphone"})
	require.Equal(t, []string{"brand_name"}, caps().static)
	require.Equal(t, []string{"is_smartphone"}, caps().virtual)

	// The single-list setters keep the previous list when no name is valid.
	c.SetRequestedStaticCapabilities([]string{"nope"})
	require.Equal(t, []string{"brand_name"}, caps().static)
	c.SetRequestedVirtualCapabilities([]string{"nope"})
	require.Equal(t, []string{"is_smartphone"}, caps().virtual)

	// SetRequestedCapabilities replaces both lists, even with no valid name.
	c.SetRequestedCapabilities([]string{"nope"})
	require.Empty(t, caps().static)
	require.Empty(t, caps().virtual)

	// nil resets to "all capabilities".
	c.SetRequestedStaticCapabilities([]string{"model_name"})
	c.SetRequestedStaticCapabilities(nil)
	require.Nil(t, caps().static)

	// The requested capabilities reach the server.
	c.SetRequestedCapabilities([]string{"brand_name", "is_smartphone"})
	d, err := c.LookupUserAgent(testUA)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"wurfl_id": "stub_device", "brand_name": "v_brand_name", "is_smartphone": "v_is_smartphone"}, d.Capabilities)
}

// --- cache -------------------------------------------------------------------

func TestStubCacheKeyFieldsDoNotCollide(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)

	_, err := c.LookupHeaders(map[string]string{"User-Agent": testUA, "Sec-CH-UA": "ab", "Sec-CH-UA-Arch": "c"})
	require.NoError(t, err)
	_, err = c.LookupHeaders(map[string]string{"User-Agent": testUA, "Sec-CH-UA": "a", "Sec-CH-UA-Arch": "bc"})
	require.NoError(t, err)

	require.Equal(t, 2, s.count(epRequest), "different header sets must not share a cache entry")
}

func TestStubUserAgentAndHeadersShareCacheEntry(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)

	_, err := c.LookupUserAgent(testUA)
	require.NoError(t, err)
	_, err = c.LookupHeaders(map[string]string{"user-agent": testUA})
	require.NoError(t, err)
	req, _ := http.NewRequest("GET", "http://example.com", nil)
	req.Header.Set("User-Agent", testUA)
	_, err = c.LookupRequest(*req)
	require.NoError(t, err)

	require.Equal(t, 1, s.count(epUA))
	require.Equal(t, 0, s.count(epRequest))
	st, _ := c.GetCacheStats()
	require.Equal(t, uint64(2), st.UserAgentCacheHits)
	require.Equal(t, uint64(1), st.UserAgentCacheMisses)
}

func TestStubCacheTypes(t *testing.T) {
	for _, ct := range []CacheType{CacheTypePlain, CacheTypeMD5Hashed} {
		ct := ct
		t.Run(map[CacheType]string{CacheTypePlain: "plain", CacheTypeMD5Hashed: "md5"}[ct], func(t *testing.T) {
			c, s := newStubClient(t)
			c.SetCacheSize(100)
			c.SetCacheType(ct)

			// LookupUserAgent, LookupHeaders and LookupRequest share the entry of a User-Agent-only lookup.
			_, err := c.LookupUserAgent(testUA)
			require.NoError(t, err)
			_, err = c.LookupHeaders(map[string]string{"USER-AGENT": testUA})
			require.NoError(t, err)
			req, _ := http.NewRequest("GET", "http://example.com", nil)
			req.Header.Set("User-Agent", testUA)
			_, err = c.LookupRequest(*req)
			require.NoError(t, err)
			require.Equal(t, 1, s.count(epUA))
			require.Equal(t, 0, s.count(epRequest))

			// Additional important headers make a different entry; unknown headers are ignored.
			h := map[string]string{"User-Agent": testUA, "Sec-CH-UA-Platform": `"iOS"`, "X-Not-Important": "x"}
			_, err = c.LookupHeaders(h)
			require.NoError(t, err)
			_, err = c.LookupHeaders(h)
			require.NoError(t, err)
			require.Equal(t, 1, s.count(epRequest))

			// An empty User-Agent and no headers share one entry.
			_, err = c.LookupUserAgent("")
			require.NoError(t, err)
			_, err = c.LookupHeaders(map[string]string{})
			require.NoError(t, err)
			require.Equal(t, 2, s.count(epUA))
			require.Equal(t, 1, s.count(epRequest))

			_, uac := c.GetActualCacheSizes()
			require.Equal(t, 3, uac)
			st, _ := c.GetCacheStats()
			require.Equal(t, uint64(4), st.UserAgentCacheHits)
			require.Equal(t, uint64(3), st.UserAgentCacheMisses)

			key := c.getUserAgentCacheKey(map[string]string{"User-Agent": testUA})
			require.Equal(t, key, c.cacheKeyFromUserAgent(testUA))
			if ct == CacheTypeMD5Hashed {
				require.Len(t, key, 32)
			} else {
				require.Contains(t, key, testUA)
			}
		})
	}
}

func TestStubSetCacheTypeClearsHeadersCache(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)
	_, _ = c.LookupUserAgent(testUA)
	_, _ = c.LookupDeviceID("stub_device")

	c.SetCacheType(CacheTypePlain) // same type: no change
	dc, uac := c.GetActualCacheSizes()
	require.Equal(t, 1, dc)
	require.Equal(t, 1, uac)

	c.SetCacheType(CacheTypeMD5Hashed)
	dc, uac = c.GetActualCacheSizes()
	require.Equal(t, 1, dc) // the device-id cache does not depend on the key type
	require.Equal(t, 0, uac)

	_, _ = c.LookupUserAgent(testUA)
	require.Equal(t, 2, s.count(epUA))

	c.SetCacheType(CacheType(99)) // unknown value: plain
	require.Equal(t, CacheTypePlain, CacheType(c.cacheType.Load()))
}

func TestStubErrorResponsesAreNotCached(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)

	d, err := c.LookupDeviceID("bogus")
	require.Error(t, err)
	require.NotNil(t, d)
	require.Empty(t, d.Error)
	_, err = c.LookupDeviceID("bogus")
	require.Error(t, err)
	require.Equal(t, 2, s.count(epDeviceID))
}

func TestStubLtimeChangeClearsCacheAndStats(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)

	_, _ = c.LookupUserAgent(testUA)
	_, _ = c.LookupUserAgent(testUA)
	st, _ := c.GetCacheStats()
	require.Equal(t, uint64(1), st.UserAgentCacheHits)

	// A cache hit does not see the new ltime.
	s.setLtime("ltime-2")
	_, _ = c.LookupUserAgent(testUA)
	require.Equal(t, 1, s.count(epUA))

	// GetInfo sees it: caches and statistics are cleared.
	_, err := c.GetInfo()
	require.NoError(t, err)
	dc, uac := c.GetActualCacheSizes()
	require.Equal(t, 0, dc)
	require.Equal(t, 0, uac)
	st, _ = c.GetCacheStats()
	require.Zero(t, st.UserAgentCacheHits)
	require.Zero(t, st.UserAgentCacheMisses)
}

// --- concurrency (run with -race) --------------------------------------------

func TestStubConcurrentLookupsAndConfigChanges(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				ua := testUA + strings.Repeat("x", j%5)
				_, _ = c.LookupUserAgent(ua)
				_, _ = c.LookupHeaders(map[string]string{"User-Agent": ua})
				_, _ = c.LookupDeviceID("stub_device")
				_, _ = c.GetAllDeviceMakes()
			}
		}(i)
	}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				c.SetRequestedCapabilities([]string{"brand_name", "is_smartphone"})
				c.SetRequestedStaticCapabilities([]string{"model_name"})
				c.SetCacheSize(100)
				c.SetHTTPTimeout(5, 10)
				s.setLtime("ltime-" + string(rune('a'+j%3)))
				_, _ = c.GetInfo()
			}
		}(i)
	}
	wg.Wait()
}

// --- client identification -----------------------------------------------------

func TestStubLookupSendsClientUserAgent(t *testing.T) {
	c, s := newStubClient(t)
	_, err := c.LookupUserAgent(testUA)
	require.NoError(t, err)
	require.Contains(t, s.userAgentOf(epUA), "go-wmclient-api-")
}

func TestStubGetCacheType(t *testing.T) {
	c, _ := newStubClient(t)
	require.Equal(t, CacheTypePlain, c.GetCacheType(), "default must be plain")

	c.SetCacheType(CacheTypeMD5Hashed)
	require.Equal(t, CacheTypeMD5Hashed, c.GetCacheType())

	c.SetCacheType(CacheTypePlain)
	require.Equal(t, CacheTypePlain, c.GetCacheType())

	c.SetCacheType(CacheType(42))
	require.Equal(t, CacheTypePlain, c.GetCacheType(), "unknown value must select plain")
}
