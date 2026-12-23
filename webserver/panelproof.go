// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"errors"
	"fmt"
	"image"
	"net/http"
	"strconv"
)

// PanelProof is the page the scope's panel shows and the same picture drawn
// afresh.
type PanelProof struct {
	PNG   []byte          // the page over the fresh picture
	Diff  int             // the pixels they differ in
	Box   image.Rectangle // that hold them all
	Seq   uint64          // the frame's
	Drawn bool            // the page was drawn in the same pass (else it stood)
}

// ErrNoPanelPage is a proof's answer on a scope whose display has no page to
// read back: the route is not there.
var ErrNoPanelPage = errors.New("this scope's display has no page to read back")

// WithPanelProof serves /debug/panel.png beside the profiles: proof is asked
// for each request, and nothing is read, kept or drawn between them.
// TRLC-LINKS: REQ-DSO-161
func WithPanelProof(proof func() (PanelProof, error)) Option {
	return func(s *Server) { s.proof = proof }
}

// hPanelProof serves the panel's page over the same picture drawn afresh, the
// count of pixels they differ in and where in the headers.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func (s *Server) hPanelProof(w http.ResponseWriter, _ *http.Request) {
	p, err := s.proof()
	if errors.Is(err, ErrNoPanelPage) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Panel-Diff", strconv.Itoa(p.Diff))
	h.Set("X-Panel-Box", fmt.Sprintf("%d,%d,%d,%d", p.Box.Min.X, p.Box.Min.Y, p.Box.Max.X, p.Box.Max.Y))
	h.Set("X-Panel-Seq", strconv.FormatUint(p.Seq, 10))
	h.Set("X-Panel-Drawn", strconv.FormatBool(p.Drawn))
	_, _ = w.Write(p.PNG)
}
