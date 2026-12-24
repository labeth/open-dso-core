package demotest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/decode/synth"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/simdemo"
	"github.com/labeth/open-dso-core/uimodel"
)

// autoMisses are the protocols AUTO in Bus names no bus for, and why.
var autoMisses = map[string]string{
	"morse": "a dot of 60 ms: a message is longer than the slowest screen the search looks at",
}

// AutoNames holds AUTO in Bus to naming every protocol of the catalog on a
// scope's composition (its profile and its demo's file), a capture coming every
// pace: the search ends by the captures it has seen (panel.patience), not by a
// clock. Time is the test's own (synctest), so a loaded computer changes nothing:
// a protocol missing here is a fault of the search or of a decoder.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223, REQ-DSO-256
func AutoNames(t *testing.T, profile, demo []byte, pace time.Duration) {
	t.Helper()
	for i, p := range synth.Protocols() {
		t.Run(fmt.Sprintf("%v/%s", pace, p.Proto), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				got, want, note := autoNames(t, profile, demo, p, i+1, pace)
				if why := autoMisses[p.Proto]; why != "" {
					if got == want {
						t.Errorf("named: take it off autoMisses (%s)", why)
					}
					return
				}
				if got != want {
					t.Errorf("AUTO names %q: %s", got, note)
				}
			})
		})
	}
}

// autoNames is the bus AUTO in Bus names on the demo of a scope with protocol
// p's first variant on its inputs from the first-th on, a capture every pace;
// want is the protocol's own name.
// TRLC-LINKS: REQ-DSO-214
func autoNames(t *testing.T, profile, demo []byte, p synth.Protocol, first int, pace time.Duration) (got, want, note string) {
	t.Helper()
	s := synth.Variants(p.Proto)[0]
	bus, err := synth.Make(s, 0)
	if err != nil {
		t.Fatal(err)
	}
	volts := "3.3,1.65"
	switch p.Proto { // lines about 0 V
	case "arinc429":
		volts = "20,0"
	case "mil1553":
		volts = "14,0"
	}
	lines := map[int]string{}
	for i, role := range p.Roles {
		var spec strings.Builder
		fmt.Fprintf(&spec, "bus.%s.%s,0,%s", s.Proto, role, volts)
		for k, v := range s.Set {
			fmt.Fprintf(&spec, ",%s=%s", k, v)
		}
		lines[first+i] = spec.String()
	}
	st := AutoBus(t, profile, demo, pace, lines, nil)
	return framecalc.ResultName(st.Display.DecProto), bus.Proto, st.Display.DecNote
}

// AutoBus is AUTO in Bus on the demo of a scope with lines on its inputs (each
// a generator's signal, siggen, by its input's number, counted round), rows set
// before it, a capture every pace: the status once AUTO has ended and the
// captures after it are taken. Call it in a synctest bubble.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func AutoBus(t *testing.T, profile, demo []byte, pace time.Duration, lines map[int]string, rows map[string]any) (st Auto) {
	t.Helper()
	d, err := simdemo.ParseDemo(demo)
	if err != nil {
		t.Fatal(err)
	}
	var h http.Handler
	b, _ := Start(t, profile, d, simdemo.Options{Version: "test", Serve: func(x http.Handler) { h = x }})
	b.SetFrameInterval(pace)
	for h == nil {
		time.Sleep(time.Millisecond)
	}
	do := func(method, path, body string, v any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
		if err := json.NewDecoder(w.Body).Decode(v); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	status := func() (st Auto) {
		do(http.MethodGet, "/api/panel/wait?seq=0&timeout_ms=1", "", &st.Status)
		return st
	}
	var res map[string]any
	set := func(row string, v any) {
		body, err := json.Marshal(map[string]any{"row": row, "value": v})
		if err != nil {
			t.Fatal(err)
		}
		do(http.MethodPost, "/api/sheets/set", string(body), &res)
	}
	do(http.MethodPost, "/api/panel", `{"workspace":"bus"}`, &res)
	n := b.Signals().Inputs()
	for ch := range n {
		if err := b.Signals().Set(ch, "dc,0,0,0"); err != nil {
			t.Fatal(err)
		}
	}
	for in, spec := range lines {
		if err := b.Signals().Set(in%n, spec); err != nil {
			t.Fatal(err)
		}
		do(http.MethodPost, "/api/sheets/set", fmt.Sprintf(`{"row":"ch%d.on","text":"On"}`, in%n+1), &res)
	}
	time.Sleep(500 * time.Millisecond)
	set("bus.protocol", framecalc.ProtoOff)
	for row, v := range rows {
		set(row, v)
	}
	time.Sleep(500 * time.Millisecond)
	before := status().AutosetDone
	do(http.MethodPost, "/api/panel", `{"button":"auto","for":"bus"}`, &res)
	t0 := time.Now()
	for st = status(); st.AutosetBusy || st.AutosetDone == before; st = status() {
		if time.Since(t0) > 10*time.Minute {
			t.Fatal("AUTO does not end")
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(5*pace + time.Second)
	st = status()
	do(http.MethodGet, "/api/status", "", &st.Scope)
	return st
}

// Auto is what AUTO in Bus left: the panel's status and the scope's.
type Auto struct {
	uimodel.Status
	Scope map[string]any
}
