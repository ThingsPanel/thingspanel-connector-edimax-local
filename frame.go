package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const maxFrame = 64 * 1024
const readPath = "/smartplug.cgi"

// Device protocol read operation only. No caller-supplied body.
const readXML = `<?xml version="1.0" encoding="UTF8"?><SMARTPLUG id="edimax"><CMD id="get"><Device.System.Power.State></Device.System.Power.State><NOW_POWER><Device.System.Power.NowPower></Device.System.Power.NowPower></NOW_POWER></CMD></SMARTPLUG>`

type sample struct {
	remoteID string
	observed time.Time
	values   map[string]any
}

func endpointID(addr string) string {
	h := sha256.Sum256([]byte(strings.ToLower(addr)))
	return "edimax-" + hex.EncodeToString(h[:16])
}
func parseFrame(b []byte, addr string) (sample, error) {
	invalid := errors.New("invalid Edimax status response")
	if len(b) > maxFrame {
		return sample{}, invalid
	}
	var r struct {
		XMLName  xml.Name `xml:"SMARTPLUG"`
		ID       string   `xml:"id,attr"`
		Commands []struct {
			ID    string   `xml:"id,attr"`
			State []string `xml:"Device.System.Power.State"`
			Power []string `xml:"NOW_POWER>Device.System.Power.NowPower"`
		} `xml:"CMD"`
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.CharsetReader = func(enc string, input io.Reader) (io.Reader, error) {
		if strings.EqualFold(enc, "utf8") || strings.EqualFold(enc, "utf-8") {
			return input, nil
		}
		return nil, invalid
	}
	// Reject external entities/DOCTYPE explicitly; encoding/xml itself resolves no external entities.
	if bytes.Contains(bytes.ToUpper(b), []byte("<!DOCTYPE")) || dec.Decode(&r) != nil || r.ID != "edimax" || len(r.Commands) != 1 {
		return sample{}, invalid
	}
	for {
		tok, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return sample{}, invalid
		}
		if ch, ok := tok.(xml.CharData); !ok || strings.TrimSpace(string(ch)) != "" {
			return sample{}, invalid
		}
	}
	c := r.Commands[0]
	if c.ID != "get" || len(c.State) != 1 || len(c.Power) != 1 {
		return sample{}, invalid
	}
	state := strings.ToUpper(strings.TrimSpace(c.State[0]))
	if state != "ON" && state != "OFF" {
		return sample{}, invalid
	}
	p, e := strconv.ParseFloat(strings.TrimSpace(c.Power[0]), 64)
	if e != nil || math.IsNaN(p) || math.IsInf(p, 0) {
		return sample{}, invalid
	}
	return sample{remoteID: endpointID(addr), observed: time.Now().UTC(), values: map[string]any{"power_w": p, "relay_on": state == "ON"}}, nil
}
