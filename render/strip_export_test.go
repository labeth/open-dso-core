// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "time"

// ShellState is what the frame's pictures remember from one to the next
// outside the page: the held layout and measurements.
type ShellState struct {
	kind, n, under int
	at             readPlace
	free           int
	meas           [MaxChans]any
	slotL, slotR   int32
	slotB          int32
	focus          bool
}

// KeepShellState is the state now.
// TRLC-LINKS: REQ-DSO-021
func KeepShellState() (s ShellState) {
	s.kind, s.n, s.under = paneHold.kind, paneHold.n, paneHold.under
	s.at, s.free = readHold.at, readHold.free
	for ch := range measSlots {
		s.meas[ch] = measSlots[ch]
	}
	s.slotL, s.slotR, s.focus = shellSlotL.Load(), shellSlotR.Load(), shellFocusShown.Load()
	s.slotB = shellSlotB.Load()
	return s
}

// RestoreShellState goes back to s, so that a picture can be drawn again from
// where the first began, and forgets what is only a record's cache. A kept
// measurement is due (due) or not, whatever the time that passes.
// TRLC-LINKS: REQ-DSO-021
func RestoreShellState(s *ShellState, due bool) {
	paneHold.kind, paneHold.n, paneHold.under = s.kind, s.n, s.under
	readHold.at, readHold.free = s.at, s.free
	for ch := range measSlots {
		restoreAs(&measSlots[ch], s.meas[ch])
		measSlots[ch].at = time.Now().Add(time.Hour)
		if due {
			measSlots[ch].at = time.Time{}
		}
	}
	navCache.c.n = 0
	shellSlotL.Store(s.slotL)
	shellSlotR.Store(s.slotR)
	shellSlotB.Store(s.slotB)
	shellFocusShown.Store(s.focus)
}

// TRLC-LINKS: REQ-DSO-021
func restoreAs[T any](dst *T, v any) {
	if s, ok := v.(T); ok {
		*dst = s
	}
}

// StripNames name the strips of a page, in the order StripWays gives them.
var StripNames = [stripKinds]string{"head", "foot", "rail", "pane", "left margin", "right margin", "sheet"}

// StripWays counts how sf's strips came onto it in the last picture, by strip:
// copied from their kept pixels, or drawn anew.
// TRLC-LINKS: REQ-DSO-021
func StripWays(sf *Image565, copied, drawn *[stripKinds]int) {
	if sf.strips == nil {
		return
	}
	for k := range sf.strips {
		switch t := &sf.strips[k]; {
		case t.rest > 0 || t.page == nil:
		case t.kept:
			copied[k]++
		default:
			drawn[k]++
		}
	}
}

// StripsAtRest are the strips whose tape could not stand for them.
// TRLC-LINKS: REQ-DSO-021
func StripsAtRest(sf *Image565) (names []string) {
	if sf.strips != nil {
		for k := range sf.strips {
			if sf.strips[k].rest > 0 {
				names = append(names, StripNames[k])
			}
		}
	}
	return names
}

// SpoilStrip changes one kept pixel of strip k of sf; false: none are kept.
// TRLC-LINKS: REQ-DSO-021
func SpoilStrip(sf *Image565, k int) bool {
	if sf.strips == nil || !sf.strips[k].kept {
		return false
	}
	p := sf.strips[k].pix
	p[len(p)/2] ^= 1
	return true
}

// ForgetPage makes sf a page nothing was drawn on.
// TRLC-LINKS: REQ-DSO-021
func ForgetPage(sf *Image565) {
	clear(sf.pix)
	sf.drawn, sf.strips = false, nil
}

// NoStripWays is a count of StripWays at its start.
var NoStripWays [stripKinds]int
