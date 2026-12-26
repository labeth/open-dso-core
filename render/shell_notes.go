// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"sync"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The frame's notes: a notice (what a key did, long work with its progress)
// and a remote change. A note never sits on something to be read. A short
// notice goes into the sub-bar or the plot's status row (drawShellSub). Any
// other is a box over the traces, under the T badge, while the plot has the
// room; over a sheet, a review, the match editor or a view that fills the
// canvas with its own texts, the notes get rows of their own: those of the
// foot under a sheet, whose hints give way for the note's time, or a strip
// over the foot, the view laid out above it.

const (
	shNoteLine = 16 // a note's line in the strip
	shNoteBarW = 160
	shNoteBoxW = 560
)

// noteLines is the most lines a notice takes.
const noteLines = 6

// shellNote is the notice to show outside the head: none while the head
// says AUTO is at work.
// TRLC-LINKS: REQ-DSO-021
func shellNote(hud HUD, focus bool) string {
	if hud.AutosetBusy && !focus {
		return ""
	}
	if n := hud.UI.RailNote; n != nil && hud.Notice == "" {
		if s := railText.of(n); s != "" {
			return shText(s)
		}
	}
	return noticeText.of(hud.Notice)
}

// noticeText keeps the last notice as the frame writes it.
var noticeText noticeTexts

type noticeTexts struct {
	mu         sync.Mutex
	from, text string
}

// of is notice s as the frame writes it, the workspaces' names in the case
// the head and the keys have them ("Measure", not "MEASURE").
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func (n *noticeTexts) of(s string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.from != s {
		n.from, n.text = strings.Clone(s), wsNamed(shText(s))
	}
	return n.text
}

// wsNamed is s with every workspace's name, a word in capitals, in sentence
// case.
// TRLC-LINKS: REQ-DSO-211
func wsNamed(s string) string {
	for _, name := range wsview.Names {
		for from := 0; ; {
			at := strings.Index(s[from:], name)
			if at < 0 {
				break
			}
			at += from
			from = at + len(name)
			if (at == 0 || !shWordByte(s[at-1])) && (from == len(s) || !shWordByte(s[from])) {
				s = s[:at+1] + strings.ToLower(name[1:]) + s[from:]
			}
		}
	}
	return s
}

// railText holds the last workspace key's note as it is written: it shows
// for many pictures.
var railText railTexts

type railTexts struct {
	mu   sync.Mutex
	note wsview.Note
	text string
}

// of is note n in one line: the view the key went to, and what it does next
// ("Scope · F1 again: X-Y").
// TRLC-LINKS: REQ-DSO-211
func (r *railTexts) of(n *wsview.Note) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.note != *n {
		r.note, r.text = *n, ""
		if key, view, ok := strings.Cut(n.Head, " "); ok {
			r.text = wsNamed(shHeading(view)) + " · " + key + " " + n.Text
		}
	}
	return r.text
}

// noted: there is a note to show outside the head.
// TRLC-LINKS: REQ-DSO-021
func noted(hud HUD) bool { return shellNote(hud, false) != "" || hud.Remote != "" }

// noteOwnsFoot: a sheet, a review or the match editor is open, whose hints'
// row the notes take.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-306
func noteOwnsFoot(hud HUD) bool { return hud.UI.Sheet != nil || hud.UI.Confirm != nil }

// noteOverText: the view fills the canvas with texts of its own, so a box
// over the plot would cover some.
// TRLC-LINKS: REQ-DSO-211
func noteOverText(hud HUD) bool {
	ui := &hud.UI
	return ui.Layout.HideTraces || ui.Eye != nil || ui.Visual != nil || streamFullScreen(hud) || hud.ViewMode != 0
}

// noteRows wraps the notes to w columns of the strip: the notice, then the
// remote change; it returns the lines and how many are the notice's.
// TRLC-LINKS: REQ-DSO-021
func noteRows(out *[noteLines + 1]string, hud HUD, w int) (n, notice int) {
	if hud.UI.HasProgress {
		w -= shNoteBarW + 12
	}
	notice = wrapPx(shellNote(hud, false), w, fSans, out[:noteLines])
	n = notice
	if hud.Remote != "" {
		out[n] = fitText(shText(hud.Remote), w, fSans)
		n++
	}
	return n, notice
}

// noteStripH is how many rows over the foot the notes need in frame g: 0
// when they fit the foot under a sheet, a bar or the plot.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func noteStripH(hud HUD, g shellGeo) int {
	note := shellNote(hud, g.focus)
	if g.focus || note == "" && hud.Remote == "" {
		return 0
	}
	var lines [noteLines + 1]string
	if noteOwnsFoot(hud) {
		n, _ := noteRows(&lines, hud, g.wsW-18)
		if n > 1 {
			return shNoteLine*(n-1) + 3
		}
		return 0
	}
	switch {
	case noteOverText(hud):
		// the sub-bar's middle has the room for a short notice
		if !g.noSub && !g.inPlot && hud.Remote == "" && !hud.UI.HasProgress && UIWidth(note, fSansB) <= 300 {
			return 0
		}
	default:
		_, y, _, h := noteBox(g, hud, note, &lines)
		if y+h <= g.gy+shellPlotLast(hud, g)-14-shStatusH*max(2, readRows(hud, &g)) { // over the ruler and the status rows
			return 0
		}
	}
	n, _ := noteRows(&lines, hud, g.wsW-18)
	return shNoteLine*n + 6
}

// noteBox is the box over the traces for the notice note and the remote
// change, with their lines.
// TRLC-LINKS: REQ-DSO-021
func noteBox(g shellGeo, hud HUD, note string, lines *[noteLines + 1]string) (x, y, w, h int) {
	maxW := min(g.wsW-80, shNoteBoxW)
	n := wrapPx(note, maxW-24, fSans, lines[:noteLines])
	if hud.Remote != "" {
		lines[n] = fitText(shText(hud.Remote), maxW-24, fSans)
		n++
	}
	for _, l := range lines[:n] {
		w = max(w, UIWidth(l, fSans))
	}
	h = 12 + 18*n
	if hud.UI.HasProgress && note != "" {
		h += 12
		w = max(w, 236)
	}
	w += 24
	top, under := g.cvT, 26 // under the trigger's badge
	if g.focus {
		top = shFocusH
	}
	if hud.CurOn && hud.CurType == 0 { // and the time cursors', which may stand below it one under the other
		under = 64
	}
	if g.read == readTop { // the readings stand there
		under = max(under, readTopY+shStatusH*readRows(hud, &g)+4)
	}
	y = top + under
	return (g.wsW - w) / 2, y, w, h
}

// drawShellNotes draws the notes: said tells that a bar carries the notice
// already.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellNotes(sf Canvas, g shellGeo, hud HUD, said bool) {
	note := shellNote(hud, g.focus)
	if said {
		note, hud.Notice, hud.UI.RailNote = "", "", nil
	}
	if note == "" && hud.Remote == "" {
		return
	}
	if noteOwnsFoot(hud) || g.noteT > 0 {
		drawNoteStrip(sf, g, hud)
		return
	}
	var lines [noteLines + 1]string
	x, y, w, h := noteBox(g, hud, note, &lines)
	fillRect(sf, x, y, w, h, cInfoBg)
	strokeRect(sf, x, y, w, h, cInfoEdge)
	if note != "" {
		fillRect(sf, x, y, 2, h, cInfoEdge)
	}
	for i, l := range lines {
		if l != "" {
			UIText(sf, x+14, y+5+18*i, l, cFg, fSans)
		}
	}
	if hud.UI.HasProgress && note != "" {
		drawNoteBar(sf, x+14, y+h-14, w-28, hud.UI.Progress)
	}
}

// drawNoteStrip draws the notes in the rows kept for them: over the foot,
// or down to the screen's edge in the place of a sheet's hints.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212
func drawNoteStrip(sf Canvas, g shellGeo, hud HUD) {
	var lines [noteLines + 1]string
	n, notice := noteRows(&lines, hud, g.wsW-18)
	top, bottom, under := g.toolT, g.footT, noteOwnsFoot(hud)
	if under {
		bottom = g.m.H
	}
	fillRect(sf, 0, top, g.wsW, bottom-top, cInfoBg)
	hline(sf, 0, g.wsW-1, top, cInfoEdge)
	for i, l := range lines[:n] {
		y := textY(fSans, top+3+shNoteLine*i, shNoteLine)
		if under {
			if y = textY(fSans, top+1+shNoteLine*i, shNoteLine); i == n-1 { // the last in the foot's row
				y = textY(fSans, g.footT+1, shToolH-1)
			}
		}
		UIText(sf, 9, y, l, cFg, fSans)
	}
	if hud.UI.HasProgress && notice > 0 {
		drawNoteBar(sf, g.wsW-9-shNoteBarW, (top+bottom)/2-3, shNoteBarW, hud.UI.Progress)
	}
}

// drawNoteBar is long work's progress, done of 1.
// TRLC-LINKS: REQ-DSO-021
func drawNoteBar(sf Canvas, x, y, w int, done float64) {
	fillRect(sf, x, y, w, 6, cPaneBg)
	fillRect(sf, x, y, int(float64(w)*min(max(done, 0), 1)), 6, cFg)
}
