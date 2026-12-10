package wmclient

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// stubServer is a hermetic WM server for tests and benchmarks. It answers the
// endpoints used by the client with canned data and can inject faults. It does
// not need a running WURFL Microservice instance.
type stubServer struct {
	srv *httptest.Server

	mu       sync.Mutex
	prefix   string         // base URI under which the endpoints are served, e.g. "/wm"
	counts   map[string]int // requests per endpoint path (prefix removed)
	status   map[string]int // forced HTTP status per endpoint path
	body     map[string]string
	delay    time.Duration
	ltime    string
	lastBody map[string][]byte // last request body per endpoint path
	lastUA   map[string]string // last User-Agent header per endpoint path
	holds    map[string]*stubHold
}

// stubHold makes the next request to one endpoint wait after it has read the stub ltime.
type stubHold struct {
	arrived chan struct{}
	release chan struct{}
}

var stubImportantHeaders = []string{
	"Accept-Encoding",
	"Device-Stock-UA",
	"Sec-CH-UA",
	"Sec-CH-UA-Arch",
	"Sec-CH-UA-Mobile",
	"Sec-CH-UA-Model",
	"Sec-CH-UA-Platform",
	"Sec-CH-UA-Platform-Version",
	"User-Agent",
	"X-OperaMini-Phone-UA",
	"X-Requested-With",
}

var stubStaticCaps = []string{"brand_name", "device_os", "device_os_version", "marketing_name", "model_name"}
var stubVirtualCaps = []string{"form_factor", "is_smartphone"}

const (
	epInfo     = "/v2/getinfo/json"
	epUA       = "/v2/lookupuseragent/json"
	epRequest  = "/v2/lookuprequest/json"
	epDeviceID = "/v2/lookupdeviceid/json"
	epMakes    = "/v2/alldevices/json"
	epOSes     = "/v2/alldeviceosversions/json"
)

func newStubServer(t testing.TB, prefix string) *stubServer {
	s := &stubServer{
		prefix:   strings.TrimRight(prefix, "/"),
		counts:   map[string]int{},
		status:   map[string]int{},
		body:     map[string]string{},
		ltime:    "ltime-1",
		lastBody: map[string][]byte{},
		lastUA:   map[string]string{},
		holds:    map[string]*stubHold{},
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

// hostPort returns the host and port of the stub, to pass to Create.
func (s *stubServer) hostPort(t testing.TB) (string, string) {
	u, err := url.Parse(s.srv.URL)
	require.NoError(t, err)
	return u.Hostname(), u.Port()
}

func (s *stubServer) setFault(path string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[path] = status
	s.body[path] = body
}

func (s *stubServer) clearFault(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.status, path)
	delete(s.body, path)
}

func (s *stubServer) setDelay(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delay = d
}

func (s *stubServer) setLtime(l string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ltime = l
}

// hold makes the next request to path read the stub ltime when it arrives and then wait
// until release is called. The returned channel is closed when that request has arrived.
// This simulates a response that the server made before a reload, but that arrives late.
func (s *stubServer) hold(path string) (arrived <-chan struct{}, release func()) {
	h := &stubHold{arrived: make(chan struct{}), release: make(chan struct{})}
	s.mu.Lock()
	s.holds[path] = h
	s.mu.Unlock()
	var once sync.Once
	return h.arrived, func() { once.Do(func() { close(h.release) }) }
}

func (s *stubServer) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[path]
}

func (s *stubServer) userAgentOf(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastUA[path]
}

func (s *stubServer) handle(w http.ResponseWriter, r *http.Request) {
	reqBody, _ := io.ReadAll(r.Body)

	s.mu.Lock()
	path := r.URL.Path
	if s.prefix != "" {
		if !strings.HasPrefix(path, s.prefix+"/") {
			s.mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
			return
		}
		path = strings.TrimPrefix(path, s.prefix)
	}
	s.counts[path]++
	s.lastBody[path] = reqBody
	s.lastUA[path] = r.Header.Get("User-Agent")
	status, hasFault := s.status[path]
	faultBody := s.body[path]
	delay := s.delay
	ltime := s.ltime
	h := s.holds[path]
	delete(s.holds, path)
	s.mu.Unlock()

	if h != nil {
		close(h.arrived)
		<-h.release
	}

	if delay > 0 {
		time.Sleep(delay)
	}
	if hasFault {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, faultBody)
		return
	}

	switch path {
	case epInfo:
		writeJSON(w, JSONInfoData{
			WurflAPIVersion:  "1.0.0",
			WurflInfo:        "stub",
			WmVersion:        "stub",
			ImportantHeaders: stubImportantHeaders,
			StaticCaps:       stubStaticCaps,
			VirtualCaps:      stubVirtualCaps,
			Ltime:            ltime,
		})
	case epUA, epRequest, epDeviceID:
		var req Request
		if err := json.Unmarshal(reqBody, &req); err != nil {
			writeJSON(w, JSONDeviceData{Error: "bad request body"})
			return
		}
		if path == epDeviceID && req.WurflID == "bogus" {
			writeJSON(w, JSONDeviceData{APIVersion: "stub", Error: "device is missing"})
			return
		}
		caps := map[string]string{"wurfl_id": "stub_device"}
		names := append(append([]string{}, req.RequestedCaps...), req.RequestedVCaps...)
		if len(names) == 0 {
			names = append(append([]string{}, stubStaticCaps...), stubVirtualCaps...)
		}
		for _, n := range names {
			caps[n] = "v_" + n
		}
		writeJSON(w, JSONDeviceData{APIVersion: "stub", Capabilities: caps, Mtime: 1, Ltime: ltime})
	case epMakes:
		writeJSON(w, []JSONMakeModel{
			{BrandName: "Apple", ModelName: "iPhone", MarketingName: "iPhone"},
			{BrandName: "Apple", ModelName: "iPad"},
			// The marketing name carries the ltime, so tests can see which data version was stored.
			{BrandName: "Samsung", ModelName: "SM-G991B", MarketingName: "ltime:" + ltime},
		})
	case epOSes:
		writeJSON(w, []JSONDeviceOsVersions{
			{OsName: "Android", OsVersion: "11.0"},
			{OsName: "Android", OsVersion: ""},
			{OsName: "iOS", OsVersion: "17.0"},
			// This version carries the ltime, so tests can see which data version was stored.
			{OsName: "iOS", OsVersion: "ltime:" + ltime},
		})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// newStubClient starts a stub server and returns a client connected to it.
func newStubClient(t testing.TB) (*WmClient, *stubServer) {
	s := newStubServer(t, "")
	host, port := s.hostPort(t)
	c, err := Create("http", host, port, "")
	require.NoError(t, err)
	return c, s
}
