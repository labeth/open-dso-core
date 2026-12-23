// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"net/http"

	"github.com/labeth/open-dso-core/instrument"
)

// WithFalseTriggers serves /debug/triggers: the last hardware triggers whose
// record showed no edge (Stats.FalseTriggers counts them), each with its
// settings and what the record held.
// TRLC-LINKS: REQ-DSO-161
func WithFalseTriggers(last func() []instrument.FalseTrigger) Option {
	return func(s *Server) { s.falseTrigs = last }
}

// hFalseTriggers serves the last false triggers, the oldest first.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-011
func (s *Server) hFalseTriggers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, s.falseTrigs())
}
