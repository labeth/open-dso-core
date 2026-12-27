// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

// BodeBand is the peak of a sweep's n gains, in the order of frequency, and the
// first points beside it, below and above, that lie more than 3 dB under it; -1
// for a side the sweep does not reach. The one rule of the screen and the page.
// TRLC-LINKS: REQ-DSO-216
func BodeBand(n int, gain func(int) float64) (peak, lower, upper int) {
	for i := range n {
		if gain(i) > gain(peak) {
			peak = i
		}
	}
	lower, upper = peak, peak
	under := func(i int) bool { return gain(i) < gain(peak)-3 }
	for lower >= 0 && !under(lower) {
		lower--
	}
	for upper < n && !under(upper) {
		upper++
	}
	if upper == n {
		upper = -1
	}
	return peak, lower, upper
}
