// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"
	"math"
)

// The FFT's plot and its table of peaks: where a frequency and a level stand,
// and which row a finger is on. View has no field for the window, its
// resolution bandwidth, a logarithmic axis and the distortion; until it has,
// they are marks without an ID (which nobody can drag), told by Value.ID.
const (
	SpecWindow     = "fft.rbw"        // Text: the window's name; Value: its resolution bandwidth
	SpecLog        = "fft.log"        // there while the frequency axis is logarithmic
	SpecDistortion = "fft.distortion" // Value: the harmonics against H1, %
	SpecView       = "fft.view"       // Text: the view that is chosen, when it is not the spectrum
)

// The grips on the FFT's plot. From is the part of the plot's width from its
// left, and the level in divisions below the top, which is 0.
const (
	GripMarker = "fft.marker"
	GripSecond = "fft.second"
)

// SpecDivs is how many divisions of level (Spectrum.PerDiv) the FFT's plot has.
const SpecDivs = 10

// SpecMark is the mark that tells id of the spectrum, nil when there is none.
// TRLC-LINKS: REQ-DSO-403
func (v *View) SpecMark(id string) *Mark {
	for i := range v.Marks {
		if v.Marks[i].Value.ID == id {
			return &v.Marks[i]
		}
	}
	return nil
}

// FreqAxis is the FFT's frequency axis from edge to edge.
type FreqAxis struct {
	Low, High float64 // Hz
	Log       bool
}

// FreqAxis is the axis of v's spectrum. Its centre is the frequency in the
// plot's middle: on a logarithmic axis the root of the product of the ends.
// TRLC-LINKS: REQ-DSO-403
func (v *View) FreqAxis() FreqAxis {
	c, s := v.FFT.Centre.V, v.FFT.Span.V
	if v.SpecMark(SpecLog) == nil {
		return FreqAxis{Low: c - s/2, High: c + s/2}
	}
	high := (s + math.Sqrt(s*s+4*c*c)) / 2
	return FreqAxis{Low: high - s, High: high, Log: true}
}

// Centre is the frequency in the middle of the axis.
// TRLC-LINKS: REQ-DSO-403
func (a FreqAxis) Centre() float64 { return a.Hz(.5) }

// Part is where frequency hz stands, as a part of the plot's width: 0 at the
// left, 1 at the right, less or more beside it.
// TRLC-LINKS: REQ-DSO-403
func (a FreqAxis) Part(hz float64) float64 {
	if !(a.High > a.Low) {
		return 0
	}
	if a.Log {
		if !(a.Low > 0) || !(hz > 0) {
			return -1
		}
		return math.Log(hz/a.Low) / math.Log(a.High/a.Low)
	}
	return (hz - a.Low) / (a.High - a.Low)
}

// Hz is the frequency at a part of the plot's width.
// TRLC-LINKS: REQ-DSO-403
func (a FreqAxis) Hz(part float64) float64 {
	if a.Log && a.Low > 0 {
		return a.Low * math.Pow(a.High/a.Low, part)
	}
	return a.Low + part*(a.High-a.Low)
}

// SpecField is the part of the FFT's plot that has the levels: above the
// frequency ruler.
// TRLC-LINKS: REQ-DSO-401
func (f *Frame) SpecField() image.Rectangle {
	r := f.Plot
	r.Max.Y -= rulerH
	return r
}

// SpecY is the row of a level, in divisions below the plot's top (0 or less).
// TRLC-LINKS: REQ-DSO-401
func (f *Frame) SpecY(div float64) int {
	r := f.SpecField()
	return r.Min.Y + int(min(max(-clampTo(div, 1000), 0), SpecDivs)*float64(r.Dy())/SpecDivs+.5)
}

// specGrip is where a mark on the FFT's plot can be taken: at the level it
// marks, the finger's place above it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func specGrip(f *Frame, m *Mark) Grip {
	r := f.SpecField()
	at := image.Pt(column(r, m.From[0], [2]float64{0, 1}), f.SpecY(m.From[1]))
	g := gripAt(m.ID, at.Sub(image.Pt(0, specFlagUp)), r)
	g.At = image.Pt(min(max(at.X, r.Min.X), r.Max.X-1), min(max(at.Y, r.Min.Y), r.Max.Y))
	return g
}

// specFlagUp is how far above its level a marker's flag has its middle.
const specFlagUp = 20

// The table of peaks takes the first rows of the FFT drawer's first page: a
// header, rows of peaks, and the distortion below them.
const (
	DrawerFFT   = "fft"
	PeakSlots   = 4 // drawer rows
	PeakHeadH   = 24
	PeakRowH    = 48
	PeakRows    = 4
	peakTableH  = PeakSlots * DrawerRowH
	peakInsetPx = 4 // the drawer's edge
)

// PeakTable is where the table of peaks stands, empty when it does not.
// TRLC-LINKS: REQ-DSO-401
func PeakTable(f *Frame, v *View) image.Rectangle {
	if d := &v.Drawer; !v.State.Drawer || f.Drawer.Empty() || v.State.Workspace != FFT || d.ID != DrawerFFT || d.Page > 1 {
		return image.Rectangle{}
	}
	top := f.Drawer.Min.Y + DrawerTitleH
	return image.Rect(f.Drawer.Min.X+peakInsetPx, top, f.Drawer.Max.X, top+peakTableH)
}

// PeakFirst is the place in Spectrum.Peaks of the table's first row: where a
// finger moved it, else so that the chosen peak is in sight.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func PeakFirst(s *Spectrum) int {
	at := s.Chosen - 1 - PeakRows/2
	if s.First > 0 {
		at = s.First - 1
	}
	return min(max(at, 0), max(len(s.Peaks)-PeakRows, 0))
}

// PeakAt is the peak a finger is on in the table, from 1; 0 none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func PeakAt(f *Frame, v *View, at image.Point) int {
	r := PeakTable(f, v)
	if !at.In(r) || at.Y < r.Min.Y+PeakHeadH {
		return 0
	}
	row := (at.Y - r.Min.Y - PeakHeadH) / PeakRowH
	if n := PeakFirst(&v.FFT) + row + 1; row < PeakRows && n <= len(v.FFT.Peaks) {
		return n
	}
	return 0
}
