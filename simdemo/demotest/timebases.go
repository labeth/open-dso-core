package demotest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeapp"
	scpihost "github.com/labeth/open-dso-core/scpi/host"
	"github.com/labeth/open-dso-core/testenv"
)

// lcdShot is what the scope's own display showed of its newest frame.
type lcdShot struct {
	TdivS float64 `json:"tdiv"` // the frame's timebase
	Hz    float64 `json:"hz"`   // the sample rate in the header
	Roll  bool    `json:"roll"`
	Held  bool    `json:"held"` // the newest sample is no captured one
	Chans int     `json:"chans"`
	Plot  [4]int  `json:"plot"` // the graticule: x, y, width, height
}

// timebaseWalk is a scope's application over a simulated board, driven to
// each timebase by the browser driver (walk_browser.mjs).
type timebaseWalk struct {
	sim *simboard.Board
	env *scopeapp.Env

	mu   sync.Mutex
	last lcdShot
}

// Timebases walks a scope's application, options o over the simulated board
// sim (rolling as the scope does, simboard.Config.Roll), from its fastest
// time/div to its slowest with one channel on and with both, in a browser:
// at each the web page draws the trace the scope's own display draws, and
// both give the same sample rate; a view that rolls moves.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-071, REQ-DSO-298
func Timebases(t *testing.T, sim *simboard.Board, o scopeapp.Options) {
	t.Helper()
	if testing.Short() {
		t.Skip("a browser run")
	}
	testenv.NeedNode(t)
	w := &timebaseWalk{sim: sim}
	var web http.Handler
	started := make(chan *scopeapp.Env, 1)
	o.Logf, o.Mark, o.MemoryLimit = t.Logf, nil, 0
	o.Listen, o.SCPIHost = "", scpihost.Config{} // the host's own ports stay free
	o.Serve = func(h http.Handler) { web = h }
	o.Display = scopeapp.Display{OnFrame: w.onFrame} // the simulated board's framebuffer
	o.Started = func(env *scopeapp.Env) { started <- env }
	ctx, stop := context.WithCancel(context.WithoutCancel(t.Context()))
	done := make(chan error, 1)
	go func() { done <- scopeapp.Run(ctx, sim, o) }()
	select {
	case w.env = <-started:
	case err := <-done:
		stop()
		t.Fatalf("the application ended: %v", err)
	}
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("the application ended: %v", err)
		}
	})

	mux := http.NewServeMux()
	mux.HandleFunc("POST /walk/set", w.set)
	mux.HandleFunc("GET /walk/lcd", w.lcd)
	mux.Handle("/", web)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	var tdivs []string
	for _, s := range sim.Profile().Timebase.TdivS {
		tdivs = append(tdivs, strconv.FormatFloat(s, 'g', -1, 64))
	}
	cmd := exec.CommandContext(t.Context(), "node", "walk_browser.mjs", srv.URL, strings.Join(tdivs, ","), //nolint:gosec // G204: the test server and the profile's numbers
		strconv.FormatFloat(sim.Profile().Timebase.RollFromS, 'g', -1, 64))
	cmd.Dir = testenv.WebDir(t)
	out, err := cmd.CombinedOutput()
	t.Logf("walk_browser.mjs:\n%s", out)
	switch {
	case strings.Contains(string(out), "SKIP:"):
		testenv.SkipBrowser(t, "%s", strings.TrimSpace(string(out)))
	case err != nil:
		t.Fatalf("walk_browser.mjs: %v", err)
	case !strings.Contains(string(out), "ALL PASS"):
		t.Fatal("walk_browser.mjs did not report ALL PASS")
	}
}

// onFrame keeps what the display's picture of frame f says.
// TRLC-LINKS: REQ-DSO-298
func (w *timebaseWalk) onFrame(f *sample.Frame, hud *render.HUD) {
	if f == nil {
		return
	}
	s := lcdShot{TdivS: f.Snapshot.TdivS, Hz: hud.RecordHz, Roll: f.Flags.Has(sample.Roll)}
	for _, tr := range f.Traces {
		if !tr.Unread {
			s.Chans++
		}
		if n := len(tr.Held); n > 0 {
			s.Held = tr.Held[n-1]
		}
	}
	s.Plot[0], s.Plot[1], s.Plot[2], s.Plot[3] = render.ShellPlot(&render.Metrics800x480, f, *hud)
	w.mu.Lock()
	w.last = s
	w.mu.Unlock()
}

// lcd answers with the newest picture's shot.
// TRLC-LINKS: REQ-DSO-298
func (w *timebaseWalk) lcd(rw http.ResponseWriter, _ *http.Request) {
	w.mu.Lock()
	s := w.last
	w.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(s)
}

// set puts the scope at a time/div with the first n channels on, and
// signals of freq hertz on its inputs: two divisions high on C1, 1.2 on C2
// below it.
// TRLC-LINKS: REQ-DSO-298
func (w *timebaseWalk) set(rw http.ResponseWriter, r *http.Request) {
	var q struct {
		TdivS float64 `json:"tdiv"`
		Freq  float64 `json:"freq"`
		Chans int     `json:"chans"`
	}
	err := json.NewDecoder(r.Body).Decode(&q)
	if err == nil {
		err = w.sim.Signals().SetMany(map[int]string{0: fmt.Sprintf("sine,%g,2,0", q.Freq), 1: fmt.Sprintf("triangle,%g,1.2,-1.9", q.Freq)})
	}
	if err == nil {
		err = w.env.Model.Change(func(st *instrument.State) error {
			st.TimeDivS, st.Running, st.Sweep = q.TdivS, true, hal.Auto
			for i := range st.Channels {
				c := &st.Channels[i]
				c.On, c.VoltsDiv, c.OffsetV, c.Probe, c.Coupling = i < q.Chans, 1, 0, 1, hal.DC
			}
			return nil
		})
	}
	if err != nil {
		http.Error(rw, err.Error(), http.StatusBadRequest)
		return
	}
	_, _ = rw.Write([]byte("{}"))
}
