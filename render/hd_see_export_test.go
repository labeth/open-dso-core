// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "image"

// HDTextRun and HDMark are what a picture's texts and marks were.
type (
	HDTextRun = hdTextRun
	HDMark    = hdMark
)

// HDSee gathers the texts and the marks that draw draws.
// TRLC-LINKS: REQ-DSO-401
func HDSee(draw func()) (runs []HDTextRun, marks []HDMark) {
	hdTextSeen = func(r hdTextRun) { runs = append(runs, r) }
	hdMarkSeen = func(m hdMark) { marks = append(marks, m) }
	defer func() { hdTextSeen, hdMarkSeen = nil, nil }()
	draw()
	return runs, marks
}

// HDStripWindow is where a window of the record stands on the memory strip.
// TRLC-LINKS: REQ-DSO-404
func HDStripWindow(r image.Rectangle, w [2]float64) (from, to int) { return hdStripWindow(r, w) }

// HDTokNames are the tokens the picture uses.
// TRLC-LINKS: REQ-DSO-322
func HDTokNames() []string { return hdTokNames[:] }

// HDContrast is the contrast of two colours, 1 to 21.
// TRLC-LINKS: REQ-DSO-322
func HDContrast(a, b Color) float64 { return contrast(a, b) }

// HDPalette is the picture's colours in a skin, by their tokens.
// TRLC-LINKS: REQ-DSO-322
func HDPalette(skin int) map[string]Color {
	var p hdPalette
	p.take(skin)
	m := map[string]Color{}
	for i, n := range hdTokNames {
		m[n] = p.c[i]
	}
	return m
}

// HDFirstSkin puts the small scopes' package-wide skin and typeface back to
// what a start of the program has.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func HDFirstSkin() {
	skin.Lock()
	defer skin.Unlock()
	setSkin(0)
	setTypeface(0)
}
