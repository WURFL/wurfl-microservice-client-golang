# wmclient
--
    import  "github.com/wurfl/wurfl-microservice-client-golang/v2/scientiamobile/wmclient"


## Usage

```go
var ErrClientClosed = errors.New("wmclient: the client connection has been destroyed")
```
ErrClientClosed is returned by the methods of a WmClient after
DestroyConnection has been called.

#### func  GetAPIVersion

```go
func GetAPIVersion() string
```
GetAPIVersion returns the version number of WM Client API

#### type CacheType

```go
type CacheType int
```

CacheType selects how the keys of the headers-based (user-agent) cache are
built.

```go
const (
	// CacheTypePlain uses the header values themselves as the cache key. This is the default and the fastest option.
	CacheTypePlain CacheType = iota
	// CacheTypeMD5Hashed uses the MD5 hex digest of the header values as the cache key.
	// Every key then uses 32 bytes, whatever the length of the headers, at the cost of computing the hash on each lookup.
	CacheTypeMD5Hashed
)
```

#### type JSONDeviceData

```go
type JSONDeviceData struct {
	APIVersion   string            `json:"apiVersion"`
	Capabilities map[string]string `json:"capabilities"`
	Error        string            `json:"error,omitempty"`
	Mtime        int64             `json:"mtime"` // timestamp of this data structure creation
	Ltime        string            `json:"ltime"` // time of last wurfl.xml file load
}
```

JSONDeviceData models a WURFL device data in JSON string only format

#### type JSONDeviceDataTyped

```go
type JSONDeviceDataTyped struct {
	APIVersion   string                 `json:"apiVersion"`
	Capabilities map[string]interface{} `json:"capabilities"`
	Error        string                 `json:"error,omitempty"`
	Mtime        int64                  `json:"mtime"`
	Ltime        string                 `json:"ltime"`
}
```

JSONDeviceDataTyped models a WURFL device data in JSON typed format

#### type JSONDeviceOsVersions

```go
type JSONDeviceOsVersions struct {
	OsName    string `json:"device_os"`
	OsVersion string `json:"device_os_version"`
}
```

JSONDeviceOsVersions holds device os name and version

#### type JSONInfoData

```go
type JSONInfoData struct {
	WurflAPIVersion  string   `json:"wurfl_api_version"`
	WurflInfo        string   `json:"wurfl_info"`
	WmVersion        string   `json:"wm_version"`
	ImportantHeaders []string `json:"important_headers"`
	StaticCaps       []string `json:"static_caps"`
	VirtualCaps      []string `json:"virtual_caps"`
	Ltime            string   `json:"ltime"`
}
```

JSONInfoData - server and API informations

#### type JSONMakeModel

```go
type JSONMakeModel struct {
	BrandName     string `json:"brand_name"`
	ModelName     string `json:"model_name"`
	MarketingName string `json:"marketing_name,omitempty"`
}
```

JSONMakeModel models simple device "identity" data in JSON format

#### type JSONModelMktName

```go
type JSONModelMktName struct {
	ModelName     string `json:"model_name"`
	MarketingName string `json:"marketing_name,omitempty"`
}
```

JSONModelMktName holds model_name and marketing_name

#### type JSONStatsData

```go
type JSONStatsData struct {
	UserAgentCacheHits   uint64 `json:"user_agent_cache_hits"`
	UserAgentCacheMisses uint64 `json:"user_agent_cache_misses"`
	DeviceIDCacheHits    uint64 `json:"device_id_cache_hits"`
	DeviceIDCacheMisses  uint64 `json:"device_id_cache_misses"`
	// Unix timestamp of the last cache reset request
	LastResetTimestamp int64 `json:"last_reset_timestamp"`
}
```

JSONStatsData holds cache statistics and client information

#### type Request

```go
type Request struct {
	LookupHeaders  map[string]string `json:"lookup_headers"`
	RequestedCaps  []string          `json:"requested_caps"`
	RequestedVCaps []string          `json:"requested_vcaps,omitempty"`
	WurflID        string            `json:"wurfl_id,omitempty"`
	TacCode        string            `json:"tac_code,omitempty"`
}
```

Request - data object that is sent to the WM server in POST requests

#### type WmClient

```go
type WmClient struct {
	StaticCaps  []string
	VirtualCaps []string

	ImportantHeaders []string
}
```

WmClient holds http connection data to WM server and the list of static and
virtual capabilities it must return in response.

A WmClient is safe for concurrent use by multiple goroutines, including calls to
its setter methods. StaticCaps, VirtualCaps and ImportantHeaders are set by
Create and must be treated as read-only.

#### func  Create

```go
func Create(Scheme string, Host string, Port string, BaseURI string) (*WmClient, error)
```
Create : creates object, checks for server visibility. Leading and trailing "/"
characters of BaseURI are ignored.

#### func (*WmClient) DestroyConnection

```go
func (c *WmClient) DestroyConnection()
```
DestroyConnection - Disposes resources used in connection to server and clears
cache and other shared data structures. After this call, the methods of the
client that contact the server return ErrClientClosed.

#### func (*WmClient) GetActualCacheSizes

```go
func (c *WmClient) GetActualCacheSizes() (int, int)
```
GetActualCacheSizes return the values of cache size. The first value being the
device-id based cache, the second value being the size of the headers-based one

#### func (*WmClient) GetAllDeviceMakes

```go
func (c *WmClient) GetAllDeviceMakes() ([]string, error)
```
GetAllDeviceMakes returns a slice of all devices brand_name capabilities in WM
server

#### func (*WmClient) GetAllDevicesForMake

```go
func (c *WmClient) GetAllDevicesForMake(brandName string) ([]JSONModelMktName, error)
```
GetAllDevicesForMake returns a slice of an aggregate containing model_names and
marketing_names for the given brand_name

#### func (*WmClient) GetAllOSes

```go
func (c *WmClient) GetAllOSes() ([]string, error)
```
GetAllOSes returns a slice of all devices device_os capabilities in WM server

#### func (*WmClient) GetAllVersionsForOS

```go
func (c *WmClient) GetAllVersionsForOS(osName string) ([]string, error)
```
GetAllVersionsForOS returns a slice of an aggregate containing device_os_version
for the given os_name

#### func (*WmClient) GetCacheStats

```go
func (c *WmClient) GetCacheStats() (*JSONStatsData, error)
```
GetCacheStats returns cache hit/miss statistics for both user-agent and device
ID caches. Only lookups made while the cache is enabled (SetCacheSize) are
counted, and a miss is counted only when the request to the WM server succeeds.
The counters are reset by ResetCacheStats and each time the caches are cleared
(SetRequested*Capabilities methods, server data reload). The returned error is
always nil.

#### func (*WmClient) GetCacheType

```go
func (c *WmClient) GetCacheType() CacheType
```
GetCacheType returns the cache key type selected with SetCacheType. The default
is CacheTypePlain.

#### func (*WmClient) GetInfo

```go
func (c *WmClient) GetInfo() (*JSONInfoData, error)
```
GetInfo - Returns information about the running WM server and API

#### func (*WmClient) HasStaticCapability

```go
func (c *WmClient) HasStaticCapability(CapName string) bool
```
HasStaticCapability - returns true if the given CapName exist in this client'
static capability set, false otherwise

#### func (*WmClient) HasVirtualCapability

```go
func (c *WmClient) HasVirtualCapability(CapName string) bool
```
HasVirtualCapability - returns true if the given CapName exist in this client'
virtual capability set, false otherwise

#### func (*WmClient) LookupDeviceID

```go
func (c *WmClient) LookupDeviceID(deviceID string) (*JSONDeviceData, error)
```
LookupDeviceID - Searches WURFL device data using its wurfl_id value. The
returned data can be shared with the client cache and other callers: do not
modify it.

#### func (*WmClient) LookupDeviceIDCtx

```go
func (c *WmClient) LookupDeviceIDCtx(ctx context.Context, deviceID string) (*JSONDeviceData, error)
```
LookupDeviceIDCtx is LookupDeviceID with a context. The context limits and
can cancel the request to the WM server; it is not used on a cache hit.

#### func (*WmClient) LookupHeaders

```go
func (c *WmClient) LookupHeaders(headers map[string]string) (*JSONDeviceData, error)
```
LookupHeaders - detects a device and returns its data in JSON format. Header
names are case insensitive. The returned data can be shared with the client
cache and other callers: do not modify it.

#### func (*WmClient) LookupHeadersCtx

```go
func (c *WmClient) LookupHeadersCtx(ctx context.Context, headers map[string]string) (*JSONDeviceData, error)
```
LookupHeadersCtx is LookupHeaders with a context. The context limits and
can cancel the request to the WM server; it is not used on a cache hit.

#### func (*WmClient) LookupRequest

```go
func (c *WmClient) LookupRequest(request http.Request) (*JSONDeviceData, error)
```
LookupRequest - detects a device and returns its data in JSON format. The
returned data can be shared with the client cache and other callers: do not
modify it.

#### func (*WmClient) LookupRequestCtx

```go
func (c *WmClient) LookupRequestCtx(ctx context.Context, request http.Request) (*JSONDeviceData, error)
```
LookupRequestCtx is LookupRequest with a context. The context limits and
can cancel the request to the WM server; it is not used on a cache hit.

#### func (*WmClient) LookupUserAgent

```go
func (c *WmClient) LookupUserAgent(userAgent string) (*JSONDeviceData, error)
```
LookupUserAgent - Searches WURFL device data using the given user-agent for
detection. The returned data can be shared with the client cache and other
callers: do not modify it.

#### func (*WmClient) LookupUserAgentCtx

```go
func (c *WmClient) LookupUserAgentCtx(ctx context.Context, userAgent string) (*JSONDeviceData, error)
```
LookupUserAgentCtx is LookupUserAgent with a context. The context limits and
can cancel the request to the WM server; it is not used on a cache hit.

#### func (*WmClient) ResetCacheStats

```go
func (c *WmClient) ResetCacheStats()
```
ResetCacheStats resets all cache statistics counters to zero and updates the
last reset timestamp. This method only resets the statistics counters
(hits/misses), it does NOT clear the cache data itself.

#### func (*WmClient) SetCacheSize

```go
func (c *WmClient) SetCacheSize(uaMaxEntries int)
```
SetCacheSize : set UA cache size. It replaces the current caches with new, empty
ones.

#### func (*WmClient) SetCacheType

```go
func (c *WmClient) SetCacheType(cacheType CacheType)
```
SetCacheType selects how the keys of the headers-based (user-agent) cache are
built. The default is CacheTypePlain. An unknown value selects CacheTypePlain.
Changing the type clears the headers-based cache.

#### func (*WmClient) SetHTTPTimeout

```go
func (c *WmClient) SetHTTPTimeout(connection int, transfer int)
```
SetHTTPTimeout sets the connection and transfer timeouts for this client in
seconds. A value <= 0 selects the default (10 s for the connection, 60 s for the
transfer). The transfer timeout limits the whole request, including the wait for
the response headers. It is safe to call it while other goroutines use the client: requests
already started keep the previous timeouts.

#### func (*WmClient) SetRequestedCapabilities

```go
func (c *WmClient) SetRequestedCapabilities(CapsList []string)
```
SetRequestedCapabilities - set the given capability names to the set they
belong. It replaces both the static and the virtual selection. Invalid names are
ignored: if no name is valid, or the list is nil, the server returns all
capabilities.

#### func (*WmClient) SetRequestedStaticCapabilities

```go
func (c *WmClient) SetRequestedStaticCapabilities(CapsList []string)
```
SetRequestedStaticCapabilities - set list of standard static capabilities to
return. A nil list resets the selection: the server then returns all
capabilities. If the list contains no valid static capability name, the current
selection is kept.

#### func (*WmClient) SetRequestedVirtualCapabilities

```go
func (c *WmClient) SetRequestedVirtualCapabilities(CapsList []string)
```
SetRequestedVirtualCapabilities - set list of virtual capabilities to return. A
nil list resets the selection: the server then returns all capabilities. If the
list contains no valid virtual capability name, the current selection is kept.
