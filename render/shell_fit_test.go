// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// sceneTexts are the texts of the design scene name, edited, in a typeface.
// TRLC-LINKS: REQ-DSO-021
func sceneTexts(t *testing.T, name string, face int, edit func(h *render.HUD)) []string {
	t.Helper()
	for _, sc := range rendertest.ShellScenes() {
		if sc.Name != name {
			continue
		}
		render.ResetShellHold()
		h := sc.HUD
		h.UI.Layout.Typeface = face
		edit(&h)
		sf := render.NewImage565(&render.Metrics800x480)
		var out []string
		for _, r := range render.RecordTexts(sf, func() { render.Render(sf, sc.Frame, h) }) {
			out = append(out, r.S)
		}
		return out
	}
	t.Fatalf("no scene %q", name)
	return nil
}

// What BUS says of its packets, and of the records its pictures are read
// from, stands whole in every typeface: "14 packets, reading sampled rec..."
// was cut.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-021
func TestBusCaptionFits(t *testing.T) {
	for face, tf := range design.Typefaces {
		for _, reads := range []string{"sampled records", "full records"} {
			const caption = "128 packets, cut"
			got := sceneTexts(t, "shell_ws_bus_packets", face, func(h *render.HUD) {
				b := *h.UI.Bus
				b.Caption, b.CapCol = caption, wsview.Text
				b.Facts = []wsview.Fact{
					{Name: "SPI", Value: "CH2 · CH1"},
					{Name: "Decodes", Value: reads},
					{Name: "Mode", Value: "0"},
					{Name: "Packet 01", Value: "8 bytes"},
					{Name: "Start", Value: "−206 µs", Col: wsview.Amber},
				}
				h.UI.Bus = &b
			})
			for _, want := range []string{caption, "Decodes", reads, "−206 µs"} {
				if !slices.Contains(got, want) {
					t.Errorf("%s: %q is not whole in %q", tf.Name, want, got)
				}
			}
		}
	}
}

// The waterfall's caption breaks between its facts, in every typeface.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-311
func TestWaterfallCaptionBreaksBetweenFacts(t *testing.T) {
	for face, tf := range design.Typefaces {
		got := sceneTexts(t, "shell_ws_spectrum", face, func(h *render.HUD) {
			s := *h.UI.Spec
			s.Caption, s.CapCol = "CH1 · Hann · RBW 2.86 kHz · rows 11.4 kHz · floor −49 dBV", wsview.Text
			h.UI.Spec = &s
		})
		all := strings.Join(got, "|")
		for _, fact := range []string{"Hann", "RBW 2.86 kHz", "rows 11.4 kHz", "floor −49 dBV"} {
			if !strings.Contains(all, fact) {
				t.Errorf("%s: %q is broken in %q", tf.Name, fact, got)
			}
		}
	}
}

// A notice names a workspace as its key does.
// TRLC-LINKS: REQ-DSO-211
func TestNoticesNameWorkspacesAlike(t *testing.T) {
	for in, want := range map[string]string{
		"MEASURE: All values":            "Measure: All values",
		"SCOPE: X-Y":                     "Scope: X-Y",
		"BUS Stream is unavailable: no":  "Bus Stream is unavailable: no",
		"Default Setup: settings, SCOPE": "Default Setup: settings, Scope",
		"SUBBUS and BUSES stay":          "SUBBUS and BUSES stay",
	} {
		got := sceneTexts(t, "shell_ws_bus_packets", 0, func(h *render.HUD) { h.UI.RailNote, h.Notice = nil, in })
		if !strings.Contains(strings.Join(got, " "), want) {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// The stream's list says how many older lines are gone, once any are.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestStreamListSaysWhatIsGone(t *testing.T) {
	for gone, want := range map[int]string{0: "of 16384", 2310: "of 16384 held, 2310 older are gone"} {
		got := strings.Join(sceneTexts(t, "shell_ws_bus_packets", 0, func(h *render.HUD) {
			h.StreamOn, h.StreamList = true, true
			h.Stream.State = streamwire.Streaming
			h.StreamPage = streamwire.Page{Header: "t ms  hex  text", Lines: []string{"-0.2411  48 69 20"}, Top: 40, Total: 16384, Gone: gone, TriggerLine: -1}
		}), " ")
		if !strings.Contains(got, want) || gone == 0 && strings.Contains(got, "gone") {
			t.Errorf("%d gone: %q, want %q in it", gone, got, want)
		}
	}
}

// A stopped stream's lines over the record are in the frame's own type.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-021
func TestStoppedStreamStripIsInTheFramesType(t *testing.T) {
	got := sceneTexts(t, "shell_ws_bus_packets", 0, func(h *render.HUD) {
		h.StreamOn, h.StreamList = true, false
		h.Stream.State = streamwire.Stopped
		h.StreamPage.Header, h.StreamPage.Lines = "t ms  hex  text", []string{"-0.2411  48 69 20", "+0.1814  55 AA"}
		h.StreamPage.TriggerLine = 0
	})
	for _, want := range []string{"t ms  hex  text", "-0.2411  48 69 20", "+0.1814  55 AA", "Zoom shows the list"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q is not among the frame's texts %q", want, got)
		}
	}
}
