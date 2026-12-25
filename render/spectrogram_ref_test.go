// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// pushMags scrolls the waterfall down one row and paints the half spectrum
// mags (peak its largest) as the top row.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) pushMags(mags []float64, peak float64) {
	sg.scroll(1)
	if sg.rows < sgRows {
		sg.rows++
	}
	sg.keepRow(0, mags, peak, 1)
	n := 1
	if sg.rescale() {
		n = sg.rows
	}
	sg.paint(n)
}

// Rows reports how many waterfall rows have been painted (debug/status).
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) Rows() int { return sg.rows }
