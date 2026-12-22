// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// sheetTexts draws the acquisition sheet as edit leaves it and gives its
// texts, one string.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-321
func sheetTexts(t *testing.T, edit func(*wsview.View)) string {
	t.Helper()
	for _, s := range rendertest.ShellScenes() {
		if s.HUD.UI.Sheet == nil || s.HUD.UI.Sheet.Sub != nil || s.HUD.UI.Keys == nil {
			continue
		}
		sh, keys := *s.HUD.UI.Sheet, *s.HUD.UI.Keys
		s.HUD.UI.Sheet, s.HUD.UI.Keys = &sh, &keys
		edit(&s.HUD.UI)
		runs, _, sf := drawnTexts(s.HUD)
		if c := clash(runs, sf); c != "" {
			t.Errorf("%s: %s", s.Name, c)
		}
		var b strings.Builder
		for _, r := range runs {
			b.WriteString(r.S + " ")
		}
		return b.String()
	}
	t.Fatal("no scene with a sheet")
	return ""
}

// The Help page shows every line whole: the longest page has 25 lines of up
// to 77 characters.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-321
func TestHelpPageIsWhole(t *testing.T) {
	got := sheetTexts(t, func(v *wsview.View) {
		v.Sheet.Guide = nil
		for i := range 25 {
			v.Sheet.Guide = append(v.Sheet.Guide, wsview.Span{Text: "The stream decodes the bus in hardware without gaps; leaving the view end" + string(rune('a'+i))})
		}
	})
	for i := range 25 {
		if w := "end" + string(rune('a'+i)) + " "; !strings.Contains(got, w) {
			t.Errorf("line %d's end is not shown", i+1)
		}
	}
}

// A choice beside an F-key with a long name takes two lines.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-321
func TestLongChoicesBesideTheKeys(t *testing.T) {
	names := [5]string{"This workspace", "Knobs, lamps", "Factory reset", "SD card (MBR)", "Largest peak"}
	got := sheetTexts(t, func(v *wsview.View) {
		for i, n := range names {
			v.Keys.Items[i] = wsview.Key{Label: n}
		}
	})
	for _, n := range names {
		for w := range strings.FieldsSeq(n) {
			if !strings.Contains(got, w+" ") {
				t.Errorf("%q: %q is not shown", n, w)
			}
		}
	}
}

// The sheet's status line goes on in a second line rather than being cut.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-321
func TestSheetStatusIsWhole(t *testing.T) {
	got := sheetTexts(t, func(v *wsview.View) {
		v.Sheet.Status = []wsview.Span{{Text: "Decode off. Pick a protocol here, or Auto-detect to find the bus."}}
	})
	if !strings.Contains(got, "bus. ") {
		t.Errorf("the status is cut: %s", got)
	}
}
