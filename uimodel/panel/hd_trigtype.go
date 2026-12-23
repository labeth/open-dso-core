// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/instrument"
)

// hdUsable gives trigger type t what it cannot run without, where the settings
// it was left with, or a scope's own defaults, have none: a pattern in which no
// channel counts gets the trigger's channel high; a qualifier that is the edge's
// own channel gets another. The rest of the type's settings stay. A board
// refuses such a type, so choosing it on the screen would do nothing.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func hdUsable(s *instrument.State, t instrument.TrigType, src, nch int) error {
	text := func(id string) string {
		v, err := s.TrigParam(t, id, 0)
		if err != nil {
			return ""
		}
		return v.Text
	}
	switch t { //nolint:exhaustive // default: they run as they are
	case instrument.TrigPattern, instrument.TrigDelay:
		if strings.ContainsAny(text("states"), "HL") {
			return nil
		}
		states := slices.Repeat([]string{"X"}, nch)
		states[src] = "H"
		return s.SetTrigParam(t, "states", instrument.ParamValue{Text: strings.Join(states, ",")})
	case instrument.TrigQualified:
		if text("gate_source") != text("source") || nch < 2 {
			return nil
		}
		other := (src + 1) % nch
		if text("source") != "C"+strconv.Itoa(src+1) {
			other = src
		}
		return s.SetTrigParam(t, "gate_source", instrument.ParamValue{Text: "C" + strconv.Itoa(other+1)})
	}
	return nil
}
