// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "testing"

// The frame writes a value with a space before its unit, micro as µ and a
// channel as CH1, whatever the shared texts say, and leaves the rest.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func TestShellText(t *testing.T) {
	for _, c := range [][2]string{
		{"3V", "3 V"},
		{"-680mV", "−680 mV"},
		{"500us/div", "500 µs/div"},
		{"1MHz", "1 MHz"},
		{"100 us", "100 µs"},
		{"10 use", "10 use"},
		{"2.61dBV", "2.61 dBV"},
		{"C1 Vpp", "CH1 Vpp"},
		{"UART 31250 8N1 on C1  -  6 packets", "UART 31250 8N1 on CH1  –  6 packets"},
		{"C1+C2 1V 500us  shown", "CH1+CH2 1 V 500 µs  shown"},
		{"1x", "1×"},
		{"52deg", "52°"},
		{"max|d| 300mV  rms 12mV  50.0% in 0.5div", "max |Δ| 300 mV  rms 12 mV  50.0% in 0.5 div"},
		{"dt 1ms  1/dt 1kHz", "Δt 1 ms  1/Δt 1 kHz"},
		{"1M (auto)", "1M (auto)"},
		{"20k", "20k"},
		{"SDS00012.PNG", "SDS00012.PNG"},
		{"8N1", "8N1"},
		{"48 69 A5", "48 69 A5"},
		{"48 69 20 55 AA 0F F0 0A", "48 69 20 55 AA 0F F0 0A"},
		{"0A", "0A"},
		{"0x0A 1B 2C 3D 4E 5F", "0x0A 1B 2C 3D 4E 5F"},
		{"100A", "100A"},
		{"S/DIV: span", "S/DIV: span"},
		{"3.00 V", "3.00 V"},
		{"+-50 cents", "±50 cents"},
		{"0.0315 V/us", "0.0315 V/µs"},
		{"C1 ---", "CH1 —"},
		{"C1-C2", "CH1−CH2"},
		{"-Width", "−Width"},
		{"DC -10mV", "DC −10 mV"},
		{"F2-F4 at 10-90%", "F2-F4 at 10-90%"},
	} {
		if got := shText(c[0]); got != c[1] {
			t.Errorf("shText(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if n := testing.AllocsPerRun(50, func() { _ = shText("C1 500us") }); n != 0 {
		t.Errorf("a kept text allocates %v times", n)
	}
	if got := shHeading("NO BUS FOUND"); got != "No bus found" {
		t.Errorf("shHeading = %q", got)
	}
	if got := shHeading("SCOPE: X-Y"); got != "Scope: X-Y" {
		t.Errorf("shHeading = %q", got)
	}
	if got := shHeading("UART AND LINE BUSES"); got != "UART and line buses" {
		t.Errorf("shHeading = %q", got)
	}
}
