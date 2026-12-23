// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// channelKeeper is a front end that captures a hidden channel while
// something reads it (instrument.State.Uses).
type channelKeeper interface {
	SetChannelUses(uses []string)
}

// SetChannelUses gives the instrument state what reads each channel besides
// the screen.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-135
func (a halAnalog) SetChannelUses(uses []string) {
	_ = a.s.m.Change(func(st *instrument.State) error {
		st.Uses = uses
		return nil
	})
}

// channelUses is, a channel, what of the panel's reads it besides the
// screen, in the words the bottom bar says after "CH2 Off", "" for nothing;
// the first reader named is the one said. The trigger's own lines the
// engine adds (engine.ChannelUses).
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-212
func (c *Controller) channelUses() (uses [maxChans]string) {
	st := c.eng.Snapshot()
	mask := -1
	if m, ok := c.eng.(interface{ MaskChannel() int }); ok && st.MaskMode != 0 {
		mask = m.MaskChannel()
	}
	snd := c.snd.Settings().Ch
	c.mu.Lock()
	defer c.mu.Unlock()
	add := func(why string, chs ...int) {
		for _, ch := range chs {
			if ch = c.chOf(ch); uses[ch] == "" {
				uses[ch] = why
			}
		}
	}
	if c.decProto != framecalc.ProtoOff {
		add("bus decode", c.decChA)
		if framecalc.TwoLine(c.decProto) {
			add("bus decode", c.decChB)
		}
	}
	if c.showMeas || c.ui.ws == wsview.Measure {
		for _, it := range c.meas {
			add("measured", it.ch)
		}
	}
	if c.mathMode != 0 {
		add("math", c.mathCh[0], c.mathCh[1])
	}
	switch c.viewMode {
	case viewXY:
		add("X-Y", c.xyCh[0], c.xyCh[1])
	case viewFFT, viewSpectrogram:
		add("FFT", c.fftSrc)
	case viewSound:
		add("sound", snd)
	}
	if st.BodeMode == engine.BodeOn || c.viewMode == viewBode {
		add("Bode", st.BodeRef, st.BodeDut)
	}
	if mask >= 0 {
		add("mask test", mask)
	}
	if c.stack != nil || c.maskBuilding {
		add("master", st.TrigSource)
	}
	if c.ui.ws == wsview.Compare && (c.refs[0].has || c.refs[1].has) {
		add("compared", st.TrigSource)
	}
	if c.srActive {
		add("super-res", c.srCh)
	}
	return uses
}

// syncUses tells the front end what the panel reads when that changed: at
// every input and tick, so a reader set from a page or SCPI counts too.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-212
func (c *Controller) syncUses() {
	k, ok := c.fe.(channelKeeper)
	if !ok {
		return
	}
	uses := c.channelUses()
	c.usesMu.Lock()
	defer c.usesMu.Unlock()
	if uses == c.usesSent {
		return
	}
	c.usesSent = uses
	k.SetChannelUses(append([]string(nil), uses[:c.nch]...))
}

// hiddenUseNote is what a channel switched off is still sampled for, "" when
// nothing reads it.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) hiddenUseNote(ch int) string {
	why := engine.JoinUse(c.channelUses()[c.chOf(ch)], c.triggerUse(c.chOf(ch)))
	if why == "" {
		return ""
	}
	return "still sampled: " + why
}

// triggerUse is how the trigger reads channel ch, in the engine's words
// (engine.ChannelUses, whose reasons the foot shows), "" when it does not.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) triggerUse(ch int) string {
	st := c.eng.Snapshot()
	if st.SerialMode != 0 {
		if sc, ok := c.eng.(hudSerialConfig); ok && engine.SerialReads(sc.SerialConfig(), ch) {
			return "bus trigger"
		}
		return ""
	}
	return choose(c.chOf(st.TrigSource) == ch, "trigger", "")
}

// sayHiddenKnob says that the knob just turned works a channel that is
// switched off: it is set all the same, for whatever reads it, with no trace
// to show that.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) sayHiddenKnob(ch int) {
	c.mu.Lock()
	on := c.chDisp[ch]
	c.mu.Unlock()
	if !on {
		c.toast(fmt.Sprintf("CH%d is off: it is set, press CH%d to show it", ch+1, ch+1), noticeFor)
	}
}
