// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A channel switched off, of which a long record holds nothing, is sent as the
// flat line it was when the record held one: the same bytes and header,
// whichever channel it is, lent or copied, of codes and of precision words, to
// the page's poll and the raw feed.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164, REQ-DSO-295
func TestAnAbsentChannelIsSentAsAFlatLine(t *testing.T) {
	for _, n := range []int{5000, 1<<16 + 1003} {
		for _, words := range []bool{false, true} {
			for idle := range 2 {
				edit := func(*sample.Frame) {}
				if words {
					edit = nil
				}
				flat := pinFrame(n, edit)
				tr := &flat.Traces[idle]
				tr.Unread, tr.Codes8 = true, sample.FlatLine(n)
				if words {
					tr.Precision = slices.Repeat([]uint16{128 << 8}, n)
				}
				none := *flat
				none.Traces = slices.Clone(flat.Traces)
				none.Traces[idle].Codes8, none.Traces[idle].Precision = nil, nil
				for _, cpl := range [][2]int{{0, 0}, {1, 1}, {2, 2}} {
					for _, url := range []string{"/api/frame.bin?full=1&cols=2048", "/api/frame.bin?raw=1", "/api/frame.bin?cols=800"} {
						for _, lent := range []bool{false, true} {
							name := fmt.Sprintf("%d/words %v/C%d off/%v/%s/lent %v", n, words, idle+1, cpl, url, lent)
							var got [2][]byte
							for i, f := range []*sample.Frame{flat, &none} {
								out := 0
								hold := &out
								if !lent {
									hold = nil
								}
								rec := httptest.NewRecorder()
								longScope(t, f, cpl, hold).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, url, nil))
								if rec.Code != http.StatusOK || out != 0 {
									t.Fatalf("%s: %d, %d held", name, rec.Code, out)
								}
								got[i] = rec.Body.Bytes()
							}
							fh, fp := split(t, got[0])
							nh, np := split(t, got[1])
							if !bytes.Equal(fp, np) {
								t.Errorf("%s: the payloads differ (%d and %d bytes)", name, len(fp), len(np))
							}
							for i := range fh.Traces {
								if !agree(fh.Traces[i].Meas, nh.Traces[i].Meas) {
									t.Errorf("%s: channel %d measures %+v, was %+v", name, i+1, nh.Traces[i].Meas, fh.Traces[i].Meas)
								}
								fh.Traces[i].Meas, nh.Traces[i].Meas = nil, nil
							}
							if a, b := fmt.Sprintf("%+v", fh), fmt.Sprintf("%+v", nh); a != b {
								t.Errorf("%s: header %s\nwas %s", name, b, a)
							}
						}
					}
				}
			}
		}
	}
}
