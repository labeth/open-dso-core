package simboard

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/keytable"
	"github.com/labeth/open-dso-core/sample"
)

// The bench's hand makes the events the board's key table says: a press
// alone where the panel reports no release, a turn split into the steps
// one event carries, a shared knob refused for a channel not selected
// until its key is pressed.
// TRLC-LINKS: REQ-DSO-1001
func TestHandFollowsTheKeyTable(t *testing.T) {
	b, err := New(Config{
		Profile: hal.Profile{
			Channels: 2, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
			Inputs: hal.InputSpec{Keys: []string{"run", "ch1", "ch2", "ch1vdivpush", "ch2vdivpush"}, Knobs: []string{"tdiv", "ch1vdiv", "ch2vdiv"}},
		},
		KeyTable: keytable.Table{
			Keys: []keytable.Key{
				{Panel: "run", Name: "run"},
				{Panel: "ch1", Name: "ch1", Release: true, Selects: 1},
				{Panel: "ch2", Name: "ch2", Release: true, Selects: 2},
				{Panel: "vpush", Name: "ch{ch}vdivpush", Release: true},
				{Panel: "nav"},
			},
			Knobs: []keytable.Knob{{Panel: "tdiv", Name: "tdiv", Max: 1}, {Panel: "vscale", Name: "ch{ch}vdiv", Max: 255}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := http.NewServeMux()
	for _, r := range b.bench().Routes {
		h.Handle(r.Pattern, r.Handler)
	}
	post := func(body string) (string, []string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sim/input", strings.NewReader(body)))
		var evs []string
		for {
			select {
			case ev := <-b.events:
				if ev.Kind == hal.KnobEvent {
					evs = append(evs, fmt.Sprintf("%s%+d", ev.Knob, ev.Steps))
				} else {
					evs = append(evs, fmt.Sprintf("%s:%v", ev.Key, ev.Down))
				}
				continue
			case <-time.After(10 * time.Millisecond):
			}
			return strings.TrimSpace(rec.Body.String()), evs
		}
	}
	for _, c := range []struct{ body, want string }{
		{`{"key":"run"}`, "[run:true]"},
		{`{"panel":"run"}`, "[run:true]"},
		{`{"knob":"tdiv","steps":-3}`, "[tdiv-1 tdiv-1 tdiv-1]"},
		{`{"panel":"vscale","detents":4}`, "[ch1vdiv+4]"},
		{`{"knob":"ch2vdiv","steps":1}`, "[]"}, // C1 is selected
		{`{"panel":"ch2"}`, "[ch2:true ch2:false]"},
		{`{"knob":"ch2vdiv","steps":1}`, "[ch2vdiv+1]"},
		{`{"panel":"vpush"}`, "[ch2vdivpush:true ch2vdivpush:false]"},
		{`{"panel":"nav"}`, "[]"},
	} {
		reply, evs := post(c.body)
		if got := fmt.Sprint(evs); got != c.want {
			t.Errorf("%s: %s (%s), want %s", c.body, got, reply, c.want)
		}
	}
	if reply, _ := post(`{"knob":"ch2vdiv","steps":1}`); !strings.Contains(reply, `"ok":true`) {
		t.Errorf("C2 selected: %s", reply)
	}
}

// The reports of one request arrive in their order; one bad report and none
// of them does.
// TRLC-LINKS: REQ-DSO-1001
func TestHandTouches(t *testing.T) {
	b, err := New(Config{Profile: hal.Profile{
		Channels: 1, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
		Display: hal.DisplaySpec{W: 100, H: 50, Touch: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ body, want string }{
		{`{"touch":{"x":1,"y":2}}`, "0:1,2:true 0:1,2:false "},
		{`{"touches":[{"x":1,"y":2,"gesture":"down","id":0},{"x":9,"y":2,"gesture":"down","id":1},{"x":3,"y":2,"gesture":"move","id":0},{"x":3,"y":2,"gesture":"up","id":0}]}`, "0:1,2:true 1:9,2:true 0:3,2:true 0:3,2:false "},
		{`{"touches":[{"x":1,"y":2,"gesture":"down"},{"gesture":"wave"}]}`, ""},
	} {
		b.hInput(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sim/input", strings.NewReader(c.body)))
		var got strings.Builder
		for len(b.events) > 0 {
			ev := <-b.events
			fmt.Fprintf(&got, "%d:%d,%d:%v ", ev.Contact, ev.TouchX, ev.TouchY, ev.Down)
		}
		if got.String() != c.want {
			t.Errorf("%s: %s, want %s", c.body, &got, c.want)
		}
	}
}

// Reports keep the times between them that they had on the page, though they
// come in one request or late; another page's clock begins again.
// TRLC-LINKS: REQ-DSO-1001
func TestHandTouchTimes(t *testing.T) {
	b, err := New(Config{Profile: hal.Profile{
		Channels: 1, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
		Display: hal.DisplaySpec{W: 100, H: 50, Touch: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var at []time.Time
	b.OnTouch(func(_ hal.InputEvent, t time.Time) { at = append(at, t) })
	post := func(body string) {
		b.hInput(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sim/input", strings.NewReader(body)))
	}
	post(`{"touches":[{"gesture":"down","t":60000},{"gesture":"up","t":60080}]}`)
	time.Sleep(300 * time.Millisecond) // the next is late: 50 ms after on the page
	post(`{"touches":[{"gesture":"down","t":60130}]}`)
	post(`{"touches":[{"gesture":"down","t":500},{"gesture":"up","t":590}]}`)
	if len(at) != 5 || len(b.events) > 0 {
		t.Fatalf("%d reports, %d events", len(at), len(b.events))
	}
	for i, want := range map[int]time.Duration{1: 80 * time.Millisecond, 2: 50 * time.Millisecond, 4: 90 * time.Millisecond} {
		if d := at[i].Sub(at[i-1]); (d - want).Abs() > time.Millisecond {
			t.Errorf("report %d is %v after the last, want %v", i, d, want)
		}
	}
	if ago := time.Since(at[4]); ago < 0 || ago > time.Second {
		t.Errorf("the other page's last report is %v ago", ago)
	}
}
