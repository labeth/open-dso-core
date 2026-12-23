// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SceneTexts gives view v of a picture made without a panel (the renderer's
// scenes) the texts the panel writes in that state, from the panel's own
// tables: what the workspace's key does again, the master's push while it is
// stacked, the byte picker's lines and the Level row's help. So the pictures
// show the words the instrument shows.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func SceneTexts(v *wsview.View) {
	switch again := againText(nil, v.WS, ""); {
	case v.Eye != nil:
		v.Eye.Again = again
	case v.Bus != nil:
		v.Bus.Again = again
	case v.Sound != nil:
		v.Sound.Again = again
	case v.Spec != nil:
		v.Spec.Again = again
	case v.Cmp != nil:
		for i := range v.Cmp.Rows {
			if r := &v.Cmp.Rows[i]; r.Bar {
				r.Action, v.Cmp.Again = pushCancelStack, join(wsKeys[wsview.Compare], " again: ", labelCancelStack)
			}
		}
	}
	if v.Picker != nil {
		v.Picker.Lines = pickLines()
	}
	if sh := v.Sheet; sh != nil {
		if sh.Sub != nil {
			sh.Sub.Lines = sheetPickLines("55 AA")
		}
		sceneSide(&sh.Side)
	}
	if v.Layout.Touch {
		touchWording(v)
	}
}

// sceneSide gives the Level row's side panel the row's help and knob line,
// round the range it has.
// TRLC-LINKS: REQ-DSO-212
func sceneSide(sd *wsview.Side) {
	r := rowByID["trig.level"]
	if sd.Label != r.label {
		return
	}
	var out []wsview.Span
	for _, l := range wrapText(r.help, sideCols) {
		out = append(out, wsview.Span{Text: l, Col: wsview.Dim})
	}
	for _, l := range sd.Lines {
		if strings.HasPrefix(l.Text, "Range ") {
			out = append(out, l)
		}
	}
	for _, l := range wrapText(r.knob, sideCols) {
		out = append(out, wsview.Span{Text: l, Col: wsview.Text})
	}
	sd.Lines = out
}
