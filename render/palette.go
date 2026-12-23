// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strconv"

	"github.com/labeth/open-dso-core/design"
)

// The display palette: each colour is a token of the shared palette
// (open-dso-core/design), so the display and the web UI cannot diverge.
var (
	colAxis, colBG, colBoxBg, colC1, colC2, colCursor   Color
	colDim, colGrid, colInfo, colMath, colMenuBg, colOK Color
	colSR, colStale, colTrig, colWarn                   Color
)

// colChans are the channels' trace colours, C1 first: tokens c1, c2, ...
var colChans []Color

// paletteColours are the palette's colours in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func paletteColours() {
	colAxis = tok("axis")
	colBG = tok("screen")
	colBoxBg = tok("lcd-box")
	colC1 = tok("c1")
	colC2 = tok("c2")
	colCursor = tok("cursor")
	colDim = tok("dim")
	colGrid = tok("grid")
	colInfo = tok("text")
	colMath = tok("math")
	colMenuBg = tok("lcd-menu")
	colOK = tok("run")
	colSR = tok("sr")
	colStale = tok("stop")
	colTrig = tok("trigger")
	colWarn = tok("warn")
	colMask = tok("mask")
	colChans = colChans[:0]
	for i := 1; ; i++ {
		name := "c" + strconv.Itoa(i)
		if _, ok := design.Tokens[name]; !ok {
			return
		}
		colChans = append(colChans, tok(name))
	}
}

// chanColor is channel ch's trace colour (none, below 0, is C1's); past the
// palette's channel tokens the colours repeat.
// TRLC-LINKS: REQ-DSO-021
func chanColor(ch int) Color { return colChans[max(ch, 0)%len(colChans)] }

// chanName is channel ch's name, C1 first.
// TRLC-LINKS: REQ-DSO-021
func chanName(ch int) string {
	if ch >= 0 && ch < MaxChans {
		return chanNames[ch]
	}
	return "C" + strconv.Itoa(ch+1)
}

// chanNames are the channels' names, made once: the readouts name them
// every frame.
var chanNames = func() (n [MaxChans]string) {
	for i := range n {
		n[i] = "C" + strconv.Itoa(i+1)
	}
	return n
}()

// tok is the shared palette's colour of that name in the skin shown. Only
// the functions setSkin calls use it, so every colour follows the skin
// (TestEveryColourFollowsTheSkin). A name the palette lacks is a programming
// error, caught at start and by the tests.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func tok(name string) Color {
	c, ok := design.Skins[skin.n].Colour(name)
	if !ok {
		panic("lcd: palette has no token " + name)
	}
	return rgb(c.R, c.G, c.B)
}
