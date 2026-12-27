package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fixtureUser = "fixture-user"
const fixturePass = "fixture-password"
const responseXML = `<?xml version="1.0" encoding="UTF8"?><SMARTPLUG id="edimax"><CMD id="get"><Device.System.Power.State>OFF</Device.System.Power.State><NOW_POWER><Device.System.Power.NowPower>0</Device.System.Power.NowPower></NOW_POWER></CMD></SMARTPLUG>`

func allowLoop(t *testing.T) []*net.IPNet {
	t.Helper()
	n, e := parseCIDRs("127.0.0.0/8", true)
	if e != nil {
		t.Fatal(e)
	}
	return n
}
func credentials(host string, port int, mode string) map[string]any {
	return map[string]any{"host": host, "port": port, "auth_mode": mode, "user": fixtureUser, "password": fixturePass, "interval_seconds": 1, "timeout_seconds": 1}
}
func gateway(t *testing.T, mode string, fail *atomic.Bool) (string, int, func()) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail != nil && fail.Load() {
			w.WriteHeader(503)
			return
		}
		b, e := io.ReadAll(r.Body)
		if e != nil || r.URL.Path != readPath || r.Method != "POST" || string(b) != readXML {
			t.Error("unexpected operation")
			w.WriteHeader(400)
			return
		}
		a := r.Header.Get("Authorization")
		if a == "" {
			if mode == "basic" {
				w.Header().Set("WWW-Authenticate", `Basic realm="plug"`)
			} else {
				w.Header().Set("WWW-Authenticate", `Digest realm="plug", nonce="challenge", qop="auth", algorithm=MD5`)
			}
			w.WriteHeader(401)
			return
		}
		if mode == "basic" {
			u, p, ok := r.BasicAuth()
			if !ok || u != fixtureUser || p != fixturePass {
				w.WriteHeader(403)
				return
			}
		} else {
			m, e := digestFields(a)
			h := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
			if e != nil || m["uri"] != readPath || m["username"] != fixtureUser || m["response"] != h(h(fixtureUser+":plug:"+fixturePass)+":challenge:00000001:"+m["cnonce"]+":auth:"+h("POST:"+readPath)) {
				w.WriteHeader(403)
				return
			}
		}
		_, _ = io.WriteString(w, responseXML)
	}))
	u, _ := url.Parse(s.URL)
	p, _ := strconv.Atoi(u.Port())
	return u.Hostname(), p, s.Close
}
func TestXMLStrict(t *testing.T) {
	s, e := parseFrame([]byte(responseXML), "host:10000")
	if e != nil || s.values["power_w"] != float64(0) || s.values["relay_on"] != false {
		t.Fatalf("valid sample %v %v", s, e)
	}
	for _, bad := range []string{"<SMARTPLUG/>", strings.Replace(responseXML, ">0<", ">NaN<", 1), strings.Replace(responseXML, ">0<", "><", 1), strings.Replace(responseXML, "id=\"get\"", "id=\"setup\"", 1), responseXML + "<x/>", "<!DOCTYPE foo>" + responseXML, strings.Repeat("x", maxFrame+1)} {
		if _, e := parseFrame([]byte(bad), "host:10000"); e == nil {
			t.Fatal("invalid XML accepted")
		}
	}
}
func TestAuthAndReadOnly(t *testing.T) {
	for _, mode := range []string{"basic", "digest"} {
		t.Run(mode, func(t *testing.T) {
			host, p, close := gateway(t, mode, nil)
			defer close()
			c, e := parseConfig(credentials(host, p, mode))
			if e != nil {
				t.Fatal(e)
			}
			s, e := collect(context.Background(), c, allowLoop(t))
			if e != nil || s.values["power_w"] != float64(0) {
				t.Fatal("authenticated sample", e)
			}
			if _, e := collect(context.Background(), c, nil); e == nil {
				t.Fatal("unauthorized address")
			}
			if mode == "digest" {
				c.mode = "basic"
			} else {
				c.mode = "digest"
			}
			if _, e := collect(context.Background(), c, allowLoop(t)); e == nil {
				t.Fatal("challenge downgrade")
			}
		})
	}
}
func TestNoRedirect(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="plug"`)
			w.WriteHeader(401)
			return
		}
		http.Redirect(w, r, other.URL, 307)
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	p, _ := strconv.Atoi(u.Port())
	c, _ := parseConfig(credentials(u.Hostname(), p, "basic"))
	if _, e := collect(context.Background(), c, allowLoop(t)); e == nil || hits.Load() != 0 {
		t.Fatal("redirect followed")
	}
}
func TestSDKDiscovery(t *testing.T) {
	host, p, close := gateway(t, "basic", nil)
	defer close()
	h := newHandler(sdk.ConnectorInfo{}, allowLoop(t))
	defer h.clearBindings()
	voucher := marshal(credentials(host, p, "basic"))
	d, e := h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: voucher, Page: 1})
	if e != nil || len(d.List) != 1 {
		t.Fatal(e)
	}
	device := d.List[0]
	pc := parseMap(device.ProtocolConfig)
	if value(pc, "remote_id") != device.DeviceNumber || value(pc, "device_number") != device.DeviceNumber || strings.Contains(device.ProtocolConfig, fixturePass) {
		t.Fatal("discovery identity leaked or wrong")
	}
	s := httptest.NewServer(sdk.NewServer(sdk.ConnectorInfo{ServiceIdentifier: "edimax-local", InstanceID: "test"}, h))
	defer s.Close()
	for path, needle := range map[string]string{"/health": "ok", "/api/v1/form/config": "auth_mode", "/api/v1/plugin/device/list?voucher=" + url.QueryEscape(voucher) + "&page=1": device.DeviceNumber} {
		resp, e := http.Get(s.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), needle) || strings.Contains(string(b), fixturePass) {
			t.Fatal("SDK response")
		}
	}
	cmd, e := http.Post(s.URL+"/api/v1/device/command", "application/json", strings.NewReader(`{"device_id":"test","command":{"relay":true}}`))
	if e != nil {
		t.Fatal(e)
	}
	defer cmd.Body.Close()
	if cmd.StatusCode < 300 {
		t.Fatal("control accepted")
	}
}
func TestMockLifecycle(t *testing.T) {
	var fail atomic.Bool
	host, p, close := gateway(t, "digest", &fail)
	defer close()
	cfg := credentials(host, p, "digest")
	c, _ := parseConfig(cfg)
	remote := endpointID(c.addr)
	var present atomic.Bool
	present.Store(true)
	var token atomic.Value
	token.Store("token1")
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer runtime" || r.URL.Path != "/api/v1/plugin/service/access/list" {
			w.WriteHeader(403)
			return
		}
		var devs []map[string]any
		if present.Load() {
			devs = append(devs, map[string]any{"id": "platform-a", "device_number": "svc-namespace", "voucher": map[string]any{"username": token.Load()}, "protocol_config": map[string]any{"remote_id": remote, "device_number": remote, "host": "169.254.169.254"}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"voucher": cfg, "devices": devs}}})
	}))
	defer mock.Close()
	info := sdk.ConnectorInfo{ServiceIdentifier: "edimax-local", RuntimeToken: "runtime", BackendURL: mock.URL}
	h := newHandler(info, allowLoop(t))
	defer h.clearBindings()
	events := make(chan string, 30)
	h.sink = func(id, key string, s *sample) error {
		if id != "platform-a" {
			return fmt.Errorf("wrong id")
		}
		events <- fmt.Sprintf("%s:%t", key, s != nil)
		return nil
	}
	client := sdk.NewPlatformClient(info, nil)
	apply := func() {
		t.Helper()
		if e := reconcileOnce(context.Background(), client, h); e != nil {
			t.Fatal(e)
		}
	}
	wait := func(want string) {
		t.Helper()
		deadline := time.After(9 * time.Second)
		for {
			select {
			case got := <-events:
				if got == want {
					return
				}
			case <-deadline:
				t.Fatal("missing", want)
			}
		}
	}
	apply()
	wait("token1:true")
	b, _ := h.snapshot()
	if value(b["platform-a"], "device_number") != remote {
		t.Fatal("external number lost")
	}
	fail.Store(true)
	wait("token1:false")
	fail.Store(false)
	wait("token1:true")
	token.Store("token2")
	apply()
	wait("token2:true")
	present.Store(false)
	apply()
	b, _ = h.snapshot()
	if len(b) != 0 {
		t.Fatal("unbind failed")
	}
}
