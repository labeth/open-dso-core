// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"sync"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A colour skin (design.Skins) is a set of token overrides. The package's
// colours are variables, set from the tokens in one place (setSkin); a
// picture names its skin in its view (wsview.Layout.Skin), and every entry
// point that draws holds that skin for as long as it draws (useSkin). The
// display loop, a screen grab for the web page and the touch input's layout
// may draw at the same time: with one skin they do not wait for each other,
// and a change of skin waits until the pictures under way are done.

// skin is the skin the package's colours are in now.
var skin struct {
	sync.RWMutex // held for reading while drawing, for writing to change skin
	n            int
	face         int  // the typeface, an index of design.Typefaces
	light        bool // dark ink on a light plot
	dim          bool // for a dark room: no bright colour
}

// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func init() { setSkin(0) }

// setSkin puts every colour of the package, and what is mixed from them, in
// skin n (the default for one there is not). skin is held for writing. A
// colour is a variable that one of the functions called here sets
// (TestEveryColourFollowsTheSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func setSkin(n int) {
	skin.n = skinOf(n)
	sty = styleOf(design.Skins[skin.n].Scheme)
	bright := func(c Color) int {
		r, g, b := c.channels()
		return (int(r) + int(g) + int(b)) / 3
	}
	skin.light, skin.dim = bright(tok("plot")) > 127, bright(tok("text")) > 127 && bright(tok("text")) < 170
	paletteColours()
	shellColours()
	pillColours()
	dimColours()
	plotColours()
	readColours()
	visualColours()
}

// contrast is the WCAG contrast of two colours as an RGB565 display shows
// them.
// TRLC-LINKS: REQ-DSO-322
func contrast(a, b Color) float64 {
	lum := func(c Color) float64 {
		r, g, b := c565(pack565(c)).channels()
		lin := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	}
	la, lb := lum(a), lum(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// skinOf is n when it is a skin, else the default.
// TRLC-LINKS: REQ-DSO-322
func skinOf(n int) int {
	if n < 0 || n >= len(design.Skins) {
		return 0
	}
	return n
}

// useSkin puts the package's colours in l's skin and its text in l's
// typeface, and holds them until the caller, done drawing, calls
// skin.RUnlock. In both already it costs an uncontended read lock.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-324
func useSkin(l *wsview.Layout) {
	n, face := skinOf(l.Skin), typefaceOf(l.Typeface)
	for {
		skin.RLock()
		if skin.n == n && skin.face == face {
			return
		}
		skin.RUnlock()
		skin.Lock()
		if skin.n != n {
			setSkin(n)
		}
		if skin.face != face {
			setTypeface(face)
		}
		skin.Unlock()
	}
}

// useSkinOf is useSkin for hud's picture. The loading indicator's HUD holds
// only the busy state: it keeps the skin of the picture it is drawn into.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-322
func useSkinOf(hud *HUD) {
	if hud.UI.Layout == (wsview.Layout{}) {
		skin.RLock()
		return
	}
	useSkin(&hud.UI.Layout)
}

// useDarkSkin is useSkin for a picture that is black by design (the screen
// saver): Night's colours in place of a light skin's dark ink.
// TRLC-LINKS: REQ-DSO-221, REQ-DSO-322
func useDarkSkin(hud *HUD) {
	useSkin(&hud.UI.Layout)
	if skin.light {
		skin.RUnlock()
		l := hud.UI.Layout
		l.Skin = 0
		useSkin(&l)
	}
}

// invertLayer turns every pixel of a trace layer into its complement.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func invertLayer(l Canvas) {
	switch m := l.(type) {
	case *Image565:
		for y := range m.h {
			p := m.pix[y*m.s : y*m.s+m.w]
			for i := range p {
				p[i] = ^p[i]
			}
		}
	case *Image32:
		for y := range m.h {
			p := m.pix[y*m.s : y*m.s+m.w]
			for i := range p {
				p[i] ^= 0xffffff
			}
		}
	}
}

// blitInverted copies the complement of src's bright enough pixels onto d:
// BlitBright for an inverted trace layer.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func blitInverted(d, src Canvas) {
	switch m := d.(type) {
	case *Image565:
		s, ok := src.(*Image565)
		if !ok || s.w != m.w || s.h != m.h {
			return
		}
		for y := range m.h {
			dr := m.pix[y*m.s : y*m.s+m.w]
			for i, c := range s.pix[y*s.s : y*s.s+m.w] {
				if c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
					dr[i] = ^c
				}
			}
		}
	case *Image32:
		s, ok := src.(*Image32)
		if !ok || s.w != m.w || s.h != m.h {
			return
		}
		for y := range m.h {
			dr := m.pix[y*m.s : y*m.s+m.w]
			for i, c := range s.pix[y*s.s : y*s.s+m.w] {
				if c&0xffffff != 0 && (c>>19&0x1f)+(c>>11&0x1f)+(c>>3&0x1f) >= 3 {
					dr[i] = (c ^ 0xffffff) | m.opaque
				}
			}
		}
	}
}

// picture is a colour of a thing drawn as it looks (a piano's keys): the
// same in every skin but the dark room's, where it is half as bright.
// TRLC-LINKS: REQ-DSO-281, REQ-DSO-322
func picture(c Color) Color {
	if skin.dim {
		return blend(c, RGB(0, 0, 0), 8)
	}
	return c
}
