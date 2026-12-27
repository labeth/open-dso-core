// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The requirements of the instrument's own frame, checked on the panel's
// keys and views.

// absentHW is hardware that names what the scope lacks, as a board's
// profile gives it.
type absentHW struct {
	testHW
	why map[string]string
}

func (h absentHW) AbsentFeature(name string) string { return h.why[name] }

// dlRig is a view rig of a scope without the external memory: no decoded
// stream, no audio stream, each with the profile's reason.
func dlRig(t *testing.T) *viewRig {
	t.Helper()
	r := newViewRig(t)
	r.c.stream = nil
	r.c.hw = absentHW{why: map[string]string{
		featDeep:   "the external SRAM is not connected",
		featSound:  "the audio stream needs the external SRAM",
		featStream: "the BUS stream needs the external SRAM",
	}}
	return r
}

// A scope without Stream decodes its captures all the same: BUS lists the
// packets, and the Stream view says why it has none and starts nothing.
// TRLC-LINKS: REQ-DSO-313
func TestPacketsWithoutStream(t *testing.T) {
	r := dlRig(t)
	c := r.c
	r.show(uartFrame([]string{"Hi U"}, 460800, 60e-6, 100e-9, 20000))
	press(t, c, "f2", "adjustpush")
	r.show(uartFrame([]string{"Hi U"}, 460800, 60e-6, 100e-9, 20000))
	b := c.View().Bus
	if b == nil || len(b.Lines) == 0 || b.Empty != "" {
		t.Fatalf("no packets on a scope without Stream: %+v", b)
	}
	press(t, c, "f2", "f2") // the eye, then Stream
	v := c.View()
	if v.Bus == nil || !v.Bus.Stream {
		t.Fatalf("Stream view: %+v", v.Bus)
	}
	if text := viewText(v); !strings.Contains(strings.ToLower(text), "the bus stream needs the external sram") {
		t.Errorf("Stream does not say why it is unavailable: %q", text)
	}
	if tl := toolText(c); !strings.HasPrefix(tl, "Adjust:no job here Position:") {
		t.Errorf("the tool line without a stream names not both knobs: %q", tl)
	}
	for range 4 { // F2 cycles the views back to the packets
		if press(t, c, "f2"); c.View().Bus != nil && !c.View().Bus.Stream {
			break
		}
	}
	r.show(uartFrame([]string{"Hi U"}, 460800, 60e-6, 100e-9, 20000))
	if b := c.View().Bus; b == nil || len(b.Lines) == 0 {
		t.Fatalf("the packets are gone after Stream was looked at: %+v", b)
	}
}

// viewText is all text of the BUS pane.
func viewText(v wsview.View) string {
	var b strings.Builder
	p := v.Bus
	b.WriteString(p.Title + " " + p.Caption + " " + p.Hint + " " + p.Empty + " " + p.Error)
	for _, l := range p.Msg {
		b.WriteString(" " + l.Text)
	}
	return b.String()
}

// SOUND on a scope without an audio stream says why, keeps the workspace
// and gives the knobs no job.
// TRLC-LINKS: REQ-DSO-313, REQ-DSO-309
func TestSoundAbsentSaysWhy(t *testing.T) {
	r := dlRig(t)
	r.show(toneFrame(""))
	press(t, r.c, "f3", "f3", "f3", "f3") // FFT, spectrogram, Bode, SOUND
	v := r.c.View()
	if v.WS != wsview.Spectrum || v.Sound == nil {
		t.Fatalf("SPECTRUM's fourth view: workspace %v, sound %v", v.WS, v.Sound != nil)
	}
	if v.Sound.Absent != "The audio stream needs the external SRAM." {
		t.Errorf("SOUND's reason %q", v.Sound.Absent)
	}
	for _, sg := range v.Sound.Tool {
		if sg.Job != "no job here" {
			t.Errorf("%s has the job %q without a stream", sg.Key, sg.Job)
		}
	}
}

// Acquire shows the actual rate beside the depth and what the scope lacks;
// a scope that has everything shows no such rows.
// TRLC-LINKS: REQ-DSO-313
func TestAcquireRowsFollowTheScope(t *testing.T) {
	rows := func(r *viewRig) map[string]string {
		r.show(toneFrame(""))
		press(t, r.c, "acquire")
		out := map[string]string{}
		for _, w := range r.c.View().Sheet.Rows {
			if w.Info {
				out[w.Label] = w.Value
			}
		}
		return out
	}
	got := rows(dlRig(t))
	want := map[string]string{"Sample rate": "4.000 MS/s", "Deep SRAM": "Unavailable", "Sound · BUS Stream": "Unavailable"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("row %q reads %q, want %q", k, got[k], v)
		}
	}
	full := newViewRig(t)
	if got := rows(full); got["Sample rate"] == "" || got["Deep SRAM"] != "" || got["BUS Stream"] != "" {
		t.Errorf("a scope with a stream: %v", got)
	}
}

// Print saves the whole screen to USB or says why it cannot; the capture
// stays on the screen either way.
// TRLC-LINKS: REQ-DSO-314
func TestPrintWithAndWithoutUSB(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	key, running := c.ana.key, r.eng.Snapshot().Running
	notice := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for c.View().Notice != want {
			if time.Now().After(deadline) {
				t.Fatalf("notice %q, want %q", c.View().Notice, want)
			}
			time.Sleep(time.Millisecond)
		}
		if c.ana.key != key || r.eng.Snapshot().Running != running || c.View().WS != wsview.Scope {
			t.Error("Print changed the capture, the run state or the workspace")
		}
	}
	usb := false
	c.SetHardcopy(func() (string, error) {
		if !usb {
			return "", errors.New("no USB drive is mounted")
		}
		return "SDS0001.png", nil
	})
	press(t, c, "print")
	notice("Print failed: no USB drive is mounted")
	usb = true
	press(t, c, "print")
	notice("Print · screenshot saved to USB · SDS0001.png")
}

// A 10x probe reads ten times the connector voltage in its scale, offset
// and trigger level, once: a repeated pick changes nothing, the other
// channel never moves, and 1x brings every value back.
// TRLC-LINKS: REQ-DSO-318
func TestProbeFactorAppliesOnce(t *testing.T) {
	c, m, _ := halRig(t, 2)
	if err := m.Change(func(st *instrument.State) error {
		st.Channels[0].OffsetV, st.Channels[1].OffsetV = 0.5, 0.25
		return st.Trigger.SetLevel(1.5, 2)
	}); err != nil {
		t.Fatal(err)
	}
	type vals struct{ vdiv, off, probe, level float64 }
	read := func(ch int) vals {
		st := m.State()
		return vals{st.Channels[ch].VoltsDiv, st.Channels[ch].OffsetV, max(st.Channels[ch].Probe, 1), st.Trigger.LevelV()}
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }
	same := func(what string, got, want vals) {
		t.Helper()
		if !near(got.vdiv, want.vdiv) || !near(got.off, want.off) || !near(got.probe, want.probe) || !near(got.level, want.level) {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	base, other := read(0), read(1)
	ten := vals{base.vdiv * 10, base.off * 10, 10, base.level * 10}
	set(t, c, "ch1.probe", "10x")
	same("CH1 at 10x", read(0), ten)
	set(t, c, "ch1.probe", "10x")
	same("CH1 at 10x picked again", read(0), ten)
	other.level = ten.level // the one level, CH1's
	same("CH2", read(1), other)
	if src := m.State().Trigger.Source(); src.Kind != hal.Analog || src.Index != 0 {
		t.Errorf("the trigger source moved to %+v", src)
	}
	set(t, c, "ch2.probe", "10x")
	if got := m.State().Trigger.LevelV(); !near(got, ten.level) {
		t.Errorf("CH2's probe moved CH1's trigger level to %g", got)
	}
	set(t, c, "ch1.probe", "1x")
	same("CH1 back at 1x", read(0), base)
}

// The record on screen is a Single's capture only when the armed Single took
// it: not while it waits, nor after it was stopped by hand.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-315
func TestSingleCapturedOnlyAfterItsRecord(t *testing.T) {
	r := newViewRig(t)
	state := func(run, single bool) {
		r.eng.set(func(st *instrument.Stats) { st.Running, st.Single = run, single })
	}
	r.show(toneFrame(""))
	state(true, true)
	if r.c.View().Single {
		t.Error("armed: the previous record counts as the Single's")
	}
	state(false, false)
	if r.c.View().Single {
		t.Error("stopped by hand before a trigger: the previous record counts as the Single's")
	}
	state(true, false)
	r.c.View()
	state(true, true)
	r.c.View()
	r.show(toneFrame(""))
	state(false, false)
	if !r.c.View().Single {
		t.Error("the Single's own record is not named as such")
	}
}

// A change that alters the readings starts a new population, says so, and
// the spread is unavailable at one reading; the time cursors name no 1/Δt
// when both are on one place.
// TRLC-LINKS: REQ-DSO-312, REQ-DSO-319
func TestNewPopulationSaysSo(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f4")
	for range 3 {
		r.show(toneFrame(""))
		r.clk.advance(200 * time.Millisecond)
	}
	set(t, c, "ch1.vdiv", "2 V")
	r.show(toneFrame(""))
	p := c.View().Meas
	if !strings.HasPrefix(p.Caption, "New population") {
		t.Errorf("caption after a V/div change: %q", p.Caption)
	}
	if n := c.ana.statN; n != 0 {
		t.Errorf("the capture in flight at the change was counted (N %d)", n)
	}
	r.clk.advance(10 * time.Second)
	r.show(toneFrame(""))
	r.show(toneFrame(""))
	if p := c.View().Meas; strings.HasPrefix(p.Caption, "New population") {
		t.Errorf("the note stayed: %q", p.Caption)
	}
	s := c.snap()
	s.curOn, s.curType = true, 0
	s.curT[0], s.curT[1] = 1e-4, 1e-4
	facts := cursorFacts(s, [maxChans][2]float64{}, [maxChans]bool{}, [maxChans]bool{})
	for _, f := range facts {
		if f.Name == "1/Δt" && f.Value != "—" {
			t.Errorf("1/Δt of cursors on one place reads %q", f.Value)
		}
	}
}

// The frame's numbers: three figures, a space before the unit, a minus sign,
// and no jump in figures where a value rounds up to the next decade.
// TRLC-LINKS: REQ-DSO-311
func TestFrameNumbers(t *testing.T) {
	for _, c := range []struct {
		v    float64
		unit string
		want string
	}{
		{3, "V", "3.00 V"},
		{999.7, "Hz", "1.00 kHz"},
		{1000.4, "Hz", "1.00 kHz"},
		{9.996, "V", "10.0 V"},
		{99.96e-3, "V", "100 mV"},
		{-0.96, "V", "−960 mV"},
		{0, "V", "0.00 V"},
		{0.4, "Hz", "0.40 Hz"},
		{12.34e-6, "s", "12.3 µs"},
		{math.NaN(), "V", "—"},
	} {
		if got := qty(c.v, c.unit, 3); got != c.want {
			t.Errorf("qty(%g) = %q, want %q", c.v, got, c.want)
		}
	}
}

// SCOPE's Adjust turns nothing until its push takes the number set last in
// a sheet: a bumped knob changes no setting, and says how to give it a job.
// The push again, or 10 s without a turn, lets go; the tool line says which.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-309
func TestScopeAdjustIsFreeUntilPushed(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	free := func(when string) {
		t.Helper()
		before := r.eng.Snapshot()
		turn(c, "adjust", 1)
		if after := r.eng.Snapshot(); after.HoldoffS != before.HoldoffS || after.TrigCode != before.TrigCode {
			t.Fatalf("%s: a bumped Adjust changed the holdoff %g to %g, the level %d to %d", when, before.HoldoffS, after.HoldoffS, before.TrigCode, after.TrigCode)
		}
		if n := c.View().Notice; !strings.HasPrefix(n, "Adjust is free") {
			t.Fatalf("%s: notice %q", when, n)
		}
	}
	if tl := toolText(c); !strings.HasPrefix(tl, "Adjust:no job here Position:") {
		t.Fatalf("nothing set yet: %q", tl)
	}
	free("nothing set yet")
	press(t, c, "adjustpush") // nothing to take: a notice, no menu
	if n := c.View().Notice; !strings.HasPrefix(n, "Adjust is free") || c.snap().ui.open {
		t.Fatalf("push with nothing set: %q", n)
	}
	goRow(t, c, "trig.holdoff")
	pickKey(t, c, "Up")
	press(t, c, "menu")
	if tl := toolText(c); !strings.HasPrefix(tl, "Adjust:no job here push:take Holdoff ") {
		t.Fatalf("a value was set: %q", tl)
	}
	free("a value was set")
	take := func() {
		t.Helper()
		press(t, c, "adjustpush")
		if tl := toolText(c); !strings.HasPrefix(tl, "Adjust:Holdoff ") || !strings.Contains(tl, " push:let go ") {
			t.Fatalf("taken: %q", tl)
		}
		h := r.eng.Snapshot().HoldoffS
		turn(c, "adjust", 1)
		if r.eng.Snapshot().HoldoffS <= h {
			t.Fatal("Adjust does not turn the value it took")
		}
	}
	take()
	press(t, c, "adjustpush")
	free("let go")
	take()
	r.clk.advance(9 * time.Second)
	turn(c, "adjust", 1) // in use: held on
	r.clk.advance(9 * time.Second)
	if tl := toolText(c); !strings.HasPrefix(tl, "Adjust:Holdoff ") {
		t.Fatalf("let go while in use: %q", tl)
	}
	r.clk.advance(2 * time.Second)
	free("10 s unused")
}

// The S/DIV push on the FFT zooms onto the marker with room for its
// harmonics, names the band shown, and pushed again shows the whole span.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-216
func TestSpectrumZoomsOntoTheMarker(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f3")
	r.show(toneFrame(""))
	whole := c.View().Spec
	if !whole.HasMark || !strings.HasPrefix(whole.Right, "0–") {
		t.Fatalf("no marker or span: %+v", whole)
	}
	press(t, c, "tdivpush")
	s := c.snap()
	if s.zoom <= 1 {
		t.Fatal("the push did not zoom")
	}
	c.amu.Lock()
	span := c.ana.spec.SpanHz
	c.amu.Unlock()
	lo, hi := specBand(span, s.zoom, s.zoomOff)
	if f := whole.MarkHz; !(lo <= f && f <= hi) || hi < 5*f {
		t.Errorf("zoomed to %g..%g Hz: the marker at %g Hz and its harmonics are not in it", lo, hi, f)
	}
	if got := c.View().Spec.Right; got == whole.Right {
		t.Errorf("zoomed, the pane still names the span %q", got)
	}
	press(t, c, "tdivpush")
	if s := c.snap(); s.zoom != 1 || c.View().Spec.Right != whole.Right {
		t.Errorf("the second push left zoom %dx, %q", s.zoom, c.View().Spec.Right)
	}
}

// Position keeps its job, the trigger position or the pan while zoomed,
// with Adjust on a cursor and after a sheet.
// TRLC-LINKS: REQ-DSO-213, REQ-DSO-309
func TestLeavingASheetReturnsPosition(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.show(toneFrame(""))
	press(t, c, "f4", "adjustpush", "adjustpush") // cursors on, Adjust on cursor B
	if tl := toolText(c); !strings.Contains(tl, "Adjust:cursor B push:cursor A Position:trigger position push:centre") {
		t.Fatalf("Adjust is not on cursor B: %q", tl)
	}
	press(t, c, "menu", "menu")
	if tl := toolText(c); !strings.Contains(tl, "Position:trigger position") {
		t.Errorf("after the sheet: %q", tl)
	}
	c.zoomToggle()
	press(t, c, "menu", "menu")
	if tl := toolText(c); !strings.Contains(tl, "Position:zoom position") {
		t.Errorf("after the sheet, zoomed: %q", tl)
	}
}
