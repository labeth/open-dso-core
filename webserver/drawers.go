// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"net/http"

	"github.com/labeth/open-dso-core/uimodel"
)

// TouchDrawers are the drawers of a touch scope's screen for the page:
// panel.TouchPage.
type TouchDrawers interface {
	// Drawers is every drawer now, with reference 0 or 1 the one shown.
	Drawers(reference int) uimodel.Drawers
	// Use works one control, or the page's Undo and Redo.
	Use(call uimodel.DrawerCall) uimodel.DrawerResult
}

// DrawersSource is optional on a Scope: one whose screen has the touch
// layout. Without it, or with none, /api/drawers is not found.
type DrawersSource interface {
	TouchDrawers() TouchDrawers
}

// hDrawers serves the drawers (GET, ?reference=1 for the second reference)
// and works one of their controls (POST, a uimodel.DrawerCall). A refusal is
// an answer too: ok false, its reason, and the drawers as they are.
// TRLC-LINKS: REQ-DSO-418, REQ-DSO-162
func (s *Server) hDrawers(w http.ResponseWriter, r *http.Request) {
	var d TouchDrawers
	if src, ok := s.sc.(DrawersSource); ok {
		d = src.TouchDrawers()
	}
	if d == nil {
		http.Error(w, "no touch layout", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		reference := 0
		if r.FormValue("reference") == "1" {
			reference = 1
		}
		WriteJSON(w, d.Drawers(reference))
	case http.MethodPost:
		var call uimodel.DrawerCall
		if err := DecodeSmall(r.Body, &call); err != nil || call.Op == "" {
			WriteJSON(w, uimodel.DrawerResult{Error: "bad json: want {\"op\":…,\"drawer\":id,\"page\":n,\"slot\":n,\"row\":id,…}", Drawers: d.Drawers(0)})
			return
		}
		WriteJSON(w, d.Use(call))
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
