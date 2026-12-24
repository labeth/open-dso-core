// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// The SDS1000CML+'s screen, which the package's tests draw on.
const (
	W = 800
	H = 480
)

var (
	m800     = &Metrics800x480
	fullPlot = fullPlotOf(m800)
)

// uartWave is n 8-bit codes of a UART line sending bytes LSB first, spb
// samples a bit, idle high around them (rendertest.UARTWave's).
// TRLC-LINKS: REQ-DSO-021
func uartWave(bytes []int, spb, n int) []uint8 {
	w := make([]uint8, 0, n)
	push := func(bit, k int) {
		v := uint8(40)
		if bit == 1 {
			v = 210
		}
		for range k {
			w = append(w, v)
		}
	}
	push(1, spb*8) // lead idle
	for _, b := range bytes {
		push(0, spb) // start
		for c := range 8 {
			push((b>>c)&1, spb) // LSB first
		}
		push(1, spb) // stop
		push(1, spb) // inter-byte idle
	}
	for len(w) < n { // trail idle
		w = append(w, 210)
	}
	return w[:n]
}

// partPlot is a plot that leaves right columns of the screen free, and top rows.
// TRLC-LINKS: REQ-DSO-211
func partPlot(right, top int) plotArea {
	p := fullPlot
	p.w = max(p.w-right, 200)
	if top > 0 {
		p.y0, p.h, p.top, p.bot = top, p.m.H-top, top, p.m.H-1
	}
	return p
}

// at565 is the RGB565 word canvas sf shows at (x, y).
// TRLC-LINKS: REQ-DSO-021
func at565(sf Canvas, x, y int) uint16 { return pack565(sf.At(x, y)) }
