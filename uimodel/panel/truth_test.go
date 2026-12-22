// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What the instrument says is so: its instructions lead where they say, one
// fact has one figure, a label names what the key does.

// keyWay is an instruction to a view in a text.
var keyWay = regexp.MustCompile(`F([1-5]) again, then F([1-5])`)

// follow presses the keys text names, as they are on the panel.
// TRLC-LINKS: REQ-DSO-211
func follow(t *testing.T, c *Controller, text string) {
	t.Helper()
	m := keyWay.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no keys named in %q", text)
	}
	for _, k := range m[1:] {
		code, ok := KeyName("f" + k)
		if !ok {
			t.Fatalf("no key F%s", k)
		}
		tapKey(c, code)
	}
}

// Every instruction to a view, followed on the panel from each view of its
// workspace, ends in the view it names; on the touch layout it names a button
// of the bar.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213, REQ-DSO-299
func TestAnInstructionLeadsWhereItSays(t *testing.T) {
	c := newViewRig(t).c
	for _, ws := range []wsview.WS{wsview.Bus, wsview.Spectrum} {
		for from := range 4 {
			for to := range 4 {
				c.switchWS(ws)
				c.showView(from)
				way := viewWay(ws, viewLabel(ws, to))
				if follow(t, c, way); wsViewIndex(c.snap()) != to {
					t.Errorf("%q in %s's %s ends in view %d, not %s", way, wsview.Names[ws], viewLabel(ws, from), wsViewIndex(c.snap()), viewLabel(ws, to))
				}
				if got := touchWords.Replace("press " + way + "."); got != "press the button "+wsViewLabels[ws][to]+"." {
					t.Errorf("for a finger: %q", got)
				}
			}
		}
	}
}

// A scope without Stream or SOUND says which keys lead to what it has: the
// text the view shows, followed, ends there.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-313
func TestTheUnavailableViewsWayOut(t *testing.T) {
	r := dlRig(t)
	c := r.c
	c.switchWS(wsview.Bus)
	c.showView(2)
	if follow(t, c, viewText(c.View())); c.View().Bus == nil || c.View().Bus.Stream || !busPackets(&c.snap().ui) {
		t.Errorf("Stream's instruction ends in %s", busViewName(&c.snap().ui))
	}
	c.showView(1)
	r.show(uartFrame([]string{"Hi"}, 115200, 0, 200e-9, 20000)) // no decoder is on
	if follow(t, c, c.View().Eye.Why); !busPackets(&c.snap().ui) {
		t.Errorf("the eye's instruction ends in %s", busViewName(&c.snap().ui))
	}
	c.switchWS(wsview.Spectrum)
	c.showView(3)
	if follow(t, c, c.View().Sound.Tip); c.snap().viewMode != viewFFT {
		t.Errorf("Sound's instruction ends in %s", viewName(c.snap().viewMode))
	}
}

// The eye's UI in samples, the interval in its note and the rate the head
// takes from it are of one record, whatever share of its samples was folded.
// TRLC-LINKS: REQ-DSO-215
func TestTheEyesFiguresAreOfOneRecord(t *testing.T) {
	for _, tc := range []struct {
		sampleS float64
		n       int
		stride  int
		note    string
	}{
		{2e-9, 600000, 16, "(1 in 16, dt 32ns)"}, // a raw record at 500 MS/s
		{200e-9, 20000, 1, "between samples (dt 200ns)"},
	} {
		r := newViewRig(t)
		c := r.c
		const baud = 115200
		c.switchWS(wsview.Bus)
		c.mu.Lock()
		c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, baud, 0
		c.mu.Unlock()
		c.showView(1)
		for range 3 {
			r.show(uartFrame([]string{"Hello"}, baud, 0, tc.sampleS, tc.n))
		}
		e := c.View().Eye
		if e == nil || e.Why != "" {
			t.Fatalf("no eye at %g s: %+v", tc.sampleS, e)
		}
		if e.SampleS != tc.sampleS {
			t.Errorf("the head's interval %g, the record's %g", e.SampleS, tc.sampleS)
		}
		_, figure, _ := strings.Cut(e.Figures[0][1][1], " ")
		n, err := strconv.ParseFloat(strings.TrimSuffix(figure, " samples"), 64)
		if want := 1.0 / baud / tc.sampleS; err != nil || math.Abs(n/want-1) > 0.01 {
			t.Errorf("the UI is %q, want %.1f samples of the record's", e.Figures[0][1][1], want)
		}
		if got := eyeBoundsNote(tc.sampleS, tc.stride); !strings.Contains(got, tc.note) {
			t.Errorf("the note %q", got)
		}
		if e.Warn == "" && !strings.Contains(e.Note, tc.note) {
			t.Errorf("the eye's note %q, want %q", e.Note, tc.note)
		}
	}
}

// The master's row says what its push does while a master is stacked, and
// the push does it.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-213
func TestThePushCancelsAStack(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	r.eng.set(func(st *instrument.Stats) { st.AvgCount = 4 })
	press(t, c, "f5")
	for range 8 {
		r.show(toneFrame(""))
	}
	press(t, c, "f5", "f5") // the review, then its Start
	if v := c.View().Cmp; c.stack == nil || v.Rows[cmpMaster].Action != "push: cancel stack" || v.Again != "F5 again: cancel stack" {
		t.Fatalf("stacking %v, the row %+v, again %q", c.stack != nil, v.Rows[cmpMaster], v.Again)
	}
	press(t, c, "adjustpush")
	if st := r.eng.Snapshot(); c.stack != nil || st.AcqMode == engine.AcqAverage || st.AvgCount != 4 {
		t.Fatalf("after the push: stacking %v, acquisition %d, averages %d", c.stack != nil, st.AcqMode, st.AvgCount)
	}
}

// No formatter writes a sign before a zero, whatever its digits and its
// surface.
// TRLC-LINKS: REQ-DSO-311
func TestNoReadingIsANegativeZero(t *testing.T) {
	bad := regexp.MustCompile(`(^|[^+])[-−]0+(\.0*)?($|[^0-9.])`) // "+-" is ±
	for _, v := range []float64{math.Copysign(0, -1), -1e-13, -4e-4, -0.004, -0.04, -0.4, -0.5, -0.049999, -0.00499} {
		for _, tx := range []texts{{frame: true}, {frame: false}} {
			for name, s := range map[string]string{
				"q": tx.q(v, "V"), "q Hz": tx.q(v, "Hz"), "dq": tx.dq(v, "V"), "dq Hz": tx.dq(v, "Hz"), "dB": tx.dB(v, "dBV"), "deg": tx.deg(v),
				"si": si(v, "V"), "si5": si5(v, "bit/s"), "sgnSI": sgnSI(v, "V"), "sgnQty": sgnQty(v, "Hz", 3), "g3": g3(v), "fmtPct": fmtPct(v),
				"fixed 0": fixed(v, 0), "fixed 1": fixed(v, 1), "fixed 2": fixed(v, 2), "signed": signed(v, 2), "dbText": dbText(v, "dbv"),
				"harmonics": spansText(soundHarmLines(zeroSound(v))), "modulation": spansText(soundModLines(zeroSound(v))),
			} {
				if bad.MatchString(s) {
					t.Errorf("%s(%g) = %q", name, v, s)
				}
			}
		}
	}
}

// spansText is the lines' texts, one after another.
// TRLC-LINKS: REQ-DSO-273
func spansText(l []wsview.Span) string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text + "\n")
	}
	return b.String()
}

// zeroSound is a sound service whose tone's levels are all v dB.
// TRLC-LINKS: REQ-DSO-270, REQ-DSO-269
func zeroSound(v float64) *soundSvc {
	ss := &soundSvc{}
	ss.harm.OK, ss.harm.F0, ss.harm.EvenOdd, ss.harm.THDPct = true, 440, v, 1
	for i := range ss.harm.H {
		ss.harm.H[i].DBV, ss.harm.H[i].RelDB, ss.harm.H[i].Found = v, v, true
	}
	ss.harm.Hum.Found, ss.harm.Hum.MainHz, ss.harm.Hum.DBV = true, 50, v
	ss.mod.OK, ss.mod.HasAM, ss.mod.AMDB = true, true, v
	return ss
}

// No line of a sheet's side ends between a value and its unit or inside a
// match, at any width that holds them.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-311
func TestTheSideKeepsAValueWhole(t *testing.T) {
	const s = "The floor is at -71 dBV here, match 55 AA 0F then, over 64 captures of 500 µs each"
	for n := 12; n < 90; n++ {
		lines := wrapText(s, n)
		if strings.Join(lines, " ") != s {
			t.Fatalf("%d wide: %q", n, lines)
		}
		at := 0
		for _, l := range lines[:len(lines)-1] {
			if at += len(l); !uimodel.Breakable(s, at) {
				t.Errorf("%d wide: a line ends in %q", n, l)
			}
			at++
		}
	}
}
