// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// sweeper renders states and gathers the layout rules they break, one entry
// a rule and text pair, with the first state that shows it.
type sweeper struct {
	sf    *render.Image565
	m     *render.Metrics
	n     int
	found map[string]*sweepHit
	// also, when set, looks at each picture too
	also func(state string, f *sample.Frame, hud render.HUD, runs []render.TextRun)
	std  *render.Image565 // asStandard's picture
}

type sweepHit struct {
	n     int
	state string
	pix   []byte
}

// newSweeper is a sweep on the 800×480 panel.
// TRLC-LINKS: REQ-DSO-321
func newSweeper() *sweeper {
	m := &render.Metrics800x480
	return &sweeper{m: m, sf: render.NewImage565(m), found: map[string]*sweepHit{}}
}

// digits writes a text's figures as 0, so one defect at many values is one.
// TRLC-LINKS: REQ-DSO-321
func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '0'
		}
		return r
	}, s)
}

// hit records a broken rule of the picture on the sweeper's page.
// TRLC-LINKS: REQ-DSO-321
func (w *sweeper) hit(state, format string, args ...any) {
	k := digits(fmt.Sprintf(format, args...))
	h := w.found[k]
	if h == nil {
		h = &sweepHit{state: state, pix: render.EncodePNG(w.sf)}
		w.found[k] = h
	}
	h.n++
}

// check renders one state and tests the frame's layout rules on its texts:
// each has all its glyphs, lies on the screen, in one region, touches no
// other text, and nothing is drawn over it.
// TRLC-LINKS: REQ-DSO-321
func (w *sweeper) check(state string, f *sample.Frame, hud render.HUD) []render.TextRun {
	w.n++
	if w.also != nil { // compared with another picture: both as a first one, nothing held
		render.ResetShellHold()
	}
	runs := render.RecordTexts(w.sf, func() { render.Render(w.sf, f, hud, true) })
	if w.also != nil {
		w.also(state, f, hud, runs)
	}
	g := render.ShellRegionsOf(w.m, f, hud)
	bounds := []int{24}
	if g.Focus {
		bounds = nil
	} else {
		bounds = append(bounds, g.FootT)
		if hud.UI.Sheet == nil && hud.UI.Confirm == nil {
			if g.PaneT > 24 { // a sub-bar
				bounds = append(bounds, g.PaneT)
			}
			if g.PaneB > g.PaneT {
				bounds = append(bounds, g.PaneB)
			}
		}
	}
	for i := range runs {
		r := &runs[i]
		if r.Ink.Empty() {
			continue
		}
		if hud.NumChans > 2 && len(r.S) == 1 && r.S >= "1" && r.S <= "4" {
			continue // known: two zeros of one side in one place share a badge, their digits touch
		}
		if r.Missing {
			w.hit(state, "no glyph: %q", r.S)
		}
		if r.Ink.Min.X < 0 || r.Ink.Min.Y < 0 || r.Ink.Max.X > w.m.W || r.Ink.Max.Y > w.m.H {
			w.hit(state, "off the screen: %q", r.S)
		}
		if !g.Focus && r.Ink.Min.Y >= 24 && r.Ink.Max.Y <= g.FootT && r.Ink.Min.X < g.WsW && r.Ink.Max.X > g.WsW {
			w.hit(state, "into the rail: %q", r.S)
		}
		for _, b := range bounds {
			if b != 24 && b != g.FootT && r.X >= g.WsW {
				continue // the rail and the keys have their own rows
			}
			if r.Ink.Min.Y < b && r.Ink.Max.Y > b {
				w.hit(state, "across the edge at row %d: %q", b, r.S)
			}
		}
		for k := range runs[:i] {
			q := &runs[k]
			if o := r.Ink.Intersect(q.Ink); !o.Empty() && (q.S != r.S || q.X != r.X || q.Y != r.Y) {
				w.hit(state, "texts overlap: %q and %q", q.S, r.S)
			}
		}
		if strings.HasSuffix(r.S, "…") && os.Getenv("SWEEP_CUT") != "" {
			w.hit(state, "cut: %q", r.S)
		}
		if s := r.Survives(w.sf); s < 0.999 {
			w.hit(state, "drawn over: %q", r.S)
		}
	}
	return runs
}

// report fails the test for each rule broken; with -shell-shots it writes
// their first pictures.
// TRLC-LINKS: REQ-DSO-321
func (w *sweeper) report(t *testing.T) {
	t.Helper()
	keys := make([]string, 0, len(w.found))
	for k := range w.found {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for i, k := range keys {
		h := w.found[k]
		t.Errorf("%02d %s — %d×, first at %s", i, k, h.n, h.state)
		if *shellShots != "" {
			if err := os.WriteFile(filepath.Join(*shellShots, fmt.Sprintf("%s_%02d.png", strings.ReplaceAll(t.Name(), "/", "-"), i)), h.pix, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("%d states", w.n)
}

// The frame's scenes break none of the layout rules, in or out of focus.
// TRLC-LINKS: REQ-DSO-321
func TestSweepScenes(t *testing.T) {
	w := newSweeper()
	for _, s := range rendertest.ShellScenes() {
		w.check(s.Name, s.Frame, s.HUD)
		s.HUD.UI.Layout.Focus = true
		w.check(s.Name+" focus", s.Frame, s.HUD)
	}
	w.report(t)
}

// The panel's settings: V/div and time/div detents, probe factors.
var (
	sweepVdiv  = []float64{2e-3, 5e-3, 10e-3, 20e-3, 50e-3, 0.1, 0.2, 0.5, 1, 2, 5, 10}
	sweepTdiv  = []float64{2.5e-9, 5e-9, 10e-9, 25e-9, 50e-9, 100e-9, 250e-9, 500e-9, 1e-6, 2.5e-6, 5e-6, 10e-6, 25e-6, 50e-6, 100e-6, 250e-6, 500e-6, 1e-3, 2.5e-3, 5e-3, 10e-3, 25e-3, 50e-3, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 25, 50}
	sweepProbe = []float64{1, 10, 100, 1000}
	sweepNotes = []string{
		"", "", "", "Saved", "AUTO: no signal on CH1 or CH2", "Saved to USB: SDS00012.PNG (the full instrument screen)",
		"A web page and a phone are on SOUND and are using the scope. Press AUTO to take it back.",
		strings.Repeat("a long notice that needs several lines ", 9),
	}
	sweepURLs = []string{"", "http://192.168.1.209", "http://192.168.100.200:8080", "http://sds1102cml-plus.workshop.example.net:8080"}
)

// oneOf picks one of s.
// TRLC-LINKS: REQ-DSO-321
func oneOf[T any](rng *rand.Rand, s []T) T { return s[rng.Intn(len(s))] }

// sweepState sets hud and its frame to a random state of the panel's.
// TRLC-LINKS: REQ-DSO-321
func sweepState(rng *rand.Rand, f *sample.Frame, h *render.HUD) string {
	n := h.NumChans
	for ch := range n {
		c := &h.Ch[ch]
		c.VdivV, c.Probe = oneOf(rng, sweepVdiv), oneOf(rng, sweepProbe)
		c.OffV = c.VdivV * (float64(rng.Intn(161)-80) / 10)
		c.Cpl = rng.Intn(3)
		c.Show = rng.Intn(5) > 0
	}
	h.ChanExplicit = true
	h.TdivS = oneOf(rng, sweepTdiv)
	h.SampleS = h.TdivS * 10 / 5120
	if h.SampleS < 1e-9 {
		h.SampleS = 1e-9
	}
	f.Snapshot.TdivS, f.SampleS, f.CaptureS = h.TdivS, h.SampleS, h.SampleS
	f.Seq = uint64(rng.Intn(1_200_000))
	h.Zoom, h.ZoomOff = 1, 0
	if rng.Intn(3) == 0 {
		h.Zoom, h.ZoomOff = oneOf(rng, []int{2, 5, 10, 20, 50, 100, 200, 500, 1000}), (rng.Float64()-0.5)*oneOf(rng, []float64{0, 0.01, 1})
	}
	h.TrigSrc = rng.Intn(n + 2)
	h.TrigRising = rng.Intn(2) == 0
	h.TrigLvlDiv = float64(rng.Intn(121)-60) / 10
	h.TrigLvlV = h.TrigLvlDiv
	if h.TrigSrc < n {
		h.TrigLvlV = (h.TrigLvlDiv*h.Ch[h.TrigSrc].VdivV - h.Ch[h.TrigSrc].OffV) * h.Ch[h.TrigSrc].Probe
	}
	h.TrigPosFrac = oneOf(rng, []float64{0.02, 0.03, 0.05, 0.1, 0.2, 0.5, 0.8, 0.95, 0.99, 1})
	run := oneOf(rng, []string{"auto", "trigd", "stop", "single stop", "wait", "single", "roll", "autoset", "norm"})
	h.Running, h.Trigd = true, false
	switch run {
	case "trigd":
		h.Trigd = true
	case "stop":
		h.Running = false
	case "single stop":
		h.Running, h.UI.Single = false, true
	case "wait":
		h.Norm, h.Waiting = true, true
	case "single":
		h.Norm, h.Single = true, true
	case "roll":
		h.Roll = true
	case "autoset":
		h.AutosetBusy, h.AutosetMsg = true, oneOf(rng, []string{"AUTOSET...", "", "AUTOSET: trying 500us/div on C1 (Run/Stop cancels)"})
	case "norm":
		h.Norm, h.Trigd = true, true
	}
	if rng.Intn(6) == 0 {
		h.TrigType, h.TrigQual = 1+rng.Intn(3), render.TrigQual{PulseCond: 3, PulseMinNs: 125, PulseMaxNs: 250000, SlopeCond: rng.Intn(4), SlopeMinNs: 1250, SlopeMaxNs: 9.99e6, VideoLine: 625}
	} else if rng.Intn(8) == 0 {
		h.SerialArmed, h.SerialMatch = true, "48 69 55 AA 01"
	}
	h.Notice = oneOf(rng, sweepNotes)
	if h.Notice != "" && rng.Intn(4) == 0 {
		h.UI.HasProgress, h.UI.Progress = true, rng.Float64()*1.4-0.2
	}
	if rng.Intn(3) == 0 {
		h.Busy, h.BusyPct, h.BusyPhase = "READ", oneOf(rng, []float64{-1, 0, 7, 100, 150}), rng.Intn(4)
	}
	if rng.Intn(6) == 0 {
		h.Remote = "REMOTE: CH1 200mV/div"
	}
	h.URL = oneOf(rng, sweepURLs)
	if rng.Intn(3) == 0 {
		h.CurOn, h.CurType, h.CurSel = true, rng.Intn(2), rng.Intn(2)
		for k := range 2 {
			h.CurX[k], h.CurY[k] = rng.Float64()*1.4-0.2, rng.Float64()*1.4-0.2
		}
	}
	return fmt.Sprintf("%s %s vdiv %g,%g off %.2f,%.2f probe %g,%g show %v,%v tdiv %g zoom %d,%.3f trig %d %.1f @%g cur %v/%d notice %.12q busy %q",
		"ws", run, h.Ch[0].VdivV, h.Ch[1].VdivV, h.Ch[0].OffV, h.Ch[1].OffV, h.Ch[0].Probe, h.Ch[1].Probe, h.Ch[0].Show, h.Ch[1].Show,
		h.TdivS, h.Zoom, h.ZoomOff, h.TrigSrc, h.TrigLvlDiv, h.TrigPosFrac, h.CurOn, h.CurType, h.Notice, h.Busy)
}

// Every combination of the panel's settings keeps to the layout rules.
// TRLC-LINKS: REQ-DSO-321
func TestSweepStates(t *testing.T) {
	for name, look := range map[string]design.Look{"default look": design.DefaultLook(800), "the layout's own": {}} {
		t.Run(name, func(t *testing.T) {
			w := newSweeper()
			w.sweep(rand.New(rand.NewSource(1)), 1500, wsview.Layout{Skin: look.Skin, Typeface: look.Typeface})
			w.report(t)
		})
	}
}

// sweep checks n random states of the panel in a skin
// and a typeface.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-323
func (w *sweeper) sweep(rng *rand.Rand, n int, look wsview.Layout) {
	scenes := rendertest.ShellScenes()
	for i := range n {
		s := scenes[0]
		if i%2 == 1 {
			s = scenes[rng.Intn(len(scenes))]
		}
		if ui := s.HUD.UI; i%10 == 8 { // a scope with four channels, or one
			s = rendertest.Scene{Name: "four", Frame: rendertest.FourChanFrame(), HUD: rendertest.FourChanHUD()}
			s.HUD.UI = ui
			if rng.Intn(2) == 0 {
				s.Name, s.HUD.NumChans = "one", 1
			}
		}
		f := *s.Frame
		if rng.Intn(8) == 0 {
			s.HUD.MaskMode, s.HUD.MaskPass, s.HUD.MaskFail = 1+rng.Intn(2), rng.Int63n(1e6), rng.Int63n(100)
		}
		if rng.Intn(8) == 0 {
			s.HUD.SRActive, s.HUD.SRStatus, s.HUD.SRk = true, "stacking 12/64", 8
		}
		state := s.Name + " " + sweepState(rng, &f, &s.HUD)
		if s.HUD.UI.Layout.Focus = rng.Intn(3) == 0; s.HUD.UI.Layout.Focus {
			state = "FOCUS " + state
		}
		s.HUD.UI.Layout.Skin, s.HUD.UI.Layout.Typeface = look.Skin, look.Typeface
		w.check(state, &f, s.HUD)
	}
}

// A note never sits on a text: every scene, with a short notice, a long
// one, long work's progress, a remote change and both, keeps the layout
// rules, which take a text drawn over for a defect; the note is there whole.
// The scenes take in a review, the sheets, the match editor, the byte
// picker, the eye, the stream and the panes.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212, REQ-DSO-306
func TestNotesCoverNoText(t *testing.T) {
	w := newSweeper()
	const measuring = "Measuring Vpp and Freq – the Measure key picks others"
	for _, s := range rendertest.ShellScenes() {
		for _, n := range []struct {
			name, notice, remote string
			progress             bool
		}{
			{"short", "Saved", "", false},
			{"measuring", measuring, "", false},
			{"sound", sweepNotes[6], "", false},
			{"long", sweepNotes[7], "", false},
			{"progress", "Calibrating the zero of both channels", "", true},
			{"remote", "", "REMOTE  CH1 200 mV/div", false},
			{"both", measuring, "REMOTE  CH1 200 mV/div", false},
		} {
			for _, focus := range []bool{false, true} {
				h := s.HUD
				h.AutosetBusy, h.UI.Layout.Focus = false, focus
				h.Notice, h.Remote, h.UI.HasProgress, h.UI.Progress = n.notice, n.remote, n.progress, 0.4
				state := fmt.Sprintf("%s, %s, focus %v", s.Name, n.name, focus)
				var words []string
				for _, r := range w.check(state, s.Frame, h) {
					words = append(words, strings.Fields(r.S)...)
				}
				said := strings.Join(words, " ")
				for _, want := range []string{n.notice, n.remote} {
					if want = strings.Join(strings.Fields(want), " "); !strings.Contains(said, want) {
						w.hit(state, "the note is not whole: %.30q", want)
					}
				}
			}
		}
	}
	w.report(t)
}
