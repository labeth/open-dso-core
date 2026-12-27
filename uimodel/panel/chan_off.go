// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"strings"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal/prototrig"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A channel switched off is not sampled, so the one left on has the scope's
// faster one-channel rate at once (REQ-DSO-300): what reads it stops, and
// the notice says what. Only a bus trigger that decodes two lines keeps it
// sampled (instrument.State.Sampled), and what reads it then goes on. What
// stopped stays stopped when the channel comes back; a reader turned on
// while its channel is off switches the channel on. The trigger itself is
// kept off such a channel by the instrument state, whoever changes it.

// chanReader is something of the panel's that reads a channel besides the
// screen.
type chanReader uint16

// The readers.
const (
	readDecode chanReader = 1 << iota
	readMath
	readXY
	readFFT
	readSound
	readBode
	readMask
	readMaster
	readSuperRes
)

// chanReaderNames are the readers in the notices' words, in the constants'
// order.
var chanReaderNames = [...]string{"bus decode", "math", "X-Y", "FFT", "sound", viewName(viewBode), "mask test", "master", "super-res"}

// String names the readers r holds: "bus decode, math".
// TRLC-LINKS: REQ-DSO-300
func (r chanReader) String() string {
	var out []string
	for i, n := range chanReaderNames {
		if r&(1<<i) != 0 {
			out = append(out, n)
		}
	}
	return strings.Join(out, ", ")
}

// chanWatch is what settle last saw.
type chanWatch struct {
	seen    bool           // it has looked
	held    int            // a setup is being put in: its channels and readers come one by one
	sampled [maxChans]bool // the channels sampled then
	reads   [maxChans]chanReader
	lost    [maxChans]bool // the channels whose switching off ended the decoder
	on      [maxChans]bool // the channels switched on
	trig    chanTrig
}

// chanTrig is what of the trigger a channel switched off changes.
type chanTrig struct {
	src           int
	serial, zones bool
}

// chanTrigNow is the trigger as it is set.
// TRLC-LINKS: REQ-DSO-300
func (c *Controller) chanTrigNow() chanTrig {
	st := c.eng.Snapshot()
	return chanTrig{st.TrigSource, st.SerialMode != 0, st.ZoneMode != instrument.ZoneOff}
}

// went is what a channel switched off took from the trigger was, in the notices'
// words, now that it is now.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-212
func (was chanTrig) went(now chanTrig) (notes []string) {
	if was.serial && !now.serial {
		notes = append(notes, "bus trigger off")
	}
	if was.zones && !now.zones {
		notes = append(notes, "zones off")
	}
	if now.src != was.src || was.serial && !now.serial {
		notes = append(notes, fmt.Sprintf("trigger on C%d", now.src+1))
	}
	return notes
}

// sampledNow is which channels are sampled as the scope is set: those on
// and, off, a two-line bus trigger's lines.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-013
func (c *Controller) sampledNow() (on, sampled [maxChans]bool) {
	cs, shower := c.fe.(channelShower)
	c.mu.Lock()
	on = c.chDisp
	c.mu.Unlock()
	for ch := range c.nch {
		if shower {
			on[ch] = cs.ChannelOn(ch)
		}
	}
	sampled = on
	if se := c.serialTrig(); se != nil && c.eng.Snapshot().SerialMode != 0 {
		if p := se.SerialConfig(); prototrig.TwoLine(p.Proto) {
			sampled[c.chOf(p.ChA)], sampled[c.chOf(p.ChB)] = true, true
		}
	}
	return on, sampled
}

// chanReaders is, a channel, what of the panel's reads it.
// TRLC-LINKS: REQ-DSO-300
func (c *Controller) chanReaders() (reads [maxChans]chanReader) {
	st := c.eng.Snapshot()
	mask := -1
	if m, ok := c.eng.(interface{ MaskChannel() int }); ok && st.MaskMode != 0 {
		mask = m.MaskChannel()
	}
	snd := c.snd.Settings().Ch
	c.mu.Lock()
	defer c.mu.Unlock()
	add := func(r chanReader, chs ...int) {
		for _, ch := range chs {
			reads[c.chOf(ch)] |= r
		}
	}
	if c.decProto != framecalc.ProtoOff {
		add(readDecode, c.decChA)
		if framecalc.TwoLine(c.decProto) {
			add(readDecode, c.decChB)
		}
	}
	if c.mathMode != 0 {
		add(readMath, c.mathCh[0], c.mathCh[1])
	}
	add(readFFT, c.fftSrc) // in any view: the spectrum opens on a channel that is on
	switch c.viewMode {
	case viewXY:
		add(readXY, c.xyCh[0], c.xyCh[1])
	case viewSound:
		add(readSound, snd)
	}
	if st.BodeMode == engine.BodeOn || c.viewMode == viewBode {
		add(readBode, st.BodeRef, st.BodeDut)
	}
	if mask >= 0 {
		add(readMask, mask)
	}
	if c.stack != nil {
		add(readMaster, c.stack.src)
	}
	if c.maskBuilding {
		add(readMaster, c.maskBuildCh)
	}
	if c.srActive {
		add(readSuperRes, c.srCh)
	}
	return reads
}

// HoldReaders keeps the readers and channels as they are while a whole
// setup is put in, whose channels and readers come one after another; the
// returned function ends that, and the setup's channels then decide.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-136
func (c *Controller) HoldReaders() (release func()) {
	over := c.lend() // half a setup is nobody's
	c.watchMu.Lock()
	c.watch.held++
	c.watchMu.Unlock()
	return func() {
		c.watchMu.Lock()
		c.watch.held--
		c.watch.seen = false
		c.watchMu.Unlock()
		over()
	}
}

// sayReaders brings the readers and the channels in step (settle) after a
// change from anywhere, a page's or SCPI's too, and shows what that did. It
// is part of the change: a layout that keeps steps to undo calls it before it
// looks what a step changed.
// TRLC-LINKS: REQ-DSO-300
func (c *Controller) sayReaders() {
	if !c.settling.TryLock() {
		return // being done
	}
	c.watchMu.Lock()
	was := c.watch
	c.watchMu.Unlock()
	stopped, shown := c.settledNow()
	on, _ := c.sampledNow()
	said := make([]string, 0, maxChans)
	for ch := range c.nch {
		var went []string
		if was.seen && was.on[ch] && !on[ch] && (was.trig.src == ch || was.trig.serial) {
			went = was.trig.went(c.chanTrigNow())
		}
		if stopped[ch] != "" {
			went = append(went, stopped[ch])
		}
		if len(went) > 0 {
			said = append(said, fmt.Sprintf("CH%d off, %s", ch+1, strings.Join(went, ", ")))
		}
		if shown[ch] != 0 {
			said = append(said, fmt.Sprintf("CH%d on for %s", ch+1, shown[ch]))
		}
	}
	if len(said) > 0 {
		t := strings.Join(said, ", ")
		c.toast(t, readersFor)
		c.sayWent(t)
	}
}

// settledNow is settle, which lets go of settling whatever happens in it: the
// readers and the channels are brought in step after a fault too.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-1101
func (c *Controller) settledNow() (stopped [maxChans]string, shown [maxChans]chanReader) {
	defer c.settling.Unlock()
	return c.settle()
}

// settle brings the panel's readers and the channels sampled in step: a
// reader of a channel no longer sampled stops, one new on a channel that is
// not sampled switches the channel on. It returns, a channel, what stopped
// and what the channel was switched on for. Under settling.
// TRLC-LINKS: REQ-DSO-300
func (c *Controller) settle() (stopped [maxChans]string, shown [maxChans]chanReader) {
	c.watchMu.Lock()
	w := c.watch
	c.watchMu.Unlock()
	if w.held > 0 {
		return stopped, shown
	}
	on, sampled := c.sampledNow()
	reads, decoding := c.chanReaders(), false
	for ch, r := range reads {
		switch {
		case r == 0:
		case sampled[ch]:
			decoding = decoding || r&readDecode != 0
		case ch < c.nch && (!w.seen || w.sampled[ch]):
			stopped[ch] = c.stopReaders(ch, r, on)
			w.lost[ch] = w.lost[ch] || r&readDecode != 0
			reads[ch] = c.chanReaders()[ch] & readFFT // all channels off: it had nowhere to go; moved, a source set to it next is new
		case ch < c.nch && r&^w.reads[ch] != 0:
			c.showChan(ch, true)
			sampled[ch], shown[ch] = true, r&^w.reads[ch]
		}
	}
	if decoding && stopped == [maxChans]string{} {
		w.lost = [maxChans]bool{} // a decoder chosen since
	}
	c.watchMu.Lock()
	if c.watch.held == 0 {
		c.watch = chanWatch{seen: true, sampled: sampled, reads: reads, lost: w.lost, on: on, trig: c.chanTrigNow()}
	}
	c.watchMu.Unlock()
	return stopped, shown
}

// stopReaders ends the readers r of channel ch, which is no longer sampled
// (on are the channels that are), and says so: "bus decode off, FFT on CH1".
// A spectrum moves to the first channel on, as a one-channel trigger does.
// TRLC-LINKS: REQ-DSO-300
func (c *Controller) stopReaders(ch int, r chanReader, on [maxChans]bool) string {
	if r&readDecode != 0 {
		_ = c.setDecoder(framecalc.ProtoOff, true) // Off is a protocol
	}
	if r&readMath != 0 {
		_ = c.setMath(0)
	}
	if r&readXY != 0 {
		_ = c.setView(viewYT)
	}
	if r&readBode != 0 {
		if b, ok := c.eng.(interface{ SetBodeMode(bool, int, int) }); ok {
			st := c.eng.Snapshot()
			b.SetBodeMode(false, st.BodeRef, st.BodeDut)
		}
	}
	if r&readMask != 0 {
		_ = c.setMaskMode(0)
	}
	if r&readMaster != 0 {
		c.mu.Lock()
		if c.maskBuilding {
			c.maskGen++ // the build under way installs nothing
		}
		c.mu.Unlock()
		c.stackCancel("", false)
	}
	if r&readSuperRes != 0 {
		c.srCancel(fmt.Sprintf("cancelled: CH%d is off", ch+1))
	}
	c.mu.Lock()
	leave := r&readSound != 0 || r&readBode != 0 && c.viewMode == viewBode
	inSpectrum := c.ui.ws == wsview.Spectrum
	shown := c.viewMode == viewFFT || c.viewMode == viewSpectrogram || leave && inSpectrum
	c.mu.Unlock()
	if leave {
		_ = c.setView(choose(inSpectrum, viewFFT, viewYT))
	}
	said := (r &^ readFFT).String()
	if said != "" {
		said = strings.ReplaceAll(said, ", ", " off, ") + " off"
	}
	first := -1
	for k := c.nch - 1; k >= 0; k-- {
		if on[k] {
			first = k
		}
	}
	c.mu.Lock()
	moved := first >= 0 && r&readFFT != 0
	if moved {
		c.fftSrc = first
	}
	c.mu.Unlock()
	moved = moved && shown // else nobody sees it
	switch {
	case moved && said != "":
		said += ", "
		fallthrough
	case moved:
		said += fmt.Sprintf("FFT on CH%d", first+1)
	}
	return said
}

// sayWent keeps what went with a change of the channels, for a layout that
// says a change in words of its own (hdWent).
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-417
func (c *Controller) sayWent(t string) {
	c.mu.Lock()
	c.ui.went = t
	c.mu.Unlock()
}

// showChan puts a channel on or off, without a word.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) showChan(ch int, on bool) {
	c.mu.Lock()
	c.chDisp[ch] = on
	c.mu.Unlock()
	if cs, ok := c.fe.(channelShower); ok && cs.ChannelOn(ch) != on {
		cs.SetChannelOn(ch, on)
	}
}

// switchChan puts a channel on or off and returns what went with it, as the
// notice says it after "CH2 off": where the trigger went, what stopped, or
// what keeps the channel sampled; on again, that the decoder it ended stays
// off.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) switchChan(ch int, on bool) (notes []string) {
	c.settling.Lock()
	defer c.settling.Unlock()
	c.settle() // what another controller changed before
	was := c.chanTrigNow()
	c.showChan(ch, on)
	notes = was.went(c.chanTrigNow())
	stopped, _ := c.settle()
	if stopped[ch] != "" {
		notes = append(notes, stopped[ch])
	}
	c.mu.Lock()
	decoding := c.decProto != framecalc.ProtoOff
	c.mu.Unlock()
	c.watchMu.Lock()
	kept, stays := c.watch.sampled[ch] && !on, on && c.watch.lost[ch] && !decoding
	if on {
		c.watch.lost[ch] = false
	}
	c.watchMu.Unlock()
	if kept {
		notes = append(notes, "still sampled: bus trigger")
	}
	if stays {
		notes = append(notes, "bus decode stays off")
	}
	return notes
}

// sayHiddenKnob says that the knob just turned works a channel that is
// switched off: it is set all the same, with no trace to show that.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) sayHiddenKnob(ch int) {
	c.mu.Lock()
	on := c.chDisp[ch]
	c.mu.Unlock()
	if !on {
		c.toast(fmt.Sprintf("CH%d is off: it is set, press CH%d to show it", ch+1, ch+1), noticeFor)
	}
}
