package simdemo_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/simdemo/demotest"
)

// composition is a scope's profile and demo as the core keeps them.
func composition(t *testing.T, scope string) (profile, demo []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "compositions", scope+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct{ Profile, Demo string }
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	return []byte(fx.Profile), []byte(fx.Demo)
}

// AUTO in Bus on the bench's signals: SPI of 200 kHz, a packet every 422 us,
// is found with the level in the middle of the clock from every timebase; a CAN
// or FlexRay line that rests low is found and named inverted; a fast UART's
// trigger watches the UART, not the stronger line beside it.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestAutoInBusOnTheBench(t *testing.T) {
	const packet = "data=48692055AA0FF00A"
	spi := map[int]string{0: "bus.spi.data,0,3.3,1.65,rate=200k,idle=0.0001," + packet, 1: "bus.spi.clk,0,3.3,1.65,rate=200k,idle=0.0001," + packet}
	type bus struct {
		name     string
		lines    map[int]string
		proto    int
		inverted bool
		src      int // the trigger's source; -1: either line
		tdivs    []float64
	}
	cases := []bus{
		{"spi", spi, framecalc.ProtoSPI, false, -1, []float64{1e-6, 100e-6, 500e-6, 1e-3, 2e-3, 5e-3, 20e-3, 100e-3}},
		{"can inverted", map[int]string{0: "bus.canfd.rx,0,-3.3,1.65"}, framecalc.ProtoCAN, true, 0, []float64{500e-6, 5e-3}},
		{"flexray inverted", map[int]string{0: "bus.flexray.bus,0,-3.3,1.65"}, framecalc.ProtoFlexRay, true, 0, []float64{500e-6}},
	}
	long := make([]byte, 1500) // a message longer than any screen looked at: no idle to start on
	for i := range long {
		long[i] = byte(i*37 + i/7)
	}
	cases = append(cases, bus{"uart without a pause", map[int]string{0: fmt.Sprintf("bus.uart.tx,0,3.3,1.65,idle=0,baud=921600,data=%X", long), 1: "square,1000,5,2.5"}, framecalc.ProtoUART, false, 0, []float64{500e-6}})
	for _, baud := range []string{"921600", "1500000"} {
		cases = append(cases, bus{"uart " + baud, map[int]string{0: "bus.uart.tx,0,3.3,1.65,idle=0,baud=" + baud, 1: "square,1000,5,2.5"}, framecalc.ProtoUART, false, 0, []float64{500e-6}})
	}
	for _, scope := range []string{"open-sds1000cml", "open-sds800xhd"} {
		profile, demo := composition(t, scope)
		for _, c := range cases {
			for _, td := range c.tdivs {
				t.Run(fmt.Sprintf("%s/%s/%g", scope, c.name, td), func(t *testing.T) {
					t.Parallel()
					synctest.Test(t, func(t *testing.T) {
						st := demotest.AutoBus(t, profile, demo, 100*time.Millisecond, c.lines, map[string]any{"time.tdiv": td})
						d := st.Display
						num := func(k string) float64 { v, _ := st.Scope[k].(float64); return v }
						at := fmt.Sprintf("protocol %d inverted=%v %q; %g s/div, level %.2f V on C%g", d.DecProto, d.DecInverted, d.DecNote,
							num("tdiv_set_s"), num("trig_volts"), num("trig_source")+1)
						t.Log(at)
						if d.DecProto != c.proto || d.DecInverted != c.inverted {
							t.Errorf("found %s", at)
						}
						if v := num("trig_volts"); v < 1.2 || v > 2.1 {
							t.Errorf("the level is not in the middle of 0 to 3.3 V: %s", at)
						}
						if c.src >= 0 && num("trig_source") != float64(c.src) {
							t.Errorf("the trigger watches the wrong line: %s", at)
						}
						if c.proto == framecalc.ProtoSPI && num("tdiv_set_s") != 100e-6 {
							t.Errorf("not the timebase of the other entries: %s", at)
						}
					})
				})
			}
		}
	}
}

// AUTO and Auto-detect give no wrong name on the traffic that once had one, on a
// board that averages a slow record and on one that picks.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestBusTrafficIsNamedRight(t *testing.T) {
	for _, scope := range []string{"open-sds1000cml", "open-sds800xhd"} {
		t.Run(scope, func(t *testing.T) {
			profile, demo := composition(t, scope)
			demotest.BusTraffic(t, profile, demo, 2)
		})
	}
}
