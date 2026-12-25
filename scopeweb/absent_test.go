// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// Of a channel the record holds no samples of, off when it was taken, the scale
// is sent and nothing else: a line in its place would be read as a signal at
// 0 V. The other channel is
// sent as it is beside one that was read, whichever it is, whether the record
// has a flat line for the missing one or nothing, lent or copied, of codes and
// of precision words, to the page's poll and the raw feed.
// TRLC-LINKS: REQ-DSO-163, REQ-DSO-164, REQ-DSO-295
func TestAnAbsentChannelIsNotSentAsALine(t *testing.T) {
	for _, n := range []int{5000, 1<<16 + 1003} {
		for _, words := range []bool{false, true} {
			for idle := range 2 {
				edit := func(*sample.Frame) {}
				if words {
					edit = nil
				}
				both := pinFrame(n, edit)
				line, none := *both, *both
				line.Traces, none.Traces = slices.Clone(both.Traces), slices.Clone(both.Traces)
				tr := &line.Traces[idle]
				if tr.Unread, tr.Codes8 = true, sample.FlatLine(n); words {
					tr.Precision = slices.Repeat([]uint16{128 << 8}, n)
				}
				none.Traces[idle].Unread, none.Traces[idle].Codes8, none.Traces[idle].Precision = true, nil, nil
				for _, cpl := range [][2]int{{0, 0}, {1, 1}, {2, 2}} {
					for _, url := range []string{"/api/frame.bin?full=1&cols=2048", "/api/frame.bin?raw=1", "/api/frame.bin?cols=800"} {
						for _, lent := range []bool{false, true} {
							name := fmt.Sprintf("%d/words %v/C%d off/%v/%s/lent %v", n, words, idle+1, cpl, url, lent)
							var got [3]wire.FrameHeader
							var bytesOf [3][]byte // the other channel's segments
							for i, f := range []*sample.Frame{both, &line, &none} {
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
								h, payload := split(t, rec.Body.Bytes())
								got[i] = h
								for _, s := range h.Segs {
									if s.Ch == 1-idle {
										size := s.N
										if s.Storage == "u16" {
											size *= 2
										}
										bytesOf[i] = append(bytesOf[i], payload[s.At:s.At+size]...)
									}
								}
							}
							for i, g := range got[1:] {
								if len(got[0].Traces) != 2 || len(g.Traces) != 2 {
									t.Fatalf("%s: %d traces, %d with both channels", name, len(g.Traces), len(got[0].Traces))
								}
								if x := g.Traces[idle]; x.Meas != nil || x.Clip || x.Head+x.Tail != 0 || x.Scale.PerCodeV != got[0].Traces[idle].Scale.PerCodeV ||
									slices.ContainsFunc(g.Segs, func(s wire.Seg) bool { return s.Ch == idle }) {
									t.Errorf("%s: the channel that is not there is sent as %+v, segments %+v", name, x, g.Segs)
								}
								a, b := got[0].Traces[1-idle], g.Traces[1-idle]
								if len(bytesOf[0]) == 0 || !bytes.Equal(bytesOf[0], bytesOf[i+1]) || a.Head != b.Head || a.Tail != b.Tail {
									t.Errorf("%s: the other channel's samples differ (case %d)", name, i)
								}
								if (a.Meas == nil) != (b.Meas == nil) || a.Meas != nil && !agree(a.Meas, b.Meas) {
									t.Errorf("%s: the other channel measures %+v, was %+v", name, b.Meas, a.Meas)
								}
							}
						}
					}
				}
			}
		}
	}
}

// nextFrames shows frame f as a newer capture at every look.
type nextFrames struct{ f *sample.Frame }

func (n nextFrames) WithFrame(fn func(*sample.Frame))      { n.f.Seq++; fn(n.f) }
func (n nextFrames) WaitNext(uint64, time.Duration) uint64 { return n.f.Seq }

// The whole record of a scope with a channel off is served, long or short: a
// line holds the place of the channel off, or nothing does.
// TRLC-LINKS: REQ-DSO-280, REQ-DSO-295
func TestTheRecordWithAChannelOffIsServed(t *testing.T) {
	for idle := range 2 {
		for _, line := range []bool{false, true} {
			f := *pinFrame(5000, func(*sample.Frame) {})
			want := f.Traces[1-idle].Codes8
			f.Traces = slices.Clone(f.Traces)
			tr := &f.Traces[idle]
			tr.Unread, tr.Codes8, tr.Precision = true, nil, nil
			if line {
				tr.Codes8 = sample.FlatLine(5000)
			}
			rec := httptest.NewRecorder()
			webserver.New(scopeweb.New(scopeweb.Config{Board: halfake.New(halfake.Config{}), Instrument: instrument.New(instrument.State{}, nil), Frames: nextFrames{&f}, Scales: pinScales{}})).Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/record.bin?sample_s=1&wait_ms=2000", nil))
			if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), want) {
				t.Errorf("C%d off, a line %v: %d, %d bytes: %.200s", idle+1, line, rec.Code, rec.Body.Len(), rec.Body.String())
			}
		}
	}
}
