package wmclient

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The transfer timeout set with SetHTTPTimeout also limits the wait for the response headers.
// Before, the header wait was fixed at 10 s, so a transfer timeout above 10 s had no effect on it.
func TestStubSetHTTPTimeoutSetsResponseHeaderTimeout(t *testing.T) {
	c, _ := newStubClient(t)
	for _, transfer := range []int{5, 30, 120} {
		c.SetHTTPTimeout(1, transfer)
		tr, ok := c.httpClient.Load().Transport.(*http.Transport)
		require.True(t, ok)
		require.Equal(t, time.Duration(transfer)*time.Second, tr.ResponseHeaderTimeout)
		require.Equal(t, time.Duration(transfer)*time.Second, c.httpClient.Load().Timeout)
		require.NotNil(t, tr.DialContext)
	}
}

// A server slower than the transfer timeout gives an error, and the error is not cached.
func TestStubSlowServerTimesOut(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)
	c.SetHTTPTimeout(1, 1)
	s.setDelay(1500 * time.Millisecond)

	_, err := c.LookupUserAgent(testUA)
	require.Error(t, err)

	s.setDelay(0)
	d, err := c.LookupUserAgent(testUA)
	require.NoError(t, err)
	require.NotNil(t, d)
	require.Equal(t, 2, s.count(epUA))
}

// GET requests (GetInfo, make/model and OS lists) send the client User-Agent, as the lookups do.
func TestStubGetRequestsSendClientUserAgent(t *testing.T) {
	c, s := newStubClient(t)
	require.Equal(t, getWmClientUserAgent(""), s.userAgentOf(epInfo))

	_, err := c.GetAllDeviceMakes()
	require.NoError(t, err)
	require.Equal(t, getWmClientUserAgent(""), s.userAgentOf(epMakes))

	_, err = c.GetAllOSes()
	require.NoError(t, err)
	require.Equal(t, getWmClientUserAgent(""), s.userAgentOf(epOSes))
}

// The context of the *Ctx lookups limits the request to the WM server. A failed request is not cached.
func TestStubLookupCtxDeadline(t *testing.T) {
	c, s := newStubClient(t)
	c.SetCacheSize(100)
	s.setDelay(500 * time.Millisecond)

	lookups := map[string]func(ctx context.Context) (*JSONDeviceData, error){
		"UserAgent": func(ctx context.Context) (*JSONDeviceData, error) { return c.LookupUserAgentCtx(ctx, testUA) },
		"Headers": func(ctx context.Context) (*JSONDeviceData, error) {
			return c.LookupHeadersCtx(ctx, map[string]string{"User-Agent": testUA, "Sec-CH-UA-Platform": `"iOS"`})
		},
		"Request": func(ctx context.Context) (*JSONDeviceData, error) {
			req, _ := http.NewRequest("GET", "http://example.com", nil)
			req.Header.Set("User-Agent", testUA)
			req.Header.Set("Sec-CH-UA-Mobile", "?1")
			return c.LookupRequestCtx(ctx, *req)
		},
		"DeviceID": func(ctx context.Context) (*JSONDeviceData, error) { return c.LookupDeviceIDCtx(ctx, "stub_device") },
	}
	for name, lookup := range lookups {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		_, err := lookup(ctx)
		cancel()
		require.Error(t, err, name)
		require.True(t, errors.Is(err, context.DeadlineExceeded), "%s: %v", name, err)
	}
	dc, uac := c.GetActualCacheSizes()
	require.Zero(t, dc)
	require.Zero(t, uac)

	// with time enough, the same lookups succeed and fill the caches
	s.setDelay(0)
	for name, lookup := range lookups {
		_, err := lookup(context.Background())
		require.NoError(t, err, name)
	}
	dc, uac = c.GetActualCacheSizes()
	require.Equal(t, 1, dc)
	require.Equal(t, 3, uac)
}
