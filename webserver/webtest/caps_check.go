// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webtest

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// checkCaps checks the capabilities document against the scope: a scope
// without caps serves none and announces none in its status; one with caps
// serves a document the page can build its lists from, repeats its
// generation in the status, and serves frames of the channels it lists.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func checkCaps(t *testing.T, c client, sc webserver.Scope) {
	t.Helper()
	status := c.json(http.MethodGet, "/api/status", "", http.StatusOK)
	cs, ok := sc.(webserver.CapsSource)
	if !ok {
		checkNoCaps(t, c, status)
		return
	}
	rec := c.do(http.MethodGet, "/api/caps", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/caps: %d", rec.Code)
	}
	var caps wire.Caps
	if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil {
		t.Fatalf("/api/caps: %v", err)
	}
	if caps.API != webserver.APIVersion || caps.Gen != cs.CapsGen() {
		t.Fatalf("caps api %d gen %d, want %d and %d", caps.API, caps.Gen, webserver.APIVersion, cs.CapsGen())
	}
	if g, _ := status["caps_gen"].(float64); uint64(g) != caps.Gen || status["api"] != float64(webserver.APIVersion) {
		t.Fatalf("status caps_gen %v api %v, caps gen %d", status["caps_gen"], status["api"], caps.Gen)
	}
	checkCapsLists(t, caps)
	if !slices.Equal(caps.Wire.Frame, []int{2}) {
		t.Fatalf("frame wire %v", caps.Wire.Frame)
	}
	checkChannels(t, c, caps)
	if rec := c.do(http.MethodPost, "/api/caps", "{}"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/caps: %d", rec.Code)
	}
	checkCapsFrames(t, c, caps)
}

// checkNoCaps checks a scope without caps: no document, and no caps_gen in
// its status.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func checkNoCaps(t *testing.T, c client, status map[string]any) {
	t.Helper()
	if rec := c.do(http.MethodGet, "/api/caps", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("/api/caps without caps: %d", rec.Code)
	}
	if _, has := status["caps_gen"]; has {
		t.Fatalf("a status without caps carries caps_gen")
	}
}

// checkCapsLists checks the lists the page builds from: channels in order
// with names, trigger sources that are channels (or EXT/LINE), and a reason
// for every unavailable feature.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func checkCapsLists(t *testing.T, caps wire.Caps) {
	t.Helper()
	if len(caps.Channels) == 0 || caps.Codes.CodesPerDiv <= 0 || caps.Codes.Storage == "" {
		t.Fatalf("caps without channels or a code format: %+v", caps)
	}
	for i, ch := range caps.Channels {
		if ch.Ch != i || ch.Name == "" {
			t.Fatalf("channel %d: %+v", i, ch)
		}
	}
	for _, s := range caps.Trigger.Sources {
		if !slices.ContainsFunc(caps.Channels, func(ch wire.CapsChannel) bool { return ch.Name == s }) && s != "EXT" && s != "LINE" {
			t.Fatalf("trigger source %q is no channel", s)
		}
	}
	for name, f := range caps.Features {
		if !f.OK && f.Why == "" {
			t.Fatalf("feature %s unavailable without a reason", name)
		}
	}
}

// checkCapsFrames checks that a frame's traces are in the caps' channel
// order.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164
func checkCapsFrames(t *testing.T, c client, caps wire.Caps) {
	t.Helper()
	h := c.frame("/api/frame.bin?cols=100")
	if h.Unchanged {
		t.Skip("the scope has published no frame")
	}
	for i, tr := range h.Traces {
		if tr.Ch < 0 || tr.Ch >= len(caps.Channels) || (i > 0 && tr.Ch <= h.Traces[i-1].Ch) {
			t.Fatalf("trace %d is channel %d: not in channel order of caps", i, tr.Ch)
		}
	}
}

// jsonUint is v in decimal.
// TRLC-LINKS: REQ-DSO-163
func jsonUint(v uint64) string { b, _ := json.Marshal(v); return string(b) }

// frame fetches a frame and checks its layout: the magic, the header,
// the padding and every segment inside the payload at an aligned offset.
// TRLC-LINKS: REQ-DSO-163
func (c client) frame(path string) wire.FrameHeader {
	c.t.Helper()
	rec := c.do(http.MethodGet, path, "")
	b := rec.Body.Bytes()
	if rec.Code != http.StatusOK || len(b) < 8 || string(b[:4]) != string(wire.FrameMagic2[:]) {
		c.t.Fatalf("%s: status %d, %d bytes", path, rec.Code, len(b))
	}
	n := int(binary.LittleEndian.Uint32(b[4:8]))
	if 8+n > len(b) {
		c.t.Fatalf("%s: header of %d bytes overruns %d", path, n, len(b))
	}
	var h wire.FrameHeader
	if err := json.Unmarshal(b[8:8+n], &h); err != nil {
		c.t.Fatalf("%s: header: %v", path, err)
	}
	start := (8 + n + 7) &^ 7
	if len(b) < start {
		c.t.Fatalf("%s: %d bytes, payload at %d", path, len(b), start)
	}
	for _, s := range h.Segs {
		size := s.N
		if s.Storage == "u16" {
			size *= 2
		}
		if s.At%8 != 0 || s.At < 0 || start+s.At+size > len(b) {
			c.t.Fatalf("%s: segment %+v outside the %d-byte payload", path, s, len(b)-start)
		}
	}
	return h
}

// checkChannels checks the per-channel controls where caps list them: a
// channel past the last, or none, is refused with why.
// TRLC-LINKS: REQ-DSO-162
func checkChannels(t *testing.T, c client, caps wire.Caps) {
	t.Helper()
	if !slices.ContainsFunc(caps.Controls, func(k wire.CapsControl) bool { return k.Name == "vdiv" && k.PerChannel }) {
		return
	}
	for _, body := range []string{
		`{"control":"vdiv","ch":` + jsonUint(uint64(len(caps.Channels))) + `,"value":1}`,
		`{"control":"vdiv","value":1}`,
	} {
		if out := c.json(http.MethodPost, "/api/set", body, http.StatusOK); out["ok"] != false || out["err"] == "" {
			t.Fatalf("%s: %v", body, out)
		}
	}
}
