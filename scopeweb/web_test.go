// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/engine/fanout"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// serve runs one request against the rig's server.
func (r *rig) serve(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	webserver.New(r.web).Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	return rec
}

// json serves one request and decodes its JSON reply.
func (r *rig) json(t *testing.T, method, path, body string) map[string]any {
	t.Helper()
	rec := r.serve(t, method, path, body)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %d %v (%s)", method, path, rec.Code, err, rec.Body)
	}
	return out
}

// set posts one control and wants it applied.
func (r *rig) set(t *testing.T, body string) map[string]any {
	t.Helper()
	out := r.json(t, http.MethodPost, "/api/set", body)
	if out["ok"] != true {
		t.Fatalf("%s: %v", body, out)
	}
	return out
}

// frame fetches the frame after since.
func (r *rig) frame(t *testing.T, since uint64) wire.Frame {
	t.Helper()
	rec := r.serve(t, http.MethodGet, "/api/frame.bin?waitms=1000&since="+jsonNum(since), "")
	f, err := wire.DecodeFrame(rec.Body.Bytes())
	if err != nil {
		t.Fatalf("frame: %d %v", rec.Code, err)
	}
	return f
}

func jsonNum(v any) string { b, _ := json.Marshal(v); return string(b) }

// num is a JSON number (NaN for anything else).
func num(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return math.NaN()
}

// settled waits until a frame shows what fn wants (the owner commits a
// change at its next commit point).
func (r *rig) settled(t *testing.T, fn func(wire.Frame) bool) wire.Frame {
	t.Helper()
	var f wire.Frame
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		f = r.frame(t, f.Header.Seq)
		if !f.Header.Unchanged && fn(f) {
			return f
		}
	}
	t.Fatalf("no frame settled: %+v", f.Header)
	return f
}

// swing is a trace's lowest and highest volts.
func swing(tr *wire.FrameTrace) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for i := range tr.Codes.Len() {
		v := tr.Volts(tr.Codes, i)
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	return lo, hi
}

// near reports a within 1 % of b.
func near(a, b float64) bool { return math.Abs(a-b) <= 0.01*math.Max(math.Abs(b), 1e-3) }

// A four-channel 12-bit scope: frames decode to the fake's ±2-division
// square on every channel; each channel's settings reach the board through the instrument model and the frames follow;
// what is not on the ladder is refused with why; the status reads back.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-163, REQ-DSO-164
func TestSettingsRoundTrip(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	f := r.settled(t, func(f wire.Frame) bool { return len(f.Traces) == 4 })
	for i := range f.Traces {
		tr := &f.Traces[i]
		if tr.Fmt.Bits != 12 || tr.Fmt.Storage != "u16" || tr.Meas == nil {
			t.Fatalf("trace %d: %+v", i, tr.TraceHeader)
		}
		if lo, hi := swing(tr); !near(lo, -2) || !near(hi, 2) {
			t.Fatalf("C%d swings %g … %g V, want ±2 V", i+1, lo, hi)
		}
		if !near(tr.Meas.Vpp, 4) {
			t.Fatalf("C%d measured Vpp %g, want 4", i+1, tr.Meas.Vpp)
		}
	}
	if out := r.set(t, `{"control":"vdiv","ch":3,"value":0.5}`); out["applied"] != 0.5 {
		t.Fatalf("vdiv C4: %v", out)
	}
	r.set(t, `{"control":"vdiv","ch":1,"value":0.2}`)
	r.set(t, `{"control":"offset","ch":2,"value":0.25}`)
	f = r.settled(t, func(f wire.Frame) bool {
		_, hi3 := swing(&f.Traces[3])
		_, hi1 := swing(&f.Traces[1])
		_, hi2 := swing(&f.Traces[2])
		return near(hi3, 1) && near(hi1, 0.4) && near(hi2, 1.75)
	})
	if lo, hi := swing(&f.Traces[2]); !near(lo, -2.25) || !near(hi, 1.75) {
		t.Fatalf("C3 with a 0.25 V offset swings %g … %g V", lo, hi)
	}
	if got := r.b.FrontEnd().Get(3).VoltsDiv; got != 0.5 {
		t.Fatalf("the board's C4 is at %g V/div", got)
	}
	for _, body := range []string{
		`{"control":"vdiv","ch":1,"value":0.3}`,
		`{"control":"vdiv","ch":4,"value":1}`,
		`{"control":"probe","ch":0,"value":7}`,
		`{"control":"trigtype","value":2}`,
		`{"control":"trigtype","text":"video"}`,
		`{"control":"trig.gate_level","value":1}`,
		`{"control":"trigtype","value":70}`,
		`{"control":"triglevelcode","value":1000}`,
		`{"control":"zonemode","value":1}`,
		`{"control":"tdiv","value":3e-6}`,
	} {
		if out := r.json(t, http.MethodPost, "/api/set", body); out["ok"] != false || out["err"] == "" {
			t.Fatalf("%s: %v", body, out)
		}
	}
	r.set(t, `{"control":"trigsource","value":2}`)
	if out := r.set(t, `{"control":"triglevel","ch":2,"value_v":0.5}`); !near(num(out["applied"]), 0.5) {
		t.Fatalf("triglevel: %v", out)
	}
	if out := r.json(t, http.MethodPost, "/api/set", `{"control":"triglevel","ch":1,"value_v":0.5}`); out["ok"] != false {
		t.Fatalf("a level for a channel that is not the source: %v", out)
	}
	r.set(t, `{"control":"tdiv","value":1e-3}`)
	r.set(t, `{"control":"coupling","ch":1,"value":1}`)
	st := r.json(t, http.MethodGet, "/api/status", "")
	chans, _ := st["channels"].([]any)
	c2, _ := chans[1].(map[string]any)
	if st["vdiv4"] != 0.5 || st["vdiv2"] != 0.2 || st["tdiv_set_s"] != 1e-3 || st["trig_source"] != 2.0 ||
		!near(num(st["trig_volts"]), 0.5) || len(chans) != 4 || c2["coupling"] != "AC" || st["caps_gen"] == nil {
		t.Fatalf("status: %v", st)
	}
	if s := r.m.State(); s.Trigger.Source() != (hal.Source{Kind: hal.Analog, Index: 2}) || s.Channels[1].Coupling != hal.AC {
		t.Fatalf("instrument: %+v", s)
	}
}

// The capabilities of a four-channel 12-bit scope come from its HAL: four
// channels, its code format, its ladders and couplings, the frame wire,
// the shared controls, and the parts it lacks with the profile's reasons.
// TRLC-LINKS: REQ-DSO-164
func TestCapsFromHAL(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	var caps wire.Caps
	if err := json.Unmarshal(r.serve(t, http.MethodGet, "/api/caps", "").Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if len(caps.Channels) != 4 || caps.Channels[3].Name != "C4" || caps.Codes.Bits != 12 || caps.Codes.Storage != "u16" ||
		caps.Codes.Mid != 0x8000 || caps.Codes.CodesPerDiv != float64(0xF7F0-0x0800)/10 {
		t.Fatalf("channels and codes: %+v %+v", caps.Channels, caps.Codes)
	}
	if len(caps.Wire.Frame) != 1 || caps.Wire.Frame[0] != 2 || len(caps.Vertical.Vdivs) != 12 || caps.Vertical.Couplings[0] != "DC" ||
		len(caps.Timebase.Tdivs) != 4 || caps.Trigger.Types[0] != "edge" || len(caps.Trigger.Sources) != 4 {
		t.Fatalf("wire %v vertical %+v timebase %+v trigger %+v", caps.Wire, caps.Vertical, caps.Timebase, caps.Trigger)
	}
	if f := caps.Features["stacker"]; f.OK || f.Why != "the fake board has no stacker" {
		t.Fatalf("stacker: %+v", f)
	}
	if f := caps.Features["mask"]; f.OK || f.Why == "" {
		t.Fatalf("mask: %+v", f)
	}
	// the fake's trigger has no zone node: the profile's reason (here the generic one)
	if f := caps.Features["zones"]; f.OK || f.Why != "this scope has no zones" {
		t.Fatalf("zones: %+v", f)
	}
	ok := false
	for _, c := range caps.Controls {
		ok = ok || (c.Name == "triglevel" && c.Unit == "V")
	}
	if !ok || caps.Screen.W != 64 || caps.Limits.LiveClients != 4 {
		t.Fatalf("controls %+v screen %+v limits %+v", caps.Controls, caps.Screen, caps.Limits)
	}
	if rec := r.serve(t, http.MethodGet, "/api/frame.bin?cols=100", ""); rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), string(wire.FrameMagic2[:])) {
		t.Fatalf("a frame: %d %.20q", rec.Code, rec.Body)
	}
}

// A record of a four-channel scope names its channels and carries each
// one's codes on the 8-bit view with its scale.
// TRLC-LINKS: REQ-DSO-280
func TestRecordChannels(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	r.set(t, `{"control":"memdepth","value":4000}`)
	rec := r.serve(t, http.MethodGet, "/api/record.bin?sample_s=1&wait_ms=3000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("record: %d %s", rec.Code, rec.Body)
	}
	b := rec.Body.Bytes()
	n := int(binary.LittleEndian.Uint32(b))
	var h wire.RecordReply
	if err := json.Unmarshal(b[4:4+n], &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Chans) != 4 || h.Chans[3] != 3 || len(h.Vpc) != 4 || h.N < 1024 || len(b) != 4+n+4*h.N {
		t.Fatalf("header %+v, %d bytes", h, len(b))
	}
	codes := b[4+n+3*h.N:]
	lo, hi := 255, 0
	for _, c := range codes {
		lo, hi = min(lo, int(c)), max(hi, int(c))
	}
	if v := (float64(hi)-128)*h.Vpc[3] - h.Off[3]; !near(v, 2) {
		t.Fatalf("C4's record peaks at %g V", v)
	}
	_ = lo
}

// A two-channel 8-bit scope serves its frame in display codes about 128 at
// its scales, with its measurements; a record of too few samples is refused.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-280
func TestTwoChannelScope(t *testing.T) {
	r := newRig(t, halfake.Config{})
	f := r.settled(t, func(f wire.Frame) bool { return len(f.Traces) == 2 })
	tr := &f.Traces[0]
	if tr.Fmt.Storage != "u8" || tr.Scale.Zero != 128 || !near(tr.Scale.PerCodeV, 1/25.5) || tr.Meas == nil || !near(tr.Meas.Vpp, 4) {
		t.Fatalf("C1 %+v meas %+v", tr.TraceHeader, tr.Meas)
	}
	out := r.json(t, http.MethodGet, "/api/record.bin?sample_s=1&wait_ms=10", "")
	if out["err"] == nil {
		t.Fatalf("a record of too few samples: %v", out)
	}
}

// At a 10x probe the wire keeps the analog range: V/div and offset are set
// and V/div reported at the BNC (the page writes both at the probe tip), the
// status's offset and the instrument's settings are at the tip.
// TRLC-LINKS: REQ-DSO-163
func TestProbeFactorOnTheWire(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	r.set(t, `{"control":"vdiv","ch":1,"value":1}`)
	r.m.SetZones([]engine.Zone{{VLo: -.5, VHi: 1}, {Ch: 1, VLo: -.5, VHi: 1}})
	r.set(t, `{"control":"probe","ch":1,"value":10}`)
	st := r.json(t, http.MethodGet, "/api/status", "")
	if st["vdiv2"] != 1.0 || st["probe2"] != 10.0 || r.m.State().Channels[1].VoltsDiv != 10 {
		t.Fatalf("10x: status %v V/div at %vx, instrument %g V/div", st["vdiv2"], st["probe2"], r.m.State().Channels[1].VoltsDiv)
	}
	if z := r.m.Zones(); z[0].VLo != -.5 || z[0].VHi != 1 || z[1].VLo != -5 || z[1].VHi != 10 {
		t.Fatalf("a zone of 1 V behind 10x is one of 10 V, on its channel only: %+v", z)
	}
	if out := r.set(t, `{"control":"vdiv","ch":1,"value":0.5}`); out["applied"] != 0.5 || r.m.State().Channels[1].VoltsDiv != 5 {
		t.Fatalf("0.5 V range at 10x: %v, instrument %g V/div", out, r.m.State().Channels[1].VoltsDiv)
	}
	r.set(t, `{"control":"offset","ch":1,"value":0.25}`)
	st = r.json(t, http.MethodGet, "/api/status", "")
	if off, ok := st["off2_v"].(float64); !ok || !near(off, 2.5) {
		t.Fatalf("0.25 V at the BNC reads %v V at the tip", st["off2_v"])
	}
}

// A probe picked on the page applies once to the channel's scale, offset and
// trigger level; the other channel's probe leaves the level alone, 1x brings
// every value back, and recalling a setup restores the level it was saved with.
// TRLC-LINKS: REQ-DSO-318
func TestProbePickMovesTheLevelOnce(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	if err := r.m.Change(func(st *instrument.State) error {
		st.Channels[0].VoltsDiv, st.Channels[0].OffsetV = 1, 0.5
		if err := st.Trigger.SetSource(hal.Source{Kind: hal.Analog}, len(st.Channels)); err != nil {
			return err
		}
		return st.Trigger.SetLevel(1.5, len(st.Channels))
	}); err != nil {
		t.Fatal(err)
	}
	check := func(what string, vdiv, off, level float64) {
		t.Helper()
		st := r.m.State()
		if ch := st.Channels[0]; !near(ch.VoltsDiv, vdiv) || !near(ch.OffsetV, off) || !near(st.Trigger.LevelV(), level) {
			t.Errorf("%s: %g V/div, offset %g, level %g; want %g, %g, %g", what, ch.VoltsDiv, ch.OffsetV, st.Trigger.LevelV(), vdiv, off, level)
		}
	}
	r.set(t, `{"control":"probe","ch":0,"value":10}`)
	check("10x", 10, 5, 15)
	r.set(t, `{"control":"probe","ch":0,"value":10}`)
	check("10x picked again", 10, 5, 15)
	r.set(t, `{"control":"probe","ch":1,"value":10}`)
	check("CH2 at 10x", 10, 5, 15)
	if out := r.json(t, http.MethodPost, "/api/setup", `{"op":"save","slot":5}`); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	r.set(t, `{"control":"probe","ch":0,"value":1}`)
	check("back at 1x", 1, 0.5, 1.5)
	if out := r.json(t, http.MethodPost, "/api/setup", `{"op":"recall","slot":5}`); out["ok"] != true {
		t.Fatalf("recall: %v", out)
	}
	check("the 10x setup recalled at 1x", 10, 5, 15)
}

// Setups keep the instrument state in the board's setup slots and recall
// it.
// TRLC-LINKS: REQ-DSO-219
func TestSetups(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	r.set(t, `{"control":"vdiv","ch":2,"value":0.2}`)
	if out := r.json(t, http.MethodPost, "/api/setup", `{"op":"save","slot":3}`); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	r.set(t, `{"control":"vdiv","ch":2,"value":2}`)
	if out := r.json(t, http.MethodPost, "/api/setup", `{"op":"recall","slot":3}`); out["ok"] != true {
		t.Fatalf("recall: %v", out)
	}
	if got := r.m.State().Channels[2].VoltsDiv; got != 0.2 {
		t.Fatalf("recalled C3 at %g V/div", got)
	}
	out := r.json(t, http.MethodGet, "/api/setup", "")
	slots, _ := out["slots"].([]any)
	s3, _ := slots[2].(map[string]any)
	if s3["used"] != true || !strings.Contains(jsonNum(s3["summary"]), "CH3 200 mV") {
		t.Fatalf("slots: %v", out)
	}
	if out := r.json(t, http.MethodPost, "/api/setup", `{"op":"recall","slot":4}`); out["ok"] != false {
		t.Fatalf("an empty slot: %v", out)
	}
}

// BuildReply measures once per frame, coupling and scale and reuses the
// result on repeat calls; a scale change measures afresh at once, a new
// frame within 200 ms only while running free.
// TRLC-LINKS: REQ-DSO-164
func TestMeasCacheReuse(t *testing.T) {
	c1, c2 := make([]uint8, 512), make([]uint8, 512)
	for i := range c1 {
		if i%100 < 50 {
			c1[i], c2[i] = 60, 70
		} else {
			c1[i], c2[i] = 200, 210
		}
	}
	f := &sample.Frame{Seq: 21, WinPoints: 512, TriggerAt: 256, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: c1, Valid: 512}, {Ch: 1, Codes8: c2, Valid: 512}}}
	s := scopeweb.New(scopeweb.Config{Frames: fanout.NewFrames()})
	reply := func(vpc0 float64, free bool) *measure.Result {
		return s.BuildReply(f, scopeweb.ReplyQuery{Cols: 512, Vpc: [2]float64{vpc0, 1. / 32}, PosFrac: 0.5, MeasThrottle: free}).M1
	}
	r1, r2 := reply(1./32, true), reply(1./32, true)
	if r1 == nil || r1 != r2 {
		t.Fatalf("cache miss on identical inputs: %p vs %p", r1, r2)
	}
	r3 := reply(1./16, true)
	if r3 == r1 {
		t.Fatal("a scale change did not measure afresh")
	}
	f.Seq = 22
	if r4 := reply(1./16, true); r4 != r3 {
		t.Fatal("a new frame within the throttle window should reuse the measurements")
	}
	f.Seq = 23
	r5 := reply(1./16, false)
	if r5 == r3 {
		t.Fatal("a new frame without the throttle did not measure afresh")
	}
	f.Seq = 24
	s.ExpireMeasurements()
	if r6 := reply(1./16, true); r6 == r5 {
		t.Fatal("an expired throttle window did not measure afresh")
	}
}

// zoneRecorder keeps the zones installed.
type zoneRecorder struct{ got []engine.Zone }

func (z *zoneRecorder) SetZones(zs []engine.Zone) { z.got = zs }

// TRLC-LINKS: REQ-DSO-162
func (z *zoneRecorder) Zones() []engine.Zone { return z.got }

// Zones are volts; a zone on a channel the zone qualifier does not compare is
// refused with why, and so is one without its levels.
// TRLC-LINKS: REQ-DSO-162
func TestZonesVolts(t *testing.T) {
	r := newRig(t, halfake.Config{})
	zr := &zoneRecorder{}
	r.web = scopeweb.New(scopeweb.Config{Frames: r.fo, Scales: fixedScales{}, Parts: scopeweb.Parts{Zones: zr}})
	out := r.json(t, http.MethodPost, "/api/zones", `[{"dt_lo_s":-1e-6,"dt_hi_s":1e-6,"v_lo":-0.5,"v_hi":1,"ch":1}]`)
	if out["ok"] != true || len(zr.got) != 1 || zr.got[0].VLo != -.5 || zr.got[0].VHi != 1 || zr.got[0].Ch != 1 {
		t.Fatalf("%v %+v", out, zr.got)
	}
	// drawn behind a 10x probe that is off again: the volts of now
	r.json(t, http.MethodPost, "/api/zones", `[{"dt_lo_s":-1e-6,"dt_hi_s":1e-6,"v_lo":-5,"v_hi":10,"ch":1,"probe":10}]`)
	if len(zr.got) != 1 || zr.got[0].VLo != -.5 || zr.got[0].VHi != 1 {
		t.Fatalf("behind another probe factor: %+v", zr.got)
	}
	if out := r.json(t, http.MethodPost, "/api/zones", `[{"dt_lo_s":0,"dt_hi_s":1,"v_lo":0,"v_hi":1,"ch":2}]`); out["ok"] != false || out["err"] == "" {
		t.Fatalf("a zone on C3: %v", out)
	}
	if out := r.json(t, http.MethodPost, "/api/zones", `[{"dt_lo_s":0,"dt_hi_s":1,"v_lo":10}]`); out["ok"] != false || len(zr.got) != 1 {
		t.Fatalf("a zone without its levels: %v %+v", out, zr.got)
	}
}

// A zone on a channel drawn upside down is in the volts the screen shows, to
// and from the page; the test gets the record's.
// TRLC-LINKS: REQ-DSO-162
func TestZonesOfAnInvertedChannel(t *testing.T) {
	r := newRig(t, halfake.Config{})
	zr := &zoneRecorder{}
	r.web = scopeweb.New(scopeweb.Config{Frames: r.fo, Scales: turnedScales{}, Parts: scopeweb.Parts{Zones: zr}})
	r.json(t, http.MethodPost, "/api/zones", `[{"dt_lo_s":-1e-6,"dt_hi_s":1e-6,"v_lo":-0.5,"v_hi":1,"ch":1},{"dt_lo_s":-1e-6,"dt_hi_s":1e-6,"v_lo":-0.5,"v_hi":1}]`)
	if len(zr.got) != 2 || zr.got[0].VLo != -1 || zr.got[0].VHi != .5 || zr.got[1].VLo != -.5 || zr.got[1].VHi != 1 {
		t.Fatalf("installed %+v", zr.got)
	}
	out := r.json(t, http.MethodGet, "/api/zones", "")
	var back map[string]any
	zs, _ := out["zones"].([]any)
	if len(zs) == 2 {
		back, _ = zs[0].(map[string]any)
	}
	if back["v_lo"] != -.5 || back["v_hi"] != 1.0 {
		t.Fatalf("read back %v", out)
	}
}

// turnedScales are fixedScales with C2 drawn upside down.
type turnedScales struct{ fixedScales }

func (turnedScales) Inverted() [2]bool { return [2]bool{false, true} }

// fixedScales are 0.05 V a code with a 0.1 V offset on both channels.
type fixedScales struct{}

func (fixedScales) Scales() (off, vpc [2]float64) {
	return [2]float64{0.1, 0.1}, [2]float64{0.05, 0.05}
}
func (fixedScales) Coupling(int) int                { return 0 }
func (fixedScales) Probe(int) float64               { return 1 }
func (fixedScales) Inverted() [2]bool               { return [2]bool{} }
func (fixedScales) Position() (float64, bool, bool) { return 0.5, true, false }

// The trigger's types and settings reach the instrument state from the
// page: caps list each type with why it cannot run here and the settings
// of those that run, trigtype picks one by name, "trig.<id>" sets the
// running type's settings, and the status reads them back; a refusal at
// the commit reaches the status with its reason.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-164, REQ-DSO-011
func TestTriggerTypesFromThePage(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 2})
	caps := r.json(t, http.MethodGet, "/api/caps", "")
	trig, _ := caps["trigger"].(map[string]any)
	avail, _ := trig["type_avail"].([]any)
	params, _ := trig["params"].(map[string]any)
	why := map[string]string{}
	for _, a := range avail {
		m, _ := a.(map[string]any)
		w, _ := m["why"].(string)
		id, _ := m["id"].(string)
		why[id] = w
	}
	if len(avail) != int(instrument.NumTrigTypes) || why["pulse"] != "" || !strings.Contains(why["video"], "no video node") ||
		params["pulse"] == nil || params["video"] != nil {
		t.Fatalf("caps trigger: %v", trig)
	}
	if out := r.set(t, `{"control":"trigtype","text":"pulse"}`); out["applied"] != "pulse" {
		t.Fatalf("trigtype: %v", out)
	}
	r.set(t, `{"control":"trig.limit","text":"inside"}`)
	r.set(t, `{"control":"trig.lower","value":2e-7}`)
	if out := r.set(t, `{"control":"trig.source","text":"C2"}`); out["applied"] != "C2" {
		t.Fatalf("trig.source: %v", out)
	}
	if out := r.json(t, http.MethodPost, "/api/set", `{"control":"trig.limit","text":"sideways"}`); out["ok"] != false {
		t.Fatalf("a choice the setting lacks: %v", out)
	}
	st := r.m.State()
	spec := st.TriggerSpec()
	if st.Trigger.Type != instrument.TrigPulse || spec.Stages[0].Qual.Op != hal.Inside || spec.Stages[0].Qual.MinS != 2e-7 ||
		spec.Stages[0].Source.Index != 1 {
		t.Fatalf("state: %+v", spec.Stages[0])
	}
	status := r.json(t, http.MethodGet, "/api/status", "")
	ts, _ := status["trig"].(map[string]any)
	p, _ := ts["params"].(map[string]any)
	if ts["type"] != "pulse" || p["limit"] != "inside" || p["lower"] != 2e-7 || status["trig_type"] != 1.0 {
		t.Fatalf("status trig: %v", ts)
	}
	// The fake board triggers on analog channels only: a digital source is
	// refused at the commit, and the status says why.
	r.set(t, `{"control":"trig.source","text":"D0"}`)
	deadline := time.Now().Add(3 * time.Second)
	for {
		ts, _ = r.json(t, http.MethodGet, "/api/status", "")["trig"].(map[string]any)
		if s, _ := ts["refused"].(string); strings.Contains(s, "analog channels only") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no refusal in the status: %v", ts)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A channel is switched on and off through the API, which the page's
// channel toggles use; a channel the scope lacks, or none, is refused; the
// status says each channel's on/off, which the toggles follow.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-204
func TestChannelOnOff(t *testing.T) {
	r := newRig(t, halfake.Config{Channels: 4, Format: format12})
	r.set(t, `{"control":"on","ch":2,"value":0}`)
	st := r.json(t, http.MethodGet, "/api/status", "")
	if st["on3"] != false || st["on1"] != true {
		t.Fatalf("after C3 off: on1 %v on3 %v", st["on1"], st["on3"])
	}
	r.set(t, `{"control":"on","ch":2,"value":1}`)
	if st := r.json(t, http.MethodGet, "/api/status", ""); st["on3"] != true {
		t.Fatalf("after C3 on: on3 %v", st["on3"])
	}
	for _, body := range []string{`{"control":"on","value":0}`, `{"control":"on","ch":4,"value":0}`} {
		if out := r.json(t, http.MethodPost, "/api/set", body); out["ok"] != false || out["err"] == "" {
			t.Fatalf("%s: %v", body, out)
		}
	}
}

// Before the first frame the codes a division come from the profile: the 12-bit
// scope's are the 7680 its frames state.
// TRLC-LINKS: REQ-DSO-164
func TestCapsCodesPerDivBeforeAFrame(t *testing.T) {
	p := hal.Profile{Format: sample.CodeFormat{Bits: 12, Shift: 4, Min: 0x0800, Max: 0xF7F0}, Display: hal.DisplaySpec{DivsV: 8}}
	if got := scopeweb.ProfileCodesPerDiv(p); got != 7680 {
		t.Errorf("%g codes a division, want 7680", got)
	}
}

// serialRecorder and maskRecorder keep what the page installed.
type serialRecorder struct{ got []engine.SerialParams }

func (r *serialRecorder) SerialConfig() (engine.SerialParams, bool) {
	return engine.SerialParams{}, false
}
func (r *serialRecorder) SetSerialParams(p engine.SerialParams) { r.got = append(r.got, p) }
func (r *serialRecorder) SerialMode() int                       { return 0 }

type maskRecorder struct{ got []*engine.Mask }

func (r *maskRecorder) SetMask(m *engine.Mask)       { r.got = append(r.got, m) }
func (r *maskRecorder) ClearMask()                   {}
func (r *maskRecorder) MaskGen() uint64              { return uint64(len(r.got)) }
func (r *maskRecorder) MaskFails() []engine.MaskFail { return nil }

// A bus trigger and a mask stay on the channel the page asked for: C3 and C4
// on a scope of four, and a channel the scope lacks is refused with the
// reason, never put on C1 or C2.
// TRLC-LINKS: REQ-DSO-162
func TestBusTriggerAndMaskKeepTheirChannel(t *testing.T) {
	for _, n := range []int{2, 4} {
		r := newRig(t, halfake.Config{Channels: n, Format: format12})
		sr, mr := &serialRecorder{}, &maskRecorder{}
		r.web = scopeweb.New(scopeweb.Config{Board: r.b, Frames: r.fo, Scales: fixedScales{}, Parts: scopeweb.Parts{Serial: sr, Masks: mr}})
		for ch := range 5 {
			serials, masks := len(sr.got), len(mr.got)
			i2c := r.json(t, http.MethodPost, "/api/serial", fmt.Sprintf(`{"proto":2,"chA":%d,"chB":%d,"addr":-1,"rw":2}`, ch, max(0, 1-ch)))
			mask := r.json(t, http.MethodPost, "/api/mask", fmt.Sprintf(`{"lo_b64":"Cgo=","hi_b64":"yMg=","win":2,"ch":%d}`, ch))
			if ch >= n {
				for what, out := range map[string]map[string]any{"bus trigger": i2c, "mask": mask} {
					if why, _ := out["err"].(string); out["ok"] != false || !strings.Contains(why, fmt.Sprintf("CH%d", ch+1)) {
						t.Errorf("%d channels: a %s on C%d: %v, want a refusal", n, what, ch+1, out)
					}
				}
				if len(sr.got) != serials || len(mr.got) != masks {
					t.Errorf("%d channels: C%d refused and installed", n, ch+1)
				}
				continue
			}
			if len(sr.got) != serials+1 || sr.got[serials].ChA != ch {
				t.Errorf("%d channels: an I2C clock on C%d installed as %+v (%v)", n, ch+1, sr.got[serials:], i2c)
			}
			if len(mr.got) != masks+1 || mr.got[masks].Ch != ch {
				t.Errorf("%d channels: a mask of C%d installed as %+v (%v)", n, ch+1, mr.got[masks:], mask)
			}
		}
	}
}

// turningScales are of a scope whose C1 is turned over as inv says.
type turningScales struct {
	fixedScales
	inv *bool
}

// TRLC-LINKS: REQ-DSO-162
func (s turningScales) Inverted() [2]bool { return [2]bool{*s.inv, false} }

// A page reads the zones, somebody inverts the channel at the scope, and the
// page sends its list back with one zone more before its next status: the zone
// nobody touched stays where it was on the signal.
// TRLC-LINKS: REQ-DSO-162
func TestZonesPostedAcrossAnInvert(t *testing.T) {
	r, inv := newRig(t, halfake.Config{}), false
	zr := &zoneRecorder{}
	r.web = scopeweb.New(scopeweb.Config{Frames: r.fo, Scales: turningScales{inv: &inv}, Parts: scopeweb.Parts{Zones: zr}})
	r.json(t, http.MethodPost, "/api/zones", `[{"dt_lo_s":-1e-6,"dt_hi_s":1e-6,"v_lo":1,"v_hi":2}]`)
	before := zr.got[0]
	list, _ := r.json(t, http.MethodGet, "/api/zones", "")["zones"].([]any)
	inv = true
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	r.json(t, http.MethodPost, "/api/zones", string(b))
	if after := zr.got[0]; after.VLo != before.VLo || after.VHi != before.VHi {
		t.Errorf("the zone was %g..%g V on the signal and is %g..%g V now", before.VLo, before.VHi, after.VLo, after.VHi)
	}
}

// A live frame from before a V/div change, or taken while the input settled,
// goes to the page without measurements, and its reading is not given with the
// next one's.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164, REQ-DSO-311
func TestAPictureOfOtherSettingsIsNotMeasured(t *testing.T) {
	c1 := make([]uint8, 512)
	for i := range c1 {
		c1[i] = 60 + uint8(i/50%2)*140
	}
	m := instrument.New(instrument.State{TimeDivS: 1e-4, Running: true, Channels: []hal.Channel{{On: true, VoltsDiv: 1, Probe: 1}, {VoltsDiv: 1, Probe: 1}}}, nil)
	s := scopeweb.New(scopeweb.Config{Frames: fanout.NewFrames(), Instrument: m})
	reply := func(seq, gen uint64, unsettled bool) wire.FrameReply {
		f := &sample.Frame{Seq: seq, ScaleGen: gen, WinPoints: 512, TriggerAt: 256, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: c1, Valid: 512}, {Ch: 1, Codes8: c1, Valid: 512}}}
		f.Status.Unsettled = unsettled
		return s.BuildReply(f, scopeweb.ReplyQuery{Cols: 512, Vpc: [2]float64{1. / 32, 1. / 32}, PosFrac: 0.5, MeasThrottle: true})
	}
	gen := m.State().ScaleGen
	was := reply(1, gen, false)
	if was.M1 == nil || was.ScaleGen != gen {
		t.Fatalf("at the settings: %+v, generation %d", was.M1, was.ScaleGen)
	}
	_ = m.Change(func(s *instrument.State) error { s.Channels[0].BWLimit = 20e6; return nil })
	if r := reply(2, gen, false); r.M1 != nil || r.MeasSeq != 0 || len(r.C1) == 0 {
		t.Errorf("a frame of the settings before: %+v, %d values", r.M1, len(r.C1))
	}
	if r := reply(3, gen+1, true); r.M1 != nil {
		t.Errorf("a frame while the input settled: %+v", r.M1)
	}
	if r := reply(4, gen+1, false); r.M1 == nil || r.MeasSeq != 4 {
		t.Errorf("the first frame at rest: %+v of frame %d", r.M1, r.MeasSeq)
	}
	_ = m.Change(func(s *instrument.State) error { s.Running, s.Channels[0].VoltsDiv = false, 2; return nil })
	if r := reply(5, gen+1, false); r.M1 == nil {
		t.Error("a stopped record is not measured")
	}
}

// Every picture says the couplings, the probe factors and the inverts its numbers were worked out with,
// and the same record asked for again those of now, with the numbers to them: a page
// shows none of others (webclient's readAsNow).
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-311
func TestAPictureSaysWhatItsNumbersAreOf(t *testing.T) {
	c1 := make([]uint8, 512)
	for i := range c1 {
		c1[i] = 140 + uint8(i/50%2)*60
	}
	m := instrument.New(instrument.State{TimeDivS: 1e-4, Running: true, Channels: []hal.Channel{{On: true, VoltsDiv: 1, Probe: 1}, {VoltsDiv: 1, Probe: 1}}}, nil)
	f := &sample.Frame{Seq: 1, ScaleGen: m.State().ScaleGen, WinPoints: 512, TriggerAt: 256, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: c1, Valid: 512}, {Ch: 1, Codes8: c1, Valid: 512}}}
	s := scopeweb.New(scopeweb.Config{Frames: oneFrame{f}, Instrument: m})
	ask := func(since uint64) (fr wire.Frame) {
		s.Frames().Frame(webserver.FrameQuery{Cols: 512, Since: since}, &fr)
		return fr
	}
	was := ask(0)
	if len(was.Traces) != 2 || was.Traces[0].ReadAs != (wire.ReadAs{Coupling: "DC", Probe: 1}) || was.Traces[0].Meas == nil || !(was.Traces[0].Meas.Vmin > 0) {
		t.Fatalf("%+v", was.Traces)
	}
	if err := m.Change(func(s *instrument.State) error {
		c := &s.Channels[0]
		c.VoltsDiv, c.Probe, c.Invert = 10, 10, true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if now := ask(1); !now.Header.Unchanged {
		t.Error("the picture the page has came again unasked")
	}
	if now := ask(0); now.Traces[0].ReadAs != (wire.ReadAs{Coupling: "DC", Probe: 10, Invert: true}) || now.Traces[0].Meas == nil || !(now.Traces[0].Meas.Vmax < 0) || now.Header.Seq != 1 {
		t.Errorf("asked again: %+v %+v", now.Traces[0].ReadAs, now.Traces[0].Meas)
	}
	if err := m.Change(func(s *instrument.State) error { s.Running, s.Channels[0].Coupling = false, hal.AC; return nil }); err != nil {
		t.Fatal(err)
	}
	if now := ask(0); now.Traces[0].Coupling != "AC" || now.Traces[0].Meas == nil {
		t.Errorf("stopped, a relay's AC coupling set: %+v %+v", now.Traces[0].ReadAs, now.Traces[0].Meas)
	}
}

// nowTurning are Scales of a scope whose own engine holds the settings: they say
// what the readings are of now.
type nowTurning struct {
	turningScales
	running bool
	gen     uint64
}

// TRLC-LINKS: REQ-DSO-163
func (s *nowTurning) Now() (running bool, scaleGen uint64) { return s.running, s.gen }

// On a scope that gives no instrument model its Scales say which settings are
// the ones of now: a frame of others goes without measurements there too.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-311
func TestAScopesOwnScalesSayWhatIsMeasured(t *testing.T) {
	c1, inv := make([]uint8, 512), false
	for i := range c1 {
		c1[i] = 60 + uint8(i/50%2)*140
	}
	now := &nowTurning{turningScales: turningScales{inv: &inv}, running: true, gen: 4}
	s := scopeweb.New(scopeweb.Config{Frames: fanout.NewFrames(), Scales: now})
	measured := func() bool {
		f := &sample.Frame{Seq: 1, ScaleGen: 4, WinPoints: 512, TriggerAt: 256, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: c1, Valid: 512}, {Ch: 1, Codes8: c1, Valid: 512}}}
		return s.BuildReply(f, scopeweb.ReplyQuery{Cols: 512, Vpc: [2]float64{1. / 32, 1. / 32}, PosFrac: .5}).M1 != nil
	}
	if !measured() {
		t.Error("a frame at the settings of now is not measured")
	}
	if now.gen = 5; measured() {
		t.Error("a frame of the settings before is measured")
	}
	if now.running = false; !measured() {
		t.Error("a stopped record is not measured")
	}
}

// A page's bus trigger is bounded whole: what a receiver cannot hold is refused
// in words, what is off a scale is left to the scope, and what is right passes as
// it is.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-013
func TestSerialTriggerIsBounded(t *testing.T) {
	data := func(v, m int) engine.PatternElem {
		return engine.PatternElem{Kind: engine.PatternData, Value: v, Mask: m}
	}
	for _, c := range []struct {
		name string
		p    engine.SerialParams
		why  string
	}{
		{"two lines on one channel", engine.SerialParams{Proto: engine.SerI2C, ChA: 1, ChB: 1}, "both are on CH2"},
		{"33 tokens", engine.SerialParams{Proto: engine.SerUART, Pattern: make([]engine.PatternElem, 33)}, "32 at most"},
		{"no kind", engine.SerialParams{Proto: engine.SerUART, Pattern: []engine.PatternElem{{Kind: 3}}}, "kind 3"},
		{"a value past the byte", engine.SerialParams{Proto: engine.SerUART, Pattern: []engine.PatternElem{data(0x155, 0xff)}}, "155"},
		{"a value below zero", engine.SerialParams{Proto: engine.SerMDIO, ChB: 1, Pattern: []engine.PatternElem{data(-1, 0xffff)}}, "no unit"},
	} {
		err := scopeweb.BoundSerial(&c.p, 2)
		if err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want a refusal with %q", c.name, err, c.why)
		}
	}
	for _, p := range []engine.SerialParams{
		{Proto: engine.SerI2C, ChB: 1, RW: 2, Addr: 0x50, HaveThr: true, Threshold: 120, Pattern: []engine.PatternElem{data(0x12, 0xf0), {Kind: engine.PatternStart}}},
		{Proto: engine.SerMIL1553, Pattern: []engine.PatternElem{data(engine.MILCommand|0x1234, engine.MILCommand|0xffff), {Kind: engine.PatternError}}},
		{Proto: engine.SerUART, Bits: 9, Pattern: []engine.PatternElem{data(0x155, 0x1ff)}},
	} {
		q := p
		q.Pattern = slices.Clone(p.Pattern)
		if err := scopeweb.BoundSerial(&q, 2); err != nil || !reflect.DeepEqual(p, q) {
			t.Errorf("%+v came out as %+v (%v)", p, q, err)
		}
	}
	p := engine.SerialParams{Proto: engine.SerSENT, HaveThr: true, Threshold: 1e9, TickNs: math.NaN(), Nibbles: 99, DataBaud: -4, Pattern: []engine.PatternElem{data(5, -1)}}
	if err := scopeweb.BoundSerial(&p, 2); err != nil || p.HaveThr || p.TickNs != 0 || p.Nibbles != 8 || p.DataBaud != 0 || p.Pattern[0].Mask != 0xf {
		t.Errorf("off the scales: %+v (%v)", p, err)
	}
}
