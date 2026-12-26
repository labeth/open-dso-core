// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"image"
	"strings"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What a hand does in the Bus workspace: it chooses a packet by its row, by its
// bytes or on the trace, looks at it closer, and sets the trigger on it.

// hdRunWait is the act of the offer to run and wait for the trigger just set.
const hdRunWait = "run.wait"

// packet chooses packet num of the list, from 1, and brings the plot to it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-408, REQ-DSO-413
func (h *HD) packet(num int) {
	c := h.c
	c.amu.Lock()
	rows, partial := busRows(&c.ana)
	ok := num >= 1 && num <= len(rows) && !partial
	same := ok && busSelected(&c.ana, rows, partial) == num-1
	if ok && !same {
		c.ana.list.Select(num - 1)
	}
	total, part := len(rows), c.ana.partly() != ""
	c.amu.Unlock()
	if !ok {
		h.refuse("The list is not whole yet", "Wait for a full record")
		return
	}
	h.u.Near = hdNear{On: true, Step: h.u.Near.Step}
	switch {
	case same && (num == 1 || num == total):
		h.say(HDChange, join("Packet ", itoa(num)), join(choose(num == 1, "is the first", "is the last"), choose(part, " decoded: move the view", "")))
	default:
		h.say(HDChange, join("Packet ", itoa(num), " of ", itoa(total)), "")
	}
}

// hdReachPx is how far from a packet a finger may be to choose it by its bytes
// or its trace.
const hdReachPx = 24

// packetAt chooses the packet under a finger in the lane or on the plot; false:
// there is none there.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-413
func (h *HD) packetAt(at image.Point) bool {
	s := &h.scr
	if s.state.Workspace != touchui.Bus || s.frame.Plot.Empty() {
		return false
	}
	c := h.c
	c.amu.Lock()
	a := &c.ana
	rows, partial := busRows(a)
	valid := float64(a.g.valid)
	if partial || len(rows) == 0 || valid <= 0 {
		c.amu.Unlock()
		return false
	}
	px := (s.window[1] - s.window[0]) / float64(s.frame.Plot.Dx()) * valid // samples a pixel
	x := s.window[0]*valid + float64(at.X-s.frame.Plot.Min.X)*px
	if a.busG != a.g && a.g.sampleS > 0 && a.busG.sampleS > 0 { // decoded from a record before the drawn one
		k := a.g.sampleS / a.busG.sampleS
		x, px = a.busG.edge()+(x-a.g.edge())*k, px*k
	}
	best, num := hdReachPx*px, 0
	for i, at := range listedAt(rows, a.live) {
		p, n := &a.live[i], at+1
		if n == 0 || n > len(rows) {
			continue
		}
		if s.errorsOnly && hdPacketError(p) == "" {
			continue
		}
		if d := max(float64(p.I0)-x, x-float64(p.I1), 0); d < best {
			best, num = d, n
		}
	}
	c.amu.Unlock()
	if num == 0 {
		return false
	}
	h.packet(num)
	return true
}

// tapLane chooses a packet by its bytes.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-413
func (h *HD) tapLane(at image.Point) {
	if !h.packetAt(at) {
		h.refuse("No packet here", "Tap one, or its row")
	}
}

// tapPlot is a tap on the plot beside every grip and trace.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-413
func (h *HD) tapPlot(at image.Point) {
	if !h.tapSpectrum(at) && !h.packetAt(at) {
		h.say(HDChange, choose(h.u.Focus, hdFocusHint[1], hdFocusHint[0]), choose(h.u.Focus, "or tap Leave", "or hold it for Tools here"))
	}
}

// errorsOnly switches the list between all packets and those with an error.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (h *HD) errorsOnly() {
	h.u.ErrorsOnly, h.u.First[touchui.Bus] = !h.u.ErrorsOnly, 0
	b := &h.look().Bus
	note := "All"
	if h.u.ErrorsOnly {
		note = join(itoa(b.Total-b.Errors), " without errors hidden")
	}
	h.say(HDChange, choose(h.u.ErrorsOnly, "Errors only", "Packets"), note)
}

// busAct runs a key of the chosen packet; m is the condition its button said.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func (h *HD) busAct(ct *touchui.Control, m hdMatch) {
	switch {
	case ct.Off != "":
		h.refuse(ct.Label, ct.Off)
	case ct.Row == hdRowDetect:
		h.detect()
	case ct.Row == hdRowNext:
		h.nextLike()
	case ct.Row == hdRowTrigger:
		h.triggerOn(m)
	case ct.Row == hdRowFault:
		h.triggerOn(hdMatch{proto: m.proto, addr: -1, rw: 2, err: true})
	}
}

// triggerOn sets the trigger to condition m, and offers to run.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-417
func (h *HD) triggerOn(m hdMatch) {
	set := false
	from := h.look().Trigger.Type
	h.change(hdChange{name: hdDrawerDefs[hdDrawTrigger].title, from: from, to: string(m.append(nil)), run: func() error {
		err := h.c.setMatch(m)
		set = err == nil
		return err
	}})
	if set && !h.c.eng.Snapshot().Running {
		h.u.Say(HDOffer, "Trigger is set", "Tap to run and wait", hdRunWait, h.c.now())
	}
}

// errOtherBus is why a condition of another protocol is not set.
var errOtherBus = errors.New("the bus has changed: tap again")

// setMatch arms the bus trigger on condition m.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-413
func (c *Controller) setMatch(m hdMatch) error {
	se := c.serialTrig()
	if se == nil {
		return errors.New("this scope has no bus trigger")
	}
	c.mu.Lock()
	proto := c.decProto
	c.mu.Unlock()
	if proto != m.proto || proto == framecalc.ProtoOff {
		return errOtherBus
	}
	p := se.SerialConfig()
	p.Bytes, p.Pattern = nil, nil
	if proto == framecalc.ProtoI2C {
		p.Addr, p.RW = m.addr, m.rw
	}
	if m.err {
		p.Pattern = []engine.PatternElem{{Kind: 4}}
	}
	for i := range m.n {
		p.Bytes = append(p.Bytes, int(m.bytes[i]))
	}
	se.SetSerialParams(c.serialBus(p))
	if err := c.armSerial(); err != nil {
		return err
	}
	se.SetSerialParams(c.serialBus(p)) // an address alone: arming takes no bytes for never set, and sets some
	return nil
}

// runAndWait is the offer after a trigger was set: Normal, so that the picture
// stands until the bus says it.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-417
func (h *HD) runAndWait() {
	h.change(hdChange{name: "Trigger mode", row: rowByID["trig.mode"], quiet: true, run: func() error { return h.c.setNorm(true) }})
	if !h.c.eng.Snapshot().Running {
		h.runKey()
	}
	h.say(HDChange, hdRunning, "Waits for the trigger")
}

// busRefusal says once why the board does not run the bus trigger just armed: the
// commit that programs it tells, a moment after the key.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-417
func (h *HD) busRefusal() {
	st := h.c.eng.Snapshot()
	why := hdSerialRefused(&st)
	switch {
	case why != "" && why != h.busRefused:
		h.refuse("No bus trigger", why)
		h.busRefused = why
	case st.SerialMode == 0 || st.SerialBackend == "hardware": // not while it waits: the same refusal may follow
		h.busRefused = ""
	}
}

// offerEnds takes the offer to run away when it has nothing left to do: the
// scope runs, or the trigger is another. An offer to write over a setup or a
// reference goes with the drawer it was made in. The word of a run that has
// ended goes too.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) offerEnds() {
	if n := &h.u.notice; n.kind == HDChange && n.lines[0] == hdRunning && !h.c.eng.Snapshot().Running && !h.c.streaming() {
		h.u.notice = hdNotice{} // a mask test stopped the run at once: the head says so
	}
	if n := &h.u.notice; strings.HasPrefix(n.act, hdReplace) && (h.u.Drawer != n.drawer || h.u.Page != n.page || h.u.Focus) {
		h.u.Withdraw(n.act)
	}
	if h.u.notice.act != hdRunWait {
		return
	}
	if st := h.c.eng.Snapshot(); st.Running || st.SerialMode == 0 {
		h.u.Withdraw(hdRunWait)
	}
}

// nextLike chooses the next packet that the first key's condition fits, past
// the end from the start again; for one with an error, the next with the same.
// TRLC-LINKS: REQ-DSO-413
func (h *HD) nextLike() {
	c := h.c
	proto := c.hdProto()
	c.amu.Lock()
	a := &c.ana
	rows, partial := busRows(a)
	at, hit, bad := busSelected(a, rows, partial), -1, ""
	if h.u.ErrorsOnly { // the chosen one is the last error up to it, as the list shows
		for at > 0 && hdPacketError(&rows[at]) == "" {
			at--
		}
		for at >= 0 && at < len(rows)-1 && hdPacketError(&rows[at]) == "" {
			at++
		}
	}
	if at >= 0 && !partial {
		m := hdMatchOf(a.res.Proto, proto, &rows[at])
		bad = hdPacketError(&rows[at])
		for k := 1; k < len(rows) && hit < 0; k++ {
			p := &rows[(at+k)%len(rows)]
			if e := hdPacketError(p); bad != "" && e == bad || bad == "" && (e == "" || !h.u.ErrorsOnly) && m.fits(p) {
				hit = (at + k) % len(rows)
			}
		}
	}
	part := a.partly() != ""
	c.amu.Unlock()
	if hit < 0 {
		h.refuse("No other packet like this", choose(bad != "", bad, choose(part, "in the part decoded", "in this record")))
		return
	}
	h.packet(hit + 1)
	if hit < at {
		h.say(HDChange, join("Packet ", itoa(hit+1)), "From the start again")
	}
}

// hdProto is the protocol that is decoded.
// TRLC-LINKS: REQ-DSO-413
func (c *Controller) hdProto() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.decProto
}

// ---- the window about the packet ----

// near reports that the plot on the screen shows the chosen packet closer.
// TRLC-LINKS: REQ-DSO-413
func (h *HD) near() bool { return h.u.Near.On && h.scr.isNear && h.workspace() == touchui.Bus }

// nearBy makes the window n places narrower; past the whole record it ends,
// and the knob turns the time/div again.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-413
func (h *HD) nearBy(n int) {
	k := h.scr.near
	if h.u.Near.Step > 0 {
		k = h.u.Near.Step
	}
	h.nearTo(k + n)
	switch {
	case !h.u.Near.On:
		h.say(HDChange, "Whole record", "The knob sets time/div now")
	case k+n >= len(hdNearFactors):
		h.say(HDRefusal, "The window is the narrowest", "The range ends there")
	default:
		h.say(HDChange, "Window at the packet", join("1/", itoa(hdNearFactors[h.u.Near.Step]), " of the record"))
	}
}

// nearTo sets the window's width to place k of hdNearFactors.
// TRLC-LINKS: REQ-DSO-413
func (h *HD) nearTo(k int) {
	k = clampInt(k, 0, len(hdNearFactors)-1)
	h.u.Near.On, h.u.Near.Step = k > 0, k
	if k == 0 {
		h.u.Near = hdNear{}
	}
}

// nearPan moves the window by a part of its own width.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-413
func (h *HD) nearPan(by float64) {
	if h.panned != h.scr.n { // from where the picture has it: at an end it stood still
		h.panned, h.u.Near.Pan = h.scr.n, h.scr.pan
	}
	h.u.Near.Pan += by * (h.scr.window[1] - h.scr.window[0])
	h.say(HDChange, "Window at the packet", "Moved")
}

// nearPush is the push of the time/div knob in Bus: the chosen packet, and the
// whole record again.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-413
func (h *HD) nearPush() {
	v := h.look()
	switch {
	case h.near():
		h.u.Near = hdNear{}
		h.say(HDChange, "Whole record", "")
	case v.Bus.Chosen == 0:
		h.refuse("No packet to look at", v.Bus.Empty)
	default:
		h.u.Near = hdNear{}
		h.packet(v.Bus.Rows[v.Bus.Chosen-1].Num)
	}
}
