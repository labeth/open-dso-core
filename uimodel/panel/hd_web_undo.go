// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The undo list of the web pages. It holds what a page changed and nothing
// else, one named step a change, with every setting that moved with it. A page
// never takes back what somebody did at the scope: when the setting a step is
// of was changed since, the step is refused, by name, and forgotten; a setting
// that only moved along and was changed since is left as it is.
//
// Not steps: run and stop, captures, statistics and counts, files.

// rowState is a row's value as it is kept, exact where the row rounds it.
type rowState struct {
	n    int
	f    float64
	t    string                    // typed bytes
	auto bool                      // the row follows the signal
	word instrument.TrigLevelSaved // the trigger level as the scope keeps it
}

// stateOf is row r's value now.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func stateOf(s *sv, r *row) rowState {
	switch r.id {
	case hdRowTrigPos:
		return rowState{f: finiteOr(s.st.TrigPosFrac) * 100}
	case hdRowZoomPos:
		return rowState{f: s.zoomOff * 100}
	case hdRowLevel: // typed again, it would be put on the board's grid
		if s.trigSaved.Word == instrument.TrigLevelShare { // its volts follow the signal, not the user
			return rowState{word: s.trigSaved}
		}
		return rowState{f: s.trigV, word: s.trigSaved}
	case "trig.pulse_level":
		return rowState{f: s.pulse[0] * 100}
	case "trig.slope_low":
		return rowState{f: s.slope[0] * 100}
	case "trig.slope_high":
		return rowState{f: s.slope[1] * 100}
	case "bus.spi_delay":
		if s.decDelayAuto {
			return rowState{auto: true}
		}
	case "acq.sr_gate_start", "acq.sr_gate_end":
		if s.srManLo < 0 && s.srManHi < 0 {
			return rowState{auto: true}
		}
	}
	switch r.kind {
	case wsview.Enum:
		return rowState{n: r.get(s)}
	case wsview.Number:
		return rowState{f: r.val(s)}
	case wsview.Bytes:
		return rowState{t: strings.Join(matchTokens(s), " ")}
	case wsview.Action, wsview.Slot, wsview.Header: // no value
	}
	return rowState{}
}

// is reports whether a and b are one value, to the rounding of a unit's
// conversion.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (a rowState) is(b rowState) bool {
	return a.n == b.n && a.t == b.t && a.auto == b.auto && (a.f == b.f || math.Abs(a.f-b.f) <= 1e-9*max(math.Abs(a.f), math.Abs(b.f)))
}

// put sets row r to x.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (a rowState) put(c *Controller, r *row) error {
	switch {
	case a.auto && r.id == "bus.spi_delay":
		return c.setSPIDelayAuto()
	case a.auto:
		return c.srAutoGate()
	case r.id == hdRowLevel:
		c.lv.RestoreTrigLevel(a.word)
		return nil
	case r.kind == wsview.Enum:
		return r.set(c, a.n)
	case r.kind == wsview.Number:
		return r.setN(c, a.f)
	}
	toks, err := parseMatchText(a.t)
	if err != nil {
		return err
	}
	return c.setMatchTokens(toks)
}

// webNoStep are the rows whose use is no step: their value is no setting, or
// they take a capture.
var webNoStep = map[string]bool{
	"acq.run": true, "cmp.stack_master": true, hdRowBuild: true, "cmp.store_a": true, "cmp.store_b": true, "acq.sr_restart": true,
}

// eachRow calls fn for every row with a value that this scope has, in the
// order of the sheets. The gate is one of the stack that runs: without one it
// is none.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func eachRow(s *sv, fn func(r *row)) {
	sh := s.shape()
	for ti := range sheetTabs {
		if !tabShown(ti, sh.nch) {
			continue
		}
		for _, r := range tabRows(ti, sh) {
			switch {
			case r.kind != wsview.Enum && r.kind != wsview.Number && r.kind != wsview.Bytes, webNoStep[r.id]:
			case strings.HasPrefix(r.id, "acq.sr_gate") && !r.relevant(s):
			default:
				fn(r)
			}
		}
	}
}

// kept is the settings before a call, and what a clearing would lose.
type kept struct {
	rows   map[string]rowState
	refs   *[2]refWave
	master bool
	mask   *engine.Mask
	mid    *midPlaced // of the Default setup before
}

// keep takes the settings as they are; r says what may be lost.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) keep(r *row) kept {
	c, s := p.c, p.c.snap()
	k := kept{rows: map[string]rowState{}, mid: c.midTo.Load()}
	eachRow(s, func(r *row) { k.rows[r.id] = stateOf(s, r) })
	switch r.id {
	case "cmp.clear_refs":
		c.mu.Lock()
		refs := c.refs
		k.refs, k.master = &refs, c.ui.hasMaster
		c.mu.Unlock()
	case "cmp.clear_mask", "sys.default":
		if s.st.MaskSet {
			k.mask = c.maskNow()
		}
	}
	return k
}

// maskNow is the mask that is installed, nil without one or when the engine
// gives none. A HAL scope's engine does not say MaskEnvelope, which the
// drawing asks for, so its mask test is asked itself.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (c *Controller) maskNow() *engine.Mask {
	switch e := c.eng.(type) {
	case hudMaskEnvelope:
		return e.MaskEnvelope()
	case interface{ frameMask() *engine.FrameMask }:
		if m := e.frameMask(); m != nil {
			return m.MaskEnvelope()
		}
	}
	return nil
}

// frameMask is the HAL scope's mask test, nil without one; the engines with
// sound have it too.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (e halEngine) frameMask() *engine.FrameMask { return e.mask }

// pageSteps is what belongs to the undo list and is not in its steps.
type pageSteps struct {
	probe  bool // a step's function only says which step it is of
	found  *pageStep
	failed []string   // names of what a step left alone
	sweep  *pageSweep // an Auto setup that a page began and that runs
}

// pageStep is one step's settings before and after it.
type pageStep struct {
	main          string // the row that was used
	before, after map[string]rowState
	kept          kept // a cleared mask or references; rows unused
	clears        bool
	into          *pageStep  // the step this one joined
	mid           *midPlaced // of a Default setup: the trigger level comes after it
}

// pageSweep is an Auto setup that runs, or a search for the bus.
type pageSweep struct {
	number uint64 // of the Auto setup; 0: a search
	before kept
	main   string
	name   string
}

// note adds the step that led from before to the settings now, and gives it;
// nil when no setting changed.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) note(before kept, main, name, from, to string, turn bool) *uimodel.DrawerStep {
	return p.noteRows(before, nil, main, name, from, to, turn)
}

// noteRows is note for the rows of only, all when it is nil.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) noteRows(before kept, only []string, main, name, from, to string, turn bool) *uimodel.DrawerStep {
	p.c.sayReaders()
	mid := p.c.midTo.Load()
	if mid == before.mid || mid.moved() != nil {
		mid = nil
	}
	s := p.c.snap()
	st := &pageStep{main: main, before: map[string]rowState{}, after: map[string]rowState{}, kept: before, mid: mid}
	eachRow(s, func(r *row) {
		was, had := before.rows[r.id]
		if now := stateOf(s, r); had && !now.is(was) && (only == nil || slices.Contains(only, r.id)) {
			st.before[r.id], st.after[r.id] = was, now
		}
	})
	st.kept.rows = nil // they are in before
	st.clears = before.mask != nil && !s.st.MaskSet || before.refs != nil && (before.refs[0].has && !s.refHas[0] || before.refs[1].has && !s.refHas[1])
	if len(st.after) == 0 && !st.clears {
		return nil
	}
	last := p.newest()
	turn = turn && (last == nil || follows(last, st))
	p.hist.Add(history.Step{
		Name: name, From: from, To: to, At: p.c.now(), Turn: turn,
		Undo: func() { p.replay(st, false) }, Redo: func() { p.replay(st, true) },
	})
	done := p.stepsDone()
	if last != nil && p.newest() == last { // the turn before goes on
		for id, x := range st.before {
			if _, ok := last.before[id]; !ok {
				last.before[id] = x
			}
		}
		maps.Copy(last.after, st.after)
		st.into = last
	}
	return &uimodel.DrawerStep{Name: done[0].Name, From: done[0].From, To: done[0].To}
}

// follows reports whether b begins where a ended: nobody changed one of its
// settings between.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func follows(a, b *pageStep) bool {
	for id, x := range b.before {
		if y, ok := a.after[id]; ok && !x.is(y) {
			return false
		}
	}
	return true
}

// stepsDone are the steps Undo takes back.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) stepsDone() []history.Step {
	done, _ := p.hist.Steps()
	return done
}

// newest is the newest step's settings, nil without one.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) newest() *pageStep {
	if done := p.stepsDone(); len(done) > 0 {
		return p.stepOf(done[0].Undo)
	}
	return nil
}

// stepOf is the step that f, its Undo or Redo, is of.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) stepOf(f func()) *pageStep {
	p.steps.probe, p.steps.found = true, nil
	f()
	p.steps.probe = false
	return p.steps.found
}

// travel undoes, or redoes, n steps (one for 0). It ends at the first that is
// refused.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) travel(undo bool, n int) error {
	p.steps.failed = nil
	word := choose(undo, "Undo ", "Redo ")
	left := func(name string) error {
		if len(p.steps.failed) == 0 {
			return nil
		}
		return fmt.Errorf("%s%s, but not: %s", word, name, strings.Join(p.steps.failed, ", "))
	}
	name := ""
	for range clampInt(n, 1, history.Limit) {
		done, undone := p.hist.Steps()
		side := undone
		if undo {
			side = done
		}
		if len(side) == 0 {
			return errors.New(choose(undo, "Nothing to undo", "Nothing to redo"))
		}
		f := side[0].Redo
		name = side[0].Name
		if undo {
			f = side[0].Undo
		}
		st := p.stepOf(f)
		if !p.stands(st, undo) {
			p.forget(undo)
			return fmt.Errorf("%s was changed since: %s", name, choose(undo, "Undo leaves it alone", "Redo leaves it alone"))
		}
		if undo {
			p.hist.Undo()
		} else {
			p.hist.Redo()
		}
		p.c.remoteLine(st.main, "REMOTE  "+word+name)
	}
	return left(name)
}

// stands reports whether a step may be taken back (done again): the setting
// it is of still has the value the step gave it (took from it). A step
// without one, Auto setup or Default setup, needs one of its settings.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) stands(st *pageStep, undo bool) bool {
	st.takeLevel()
	s := p.c.snap()
	from := st.after
	if !undo {
		from = st.before
	}
	if x, ok := from[st.main]; ok {
		return stateOf(s, rowByID[st.main]).is(x)
	}
	if st.clears || len(from) == 0 {
		return true
	}
	for id, x := range from {
		if stateOf(s, rowByID[id]).is(x) {
			return true
		}
	}
	return false
}

// takeLevel makes the trigger level that came after a Default setup a part of its
// step.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407, REQ-DSO-418
func (st *pageStep) takeLevel() {
	m := st.mid.moved()
	if m == nil {
		return
	}
	if _, ok := st.before[hdRowLevel]; !ok { // it was at 0 V before too
		st.before[hdRowLevel] = m.rowWas
	}
	st.after[hdRowLevel] = m.rowNow
}

// forget drops the step beside the bar.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) forget(undo bool) {
	done, undone := p.hist.Steps()
	if undo {
		done = done[1:]
	} else {
		undone = undone[1:]
	}
	fresh := history.New()
	for _, x := range slices.Backward(done) {
		x.Turn = false
		fresh.Add(x)
	}
	for i := range undone { // the nearest undone step is the oldest of them
		x := undone[i]
		x.Turn = false
		fresh.Add(x)
	}
	p.steps.probe = true // moving over the bar changes nothing
	for range undone {
		fresh.Undo()
	}
	p.steps.probe = false
	p.hist = fresh
}

// restorePasses is how often the settings of a step are set over: one can
// move or bound another.
const restorePasses = 6

// replay sets a step's settings to what they were before it, or after it
// (redo). One that was changed since stays as it is.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) replay(st *pageStep, redo bool) {
	for st.into != nil {
		st = st.into
	}
	if p.steps.probe {
		p.steps.found = st
		return
	}
	c := p.c
	defer c.HoldReaders()()
	from, to := st.after, st.before
	if redo {
		from, to = st.before, st.after
	}
	if st.clears {
		if redo {
			p.clearAgain(st)
		} else {
			p.bringBack(st)
		}
	}
	s := c.snap()
	want := map[string]rowState{} // every setting: setting one may move one that is not the step's
	eachRow(s, func(r *row) {
		now := stateOf(s, r)
		want[r.id] = now
		x, ok := to[r.id]
		switch {
		case !ok:
		case now.is(from[r.id]) || now.is(x):
			want[r.id] = x
		default: // changed since
			p.fail(r.id)
		}
	})
	if st.mid != nil { // undone, no level is to come any more
		c.mid.Store(nil)
	}
	for id := range c.setAll(want) {
		p.fail(id)
	}
	if redo && st.mid != nil && st.mid.moved() == nil { // undone before a capture had shown it
		c.midLevelDue()
		st.mid = c.midTo.Load()
	}
}

// setAll sets the settings to want and gives those that would not be.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (c *Controller) setAll(want map[string]rowState) map[string]bool {
	var off map[string]bool
	for pass := range restorePasses {
		off = map[string]bool{}
		s := c.snap()
		eachRow(s, func(r *row) {
			x, ok := want[r.id]
			if !ok || stateOf(s, r).is(x) {
				return
			}
			off[r.id] = true
			if pass < restorePasses-1 { // the last only looks
				_ = x.put(c, r) // a refusal shows in the next look
			}
		})
		if len(off) == 0 {
			break
		}
	}
	return off
}

// fail notes a setting that a step left as it is.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) fail(id string) {
	if n := webRowName(id); !slices.Contains(p.steps.failed, n) {
		p.steps.failed = append(p.steps.failed, n)
	}
}

// webRowName is the name of a setting where it is not the step's own.
// TRLC-LINKS: REQ-DSO-418
func webRowName(id string) string {
	for i := range hdPlaces {
		if p := &hdPlaces[i]; p.row == id && !p.own {
			return webStepName(p, &touchui.Control{Label: p.label}, &uimodel.DrawerCall{})
		}
	}
	return id
}

// bringBack gives back a mask or references that a step cleared, where there
// is none now.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) bringBack(st *pageStep) {
	c, k := p.c, &st.kept
	if k.mask != nil && !c.eng.Snapshot().MaskSet {
		c.eng.SetMask(k.mask)
	}
	if k.refs == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.refs {
		if !c.refs[i].has && k.refs[i].has {
			c.refs[i] = k.refs[i]
			if i == 0 {
				c.ui.hasMaster = k.master
			}
		}
	}
}

// clearAgain clears what the step cleared, unless something else is there now.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) clearAgain(st *pageStep) {
	c, k := p.c, &st.kept
	if k.mask != nil {
		c.clearMask()
	}
	if k.refs == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.refs {
		if c.refs[i].has && c.refs[i].gen == k.refs[i].gen {
			c.refs[i] = refWave{}
			if i == 0 {
				c.ui.hasMaster = false
			}
		}
	}
}

// ---- Auto setup, and the search for the bus ----

// sweepLook is how often a page's Auto setup is looked at for its end.
const sweepLook = 20 * time.Millisecond

// waitSweep makes the step of w when it ends, so that what is changed at the
// scope afterwards is not in it.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) waitSweep(w *pageSweep) {
	done := func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.settle()
		return p.steps.sweep != w
	}
	for !done() {
		time.Sleep(sweepLook)
	}
}

// settle makes the step of an Auto setup that has ended, with the rows the
// scope says it changed, or of a search, with the bus's.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-418
func (p *TouchPage) settle() {
	w := p.steps.sweep
	if w == nil {
		return
	}
	c := p.c
	c.mu.Lock()
	ended, changed := c.autosetDone >= w.number, slices.Clone(c.autosetChanged)
	if w.number == 0 {
		ended, changed = !c.ui.busDetecting, nil
	}
	c.mu.Unlock()
	if !ended {
		return
	}
	p.steps.sweep = nil
	if w.number == 0 {
		for id := range w.before.rows {
			if strings.HasPrefix(id, hdDrawBus+".") {
				changed = append(changed, id)
			}
		}
	}
	p.noteRows(w.before, append([]string{}, changed...), w.main, w.name, "", "", false)
}
