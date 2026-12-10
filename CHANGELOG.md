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
- Fixed: when the server reloaded its data while lookups were in progress, a result of the old data could stay in the cache, and the make/model or OS list of the old data could stay in the client.
- Changed: a server data reload is detected only when the `ltime` of a response is later than the last one. A late response with an earlier `ltime` no longer clears the caches. If `ltime` is not in the `time.ANSIC` layout, any change clears the caches, as before.
- Added `LookupUserAgentCtx`, `LookupHeadersCtx`, `LookupRequestCtx` and `LookupDeviceIDCtx`: the context limits and can cancel the request to the WM server.
- Fixed: the wait for the response headers was fixed at 10 s, whatever the transfer timeout set with `SetHTTPTimeout`. It now uses the transfer timeout (default 60 s).
- GET requests (`GetInfo`, make/model and OS lists) now send the client User-Agent, as the lookups do.
- Concurrent first calls to the make/model and OS methods download the list only once.
- `GetAllDeviceMakes`, `GetAllDevicesForMake` and `GetAllOSes` return a copy of the client data.
- Faster cache hits: about 3x for `LookupUserAgent` and 4x to 5x for `LookupHeaders` and `LookupRequest`, with 1 memory allocation per hit.
- Documented that lookup results can be shared with the cache and must not be modified, and how the `SetRequested*Capabilities` methods handle invalid names.
- Documented which lookups the cache statistics count, and that the error of `GetCacheStats` is always nil.
- Replaced the deprecated `ioutil.ReadAll` and `net.Dialer.Dial` with `io.ReadAll` and `DialContext`. Added a `.gitignore`.
- Documented how the client detects a server data reload (README, "Server data reload"): only on a cache miss and in `GetInfo()`, the time zone requirement for several servers, and the reset of the cache statistics.
- The examples moved from the repository root to `examples/basic` and `examples/httpserver`, so `go build ./...`, `go vet ./...` and `go test ./...` work from the root.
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
