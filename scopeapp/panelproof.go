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
// pass drew or not, and draws the same frame and heads-up state afresh.

// PageReader is a Screen whose page on show can be read back.
type PageReader interface {
	// ReadShown copies the page the panel scans out now, RGB565 little-endian
	// and tightly packed, into dst (display goroutine).
	ReadShown(dst []byte) error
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
	reply := make(chan *webserver.PanelProof, 1)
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
		return *p, nil
	case <-t.C:
		return webserver.PanelProof{}, errNoProof
	}
}

// freshPage is frame f under hud on a canvas that keeps nothing.
// TRLC-LINKS: REQ-DSO-168
func freshPage(back render.Canvas, f *sample.Frame, hud render.HUD, live bool) *render.Image565 {
	if _, ok := back.(*render.Image565); !ok {
		return nil
	}
	c := render.NewImage565(back.Metrics())
	render.Render(c, f, hud, live)
	return c
}

// proofOf compares the page on show with fresh; nil when it cannot be read.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func (d *display) proofOf(scr Screen, fresh *render.Image565, seq uint64, drawn bool) *webserver.PanelProof {
	r, ok := scr.(PageReader)
	if !ok || fresh == nil {
		return nil
	}
	page := make([]byte, len(fresh.Pix))
	if err := r.ReadShown(page); err != nil {
		d.env.Logf("display: read the panel's page: %v", err)
		return nil
	}
	m := fresh.Metrics()
	p := &webserver.PanelProof{Seq: seq, Drawn: drawn}
	both := image.NewRGBA(image.Rect(0, 0, m.W, 2*m.H))
	for i := range m.W * m.H {
		a, b := binary.LittleEndian.Uint16(page[2*i:]), binary.LittleEndian.Uint16(fresh.Pix[2*i:])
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
	if enc.Encode(&buf, both) != nil {
		return nil // not reached: a fixed-size image into a memory buffer
	}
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
