// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// takenWith is a tone on two channels at settings st, as a record taken at
// 1/k of the V/div, up codes higher and behind 1/probe of the probe factor.
// wide states it in 14-bit words, as the touch scope does.
// TRLC-LINKS: REQ-DSO-015
func takenWith(st []hal.Channel, k, up int, probe float64, wide bool) *sample.Frame {
	f := toneFrame("")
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
		".Scale.PerCode":    nil,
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
				t.Errorf("%s uses %s: read codes with codeScale or placed", name, call)
			}
		}
	}
}

// A record held while its V/div, position or probe factor is changed says and
// shows on both layouts, in every workspace, what the record read again with
// the settings of now does: the panes, the tables, cursors, maths, spectrum, a
// reference stored of it. Whoever reads its codes past codeScale and placed is
// found here. (The F-key scopes read a held record at the V/div of now.)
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
		hud := r.c.HUD(4)
		hud.SampleS = f.SampleS
		render.ResetShellHold()
		render.Render(sf, r.f, hud)
		v := r.draw()
		for i := range v.Channels { // these say how the record was taken
			v.Channels[i].Used, v.Channels[i].Probed = 0, 0
		}
		// each reader's own figures, on screen or not
		view, a, sv := r.c.view8.Of(r.f), &anaState{}, r.c.snap()
		cur, _ := cursorTraceVolts(view, sv)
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
		return shown{small: slices.Clone(render.EncodePNG(sf)), words: said(v.Memory, v.Channels, v.Extra, v.Lines, v.Marks, v.Measure, v.FFT) + readers}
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
						i := 0
						for i < min(len(a), len(b)) && a[i] == b[i] {
							i++
						}
						t.Errorf("%s: it says\n%.240s\nwant\n%.240s", where, a[max(i-120, 0):], b[max(i-120, 0):])
					}
				}
			})
		}
	}
}
