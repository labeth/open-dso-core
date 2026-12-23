// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SceneTexts gives view v of a picture made without a panel (the renderer's
// scenes) the texts the panel writes in that state, from the panel's own
// tables: what the workspace's key does again, the master's push while it is
// stacked, the rail's label, a stream's controls, the byte picker's lines and
// the Level row's help. So the pictures show the words the instrument shows.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func SceneTexts(v *wsview.View) {
	switch again := againText(nil, v.WS, ""); {
	case v.Eye != nil:
		v.Eye.Again = again
	case v.Bus != nil:
		v.Bus.Again = again
		if v.Bus.Off {
			sceneStream(v.Bus)
		}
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
	if v.RailNote != nil {
		v.RailNote.Text = "again: " + wsDefs[v.RailNote.WS].cycle
	}
	if v.Picker != nil {
		v.Picker.Lines = pickLines()
	}
	if sh := v.Sheet; sh != nil {
		if sh.Sub != nil {
			sh.Sub.Lines = sheetPickLines("55 AA")
			sh.Side = pickSide()
		}
		sceneSide(&sh.Side)
	}
	if v.Layout.Touch {
		touchWording(v)
	}
}

// sceneStream gives a running stream's pane its controls: what stops it, the
// knobs' and Run/Stop's jobs, under the state and the counts it has. The
// scene's transcript is scrolled back, which is Adjust's second job.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-213
func sceneStream(b *wsview.BusPane) {
	s := &sv{decProto: framecalc.ProtoUART, decMode: decModeStream, hasStream: true}
	s.ui.ws, s.ui.busStream, s.ui.adj2 = wsview.Bus, true, true
	b.Right = "stops " + streamStopText(s.decTrig, s.decValue)
	b.Tool = append(toolLine(s, adjustSegs(s)...), wsview.Seg{Key: "Run/Stop", Job: jobStop})
	b.Msg = append(b.Msg[:min(2, len(b.Msg)):2], wsview.Span{Text: streamStopLine, Col: wsview.Dim}, wsview.Span{Text: streamAdjustLine, Col: wsview.Dim})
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
