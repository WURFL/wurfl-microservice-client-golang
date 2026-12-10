package wmclient

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Tests for the cache reload rule. The WM server sends in every response the time when it
// loaded its WURFL data ("ltime", layout time.ANSIC). When it changes, the client clears its caches.

const (
	reloadT1 = "Thu Dec 10 08:00:00 2026"
	reloadT2 = "Thu Dec 10 09:00:00 2026"
	reloadUA = "Mozilla/5.0 (Linux; Android 14; reload-A) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36"
	otherUA  = "Mozilla/5.0 (Linux; Android 14; reload-B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36"
)

// newStubClientAt returns a client whose server has loaded its data at ltime.
func newStubClientAt(t testing.TB, ltime string) (*WmClient, *stubServer) {
	s := newStubServer(t, "")
	s.setLtime(ltime)
	host, port := s.hostPort(t)
	c, err := Create("http", host, port, "")
	require.NoError(t, err)
	c.SetCacheSize(1000)
	return c, s
}

// reloadServer simulates a server reload to ltime and lets the client see it.
func reloadServer(t testing.TB, c *WmClient, s *stubServer, ltime string) {
	s.setLtime(ltime)
	_, err := c.GetInfo()
	require.NoError(t, err)
}

func clientLtimeOf(c *WmClient) string {
	c.ltimeMutex.Lock()
	defer c.ltimeMutex.Unlock()
	return c.clientLtime
}

func setTestHookBeforeCacheAdd(t *testing.T, hook func()) {
	testHookBeforeCacheAdd = hook
	t.Cleanup(func() { testHookBeforeCacheAdd = nil })
}

// A reload that happens between the reload check of a response and its cache add
// must not leave the old data in the cache.
func TestStubReloadStaleEntryNotCached(t *testing.T) {
	c, s := newStubClientAt(t, reloadT1)

	var once sync.Once
	setTestHookBeforeCacheAdd(t, func() {
		once.Do(func() { reloadServer(t, c, s, reloadT2) })
	})
	d, err := c.LookupUserAgent(reloadUA)
	require.NoError(t, err)
	require.Equal(t, reloadT1, d.Ltime, "the server made this response before the reload")
	require.Equal(t, reloadT2, clientLtimeOf(c))

	d, err = c.LookupUserAgent(reloadUA)
	require.NoError(t, err)
	require.Equal(t, reloadT2, d.Ltime, "a lookup after the reload returned the data of the old load")
	require.Equal(t, 2, s.count(epUA))
}

// A response from before a reload that arrives after it must not move the client back
// to the old ltime, must not clear the cache, and must not be cached.
func TestStubReloadLateOlderLtime(t *testing.T) {
	c, s := newStubClientAt(t, reloadT1)

	arrived, release := s.hold(epUA)
	t.Cleanup(release)
	done := make(chan *JSONDeviceData)
	go func() {
		d, err := c.LookupUserAgent(reloadUA)
		if err != nil {
			t.Error(err)
			d = &JSONDeviceData{}
		}
		done <- d
	}()
	<-arrived

	reloadServer(t, c, s, reloadT2)
	_, err := c.LookupUserAgent(otherUA)
	require.NoError(t, err)

	release()
	late := <-done
	require.Equal(t, reloadT1, late.Ltime)

	require.Equal(t, reloadT2, clientLtimeOf(c), "the late response moved the client back to the old ltime")
	_, err = c.LookupUserAgent(otherUA)
	require.NoError(t, err)
	require.Equal(t, 2, s.count(epUA), "the late response cleared the cache")

	d, err := c.LookupUserAgent(reloadUA)
	require.NoError(t, err)
	require.Equal(t, reloadT2, d.Ltime, "the late response was cached")
}

// An enumeration list downloaded before a reload, and stored after it, must not stay in the client.
func TestStubReloadEnumerationNotStale(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		latest   func(c *WmClient) (string, error)
	}{
		{"makes", epMakes, func(c *WmClient) (string, error) {
			devs, err := c.GetAllDevicesForMake("Samsung")
			if err != nil {
				return "", err
			}
			return devs[0].MarketingName, nil
		}},
		{"oses", epOSes, func(c *WmClient) (string, error) {
			vers, err := c.GetAllVersionsForOS("iOS")
			if err != nil {
				return "", err
			}
			return vers[len(vers)-1], nil
		}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			c, s := newStubClientAt(t, reloadT1)

			arrived, release := s.hold(tc.endpoint)
			t.Cleanup(release)
			done := make(chan string)
			go func() {
				v, err := tc.latest(c)
				if err != nil {
					t.Error(err)
				}
				done <- v
			}()
			<-arrived
			reloadServer(t, c, s, reloadT2)
			release()
			require.Equal(t, "ltime:"+reloadT1, <-done)

			v, err := tc.latest(c)
			require.NoError(t, err)
			require.Equal(t, "ltime:"+reloadT2, v, "the list of the old load stayed in the client after the reload")
		})
	}
}

// A later ltime clears the caches and the statistics.
func TestStubReloadNewerLtimeClears(t *testing.T) {
	c, s := newStubClientAt(t, reloadT1)
	for i := 0; i < 2; i++ {
		_, err := c.LookupUserAgent(reloadUA)
		require.NoError(t, err)
	}
	_, uac := c.GetActualCacheSizes()
	require.Equal(t, 1, uac)

	reloadServer(t, c, s, reloadT2)

	require.Equal(t, reloadT2, clientLtimeOf(c))
	_, uac = c.GetActualCacheSizes()
	require.Equal(t, 0, uac)
	st, _ := c.GetCacheStats()
	require.Zero(t, st.UserAgentCacheHits)
	require.Zero(t, st.UserAgentCacheMisses)
}

// A lookup whose own response shows the reload clears the caches, and its result
// (data of the new load) is cached.
func TestStubReloadDetectedByLookupIsCached(t *testing.T) {
	c, s := newStubClientAt(t, reloadT1)
	_, err := c.LookupUserAgent(otherUA)
	require.NoError(t, err)

	s.setLtime(reloadT2)
	d, err := c.LookupUserAgent(reloadUA)
	require.NoError(t, err)
	require.Equal(t, reloadT2, d.Ltime)
	require.Equal(t, reloadT2, clientLtimeOf(c))

	_, uac := c.GetActualCacheSizes()
	require.Equal(t, 1, uac, "the cache must hold only the result of the new load")
	_, err = c.LookupUserAgent(reloadUA)
	require.NoError(t, err)
	require.Equal(t, 2, s.count(epUA), "the result of the new load was not cached")

	// the same for the device-id cache
	s.setLtime("Thu Dec 10 10:00:00 2026")
	_, err = c.LookupDeviceID("stub_device")
	require.NoError(t, err)
	_, err = c.LookupDeviceID("stub_device")
	require.NoError(t, err)
	require.Equal(t, 1, s.count(epDeviceID))
}

// An ltime that is not in the time.ANSIC layout keeps the rule "any change clears the caches",
// also when it goes back to an earlier value.
func TestStubReloadUnparsableLtime(t *testing.T) {
	c, s := newStubClientAt(t, "ltime-1")
	for _, l := range []string{"ltime-2", "ltime-1"} {
		_, err := c.LookupUserAgent(reloadUA)
		require.NoError(t, err)
		_, uac := c.GetActualCacheSizes()
		require.Equal(t, 1, uac)

		reloadServer(t, c, s, l)

		require.Equal(t, l, clientLtimeOf(c))
		_, uac = c.GetActualCacheSizes()
		require.Equal(t, 0, uac, "change to %s did not clear the cache", l)
	}
}

// Many goroutines do lookups while the server reloads. After the reload, every lookup must
// return the data of the new load. Without a test hook this can pass by chance: run it with -count.
func TestStubReloadStress(t *testing.T) {
	const workers, nUA = 32, 200
	c, s := newStubClientAt(t, reloadT1)
	s.setDelay(time.Millisecond) // responses made before the reload arrive after it

	uas := make([]string, nUA)
	for i := range uas {
		uas[i] = fmt.Sprintf("Mozilla/5.0 (Linux; Android 14; reload-%03d) Mobile", i)
	}

	var stop atomic.Bool
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := w; !stop.Load(); i++ {
				if _, err := c.LookupUserAgent(uas[i%nUA]); err != nil {
					t.Error(err)
					return
				}
			}
		}(w)
	}
	time.Sleep(20 * time.Millisecond)
	reloadServer(t, c, s, reloadT2)
	time.Sleep(20 * time.Millisecond)
	stop.Store(true)
	wg.Wait()

	s.setDelay(0)
	reloadServer(t, c, s, reloadT2)
	stale := 0
	for _, ua := range uas {
		d, err := c.LookupUserAgent(ua)
		require.NoError(t, err)
		if d.Ltime != reloadT2 {
			stale++
		}
	}
	require.Zero(t, stale, "lookups returned data of the old load")
}
