// ENGMODEL-OWNER-UNIT: FU-DSO-SIMBOARD

package simdemo_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	"github.com/labeth/open-dso-core/simdemo"
)

// Asking for the samples of a record for the measurements leaves the record as
// it is: neither its rate nor its length changes, at a fast, a middle and a
// slow time/div.
// TRLC-LINKS: REQ-DSO-414, REQ-DSO-010
func TestMeasuringLeavesTheRecordAsItIs(t *testing.T) {
	profile, err := os.ReadFile("testdata/profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	demo, err := os.ReadFile("testdata/demo.json")
	if err != nil {
		t.Fatal(err)
	}
	d, err := simdemo.ParseDemo(demo)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	up, ended := make(chan *scopeapp.Env, 1), make(chan error, 1)
	go func() {
		ended <- simdemo.Run(ctx, profile, d, simdemo.Options{
			Version: "test", Started: func(_ *simboard.Board, env *scopeapp.Env) { up <- env },
		})
	}()
	var env *scopeapp.Env
	select {
	case env = <-up:
	case err := <-ended:
		t.Fatalf("the demo ended before it started: %v", err)
	}
	e, ok := env.HALScope.Engine().(interface{ LeaseMeasure(d time.Duration) })
	if !ok {
		t.Fatal("the engine has no lease for measurements")
	}
	type record struct {
		seq    uint64
		depth  int
		every  float64
		points int
	}
	next := func(tdiv float64, after uint64) (r record) {
		t.Helper()
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
			env.Frames.WithFrame(func(f *sample.Frame) {
				if f != nil && f.Seq > after && f.Snapshot.TdivS == tdiv {
					r = record{f.Seq, f.Depth, f.SampleS, f.WinPoints}
				}
			})
			if r.seq != 0 {
				return r
			}
		}
		t.Fatalf("no new record at %g s/div in a minute", tdiv)
		return r
	}
	for _, tdiv := range []float64{1e-6, 200e-6, 5e-3} {
		if a := env.UI.SheetSet("time.tdiv", tdiv, ""); !a.OK {
			t.Fatalf("%g s/div: %s", tdiv, a.Error)
		}
		plain := next(tdiv, 0)
		e.LeaseMeasure(10 * time.Second)
		for last, n := plain.seq, 0; n < 12; n++ {
			r := next(tdiv, last)
			last = r.seq
			if r.depth != plain.depth || r.every != plain.every {
				t.Fatalf("%g s/div: a record of %d samples every %g s is one of %d every %g s while it is measured", tdiv, plain.depth, plain.every, r.depth, r.every)
			}
		}
		e.LeaseMeasure(0)
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("the demo ended: %v", err)
	}
}
