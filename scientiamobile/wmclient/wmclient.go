/*
Copyright 2019 ScientiaMobile Inc. http://www.scientiamobile.com

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package wmclient

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// userAgentHeader is the User-Agent header name
const userAgentHeader = "User-Agent"
const deviceDefaultCacheSize = 20000

// default timeouts
const defaultConnTimeout = time.Duration(10 * time.Second)
const defaultTransferTimeout = time.Duration(60 * time.Second)

// maximum number of characters of a response body that is copied into an error message
const maxErrorBodySnippet = 200

// ErrClientClosed is returned by the methods of a WmClient after DestroyConnection has been called.
var ErrClientClosed = errors.New("wmclient: the client connection has been destroyed")

// CacheType selects how the keys of the headers-based (user-agent) cache are built.
type CacheType int

const (
	// CacheTypePlain uses the header values themselves as the cache key. This is the default and the fastest option.
	CacheTypePlain CacheType = iota
	// CacheTypeMD5Hashed uses the MD5 hex digest of the header values as the cache key.
	// Every key then uses 32 bytes, whatever the length of the headers, at the cost of computing the hash on each lookup.
	CacheTypeMD5Hashed
)

// WmClient holds http connection data to  WM server and the list of static and virtual capabilities it must return in response.
//
// A WmClient is safe for concurrent use by multiple goroutines, including calls to its setter methods.
// StaticCaps, VirtualCaps and ImportantHeaders are set by Create and must be treated as read-only.
type WmClient struct {
	scheme      string
	host        string
	port        string
	baseURI     string
	StaticCaps  []string
	VirtualCaps []string
	// requested capabilities used in the lookup requests, set via the SetRequested[...] methods
	requestedCaps atomic.Pointer[requestedCaps]
	configMu      sync.Mutex // serializes the setters that read and then replace requestedCaps
	httpClient    atomic.Pointer[http.Client]

	ImportantHeaders []string
	// lookup structures derived from ImportantHeaders by Create
	headerIndex      map[string]int // exact, lower-case and canonical header name -> index in ImportantHeaders
	canonicalHeaders []string       // canonical MIME form of each ImportantHeaders name, for http.Header access
	uaKeyPrefix      string         // cache key prefix of a lookup that has only the User-Agent header

	deviceCache    atomic.Pointer[lruCache]
	userAgentCache atomic.Pointer[lruCache]
	cacheType      atomic.Int32
	closed         atomic.Bool

	mkMdMutex        sync.Mutex // protects the data shared data structure below
	mkModels         []JSONMakeModel
	makesLoadMutex   sync.Mutex // held during the download of the makes list, so that only one download runs
	deviceMakesMutex sync.Mutex // protects the data shared data structure below
	deviceMakes      []string
	deviceMakesMap   map[string][]JSONModelMktName

	osesLoadMutex   sync.Mutex // held during the download of the OS list, so that only one download runs
	deviceOsesMutex sync.Mutex // protects the data shared data structure below
	deviceOses      []string
	deviceOsVerMap  map[string][]string

	// Reload detection. clearMu is held for writing while the caches are cleared, and for reading while
	// a lookup result or a list is stored; cacheGen is incremented by each clear. A result is stored only if
	// no clear happened since its request started, so data of an old load cannot enter the caches after a clear.
	clearMu      sync.RWMutex
	cacheGen     atomic.Uint64
	ltimeMutex   sync.Mutex // protects clientLtime and clientLtimeT
	clientLtime  string
	clientLtimeT time.Time // clientLtime parsed with the time.ANSIC layout; zero if it does not parse

	// Cache statistics using atomic counters for thread-safe access
	cacheHitUser            uint64 // user-agent cache hits
	cacheMissUser           uint64 // user-agent cache misses
	cacheHitDevice          uint64 // device ID cache hits
	cacheMissDevice         uint64 // device ID cache misses
	cacheLastResetTimestamp int64  // timestamp of the last cache reset
}

// requestedCaps is an immutable snapshot of the capabilities requested in lookups
type requestedCaps struct {
	static  []string
	virtual []string
}

// GetAPIVersion returns the version number of WM Client API
func GetAPIVersion() string {
	return "2.3.0"
}

// creates a new http.Client with the specified timeouts
// createHTTPClient returns an HTTP client with the given connection and transfer timeouts.
// The transfer timeout limits the whole request, including the wait for the response headers.
func createHTTPClient(connTimeout time.Duration, transferTimeout time.Duration) *http.Client {
	var netTransport = &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: connTimeout,
		}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   100,
		ResponseHeaderTimeout: transferTimeout,
	}

	cl := &http.Client{
		Timeout:   transferTimeout,
		Transport: netTransport,
	}

	return cl
}

// Create : creates object, checks for server visibility.
// Leading and trailing "/" characters of BaseURI are ignored.
func Create(Scheme string, Host string, Port string, BaseURI string) (*WmClient, error) {
	client := &WmClient{}
	if len(Scheme) > 0 {
		client.scheme = Scheme
	} else {
		client.scheme = "http"
	}

	client.host = Host
	client.port = Port

	client.baseURI = strings.Trim(BaseURI, "/")
	client.httpClient.Store(createHTTPClient(defaultConnTimeout, defaultTransferTimeout))
	client.requestedCaps.Store(&requestedCaps{})

	// Test server connection and save important headers taken using getInfo function
	data, err := client.GetInfo()
	if err != nil {
		return nil, err
	}

	client.ImportantHeaders = data.ImportantHeaders
	client.StaticCaps = data.StaticCaps
	client.VirtualCaps = data.VirtualCaps
	sort.Strings(client.StaticCaps)
	sort.Strings(client.VirtualCaps)
	client.buildHeaderIndex()

	client.cacheLastResetTimestamp = time.Now().Unix()

	return client, nil
}

// buildHeaderIndex prepares the structures used to find the important headers in a lookup without allocations
func (c *WmClient) buildHeaderIndex() {
	c.headerIndex = make(map[string]int, 3*len(c.ImportantHeaders))
	c.canonicalHeaders = make([]string, len(c.ImportantHeaders))
	uaIndex := -1
	for i, name := range c.ImportantHeaders {
		canonical := textproto.CanonicalMIMEHeaderKey(name)
		c.canonicalHeaders[i] = canonical
		c.headerIndex[name] = i
		c.headerIndex[strings.ToLower(name)] = i
		c.headerIndex[canonical] = i
		if strings.EqualFold(name, userAgentHeader) {
			uaIndex = i
		}
	}
	if uaIndex >= 0 {
		c.uaKeyPrefix = string([]byte{keyFieldTag(uaIndex)})
	} else {
		// the server does not list User-Agent as an important header: use a tag that no header can have
		c.uaKeyPrefix = "\xff"
	}
}

// SetRequestedStaticCapabilities - set list of standard static capabilities to return.
// A nil list resets the selection: the server then returns all capabilities.
// If the list contains no valid static capability name, the current selection is kept.
func (c *WmClient) SetRequestedStaticCapabilities(CapsList []string) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	current := c.loadRequestedCaps()

	if CapsList == nil {
		c.requestedCaps.Store(&requestedCaps{static: nil, virtual: current.virtual})
		c.clearCache()
		return
	}

	var capNames = make([]string, 0, 16)
	for _, name := range CapsList {
		if c.HasStaticCapability(name) {
			capNames = append(capNames, name)
		}
	}

	if len(capNames) > 0 {
		c.requestedCaps.Store(&requestedCaps{static: capNames, virtual: current.virtual})
		c.clearCache()
	}
}

// SetRequestedVirtualCapabilities - set list of virtual capabilities to return.
// A nil list resets the selection: the server then returns all capabilities.
// If the list contains no valid virtual capability name, the current selection is kept.
func (c *WmClient) SetRequestedVirtualCapabilities(CapsList []string) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	current := c.loadRequestedCaps()

	if CapsList == nil {
		c.requestedCaps.Store(&requestedCaps{static: current.static, virtual: nil})
		c.clearCache()
		return
	}

	var vcapNames = make([]string, 0, 4)
	for _, name := range CapsList {
		if c.HasVirtualCapability(name) {
			vcapNames = append(vcapNames, name)
		}
	}

	if len(vcapNames) > 0 {
		c.requestedCaps.Store(&requestedCaps{static: current.static, virtual: vcapNames})
		c.clearCache()
	}
}

// SetRequestedCapabilities - set the given capability names to the set they belong.
// It replaces both the static and the virtual selection. Invalid names are ignored: if no name is valid,
// or the list is nil, the server returns all capabilities.
func (c *WmClient) SetRequestedCapabilities(CapsList []string) {
	c.configMu.Lock()
	defer c.configMu.Unlock()

	if CapsList == nil {
		c.requestedCaps.Store(&requestedCaps{})
		c.clearCache()
		return
	}

	capNames := make([]string, 0, 16)
	vcapNames := make([]string, 0, 4)
	for _, name := range CapsList {
		if c.HasStaticCapability(name) {
			capNames = append(capNames, name)
		} else if c.HasVirtualCapability(name) {
			vcapNames = append(vcapNames, name)
		}
	}
	c.requestedCaps.Store(&requestedCaps{static: capNames, virtual: vcapNames})
	c.clearCache()
}

// loadRequestedCaps returns the current requested capabilities snapshot, never nil
func (c *WmClient) loadRequestedCaps() *requestedCaps {
	if rc := c.requestedCaps.Load(); rc != nil {
		return rc
	}
	return &requestedCaps{}
}

// SetCacheSize : set UA cache size. It replaces the current caches with new, empty ones.
func (c *WmClient) SetCacheSize(uaMaxEntries int) {
	c.userAgentCache.Store(newLRUCache(uaMaxEntries))
	c.deviceCache.Store(newLRUCache(deviceDefaultCacheSize))
}

// SetCacheType selects how the keys of the headers-based (user-agent) cache are built. The default is CacheTypePlain.
// An unknown value selects CacheTypePlain. Changing the type clears the headers-based cache.
func (c *WmClient) SetCacheType(cacheType CacheType) {
	if cacheType != CacheTypeMD5Hashed {
		cacheType = CacheTypePlain
	}
	if CacheType(c.cacheType.Swap(int32(cacheType))) != cacheType {
		if uac := c.userAgentCache.Load(); uac != nil {
			uac.clear()
		}
	}
}

// GetCacheType returns the cache key type selected with SetCacheType. The default is CacheTypePlain.
func (c *WmClient) GetCacheType() CacheType {
	return CacheType(c.cacheType.Load())
}

// clearCache Removes all entries from WM client cache, every cache is cleared using its own mutex, to avoid goroutines to use it while we are clearing it.
// This method clears all cache data AND resets all cache statistics counters.
// It returns the new cache generation.
func (c *WmClient) clearCache() uint64 {
	c.clearMu.Lock()
	defer c.clearMu.Unlock()
	gen := c.cacheGen.Add(1)

	if uac := c.userAgentCache.Load(); uac != nil {
		uac.clear()
	}
	if dc := c.deviceCache.Load(); dc != nil {
		dc.clear()
	}

	c.mkMdMutex.Lock()
	c.mkModels = nil
	c.mkMdMutex.Unlock()

	c.deviceMakesMutex.Lock()
	c.deviceMakes = nil
	c.deviceMakesMap = nil
	c.deviceMakesMutex.Unlock()

	c.deviceOsesMutex.Lock()
	c.deviceOses = nil
	c.deviceOsVerMap = nil
	c.deviceOsesMutex.Unlock()

	// Reset cache statistics counters and update last reset timestamp
	atomic.StoreUint64(&c.cacheHitUser, 0)
	atomic.StoreUint64(&c.cacheMissUser, 0)
	atomic.StoreUint64(&c.cacheHitDevice, 0)
	atomic.StoreUint64(&c.cacheMissDevice, 0)
	atomic.StoreInt64(&c.cacheLastResetTimestamp, time.Now().Unix())
	return gen
}

// GetActualCacheSizes return the values of cache size. The first value being the device-id based cache, the second value being
// the size of the headers-based one
func (c *WmClient) GetActualCacheSizes() (int, int) {
	var dSize int
	var uaSize int

	if dc := c.deviceCache.Load(); dc != nil {
		dSize = dc.len()
	}
	if uac := c.userAgentCache.Load(); uac != nil {
		uaSize = uac.len()
	}

	return dSize, uaSize
}

// GetCacheStats returns cache hit/miss statistics for both user-agent and device ID caches.
// Only lookups made while the cache is enabled (SetCacheSize) are counted, and a miss is counted only when
// the request to the WM server succeeds. The counters are reset by ResetCacheStats and each time the caches are
// cleared (SetRequested*Capabilities methods, server data reload). The returned error is always nil.
func (c *WmClient) GetCacheStats() (*JSONStatsData, error) {
	return &JSONStatsData{
		UserAgentCacheHits:   atomic.LoadUint64(&c.cacheHitUser),
		UserAgentCacheMisses: atomic.LoadUint64(&c.cacheMissUser),
		DeviceIDCacheHits:    atomic.LoadUint64(&c.cacheHitDevice),
		DeviceIDCacheMisses:  atomic.LoadUint64(&c.cacheMissDevice),
		LastResetTimestamp:   atomic.LoadInt64(&c.cacheLastResetTimestamp),
	}, nil
}

// ResetCacheStats resets all cache statistics counters to zero and updates the last reset timestamp.
// This method only resets the statistics counters (hits/misses), it does NOT clear the cache data itself.
func (c *WmClient) ResetCacheStats() {
	atomic.StoreUint64(&c.cacheHitUser, 0)
	atomic.StoreUint64(&c.cacheMissUser, 0)
	atomic.StoreUint64(&c.cacheHitDevice, 0)
	atomic.StoreUint64(&c.cacheMissDevice, 0)
	atomic.StoreInt64(&c.cacheLastResetTimestamp, time.Now().Unix())
}

// HasStaticCapability - returns true if the given CapName exist in this client' static capability set, false otherwise
func (c *WmClient) HasStaticCapability(CapName string) bool {
	return sliceHasValue(c.StaticCaps, CapName)
}

// HasVirtualCapability - returns true if the given CapName exist in this client' virtual capability set, false otherwise
func (c *WmClient) HasVirtualCapability(CapName string) bool {
	return sliceHasValue(c.VirtualCaps, CapName)
}

// checks whether the given value is present in the given slice of strings
func sliceHasValue(slist []string, value string) bool {
	if slist == nil {
		return false
	}

	index := sort.SearchStrings(slist, value)
	// When this function DOES NOT find the searched value inside the slice, it returns the index where it SHOULD be in case it was found.
	// Thus, a check of equality between the expected value and the actual one is needed
	return index < len(slist) && value == slist[index]
}

// maximum number of important headers whose values are kept on the stack during a lookup
const inlineHeaders = 32

// LookupRequest - detects a device and returns its data in JSON format.
// The returned data can be shared with the client cache and other callers: do not modify it.
func (c *WmClient) LookupRequest(request http.Request) (*JSONDeviceData, error) {
	return c.LookupRequestCtx(context.Background(), request)
}

// LookupRequestCtx is LookupRequest with a context. The context limits and can cancel the request to the WM server;
// it is not used on a cache hit.
func (c *WmClient) LookupRequestCtx(ctx context.Context, request http.Request) (*JSONDeviceData, error) {
	if c.closed.Load() {
		return nil, ErrClientClosed
	}

	var buf [inlineHeaders]string
	vals := c.headerValueSlice(buf[:])
	for i, name := range c.canonicalHeaders {
		// same result as request.Header.Get, without canonicalizing the name on every call
		if v := request.Header[name]; len(v) > 0 {
			vals[i] = v[0]
		}
	}

	return c.lookupHeaderValues(ctx, vals)
}

// LookupHeaders - detects a device and returns its data in JSON format. Header names are case insensitive.
// The returned data can be shared with the client cache and other callers: do not modify it.
func (c *WmClient) LookupHeaders(headers map[string]string) (*JSONDeviceData, error) {
	return c.LookupHeadersCtx(context.Background(), headers)
}

// LookupHeadersCtx is LookupHeaders with a context. The context limits and can cancel the request to the WM server;
// it is not used on a cache hit.
func (c *WmClient) LookupHeadersCtx(ctx context.Context, headers map[string]string) (*JSONDeviceData, error) {
	if c.closed.Load() {
		return nil, ErrClientClosed
	}

	var buf [inlineHeaders]string
	vals := c.headerValueSlice(buf[:])
	for name, value := range headers {
		if value == "" {
			continue
		}
		i, ok := c.headerIndex[name]
		if !ok {
			// names in an unusual case, for example "UsEr-AgEnT"
			if i, ok = c.headerIndex[strings.ToLower(name)]; !ok {
				continue
			}
		}
		vals[i] = value
	}

	return c.lookupHeaderValues(ctx, vals)
}

// headerValueSlice returns a slice of len(ImportantHeaders) empty strings, using buf when it is large enough
func (c *WmClient) headerValueSlice(buf []string) []string {
	if len(c.ImportantHeaders) <= len(buf) {
		return buf[:len(c.ImportantHeaders)]
	}
	return make([]string, len(c.ImportantHeaders))
}

// lookupHeaderValues performs a cached lookup of the given important header values (same order as ImportantHeaders)
func (c *WmClient) lookupHeaderValues(ctx context.Context, vals []string) (*JSONDeviceData, error) {
	cache := c.userAgentCache.Load()
	var key string
	if cache != nil {
		key = c.cacheKeyFromValues(vals)
		if jdd, ok := cache.get(key); ok {
			atomic.AddUint64(&c.cacheHitUser, 1)
			return jdd, nil
		}
	}

	jrequest := Request{LookupHeaders: make(map[string]string)}
	for i, v := range vals {
		if v != "" {
			jrequest.LookupHeaders[c.ImportantHeaders[i]] = v
		}
	}
	return c.lookupAndCache(ctx, cache, key, &c.cacheMissUser, jrequest, "/v2/lookuprequest/json")
}

// LookupUserAgent - Searches WURFL device data using the given user-agent for detection.
// The returned data can be shared with the client cache and other callers: do not modify it.
func (c *WmClient) LookupUserAgent(userAgent string) (*JSONDeviceData, error) {
	return c.LookupUserAgentCtx(context.Background(), userAgent)
}

// LookupUserAgentCtx is LookupUserAgent with a context. The context limits and can cancel the request to the WM server;
// it is not used on a cache hit.
func (c *WmClient) LookupUserAgentCtx(ctx context.Context, userAgent string) (*JSONDeviceData, error) {
	if c.closed.Load() {
		return nil, ErrClientClosed
	}

	cache := c.userAgentCache.Load()
	var key string
	if cache != nil {
		key = c.cacheKeyFromUserAgent(userAgent)
		if jdd, ok := cache.get(key); ok {
			atomic.AddUint64(&c.cacheHitUser, 1)
			return jdd, nil
		}
	}

	jsonRequest := Request{LookupHeaders: map[string]string{userAgentHeader: userAgent}}
	return c.lookupAndCache(ctx, cache, key, &c.cacheMissUser, jsonRequest, "/v2/lookupuseragent/json")
}

// LookupDeviceID - Searches WURFL device data using its wurfl_id value.
// The returned data can be shared with the client cache and other callers: do not modify it.
func (c *WmClient) LookupDeviceID(deviceID string) (*JSONDeviceData, error) {
	return c.LookupDeviceIDCtx(context.Background(), deviceID)
}

// LookupDeviceIDCtx is LookupDeviceID with a context. The context limits and can cancel the request to the WM server;
// it is not used on a cache hit.
func (c *WmClient) LookupDeviceIDCtx(ctx context.Context, deviceID string) (*JSONDeviceData, error) {
	if c.closed.Load() {
		return nil, ErrClientClosed
	}

	cache := c.deviceCache.Load()
	if cache != nil {
		if jdd, ok := cache.get(deviceID); ok {
			atomic.AddUint64(&c.cacheHitDevice, 1)
			return jdd, nil
		}
	}

	jsonRequest := Request{WurflID: deviceID}
	return c.lookupAndCache(ctx, cache, deviceID, &c.cacheMissDevice, jsonRequest, "/v2/lookupdeviceid/json")
}

// testHookBeforeCacheAdd is called by lookupAndCache after the reload check and before the cache add.
// It is nil in production. Tests use it to make a reload happen at that moment.
var testHookBeforeCacheAdd func()

// lookupAndCache sends the lookup request to the server and, on success, adds the result to the given cache (if not nil)
// The result is not cached if the caches were cleared while the request was in progress (server reload or
// configuration change), because it can belong to the old state. A result whose own ltime caused the clear
// belongs to the new state and is cached.
func (c *WmClient) lookupAndCache(ctx context.Context, cache *lruCache, key string, missCounter *uint64, request Request, path string) (*JSONDeviceData, error) {
	gen := c.cacheGen.Load()
	rc := c.loadRequestedCaps()
	request.RequestedCaps = rc.static
	request.RequestedVCaps = rc.virtual

	deviceData, err := c.internalLookup(ctx, request, path)
	if err == nil {
		// check if server WURFL.xml has been updated and, if so, clear caches
		if newGen, cleared := c.clearCachesIfNeeded(deviceData.Ltime); cleared {
			gen = newGen
		}

		if testHookBeforeCacheAdd != nil {
			testHookBeforeCacheAdd()
		}
		if cache != nil {
			// data was not found in cache and had to be fetched from server
			atomic.AddUint64(missCounter, 1)
			c.clearMu.RLock()
			if c.cacheGen.Load() == gen {
				cache.add(key, deviceData)
			}
			c.clearMu.RUnlock()
		}
	}
	return deviceData, err
}

// GetInfo - Returns information about the running WM server and API
func (c *WmClient) GetInfo() (*JSONInfoData, error) {
	if c.closed.Load() {
		return nil, ErrClientClosed
	}

	var info = JSONInfoData{}

	var body, berr = c.internalGet("/v2/getinfo/json")
	if berr != nil {
		return nil, berr
	}

	var merror = json.Unmarshal(body, &info)
	if merror != nil {

		return nil, merror
	}

	if !checkData(&info) {
		return nil, errors.New("server returned empty data or a wrong json format")
	}

	// check if server WURFL.xml has been updated and, if so, clear caches
	c.clearCachesIfNeeded(info.Ltime)

	return &info, nil
}

// DestroyConnection - Disposes resources used in connection to server and clears cache and other shared data structures.
// After this call, the methods of the client that contact the server return ErrClientClosed.
func (c *WmClient) DestroyConnection() {
	if c != nil {
		c.closed.Store(true)
		c.clearCache()
		c.mkMdMutex.Lock()
		c.mkModels = nil
		c.mkMdMutex.Unlock()
		if hc := c.httpClient.Load(); hc != nil {
			hc.CloseIdleConnections()
		}
	}
}

func (c *WmClient) createURL(path string) string {

	url := c.scheme + "://" + c.host
	if len(c.port) > 0 {
		url += ":" + c.port
	}

	if len(c.baseURI) > 0 {
		return url + "/" + c.baseURI + path
	}
	return url + path
}

// checkStatus returns an error if the HTTP status of a server response is not 2xx
func checkStatus(res *http.Response, body []byte, endpoint string) error {
	if res.StatusCode >= 200 && res.StatusCode <= 299 {
		return nil
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > maxErrorBodySnippet {
		snippet = snippet[:maxErrorBodySnippet] + "..."
	}
	return fmt.Errorf("WM server returned HTTP status %d for %s: %s", res.StatusCode, endpoint, snippet)
}

// Performs a GET request and returns the response body as a byte array JSON that can be unmarshalled
func (c *WmClient) internalGet(endpoint string) ([]byte, error) {
	url := c.createURL(endpoint)
	request, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set(userAgentHeader, getWmClientUserAgent(""))
	res, reserr := c.httpClient.Load().Do(request)
	if reserr != nil {
		return nil, reserr
	}

	defer res.Body.Close()

	var body, berr = io.ReadAll(res.Body)
	if berr != nil {
		return nil, berr
	}

	if serr := checkStatus(res, body, endpoint); serr != nil {
		return nil, serr
	}

	return body, nil
}

func (c *WmClient) internalLookup(ctx context.Context, request Request, path string) (*JSONDeviceData, error) {
	var deviceData = JSONDeviceData{}
	url := c.createURL(path)

	reqbody, merr := json.Marshal(request)
	if merr != nil {
		return nil, merr
	}

	httpreq, herr := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(reqbody))
	if herr != nil {
		return nil, herr
	}

	httpreq.Header.Set(userAgentHeader, getWmClientUserAgent(""))

	res, err := c.httpClient.Load().Do(httpreq)
	if err != nil {
		return nil, err
	}

	defer res.Body.Close()

	var resbody, berr = io.ReadAll(res.Body)
	if berr != nil {
		return nil, berr
	}

	if serr := checkStatus(res, resbody, path); serr != nil {
		return nil, serr
	}

	var umerr = json.Unmarshal(resbody, &deviceData)
	if umerr != nil {
		return nil, umerr
	}

	// check for error messages in json and return it with data from device
	if len(deviceData.Error) > 0 {
		errMsg := deviceData.Error
		deviceData.Error = ""
		return &deviceData, errors.New("Received error from WM server: " + errMsg)
	}

	return &deviceData, nil
}

func getWmClientUserAgent(userAgent string) string {
	return userAgent + "go-wmclient-api-" + GetAPIVersion()
}

// keyFieldTag returns the byte that marks the field of the header with the given index in a cache key
func keyFieldTag(index int) byte {
	if index >= 0xfe {
		return 0xfe
	}
	return byte(index + 1)
}

// getUserAgentCacheKey returns the cache key of the given headers. Header names must be spelled as in ImportantHeaders.
func (c *WmClient) getUserAgentCacheKey(headers map[string]string) string {
	vals := make([]string, len(c.ImportantHeaders))
	for i, name := range c.ImportantHeaders {
		vals[i] = headers[name]
	}
	return c.cacheKeyFromValues(vals)
}

// cacheKeyFromValues builds the cache key from the important header values (same order as ImportantHeaders).
// Each non-empty value is stored as: one tag byte (header index + 1), the value, one 0 byte.
// The tags and separators make the key unambiguous: "ab"+"c" and "a"+"bc" give different keys.
func (c *WmClient) cacheKeyFromValues(vals []string) string {
	size := 0
	for _, v := range vals {
		if v != "" {
			size += len(v) + 2
		}
	}
	var b strings.Builder
	b.Grow(size)
	for i, v := range vals {
		if v != "" {
			b.WriteByte(keyFieldTag(i))
			b.WriteString(v)
			b.WriteByte(0)
		}
	}
	return c.finalizeKey(b.String())
}

// cacheKeyFromUserAgent returns the same key as cacheKeyFromValues for a lookup with only the User-Agent header
func (c *WmClient) cacheKeyFromUserAgent(userAgent string) string {
	if userAgent == "" {
		return c.finalizeKey("")
	}
	return c.finalizeKey(c.uaKeyPrefix + userAgent + "\x00")
}

// finalizeKey applies the configured cache type to a plain key
func (c *WmClient) finalizeKey(plain string) string {
	if CacheType(c.cacheType.Load()) == CacheTypeMD5Hashed {
		md5Sum := md5.Sum([]byte(plain))
		return hex.EncodeToString(md5Sum[:])
	}
	return plain
}

func checkData(data *JSONInfoData) bool {
	// These check ensure received data is OK
	return len(data.WmVersion) > 0 && len(data.WurflAPIVersion) > 0 && len(data.WurflInfo) > 0 &&
		(len(data.StaticCaps) > 0 || len(data.VirtualCaps) > 0)
}

// SetHTTPTimeout sets the connection and transfer timeouts for this client in seconds.
// A value <= 0 selects the default (10 s for the connection, 60 s for the transfer).
// The transfer timeout limits the whole request, including the wait for the response headers.
// It is safe to call it while other goroutines use the client: requests already started keep the previous timeouts.
func (c *WmClient) SetHTTPTimeout(connection int, transfer int) {
	connTimeout := defaultConnTimeout
	if connection > 0 {
		connTimeout = time.Duration(connection) * time.Second
	}

	transferTimeout := defaultTransferTimeout
	if transfer > 0 {
		transferTimeout = time.Duration(transfer) * time.Second
	}

	old := c.httpClient.Swap(createHTTPClient(connTimeout, transferTimeout))
	if old != nil {
		old.CloseIdleConnections()
	}
}

// GetAllOSes returns a slice of all devices device_os capabilities in WM server
func (c *WmClient) GetAllOSes() ([]string, error) {
	oses, _, err := c.deviceOsesData()
	if err != nil {
		return nil, err
	}
	return append([]string(nil), oses...), nil
}

// GetAllVersionsForOS returns a slice of an aggregate containing device_os_version for the given os_name
func (c *WmClient) GetAllVersionsForOS(osName string) ([]string, error) {
	_, verMap, err := c.deviceOsesData()
	if err != nil {
		return nil, err
	}
	val, ok := verMap[osName]
	if !ok {
		return nil, fmt.Errorf("Error getting data from WM server: %s does not exist", osName)
	}
	// remove all empty version fields
	osval := make([]string, 0, len(val))
	for _, v := range val {
		if v != "" {
			osval = append(osval, v)
		}
	}
	return osval, nil
}

// deviceOsesData returns the OS list and the OS -> versions map. It downloads them on first use, and again after
// a clear. Only one download runs at a time. The returned data must not be modified.
func (c *WmClient) deviceOsesData() ([]string, map[string][]string, error) {
	if c.closed.Load() {
		return nil, nil, ErrClientClosed
	}
	c.osesLoadMutex.Lock()
	defer c.osesLoadMutex.Unlock()

	c.deviceOsesMutex.Lock()
	oses, verMap := c.deviceOses, c.deviceOsVerMap
	c.deviceOsesMutex.Unlock()
	if len(oses) > 0 {
		return oses, verMap, nil
	}

	gen := c.cacheGen.Load()
	var osVersionModels []JSONDeviceOsVersions
	var body, berr = c.internalGet("/v2/alldeviceosversions/json")
	if berr != nil {
		return nil, nil, berr
	}
	if merror := json.Unmarshal(body, &osVersionModels); merror != nil {
		return nil, nil, merror
	}

	verMap = make(map[string][]string)
	oses = make([]string, 0)
	for _, ovModel := range osVersionModels {
		if _, ok := verMap[ovModel.OsName]; !ok {
			oses = append(oses, ovModel.OsName)
		}
		verMap[ovModel.OsName] = append(verMap[ovModel.OsName], ovModel.OsVersion)
	}

	// store the lists only if no clear (server reload) happened during the download
	c.clearMu.RLock()
	if c.cacheGen.Load() == gen {
		c.deviceOsesMutex.Lock()
		c.deviceOsVerMap = verMap
		c.deviceOses = oses
		c.deviceOsesMutex.Unlock()
	}
	c.clearMu.RUnlock()
	return oses, verMap, nil
}

// GetAllDeviceMakes returns a slice of all devices brand_name capabilities in WM server
func (c *WmClient) GetAllDeviceMakes() ([]string, error) {
	makes, _, err := c.deviceMakesData()
	if err != nil {
		return nil, err
	}
	return append([]string(nil), makes...), nil
}

// GetAllDevicesForMake returns a slice of an aggregate containing model_names and marketing_names for the given brand_name
func (c *WmClient) GetAllDevicesForMake(brandName string) ([]JSONModelMktName, error) {
	_, makesMap, err := c.deviceMakesData()
	if err != nil {
		return nil, err
	}
	val, ok := makesMap[brandName]
	if !ok {
		return nil, fmt.Errorf("Error getting data from WM server: %s does not exist", brandName)
	}
	return append([]JSONModelMktName(nil), val...), nil
}

// deviceMakesData returns the brand list and the brand -> models map. It downloads them on first use, and again
// after a clear. Only one download runs at a time. The returned data must not be modified.
func (c *WmClient) deviceMakesData() ([]string, map[string][]JSONModelMktName, error) {
	if c.closed.Load() {
		return nil, nil, ErrClientClosed
	}
	c.makesLoadMutex.Lock()
	defer c.makesLoadMutex.Unlock()

	c.deviceMakesMutex.Lock()
	makes, makesMap := c.deviceMakes, c.deviceMakesMap
	c.deviceMakesMutex.Unlock()
	if len(makes) > 0 {
		return makes, makesMap, nil
	}

	gen := c.cacheGen.Load()
	var mkModels []JSONMakeModel
	var body, berr = c.internalGet("/v2/alldevices/json")
	if berr != nil {
		return nil, nil, berr
	}
	if merror := json.Unmarshal(body, &mkModels); merror != nil {
		return nil, nil, merror
	}

	makesMap = make(map[string][]JSONModelMktName)
	makes = make([]string, 0)
	for _, mkModel := range mkModels {
		if _, ok := makesMap[mkModel.BrandName]; !ok {
			makes = append(makes, mkModel.BrandName)
		}
		makesMap[mkModel.BrandName] = append(makesMap[mkModel.BrandName], JSONModelMktName{mkModel.ModelName, mkModel.MarketingName})
	}

	// store the lists only if no clear (server reload) happened during the download
	c.clearMu.RLock()
	if c.cacheGen.Load() == gen {
		c.deviceMakesMutex.Lock()
		c.deviceMakesMap = makesMap
		c.deviceMakes = makes
		c.deviceMakesMutex.Unlock()
	}
	c.clearMu.RUnlock()
	return makes, makesMap, nil
}

// clearCachesIfNeeded clears all caches when ltime shows that the server has loaded new WURFL data.
// ltime is the time of the last data load on the server, in the time.ANSIC layout and in the server's local time.
// If ltime and the client value both parse, only a later ltime clears: an earlier one comes from a response
// made before the last reload and is ignored. If one of them does not parse, any change clears.
// If it clears the caches, it returns the new cache generation and true.
func (c *WmClient) clearCachesIfNeeded(ltime string) (uint64, bool) {
	if len(ltime) == 0 {
		return 0, false
	}

	c.ltimeMutex.Lock()
	defer c.ltimeMutex.Unlock()
	if ltime == c.clientLtime {
		return 0, false
	}
	t, err := time.Parse(time.ANSIC, ltime)
	if err != nil {
		t = time.Time{}
	}
	if !t.IsZero() && !c.clientLtimeT.IsZero() && !t.After(c.clientLtimeT) {
		return 0, false
	}
	c.clientLtime = ltime
	c.clientLtimeT = t
	return c.clearCache(), true
}

/*
 *
 * Project : WURFL Microservice 2.0 Client API
 *
 * Author(s): Paul Stephen Borile, Andrea Castello
 *
 * Date: Apr 23 2017 / September 2019
 *
 * Copyright (c) ScientiaMobile, Inc.
 * http://www.scientiamobile.com
 */
