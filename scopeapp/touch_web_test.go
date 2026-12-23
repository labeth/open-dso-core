// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine/fanout"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/panel"
	"github.com/labeth/open-dso-core/webserver"
)

// touchBoard is a fake board with a touch screen, and F-keys when keys names
// them.
type touchBoard struct {
	*halfake.Board
	keys []string
}

// TRLC-LINKS: REQ-DSO-418
func (b touchBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.Display.Touch, p.Inputs.Keys = true, b.keys
	return p
}

// The page gets the touch layout's drawers when the scope's screen is touch
// first, and what the application says of its board reaches the layout.
// TRLC-LINKS: REQ-DSO-418
func TestTouchDrawersOfATouchScreen(t *testing.T) {
	b := halfake.New(halfake.Config{Channels: 4})
	env, stop := run(t, b)
	defer stop()
	for _, x := range []struct {
		name  string
		board hal.Board
		want  bool
	}{
		{"touch first", touchBoard{b, nil}, true},
		{"touch and F-keys", touchBoard{b, []string{"F1"}}, false},
		{"no touch", b, false},
	} {
		for _, told := range []bool{false, true} {
			e, asked := *env, false
			e.Board = x.board
			o := Options{}
			if told {
				o.Touch = func(*Env) panel.HDOptions { asked = true; return panel.HDOptions{} }
			}
			if err := buildUI(&e, o); err != nil {
				t.Fatal(err)
			}
			sc, err := buildWeb(&e, o)
			if err != nil {
				t.Fatal(err)
			}
			src, ok := sc.(webserver.DrawersSource)
			if got := ok && src.TouchDrawers() != nil; got != x.want || asked != (told && x.want) {
				t.Errorf("%s: drawers %v, the board's facts asked for %v", x.name, got, asked)
			}
		}
	}
}

// oneFrame is a source of the frames it is sent.
type oneFrame chan *sample.Frame

// TRLC-LINKS: REQ-DSO-020
func (c oneFrame) Consume() (*sample.Frame, bool) {
	select {
	case f := <-c:
		return f, true
	default:
		return nil, false
	}
}

// A copy of the touch layout says the figures of the record it shows, though
// the loop that draws the screen has not had that record yet: else every other
// picture a page takes shows the statistics as old.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-403
func TestTouchCopyIsOfItsRecord(t *testing.T) {
	b := halfake.New(halfake.Config{Channels: 4})
	env, stop := run(t, b)
	defer stop()
	e := *env
	e.Board, e.Frames = touchBoard{b, nil}, fanout.NewFrames()
	if err := buildUI(&e, Options{}); err != nil {
		t.Fatal(err)
	}
	if r := e.UI.RemoteWorkspace("measure"); r.Error != "" {
		t.Fatal(r.Error)
	}
	src, over := make(oneFrame), make(chan struct{})
	defer close(over)
	go e.Frames.Run(src, over)
	d := &display{env: &e, chans: 4}
	dst := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
	for i := range 4 {
		codes := make([]uint8, 1000)
		for k := range codes {
			codes[k] = uint8(128 + 60*math.Sin(float64(k)/20+float64(i)))
		}
		f := &sample.Frame{
			Seq: uint64(i + 1), ContentID: uint64(i + 1), WinPoints: 1000, TriggerAt: 500, SampleS: 1e-6, AcqDecim: 1,
			Snapshot: sample.Settings{TdivS: 1e-4}, Status: sample.Status{Triggered: true},
			Traces: []sample.Trace{{Codes8: codes, Valid: 1000, Scale: sample.Scale{Zero: 128, PerCode: .04}, CodesPerDiv: 25}},
		}
		src <- f
		if e.Frames.WaitNext(f.Seq-1, time.Minute) != f.Seq {
			t.Fatal("no frame")
		}
		d.touch(dst, i%2 == 0)
		v := &d.copy.view
		if len(v.Measure.Rows) == 0 {
			t.Fatal("no measurements")
		}
		if m := v.Measure.Rows[0].Mean; v.Seq != f.Seq || m.Seq != f.Seq || m.Stale {
			t.Errorf("record %d: the copy is of %d, its mean %+v", f.Seq, v.Seq, m)
		}
	}
}
