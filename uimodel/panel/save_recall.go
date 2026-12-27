// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SetupMemory stores and recalls whole setups in numbered slots (the same
// store as SCPI *SAV/*RCL).
type SetupMemory interface {
	SaveSetup(slot int) error
	RecallSetup(slot int) error
}

// setupPeeker reads a slot without applying it (for the FILE rows).
type setupPeeker interface {
	PeekSetup(slot int) (settings.Settings, bool)
}

// setupWriter takes the setup as it is now and returns the write of it, which may
// take a stick's time.
type setupWriter interface {
	SetupWriter(slot int) func() error
}

// setupCurrent gives the whole setup a save would write now (the Save/Recall
// lamp compares it).
type setupCurrent interface {
	CurrentSetup() settings.Settings
}

// setupCheckEvery is how often, without an input, the Save/Recall lamp
// compares the settings with the setup last saved or recalled (a web page or
// SCPI can change them).
const setupCheckEvery = 250 * time.Millisecond

// noteSetup takes the settings now as those of slot n.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) noteSetup(n int) { c.setupNow(n)() }

// setupNow keeps the settings of now; the function returned takes them as those of
// slot n.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) setupNow(n int) func() {
	fingerprint := setupPrint(c.snap())
	c.mu.Lock()
	m := c.setups
	c.mu.Unlock()
	var cur settings.Settings
	if sc, ok := m.(setupCurrent); ok {
		cur = sc.CurrentSetup()
	}
	return func() {
		c.mu.Lock()
		c.lastSetup, c.lastSetupPrint, c.lastSetupSt = n, fingerprint, cur
		c.setupSameAt = time.Time{}
		c.mu.Unlock()
	}
}

// sameAsSavedSetup reports whether the settings are still those last saved
// or recalled: the whole setup a save writes, compared again after an input
// and otherwise at most every setupCheckEvery. A store that cannot give it
// compares setupPrint.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) sameAsSavedSetup(s *sv) bool {
	c.mu.Lock()
	last, lastPrint, base, m := c.lastSetup, c.lastSetupPrint, c.lastSetupSt, c.setups
	same, at := c.setupSame, c.setupSameAt
	c.mu.Unlock()
	if last <= 0 || !s.slotUsed[last] {
		return false
	}
	sc, ok := m.(setupCurrent)
	if !ok {
		return lastPrint == setupPrint(s)
	}
	if !at.IsZero() && s.now.Sub(at) < setupCheckEvery && !s.now.Before(at) {
		return same
	}
	same = sc.CurrentSetup() == base
	c.mu.Lock()
	c.setupSame, c.setupSameAt = same, s.now
	c.mu.Unlock()
	return same
}

// setupSlots is the FILE tab's slot count (the SCPI *SAV range).
const setupSlots = 20

// SetupSlots is the number of setup memories the FILE tab offers.
const SetupSlots = setupSlots

// SetSetupMemory wires the FILE tab (Save/Recall key) to a setup store.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetSetupMemory(m SetupMemory) {
	c.mu.Lock()
	c.setups = m
	c.mu.Unlock()
	for n := 1; n <= setupSlots; n++ {
		c.refreshSlot(n)
	}
}

// refreshSlot reads slot n's summary for its FILE row.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) refreshSlot(n int) {
	c.mu.Lock()
	m := c.setups
	c.mu.Unlock()
	p, ok := m.(setupPeeker)
	if !ok {
		return
	}
	st, used := p.PeekSetup(n)
	c.mu.Lock()
	c.slotUsed[n], c.slotSum[n], c.slotWS[n] = used, "", -1
	if used {
		c.slotSum[n] = setupSummary(st, c.lv)
		if st.UI.Set {
			c.slotWS[n] = clampInt(st.UI.Workspace, 0, wsview.Count-1)
		}
	}
	c.mu.Unlock()
}

// slotWorkspace is the workspace a slot holds (-1 unknown).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) slotWorkspace(n int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.slotWS[n]
}

// savedProbe is the probe factor st holds for channel ch (0: none).
// TRLC-LINKS: REQ-DSO-136
func savedProbe(st *settings.Settings, ch int) float64 {
	switch {
	case ch >= 0 && ch < len(st.Ch):
		return st.Ch[ch].Probe
	case ch >= len(st.Ch) && ch < len(st.Ch)+len(st.ChMore):
		return st.ChMore[ch-len(st.Ch)].Probe
	}
	return 0
}

// setupSummary is a slot's FILE row: "BUS  500us/div  C1^ 0V  C1 1V C2 1V  UART".
// TRLC-LINKS: REQ-DSO-136
func setupSummary(st settings.Settings, lv Levels) string {
	parts := make([]string, 0, 6)
	if st.UI.Set {
		parts = append(parts, wsview.Names[clampInt(st.UI.Workspace, 0, wsview.Count-1)])
	}
	parts = append(parts, si(st.TdivS, "s")+"/div")
	edge := "^"
	if !st.Trigger.Rising {
		edge = "v"
	}
	tr := map[instrument.TrigType]string{instrument.TrigEdge: "", instrument.TrigPulse: "PLS ", instrument.TrigSlope: "SLP ", instrument.TrigVideo: "VID "}
	kind, short := tr[instrument.TrigType(st.Trigger.Type)]
	if !short {
		kind = strings.ToUpper(typeLabel(instrument.TrigType(st.Trigger.Type))) + " "
	}
	level := st.Trigger.LevelV
	if !st.Trigger.LevelSet { // a board's own word, the level at the input
		level = math.NaN() // none was set yet
		if st.Trigger.LevelCode != 0 {
			level = lv.LevelWordV(st.Trigger.LevelCode) * hal.ProbeFactor(savedProbe(&st, st.Trigger.Source))
		}
		if src := st.Trigger.Source; src >= 0 && src < 2 && st.Display.Invert[src] || src >= 2 && src < 4 && st.Display.InvertMore[src-2] {
			level = 0 - level
		}
	}
	parts = append(parts, kind+"C"+strconv.Itoa(st.Trigger.Source+1)+edge+" "+si(level, "V"))
	var chs []string
	add := func(n int, hidden bool, c settings.Channel) {
		if !hidden && c.VdivV > 0 {
			chs = append(chs, "C"+strconv.Itoa(n)+" "+si(c.VdivV*hal.ProbeFactor(c.Probe), "V"))
		}
	}
	for i, c := range st.Ch {
		add(i+1, st.Display.Hidden[i], c)
	}
	for i, c := range st.ChMore {
		add(i+3, st.Display.HiddenMore[i], c)
	}
	parts = append(parts, strings.Join(chs, " "))
	if st.Decode.Proto != framecalc.ProtoOff {
		parts = append(parts, strings.ToUpper(protoName(st.Decode.Proto)))
	}
	if st.ViewMode != viewYT {
		parts = append(parts, strings.ToUpper(viewName(st.ViewMode)))
	}
	return strings.Join(parts, "  ")
}

// SharedSetups is the panel's setup store as the web page and SCPI use it:
// the same slots, and the FILE rows and the SAVE/RECALL lamp follow a save or
// recall made there as they follow the scope's own (a slot saved from the web
// must not read "empty" on the scope until a restart).
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SharedSetups() *SharedSetups { return &SharedSetups{c: c} }

// SharedSetups wraps the store SetSetupMemory wired.
type SharedSetups struct{ c *Controller }

// SetupSlot is one setup slot as the FILE tab shows it.
type SetupSlot struct {
	Slot    int
	Used    bool
	Summary string
}

// store is the controller's setup memory (nil without one).
// TRLC-LINKS: REQ-DSO-136
func (s *SharedSetups) store() SetupMemory {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	return s.c.setups
}

// SaveSetup saves slot n and updates its FILE row and the lamp. The settings are
// the user's: an Auto or a search under way ends first and puts them back. The stick
// is not written on the panel goroutine.
// TRLC-LINKS: REQ-DSO-136
func (s *SharedSetups) SaveSetup(n int) error {
	m := s.store()
	if m == nil {
		return errors.New("setup memory unavailable")
	}
	var write func() error
	err := s.c.fromOutside(func() (err error) { write, err = s.c.setupFor(m, n); return err })
	if err != nil {
		return err
	}
	defer s.c.setupWritten()
	return write()
}

// RecallSetup recalls slot n for a page or SCPI, as the scope's own Recall does:
// on the panel goroutine, after an Auto or a search under way has ended, with its
// notice and its undo. The menus open on the scope stay.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212
func (s *SharedSetups) RecallSetup(n int) error {
	return s.c.fromOutside(func() error { return s.c.recallSlot(n) })
}

// fromOutside runs do, an action of the panel, for a page or SCPI.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-212
func (c *Controller) fromOutside(do func() error) error {
	err := errFault // unless do returns
	if !c.onPanel(func() {
		if c.endWork() {
			err = errStillBusy
			return
		}
		err = c.runApart(func(*Controller) error { return do() })
		c.afterInput()
	}) {
		return errPanelBusy
	}
	return err
}

// SaveSetupFile saves a named setup (SCPI STPN) when the store keeps them, as
// SaveSetup saves a slot.
// TRLC-LINKS: REQ-DSO-136
func (s *SharedSetups) SaveSetupFile(name string) error {
	f, ok := s.store().(interface{ SaveSetupFile(string) error })
	if !ok {
		return errors.New("named setups unavailable")
	}
	w, ok := f.(interface{ SetupFileWriter(string) func() error })
	if !ok {
		return s.c.fromOutside(func() error { return f.SaveSetupFile(name) })
	}
	var write func() error
	if err := s.c.fromOutside(func() error { write = w.SetupFileWriter(name); return nil }); err != nil {
		return err
	}
	return write()
}

// RecallSetupFile recalls a named setup (SCPI RCPN) when the store keeps them.
// TRLC-LINKS: REQ-DSO-136
func (s *SharedSetups) RecallSetupFile(name string) error {
	f, ok := s.store().(interface{ RecallSetupFile(string) error })
	if !ok {
		return errors.New("named setups unavailable")
	}
	return s.c.fromOutside(func() error {
		s.c.dropUndo() // no key of the scope recalls a file, so none could undo it
		off := s.c.recallStops()
		if err := f.RecallSetupFile(name); err != nil {
			return err
		}
		s.c.toast("Setup "+cut(name, 40)+" recalled"+off(), noticeFor)
		return nil
	})
}

// Slots lists the slots as the FILE rows show them.
// TRLC-LINKS: REQ-DSO-136
func (s *SharedSetups) Slots() []SetupSlot {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	out := make([]SetupSlot, 0, setupSlots)
	for n := 1; n <= setupSlots; n++ {
		out = append(out, SetupSlot{Slot: n, Used: s.c.slotUsed[n], Summary: s.c.slotSum[n]})
	}
	return out
}

// errSetupSaving refuses a save, and a recall of the same setup, while one is
// written.
var errSetupSaving = errors.New("a setup is being saved")

// saveSlot stores every setting and the workspace in slot n. The notice says that
// it is being saved, and how that ended.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) saveSlot(n int) error {
	var failed error
	inline := !c.looping.Load()
	err := c.saveSlotThen(n, func(err error) {
		switch {
		case errors.Is(err, settings.ErrNewer):
			err = fmt.Errorf("Setup %02d is of a newer version: kept", n) //nolint:staticcheck // a notice
			c.toast(err.Error(), 4*time.Second)
		case err != nil:
			err = fmt.Errorf("Setup %02d not saved: %s", n, cut(err.Error(), 70)) //nolint:staticcheck // a notice
			c.toast(err.Error(), 4*time.Second)
		default:
			c.toast(fmt.Sprintf("Setup saved to slot %d", n), 1500*time.Millisecond)
		}
		if inline {
			failed = err
		}
	})
	if err != nil {
		return err
	}
	return failed
}

// saveSlotThen takes every setting and the workspace as they are now and writes
// them to slot n off the panel goroutine, for a stick may take seconds and the keys
// go on meanwhile; done hears how it ended, from there. Without the panel's loop it
// all runs here.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) saveSlotThen(n int, done func(error)) error {
	c.mu.Lock()
	m := c.setups
	c.mu.Unlock()
	if m == nil {
		return errors.New("setup memory unavailable")
	}
	write, err := c.setupFor(m, n)
	if err != nil {
		return err
	}
	run := func() {
		err := c.kept(write)
		if err != nil {
			c.logf("panel: setup slot %d: %v", n, err)
		}
		c.setupWritten()
		done(err)
	}
	if !c.looping.Load() {
		run()
		return nil
	}
	c.toast(fmt.Sprintf("Setup %02d: saving...", n), 10*time.Second)
	if !c.job(run) {
		c.setupWritten()
		done(errPanelBusy) // the scope is going off
	}
	return nil
}

// setupFor takes every setting and the workspace as they are now for slot n of m,
// and is what writes them there, updates the slot's row and the lamp. One setup is
// written at a time: setupWritten ends it.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) setupFor(m SetupMemory, n int) (write func() error, err error) {
	c.mu.Lock()
	busy := c.setupSaving != 0
	if !busy {
		c.setupSaving = n
	}
	c.mu.Unlock()
	if busy {
		return nil, errSetupSaving
	}
	defer func() {
		if write == nil { // a fault: nobody will write it
			c.setupWritten()
		}
	}()
	put := func() error { return m.SaveSetup(n) }
	if w, ok := m.(setupWriter); ok {
		put = w.SetupWriter(n)
	}
	note := c.setupNow(n)
	return func() error {
		if err := put(); err != nil {
			return err
		}
		c.refreshSlot(n)
		note()
		return nil
	}, nil
}

// setupWritten ends the writing of the setup that setupFor took.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) setupWritten() {
	c.mu.Lock()
	c.setupSaving = 0
	c.mu.Unlock()
}

// recallSlot restores slot n: its settings and the workspace it was saved in.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) recallSlot(n int) error {
	c.mu.Lock()
	m, saving := c.setups, c.setupSaving == n
	c.mu.Unlock()
	if m == nil {
		return errors.New("setup memory unavailable")
	}
	if saving {
		return errSetupSaving
	}
	into := ""
	if w := c.slotWorkspace(n); w >= 0 {
		into = " into " + wsview.Names[w]
	}
	again := "Save/Recall, F2"
	c.mu.Lock()
	if c.apiDepth > 0 { // the scope's sheet may stand on another slot
		again = fmt.Sprintf("Save/Recall, setup %02d, F2", n)
	}
	c.mu.Unlock()
	said := fmt.Sprintf("Setup %02d recalled%s", n, into)
	return c.undoableSaid(undoRecall+strconv.Itoa(n), func() string { return said }, again, func() error {
		off := c.recallStops()
		if err := m.RecallSetup(n); err != nil {
			return err // empty, damaged, of a newer version or not read: the store says which
		}
		if t := off(); t != "" {
			said += t
			c.sayWent("Recalled" + t)
		}
		c.noteSetup(n)
		return nil
	})
}

// recallStops notes the mask test and the zone trigger that run before a recall.
// A setup does not hold them, and they are of the picture before it: the function
// returned switches them off after it, their mask and zones kept, and says so for
// the notice ("" for none).
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-014
func (c *Controller) recallStops() func() string {
	st := c.eng.Snapshot()
	return func() string {
		var off []string
		if st.MaskMode != 0 {
			c.eng.SetMaskMode(0)
			off = append(off, "mask test")
		}
		if e, ok := c.eng.(interface{ SetZoneMode(int) }); ok && st.ZoneMode != instrument.ZoneOff {
			e.SetZoneMode(instrument.ZoneOff)
			off = append(off, "zone trigger")
		}
		if len(off) == 0 {
			return ""
		}
		return ", " + strings.Join(off, " and ") + " off"
	}
}

// SetHardcopy wires the PRINT key: fn saves a screenshot and returns where.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) SetHardcopy(fn func() (string, error)) {
	c.mu.Lock()
	c.hardcopy = fn
	c.mu.Unlock()
}

// printScreen saves a hardcopy off the panel goroutine and says for a few
// seconds where it is, or why there is none. The capture is not touched.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-314
func (c *Controller) printScreen() {
	c.mu.Lock()
	fn := c.hardcopy
	c.mu.Unlock()
	if fn == nil {
		c.toast(noPrint, 3*time.Second)
		return
	}
	c.job(func() {
		var name string
		err := c.kept(func() (err error) { name, err = fn(); return err })
		if err != nil {
			c.logf("panel: print: %v", err)
			c.toast(printEnd(name, err), 4*time.Second)
			return
		}
		c.toast(printEnd(name, nil), 3*time.Second)
	})
}

// noPrint is why there is no screenshot on a scope without a place for one.
const noPrint = "Print unavailable: this scope has no USB screenshot"

// printEnd says how saving a screenshot ended. A page that pressed PRINT waits
// for these words in the status's notice.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-314
func printEnd(name string, err error) string {
	if err != nil {
		return "Print failed: " + cut(err.Error(), 70)
	}
	return "Print · screenshot saved to USB · " + name
}
