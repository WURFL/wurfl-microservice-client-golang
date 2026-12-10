# Changelog

### 2.3.0
- Requires Go 1.19 or newer.
- Added `SetCacheType(CacheType)` and `GetCacheType()` with `CacheTypePlain` (default) and `CacheTypeMD5Hashed`. Before this version the cache key was always an MD5 hash; the default is now the plain header values, which is faster.
- Added `ErrClientClosed`. After `DestroyConnection()` the client methods return this error instead of a nil pointer panic. `DestroyConnection()` also closes the idle HTTP connections.
- Fixed: `GetAllDeviceMakes`, `GetAllDevicesForMake`, `GetAllOSes` and `GetAllVersionsForOS` returned an empty result and no error when the download from the server failed.
- Fixed: the client is now safe for concurrent use, also when the setter methods (`SetRequested*Capabilities`, `SetCacheSize`, `SetHTTPTimeout`) are called while other goroutines perform lookups.
- Fixed: cache keys built from different header values could be equal (for example "ab"+"c" and "a"+"bc").
- Fixed: a server response with an HTTP status other than 2xx now gives an error with the status and the start of the body.
- Fixed: a `BaseURI` with a leading or trailing "/" made every lookup fail. These characters are now ignored.
- `GetAllDeviceMakes`, `GetAllDevicesForMake` and `GetAllOSes` return a copy of the client data.
- Faster cache hits: about 3x for `LookupUserAgent` and 4x to 5x for `LookupHeaders` and `LookupRequest`, with 1 memory allocation per hit.
- Documented that lookup results can be shared with the cache and must not be modified, and how the `SetRequested*Capabilities` methods handle invalid names.
- Added tests with an in-process stub server (no WM server needed) and benchmarks.

### 2.2.0
- Collects cache hit/miss statistics
  Added GetCacheStats() and ResetCacheStats() methods to API

### 2.1.3
- Updated dependencies

### 2.1.2
- Revamped example.go, fixed tests

### 2.1.1
- Fixed issue in `LookupHeaders(map[string]string` when correct headers are passed using mixed case keys (ie: "UsEr-Agent")

### 2.1.0
- Added `LookupHeaders(map[string]string` method to API

### 2.0.1
- Adapted unit tests to new server behavior of not returning error on empty user-agent or header. They are also adapted to run with different server configurations (ie AWS/Azure Professional edition, Docker server).

### 2.0.0
- Initial version: GetInfo, LookupUseragent, LookupRequest, LookupDeviceId and other functions to set cache and requested capabilitities
