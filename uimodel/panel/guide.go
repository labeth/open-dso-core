// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"strings"
	"sync"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The Help guide (the SYS tab, opened by the Help key on its Help row): the
// workspace you are in, the sheets, or the knobs and lamps. Its F-keys are
// these pages, so Help then F1 never runs an action.

// gl is one line of the Help guide.
type gl = wsview.Span

// gT is a guide heading line (amber).
// TRLC-LINKS: REQ-DSO-212
func gT(t string) gl { return gl{Text: t, Col: wsview.Amber} }

// gN is a guide text line.
// TRLC-LINKS: REQ-DSO-212
func gN(t string) gl { return gl{Text: t, Col: wsview.Text} }

// The guide is made of the tables the panel runs on: the workspaces' names
// and views (wsDefs, viewNames), their sheet's tabs (tabOrder), the keys that
// open a tab (keyTabs) and guideKeys, one line for every key the panel has.
// guide_test.go holds it to them, so no line names what does not exist and
// no view, tab or key goes unsaid.

// guideAbout is what each workspace is for.
var guideAbout = [wsview.Count]string{
	"the traces, large", "a serial bus decoded: list, eye, stream, picture; trigger on its bytes",
	"what frequencies are in the signal; frequency response; sound", "readings and their statistics, cursors",
	"the live trace against a master, references and a mask; math",
}

// viewJob is a view's name and what Adjust and its push do there.
type viewJob struct{ view, turn, push string }

// guideJobs are the views of each workspace in the order of its list (or of
// its key again) with Adjust's jobs, in the tool line's words.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func guideJobs(ws wsview.WS) []viewJob {
	two := func(name string, s sv) viewJob {
		s.ui.ws = ws
		a, b := adjustJobs(&s)
		return viewJob{name, a, b}
	}
	spec := func(mode int) viewJob { return two(viewName(mode), sv{viewMode: mode}) }
	cursors := func(name string) viewJob { return two(name+", cursors on", sv{curOn: true}) }
	switch ws { //nolint:exhaustive // COMPARE is below
	case wsview.Scope:
		return []viewJob{
			{viewName(viewYT), jobNone, "take the number set last in a sheet, to turn it here"},
			{viewName(viewXY), "", ""},
			cursors("Either"),
		}
	case wsview.Bus:
		eye := sv{}
		eye.ui.busEye = true
		return []viewJob{{busViews[0], "packet", "pick bytes"}, two(busViews[1], eye), {busViews[2], "what stops it", "transcript"}, {busViews[3], jobNone, ""}}
	case wsview.Spectrum:
		return []viewJob{spec(specViews[0]), spec(specViews[1]), {viewName(specViews[2]), "point", "delta"}, {viewName(specViews[3]), "page", "its action: clear, arm, swap inputs, take a point"}}
	case wsview.Measure:
		return []viewJob{{"Statistics", jobNone, "time cursors"}, {"All values", "", ""}, {"Over " + itoa(wsview.MeasRows) + " readouts", measJobs[2], "time cursors"}, cursors("Either")}
	}
	return []viewJob{{"Compare", "choose a row", "run its action"}}
}

// guideKeys says what each key does with no menu open; keyed by the panel's
// key names, so a test finds a key without a line. The V/DIV and Position
// pushes are said for all channels at once.
var guideKeys = []struct {
	keys []string
	name string
	does string
}{
	{[]string{KeyRunStop}, "Run/Stop", "stop, run again; after Single in the mode set before it"},
	{[]string{KeySingle}, "Single", "wait for one trigger, show it, stop"},
	{[]string{KeyAuto}, "Auto", "fit the scales to the signal; in BUS, find the bus"},
	{[]string{KeyDefaultSetup}, "Default", "factory settings, in SCOPE; press again within 10 s: undo"},
	{[]string{KeyMenu}, "Menu On/Off", "the workspace's sheet; back from any menu"},
	{[]string{KeyDisplay}, "Display", "focus view: the plot alone; again or F1-F5: back; no plot or a menu open: the VIEW tab"},
	{[]string{KeyCh1, KeyCh2, KeyCh3, KeyCh4}, "1, 2", "channel on, off (what still reads it stays sampled)"},
	{[]string{KeyCh1VdivPush, KeyCh2VdivPush, KeyCh3VdivPush, KeyCh4VdivPush}, "V/DIV push", "the channel's tab"},
	{[]string{KeyCh1PosPush, KeyCh2PosPush, KeyCh3PosPush, KeyCh4PosPush}, "Position push", "the channel's offset to 0 V"},
	{[]string{KeyTrigLvlPush, KeySet50}, "Level push, 50%", "trigger level to 50 % of the signal (0 V: TRIG tab)"},
	{[]string{KeyHorizPosPush}, "Horizontal push", "the trigger to the centre (SPECTRUM's Sound: a take to its trigger)"},
	{[]string{KeyTdivPush}, "S/DIV push", "zoom on, off"},
	{[]string{KeyAdjustPush}, ctlAdjustPush, "the view's other job, as its line says"},
	{[]string{KeyForce}, "Force", "trigger once now"},
	{[]string{KeyPrint}, "Print", "save the screen to USB"},
	{[]string{KeyHelp}, "Help", "this guide (SYS tab)"},
}

// guideLine is a guide line of a name and what it does; without a name it
// goes on from the line above.
// TRLC-LINKS: REQ-DSO-212
func guideLine(name, does string) gl {
	if name == "" {
		return gN("  " + does)
	}
	return gN(name + ": " + does)
}

// guideWS is workspace ws's page.
// TRLC-LINKS: REQ-DSO-212
func guideWS(ws wsview.WS, nch int) []gl {
	f := fmt.Sprintf("F%d", ws+1)
	jobs := guideJobs(ws)
	out := []gl{gT(wsview.Names[ws] + " (" + f + "): " + guideAbout[ws])}
	switch {
	case wsHasViewList(ws):
		var l []string
		for i := range 4 {
			l = append(l, fmt.Sprintf("F%d %s", i+1, jobs[i].view))
		}
		out = append(out, guideLine(f+" again", "a list of views: "+strings.Join(l, "  ")), guideLine("", "F5 there: the view's own action, when it has one"))
	case ws == wsview.Compare:
		out = append(out, guideLine(f+" again", "review the master, then F5 starts it; while stacking: cancel"))
	default:
		out = append(out, guideLine(f+" again", jobs[0].view+" / "+jobs[1].view))
	}
	out = append(out, gT("ADJUST: the view's line tells what it does now"))
	for _, j := range jobs {
		switch {
		case j.turn == "" && j.push == "":
			continue
		case j.push == "":
			out = append(out, guideLine(j.view, "turn: "+j.turn))
		default:
			out = append(out, guideLine(j.view, "turn: "+j.turn+"   push: "+j.push))
		}
	}
	order, own := tabOrder(ws, nch)
	var tabs []string
	for _, ti := range order[:own] {
		tabs = append(tabs, sheetTabs[ti].name)
	}
	return append(out,
		gT("ANY WORKSPACE"),
		guideLine("F1-F5", strings.Join(wsview.Names[:], "  ")),
		guideLine("Horizontal", "the trigger position; push: to the centre"),
		guideLine("Menu On/Off", "the settings; first here: "+strings.Join(tabs, " ")),
		guideLine("Next page", "F2 Sheets, F3 Keys"),
	)
}

// guideSheet is the page of the settings sheet: how it works and which key
// opens which tab.
// TRLC-LINKS: REQ-DSO-212
func guideSheet(nch int) []gl {
	out := []gl{
		gT("SETTINGS (Menu On/Off, or a tab's own key; the same key closes)"),
		guideLine("S/DIV", "the next tab"),
		guideLine("Adjust", "the next row; push: edit it"),
		guideLine("F1-F5", "the choice beside the key"),
		guideLine("Horizontal", "changes the row in steps"),
		gT("EDITING A ROW"),
		guideLine("Adjust", "changes it; a number digit by digit, push: the next digit"),
		guideLine("F1 F4 F5", "cancel, factory value, done (in every editor F1 cancels)"),
		gT("TABS AND THEIR KEYS (the workspace's own come first)"),
	}
	for i, t := range sheetTabs {
		if !tabShown(i, nch) {
			continue
		}
		key := t.key
		if t.id == "cmp" {
			key = "Math, Ref"
		}
		title := t.title
		if key != "" {
			title += "  (" + key + ")"
		}
		out = append(out, guideLine(t.name, title))
	}
	return out
}

// guideKeyPage is the page of the keys and lamps.
// TRLC-LINKS: REQ-DSO-212
func guideKeyPage() []gl {
	out := []gl{gT("KEYS AND KNOB PUSHES")}
	for _, k := range guideKeys {
		out = append(out, guideLine(k.name, k.does))
	}
	return append(out,
		gT("LAMPS (the key's function is in use)"),
		guideLine("Run/Stop", "green: running, amber: waiting for a trigger, red: stopped"),
		guideLine("Single  1  2", "armed; channel shown"),
		guideLine("Measure Cursors", "readouts on; cursors on"),
		guideLine("Math  Ref", "a math trace; a reference shown"),
		guideLine("Acquire Display", "not Normal; not Y-T, or persistence"),
		guideLine("Utility Save", "decoding; settings as last saved or recalled"),
	)
}

// guidePages are the guide's pages by channel count (1..maxChans), made
// once: a page is drawn every frame.
var guidePages = sync.OnceValue(func() (p [maxChans + 1][int(wsview.Count) + 2][]gl) {
	for n := 1; n <= maxChans; n++ {
		for ws := range int(wsview.Count) {
			p[n][ws] = guideWS(wsview.WS(ws), n)
		}
		p[n][wsview.Count], p[n][wsview.Count+1] = guideSheet(n), guideKeyPage()
	}
	return p
})

// guidePage is the Help page on show.
// TRLC-LINKS: REQ-DSO-212
func guidePage(s *sv) []wsview.Span {
	page := int(s.ui.ws)
	if s.ui.guide > 0 {
		page = int(wsview.Count) + min(s.ui.guide, 2) - 1
	}
	return guidePages()[min(max(s.nch, 1), maxChans)][page]
}
