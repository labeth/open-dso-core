// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"bytes"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// hdLook is a folder for every picture the goldens are made of.
var hdLook = flag.String("hd-look", "", "a folder for the touch layout's goldens and contact sheets")

// hdPNG is a picture with a palette, a third of the size of one without.
// TRLC-LINKS: REQ-DSO-401
func hdPNG(tb testing.TB, sf *render.Image32) []byte {
	tb.Helper()
	m := sf.Metrics()
	im := image.NewPaletted(image.Rect(0, 0, m.W, m.H), nil)
	at := map[color.RGBA]uint8{}
	for y := range m.H {
		for x := range m.W {
			c := sf.At(x, y)
			k := color.RGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255}
			if c == render.Transparent {
				k = color.RGBA{}
			}
			i, ok := at[k]
			if !ok {
				if len(im.Palette) == 256 {
					return render.EncodePNG(sf)
				}
				i = uint8(len(im.Palette))
				at[k], im.Palette = i, append(im.Palette, k)
			}
			im.Pix[y*im.Stride+x] = i
		}
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&b, im); err != nil {
		tb.Fatal(err)
	}
	return b.Bytes()
}

// hdDraw is scene s in a skin and a typeface, its traces by software.
// TRLC-LINKS: REQ-DSO-401
func hdDraw(s *hdScene, skin, face int) *render.Image32 {
	v := *s.view
	v.Skin, v.Typeface = skin, face
	v.State.OwnColours = design.Skins[skin].OwnTraces()
	sf := render.NewImage32(&render.Metrics1024x600, hal.XRGB8888)
	(&render.HD{}).RenderHD(sf, s.f, &v, false)
	return sf
}

// hdSkins are the skins of the goldens: the one a screen of this size starts
// with (design.DefaultLook), in which the design was accepted, a second scheme,
// a light one and one for the colour-blind.
var hdSkins = []string{"night", "flint-night", "day", "night-cvd"}

// Every picture of the frozen design, drawn as it was accepted.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-404, REQ-DSO-408, REQ-DSO-410, REQ-DSO-411, REQ-DSO-416, REQ-DSO-417
func TestHDGoldens(t *testing.T) {
	scenes := hdSceneList(t)
	for _, name := range hdSkins {
		skin := hdSkinNo(t, name)
		for i := range scenes {
			s := &scenes[i]
			t.Run(name+"/"+s.name, func(t *testing.T) {
				got := hdPNG(t, hdDraw(s, skin, 0))
				if *hdLook != "" {
					if err := os.WriteFile(filepath.Join(*hdLook, name+"_"+s.name+".png"), got, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				rendertest.Check(t, filepath.Join("testdata", "hd", name), s.name, got, rendertest.MaxDiffPixels, *updateGolden)
			})
		}
	}
}

// pngOf reads a picture.
// TRLC-LINKS: REQ-DSO-401
func pngOf(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) }
