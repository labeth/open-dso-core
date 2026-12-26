// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
)

// A UART is named with the parity it is read with, in its name and in the
// facts beside it.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-244
func TestAUARTIsNamedByItsFraming(t *testing.T) {
	c, _, _ := newC(t)
	if r := c.SheetSet("bus.protocol", nil, "UART"); !r.OK {
		t.Fatal(r.Error)
	}
	for parity, want := range map[string]string{"Auto": "8N1", "None": "8N1", "Even": "8E1", "Odd": "8O1"} {
		if r := c.SheetSet("bus.parity", nil, parity); !r.OK {
			t.Fatal(r.Error)
		}
		s := c.snap()
		if name := busNameNow(s); !strings.HasPrefix(name, "UART 115200 "+want+" on ") {
			t.Errorf("parity %s: %q", parity, name)
		}
		if f := busFacts(s, nil, -1, "uart")[1]; f.Value != "115200 · "+want {
			t.Errorf("parity %s: facts say %q", parity, f.Value)
		}
	}
	c.mu.Lock()
	c.decParity, c.decLayer = parityEven, "sbus"
	c.mu.Unlock()
	if name := busNameNow(c.snap()); !strings.Contains(name, "8E2") {
		t.Errorf("S.BUS: %q", name)
	}
}

// A rate is in bit/s wherever it is read, and typed with any of the unit's
// names.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func TestARateIsInBitsASecond(t *testing.T) {
	c, _, _ := newC(t)
	for _, typed := range []string{"500kbit/s", "500kb/s", "500kbps", "500k"} {
		if r := c.SheetSet("bus.bit_rate", nil, typed); !r.OK {
			t.Fatalf("%s: %s", typed, r.Error)
		}
		if got := rowText(c, "bus.bit_rate"); got != "500kbit/s" {
			t.Errorf("%s reads %s", typed, got)
		}
	}
}
