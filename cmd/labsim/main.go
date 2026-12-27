// Synthetic Edimax lab only: fixed read command; never permits switching.
package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"time"
)

const user = "fixture-user"
const pass = "fixture-password"
const request = `<?xml version="1.0" encoding="UTF8"?><SMARTPLUG id="edimax"><CMD id="get"><Device.System.Power.State></Device.System.Power.State><NOW_POWER><Device.System.Power.NowPower></Device.System.Power.NowPower></NOW_POWER></CMD></SMARTPLUG>`

var headerRE = regexp.MustCompile(`([a-zA-Z]+)="([^"]*)"|([a-zA-Z]+)=([a-zA-Z0-9-]+)`)

func hash(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
func authenticated(r *http.Request, mode string) bool {
	if mode == "basic" {
		u, p, ok := r.BasicAuth()
		return ok && u == user && p == pass
	}
	m := map[string]string{}
	for _, v := range headerRE.FindAllStringSubmatch(r.Header.Get("Authorization"), -1) {
		if v[1] != "" {
			m[v[1]] = v[2]
		} else {
			m[v[3]] = v[4]
		}
	}
	return m["username"] == user && m["uri"] == "/smartplug.cgi" && m["response"] == hash(hash(user+":plug:"+pass)+":challenge:00000001:"+m["cnonce"]+":auth:"+hash("POST:/smartplug.cgi"))
}
func serve(mode, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, e := io.ReadAll(io.LimitReader(r.Body, 4096))
		if e != nil || r.Method != "POST" || r.URL.Path != "/smartplug.cgi" || string(b) != request {
			w.WriteHeader(400)
			return
		}
		if !authenticated(r, mode) {
			if mode == "basic" {
				w.Header().Set("WWW-Authenticate", `Basic realm="plug"`)
			} else {
				w.Header().Set("WWW-Authenticate", `Digest realm="plug", nonce="challenge", qop="auth", algorithm=MD5`)
			}
			w.WriteHeader(401)
			return
		}
		raw, e := os.ReadFile(path)
		var f map[string]string
		if e != nil || json.Unmarshal(raw, &f) != nil {
			w.WriteHeader(503)
			return
		}
		power := 125.25
		state := "ON"
		if mode == "digest" {
			power = 52.5
		}
		if f["phase"] == "recovery" {
			power = 0
			state = "OFF"
		} else if f["phase"] != "baseline" {
			w.WriteHeader(503)
			return
		}
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF8"?><SMARTPLUG id="edimax"><CMD id="get"><Device.System.Power.State>%s</Device.System.Power.State><NOW_POWER><Device.System.Power.NowPower>%.2f</Device.System.Power.NowPower></NOW_POWER></CMD></SMARTPLUG>`, state, power)
	})
}
func main() {
	path := os.Getenv("P013_LAB_STATE")
	if path == "" {
		log.Fatal("fixture state required")
	}
	go func() {
		s := http.Server{Addr: ":10000", Handler: serve("basic", path), ReadHeaderTimeout: 3 * time.Second}
		log.Fatal(s.ListenAndServe())
	}()
	s := http.Server{Addr: ":10001", Handler: serve("digest", path), ReadHeaderTimeout: 3 * time.Second}
	log.Fatal(s.ListenAndServe())
}
