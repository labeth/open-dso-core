// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
	"github.com/labeth/open-dso-core/sample"
)

// The frame's readings are the drawn record's: a bus line idle in one record
// and busy in the next, drawn right after it, reads the busy one's swing, and
// a scope stopped on a record like the last shows that record's own.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func TestReadingsAreTheDrawnRecords(t *testing.T) {
	record := func(seq uint64, lo, hi uint8) *sample.Frame {
		f := rendertest.DesignFrame()
		f.Seq, f.ContentID = seq, seq
		for i, c := 0, f.Codes8(0); i < len(c); i++ {
			c[i] = lo
			if i/64%2 == 1 {
				c[i] = hi
			}
		}
		return f
	}
	read := func(f *sample.Frame, running bool) string {
		h := rendertest.DesignHUD()
		h.Running = running
		sf := render.NewImage565(&render.Metrics800x480)
		for _, r := range render.RecordTexts(sf, func() { render.Render(sf, f, h, true) }) {
			if strings.HasSuffix(r.S, "Vpp") {
				return r.S // CH1's is the first
			}
		}
		return ""
	}
	for _, c := range []struct {
		name    string
		f       *sample.Frame
		running bool
		want    string
	}{
		{"idle", record(7001, 120, 130), true, "400 mVpp"},
		{"busy within the refresh", record(7002, 80, 168), true, "3.52 Vpp"},
		{"stopped within the refresh", record(7003, 81, 168), false, "3.48 Vpp"},
	} {
		if got := read(c.f, c.running); got != c.want {
			t.Errorf("%s: the frame reads %q, want %q", c.name, got, c.want)
		}
	}
}
