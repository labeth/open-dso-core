// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"time"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/webserver"
)

// The panel's proof: what the panel really shows beside what it should. The
// web's screen.png draws a picture of its own, on a canvas that keeps
// nothing; the panel's page is drawn with the strips kept from the pictures
// before, skipped while its signature stays, copied and flipped. A pixel
// left over by any of that is on no screen.png. Asked for one, the display
// loop reads the page the panel scans out at the end of its pass, whether the
// pass drew or not, and draws the same frame and heads-up state afresh, with
// the readouts and the held places the page was drawn with (render.DrawnWith): a
// readout is refreshed by the clock, and the readings go back into the plot at
// the sixtieth picture that has room for them; what changed between the two
// drawings is no pixel left over, and the second drawing is no picture more. The two pages are compared and encoded by who
// asked: that takes seconds on a busy core, and the display would stand.

// PageReader is a Screen whose page on show can be read back.
type PageReader interface {
	// ReadShown copies the page the panel scans out now, RGB565 little-endian
	// and tightly packed, into dst (display goroutine).
	ReadShown(dst []byte) error
}

// proofPages are the page on show and the same picture drawn afresh.
type proofPages struct {
	page  []byte
	fresh *render.Image565
	seq   uint64
	drawn bool // the page was drawn in the same pass
}

// errNoProof is why a display with a page has no proof to give now.
var errNoProof = errors.New("the display is asleep or busy, or its page could not be read")

// panelProof asks the display loop for a proof; at once, with
// ErrNoPanelPage, where none runs over a page that can be read: no display,
// a screen without one, or the touch layout.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func (d *display) panelProof() (webserver.PanelProof, error) {
	if !d.paged.Load() {
		return webserver.PanelProof{}, webserver.ErrNoPanelPage
	}
	reply := make(chan *proofPages, 1)
	t := time.NewTimer(shotWait)
	defer t.Stop()
	select {
	case d.proofs <- reply:
	case <-t.C:
		return webserver.PanelProof{}, errNoProof
	}
	select {
	case p := <-reply:
		if p == nil {
			return webserver.PanelProof{}, errNoProof
		}
		return p.compare(), nil
	case <-t.C:
		return webserver.PanelProof{}, errNoProof
	}
}

// freshPage is frame f under hud on a canvas that keeps nothing, with the
// readouts and places the page was drawn with.
// TRLC-LINKS: REQ-DSO-168
func freshPage(back render.Canvas, f *sample.Frame, hud render.HUD, live bool, with *render.DrawnWith) *render.Image565 {
	if _, ok := back.(*render.Image565); !ok {
		return nil
	}
	c := render.NewImage565(back.Metrics())
	with.Again(func() { render.Render(c, f, hud, live) })
	return c
}

// proofOf reads the page on show beside fresh; nil when it cannot be read.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func (d *display) proofOf(scr Screen, fresh *render.Image565, seq uint64, drawn bool) *proofPages {
	r, ok := scr.(PageReader)
	if !ok || fresh == nil {
		return nil
	}
	page := make([]byte, len(fresh.Pix))
	if err := r.ReadShown(page); err != nil {
		d.env.Logf("display: read the panel's page: %v", err)
		return nil
	}
	return &proofPages{page, fresh, seq, drawn}
}

// compare counts the pixels the two pages differ in and draws one over the
// other.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func (pp *proofPages) compare() webserver.PanelProof {
	m := pp.fresh.Metrics()
	p := webserver.PanelProof{Seq: pp.seq, Drawn: pp.drawn}
	both := image.NewRGBA(image.Rect(0, 0, m.W, 2*m.H))
	for i := range m.W * m.H {
		a, b := binary.LittleEndian.Uint16(pp.page[2*i:]), binary.LittleEndian.Uint16(pp.fresh.Pix[2*i:])
		x, y := i%m.W, i/m.W
		if a != b {
			p.Diff++
			p.Box = p.Box.Union(image.Rect(x, y, x+1, y+1))
		}
		put565(both, x, y, a)
		put565(both, x, y+m.H, b)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = enc.Encode(&buf, both) // a fixed-size image into a memory buffer: it cannot fail
	p.PNG = buf.Bytes()
	return p
}

// put565 sets a pixel of img from an RGB565 word, as screen.png writes it.
// TRLC-LINKS: REQ-DSO-161
func put565(img *image.RGBA, x, y int, c uint16) {
	o := img.PixOffset(x, y)
	d := img.Pix[o : o+4]
	d[0], d[1], d[2], d[3] = uint8(c>>11)<<3, uint8(c>>5&0x3f)<<2, uint8(c&0x1f)<<3, 255
}
