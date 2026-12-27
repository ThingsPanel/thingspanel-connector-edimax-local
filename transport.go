package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bytes"
	"io"
	"net/http"
)

type endpointConfig struct {
	host, addr, user, password, mode string
	port                             int
	timeout, interval                time.Duration
}

func numeric(m map[string]any, k string, def, min, max int) (int, error) {
	raw, ok := m[k]
	if !ok || raw == nil || raw == "" {
		return def, nil
	}
	var n int
	switch x := raw.(type) {
	case float64:
		n = int(x)
		if float64(n) != x {
			return 0, fmt.Errorf("%s must be integer", k)
		}
	case int:
		n = x
	case string:
		var err error
		n, err = strconv.Atoi(x)
		if err != nil {
			return 0, fmt.Errorf("%s must be integer", k)
		}
	default:
		return 0, fmt.Errorf("%s must be integer", k)
	}
	if n < min || n > max {
		return 0, fmt.Errorf("%s outside range", k)
	}
	return n, nil
}
func parseConfig(v map[string]any) (endpointConfig, error) {
	c := endpointConfig{host: strings.ToLower(strings.Trim(value(v, "host"), "[]")), mode: value(v, "auth_mode"), user: value(v, "user")}
	c.password, _ = v["password"].(string)
	if c.host == "" || strings.ContainsAny(c.host, "/\\@?#% \r\n\t") || (strings.Contains(c.host, ":") && net.ParseIP(c.host) == nil) {
		return c, errors.New("host must be hostname or IP")
	}
	if (c.mode != "basic" && c.mode != "digest") || c.user == "" || c.password == "" || len(c.user) > 128 || len(c.password) > 512 || strings.ContainsAny(c.user+c.password, "\r\n\x00") || strings.Contains(c.user, ":") {
		return c, errors.New("explicit valid authentication required")
	}
	var e error
	c.port, e = numeric(v, "port", 10000, 1, 65535)
	if e != nil {
		return c, e
	}
	t, e := numeric(v, "timeout_seconds", 10, 1, 60)
	if e != nil {
		return c, e
	}
	i, e := numeric(v, "interval_seconds", 10, 1, 3600)
	if e != nil {
		return c, e
	}
	c.timeout = time.Duration(t) * time.Second
	c.interval = time.Duration(i) * time.Second
	c.addr = net.JoinHostPort(c.host, strconv.Itoa(c.port))
	return c, nil
}
func parseCIDRs(raw string, managed bool) ([]*net.IPNet, error) {
	if strings.TrimSpace(raw) == "" {
		if managed {
			return nil, errors.New("EDIMAX_ALLOWED_CIDRS required in managed mode")
		}
		raw = "127.0.0.0/8,::1/128"
	}
	var out []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		_, n, e := net.ParseCIDR(strings.TrimSpace(item))
		if e != nil {
			return nil, errors.New("invalid EDIMAX_ALLOWED_CIDRS")
		}
		ones, _ := n.Mask.Size()
		if ones == 0 {
			return nil, errors.New("allowlist /0 forbidden")
		}
		out = append(out, n)
	}
	return out, nil
}
func permitted(ip net.IP, allow []*net.IPNet) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, n := range allow {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
func dialAllowed(ctx context.Context, network, address string, allow []*net.IPNet) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil {
		return nil, errors.New("invalid upstream address")
	}
	ips, e := net.DefaultResolver.LookupIPAddr(ctx, host)
	if e != nil || len(ips) == 0 {
		return nil, errors.New("upstream DNS failed")
	}
	// Reject mixed DNS response rather than choosing a possibly unsafe endpoint.
	for _, ip := range ips {
		if !permitted(ip.IP, allow) {
			return nil, errors.New("upstream address outside operator allowlist")
		}
	}
	d := net.Dialer{}
	var last error
	for _, ip := range ips {
		conn, e := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if e == nil {
			return conn, nil
		}
		last = e
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	_ = last
	return nil, errors.New("upstream connection failed")
}

func collect(ctx context.Context, c endpointConfig, allow []*net.IPNet) (sample, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: func(ctx context.Context, n, a string) (net.Conn, error) { return dialAllowed(ctx, n, a, allow) }}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: c.timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	u := url.URL{Scheme: "http", Host: c.addr, Path: readPath}
	request := func(auth string) (*http.Response, error) {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader([]byte(readXML)))
		if e != nil {
			return nil, errors.New("invalid fixed request")
		}
		req.Header.Set("Content-Type", "application/xml")
		if auth == "basic" {
			req.SetBasicAuth(c.user, c.password)
		} else if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return client.Do(req)
	}
	resp, e := request("")
	if e != nil {
		return sample{}, errors.New("upstream request failed")
	}
	if resp.StatusCode != http.StatusUnauthorized {
		resp.Body.Close()
		return sample{}, errors.New("upstream did not offer configured authentication")
	}
	headers := resp.Header.Values("WWW-Authenticate")
	resp.Body.Close()
	var auth string
	if c.mode == "digest" {
		auth, e = digestAuthorization(headers, c.user, c.password)
		if e != nil {
			return sample{}, e
		}
	} else {
		basic, digest := false, false
		for _, v := range headers {
			v = strings.ToLower(strings.TrimSpace(v))
			basic = basic || strings.HasPrefix(v, "basic ")
			digest = digest || strings.Contains(v, "digest ")
		}
		if !basic || digest {
			return sample{}, errors.New("Basic authentication challenge refused")
		}
		auth = "basic"
	}
	resp, e = request(auth)
	if e != nil {
		return sample{}, errors.New("authenticated read failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return sample{}, errors.New("upstream refused read")
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, maxFrame+1))
	if e != nil || len(b) > maxFrame {
		return sample{}, errors.New("response incomplete or oversized")
	}
	return parseFrame(b, c.addr)
}
