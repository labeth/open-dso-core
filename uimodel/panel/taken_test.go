// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// takenWith is a tone on two channels at settings st, as a record taken at
// 1/k of the V/div, up codes higher and behind 1/probe of the probe factor.
// wide states it in 14-bit words, as the touch scope does.
// TRLC-LINKS: REQ-DSO-015
func takenWith(st []hal.Channel, k, up int, probe float64, wide bool) *sample.Frame {
	return takenAs(toneFrame(""), st, k, up, probe, wide)
}

// takenAs is takenWith of f's codes.
// TRLC-LINKS: REQ-DSO-015
func takenAs(f *sample.Frame, st []hal.Channel, k, up int, probe float64, wide bool) *sample.Frame {
	f.ContentID = rigContent.Add(1)
	f.Content = sample.RawFullRate
	for i := range f.Traces {
		t, c := &f.Traces[i], st[i]
		vpc := c.VoltsDiv / 25 / float64(k) / probe
		t.Format, t.CodesPerDiv, t.Probe = sample.Format8, 25, c.Probe/probe
		t.Scale = sample.Scale{Zero: 128, PerCode: vpc, OffsetV: c.OffsetV/probe + float64(up)*vpc}
		for j, v := range t.Codes8 {
			t.Codes8[j] = uint8(128 + (int(v)-128)/2*k + up)
		}
		if wide {
			t.Format = sample.CodeFormat{Bits: 14, Storage: sample.U16, Shift: 2, Max: 0xFFFC, Mid: 0x8000}
			t.Codes16 = make([]uint16, len(t.Codes8))
			for j, v := range t.Codes8 {
				t.Codes16[j] = uint16(v) << 8
			}
			t.Codes8, t.CodesPerDiv = nil, 25*256
			t.Scale.Zero, t.Scale.PerCode = 0x8000, vpc/256
		}
	}
	return f
}

// longNumber is a number with more digits than a reading shows.
var longNumber = regexp.MustCompile(`-?\d+\.\d{5,}(e[-+]\d+)?`)

// said is v in words, its numbers to six digits.
// TRLC-LINKS: REQ-DSO-015
func said(v ...any) string {
	return longNumber.ReplaceAllStringFunc(fmt.Sprintf("%+v", v), func(s string) string {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return s
		}
		if math.Abs(x) < 1e-9 { // rounding
			x = 0
		}
		return strconv.FormatFloat(x, 'g', 6, 64)
	})
}

// The primitives of the settings of now stay behind codeScale and placed: a new
// reader of codes that uses them itself would read a held record wrong.
// TRLC-LINKS: REQ-DSO-015
func TestCodesAreReadThroughCodeScale(t *testing.T) {
	may := map[string][]string{
		"voltsPerCodeAt(":   {"taken.go", "ws_frame.go"},
		"voltsPerCode(":     {"ws_frame.go", "ws_view.go"}, // the eye's threshold, on displayCodes
		"frameCodesPerDiv(": {"taken.go", "ws_frame.go", "hd_values.go"},
		".Scale.PerCode":    {"superres.go"}, // compares two frames' scales
		// coupled and all: a reader of volts goes through tipVolts or measureCh
		"codeScale(": {"taken.go", "ws_frame.go", "hd_values.go", "ws_spectrum.go"},
		// and a place on the screen through drawnOffset
		"s.offV[ch]*s.probe[ch]": {"taken.go", "ws_view.go"},
	}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 50 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for call, ok := range may {
			if bytes.Contains(src, []byte(call)) && !slices.Contains(ok, name) {
				t.Errorf("%s uses %s: read codes with tipVolts, codeScale or placed, and places with drawnOffset", name, call)
			}
		}
	}
}

// A record held while its V/div, position or probe factor is changed says and
// shows on both layouts, in every workspace, what the record read again with
// the settings of now does: the panes, the tables, cursors, maths, spectrum, a
// reference stored of it. Whoever reads its codes past codeScale and placed is
// found here.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-216, REQ-DSO-217, REQ-DSO-403
func TestEveryReaderTakesTheRecordsScale(t *testing.T) {
	type shown struct {
		small []byte
		words string
	}
	show := func(t *testing.T, ws wsview.WS, k, up int, probe float64, wide bool) shown {
		t.Helper()
		r := newHDHand(t)
		for ch := range 2 {
			r.c.fe.SetProbe(ch, 10)
		}
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		must(r.c.setOffsetTip(0, 1.2)) // three codes: maths lands on no half code
		r.key(KeyRunStop)
		r.c.switchWS(ws)
		r.c.mu.Lock()
		r.c.curOn, r.c.mathMode = true, 1
		r.c.mu.Unlock()
		f := takenWith(r.m.State().Channels, k, up, probe, wide)
		f.Snapshot.TdivS = r.c.snap().st.TdivSet()
		r.show(f)
		must(r.c.storeRef(0))
		r.show(f)
		sf := render.NewImage565(&render.Metrics800x480)
		hud := r.keyHUD()
		hud.SampleS = f.SampleS
		if p := hud.UI.Cmp; p != nil { // a reference says what it was stored at
			for i := range p.Rows {
				p.Rows[i].Info = storedAt.ReplaceAllString(p.Rows[i].Info, "")
			}
		}
		render.ResetShellHold()
		render.Render(sf, r.f, hud)
		v := r.draw()
		for i := range v.Channels { // these say how the record was taken
			v.Channels[i].Used, v.Channels[i].Probed = 0, 0
		}
		// each reader's own figures, on screen or not
		view, a, sv := r.c.view8.Of(r.f), &anaState{}, r.c.snap()
		cur, _, _ := cursorTraceVolts(view, sv)
		measVals(a, sv, view, [maxChans]bool{true, true})
		r.c.specFrame(a, sv, view)
		r.c.refDiffFrame(a, sv, view)
		low, high := make([]float64, 64), make([]float64, 64)
		screenExtremes(view, sv, 0, low, high)
		readers := said(cur, a.allVals, slices.Max(a.specDBV), a.refDiff, low, high, screenPoints(view, sv, 0), displayCodes(a, view, sv, 0, 0, 200, 97))
		h := hdFill{c: r.c, s: sv, u: &HDState{Frame: r.f}, v: &touchui.View{}, f: view, g: hdFrameGeom(view)}
		x, _, ok := h.crossings(0, -5, 5)
		if !ok {
			t.Fatal("no crossings")
		}
		readers += said(h.codeLevel(0, float64(x.sig[0])), h.codeLevel(0, x.low), h.codeLevel(0, x.high))
		return shown{small: slices.Clone(render.EncodePNG(sf)), words: panes(hud.UI) + said(v.Memory, v.Channels, v.Extra, v.Lines, v.Marks, v.Measure, v.FFT) + readers}
	}
	for _, wide := range []bool{false, true} {
		for _, ws := range []wsview.WS{wsview.Scope, wsview.Spectrum, wsview.Measure, wsview.Compare} {
			t.Run(fmt.Sprintf("%v/wide %v", ws, wide), func(t *testing.T) {
				want := show(t, ws, 1, 0, 1, wide)
				for _, tc := range []struct {
					k, up int
					probe float64
				}{{2, 0, 1}, {1, 8, 1}, {1, 0, 10}, {2, -6, 10}} {
					got := show(t, ws, tc.k, tc.up, tc.probe, wide)
					where := fmt.Sprintf("taken at 1/%d of the V/div, %d codes up, behind 1/%g of the probe", tc.k, tc.up, tc.probe)
					if !bytes.Equal(got.small, want.small) {
						t.Errorf("%s: another picture on the F-key layout", where)
					}
					if a, b := got.words, want.words; a != b {
						t.Errorf("%s: %s", where, wordsApart(a, b))
					}
				}
			})
		}
	}
}

// BUS and its eye say and draw of a held record, once the V/div or the position
// is turned, what they do of the record read again with those settings: the
// packets, the threshold, the folded eye and its figures in volts.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-214, REQ-DSO-215
func TestBusAndEyeTakeTheRecordsScale(t *testing.T) {
	show := func(t *testing.T, eye, held bool, vdiv, pos float64) (small []byte, words string) {
		t.Helper()
		r := newHDHand(t)
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		set := func(vdiv, pos float64) {
			t.Helper()
			must(r.c.fe.SetVdivV(0, vdiv))
			must(r.c.setOffsetTip(0, pos))
		}
		r.c.mu.Lock()
		r.c.decProto, r.c.decBaud, r.c.decChA, r.c.decChB = framecalc.ProtoUART, 9600, 0, 1
		r.c.mu.Unlock()
		r.key(KeyRunStop)
		r.c.switchWS(wsview.Bus)
		r.c.mu.Lock()
		r.c.ui.busEye = eye
		r.c.mu.Unlock()
		// taken at 1 V/div, centred; read again, its codes are those of now
		set(1, 0)
		f := takenAs(uartFrame([]string{"HELLO", "WORLD"}, 9600, 1e-3, 1e-6, 20000), r.m.State().Channels, 2, 0, 1, false)
		c1 := &f.Traces[0]
		c1.Scale.PerCode *= 2 // the settings of now
		if !held {
			vpc := vdiv / 25
			for i, v := range c1.Codes8 {
				c1.Codes8[i] = uint8(math.Round(128 + ((float64(v)-128)/25+pos)/vpc))
			}
			c1.Scale = sample.Scale{Zero: 128, PerCode: vpc, OffsetV: pos}
			set(vdiv, pos)
			f.Seq++ // the held one is shown twice
		}
		f.Snapshot.TdivS = r.c.snap().st.TdivSet()
		r.show(f)
		if held {
			r.keyHUD()
			set(vdiv, pos)
			r.show(r.f)
		}
		hud := r.keyHUD()
		hud.SampleS = f.SampleS
		sf := render.NewImage565(&render.Metrics800x480)
		render.ResetShellHold()
		render.Render(sf, r.f, hud)
		v := hud.UI
		if eye {
			if v.Eye == nil || v.Eye.Why != "" {
				t.Fatalf("no eye: %+v", v.Eye)
			}
			words = said(v.Eye.Figures)
		} else {
			if v.Bus == nil || len(v.Bus.Lines) == 0 {
				t.Fatalf("no packets %+v", v.Bus)
			}
			v.Bus.MarksGen = 0 // counts
			words = said(*v.Bus, r.draw().Bus)
		}
		return slices.Clone(render.EncodePNG(sf)), words
	}
	for _, eye := range []bool{false, true} {
		for _, tc := range []struct{ vdiv, pos float64 }{{2, 0}, {1, -.4}, {2, .8}} {
			t.Run(fmt.Sprintf("eye %v/%g V, %g V up", eye, tc.vdiv, tc.pos), func(t *testing.T) {
				small, words := show(t, eye, true, tc.vdiv, tc.pos)
				again, want := show(t, eye, false, tc.vdiv, tc.pos)
				if words != want {
					t.Error(wordsApart(words, want))
				}
				if !bytes.Equal(small, again) {
					t.Error("held it is another picture")
				}
			})
		}
	}
}

// keyHUD is the display's input for the F-key layout, workspace pane and all:
// the touch layout has none of those.
// TRLC-LINKS: REQ-DSO-211
func (r *hdHand) keyHUD() render.HUD {
	h := r.c.hd.Load()
	r.c.hd.Store(nil)
	defer r.c.hd.Store(h)
	return r.c.HUD(4)
}

// panes is what v's workspace panes say.
// TRLC-LINKS: REQ-DSO-211
func panes(v wsview.View) string {
	var out strings.Builder
	for _, p := range []any{v.Scope, v.Spec, v.Meas, v.Cmp} {
		if e := reflect.ValueOf(p); !e.IsNil() {
			out.WriteString(said(e.Elem().Interface()))
		}
	}
	return out.String()
}

// storedAt is a reference's note of the V/div it was stored at.
var storedAt = regexp.MustCompile(` \(stored at [^)]*\)`)

// wordsApart shows where got leaves want.
// TRLC-LINKS: REQ-DSO-015
func wordsApart(got, want string) string {
	i := 0
	for i < min(len(got), len(want)) && got[i] == want[i] {
		i++
	}
	i = max(i-120, 0)
	return fmt.Sprintf("it says\n%.240s\nwant\n%.240s", got[i:], want[i:])
}

// The mask's band lies on a held record's trace once the V/div, the position or
// the probe factor is changed, as it does on the record read again.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-403, REQ-DSO-404
func TestMaskBandStaysOnAHeldRecord(t *testing.T) {
	band := func(k, up int, probe float64) string {
		r := newHDHand(t)
		r.key(KeyRunStop)
		r.key("f5")
		f := takenWith(r.m.State().Channels, k, up, probe, false)
		f.Snapshot.TdivS = r.c.snap().st.TdivSet()
		m := engine.MaskFromFrame(f, 0, r.pos(), 0, 0, 10)
		if m == nil {
			t.Fatal("no mask")
		}
		r.engineMask().SetMask(m)
		r.engineMask().SetMaskMode(engine.MaskTest)
		r.show(f)
		low, high := slices.Min(r.v.Mask.Low[10:len(r.v.Mask.Low)-10]), slices.Max(r.v.Mask.High[10:len(r.v.Mask.High)-10])
		return fmt.Sprintf("%.3f %.3f", low, high)
	}
	want := band(1, 0, 1)
	for _, tc := range []struct {
		k, up int
		probe float64
	}{{2, 0, 1}, {1, 8, 1}, {1, 0, 10}, {2, -6, 10}} {
		if got := band(tc.k, tc.up, tc.probe); got != want {
			t.Errorf("taken at 1/%d of the V/div, %d codes up, behind 1/%g of the probe: the band is %s divisions, want %s", tc.k, tc.up, tc.probe, got, want)
		}
	}
}

// A capture at another V/div or position ends a super-res stack, whose codes it
// would be averaged with; the same settings, a channel switched off and an AC
// channel's mean do not.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-015
func TestAnotherScaleEndsTheStack(t *testing.T) {
	st := superres.New(32, 8)
	lane := sample.Trace{Scale: sample.Scale{Zero: 128, PerCode: .04, OffsetV: .2}, Probe: 1}
	seed := [2]sample.Trace{lane, lane}
	for name, x := range map[string]struct {
		edit func(tr *sample.Trace)
		ends bool
	}{
		"the same":     {func(*sample.Trace) {}, false},
		"V/div":        {func(tr *sample.Trace) { tr.Scale.PerCode = .08 }, true},
		"position":     {func(tr *sample.Trace) { tr.Scale.OffsetV = .3 }, true},
		"probe":        {func(tr *sample.Trace) { tr.Probe = 10 }, true},
		"another mean": {func(tr *sample.Trace) { tr.Scale.Zero = 131 }, false},
		"off":          {func(tr *sample.Trace) { *tr = sample.Trace{Unread: true} }, false},
	} {
		for i := range 2 {
			fr := srFrame{taken: seed}
			x.edit(&fr.taken[i])
			if why := srFrameChange(st, fr, 0, seed); why != "" != x.ends {
				t.Errorf("lane %d, %s: %q", i, name, why)
			}
		}
	}
}
