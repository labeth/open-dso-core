// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import "math"

// Screen says what of a record a Y-T screen shows. One rule for every surface:
// the screen is ten divisions of the time/div of now, whatever time/div the
// record was taken at. A record held by a stop, or shown until the first one at
// a new time/div is there, is drawn at the scale the axis says: a faster one
// shows less of it, larger, a slower one all of it, smaller, with nothing beside
// it. What stands at the trigger position stays there.
type Screen struct {
	Valid int     // the record's samples
	Cols  int     // those across the screen at its own time/div (Frame.WinPoints), 0: all
	Edge  float64 // the trigger's sample; below 0 for none
	Pos   float64 // the trigger's place across the screen
	Tdiv  float64 // the record's own time/div, 0 when it does not say
	Now   float64 // the time/div of now
	Zoom  int     // the zoom about the screen's middle, below 2 for none
	Off   float64 // its pan, a part of the record
}

// screenLeast is the fewest samples a magnified screen shows.
const screenLeast = 8

// Stretch is the time/div of now over the record's own: 1 when it is the same
// or either is not known.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-404
func (s Screen) Stretch() float64 {
	if s.Tdiv > 0 && s.Now > 0 && math.Abs(s.Tdiv/s.Now-1) > .01 {
		return s.Now / s.Tdiv
	}
	return 1
}

// Window is the span of samples across the screen, and the sample at that
// stands at part pos of it. A record without a trigger has its middle in the
// middle of its own screen.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-404
func (s Screen) Window() (at, span, pos float64) {
	cols, pos := s.Cols, s.Pos
	if cols <= 0 {
		cols = s.Valid
	}
	if at = s.Edge; at < 0 {
		at = float64(s.Valid)/2 + (pos-.5)*float64(cols)
	}
	if s.Zoom > 1 {
		cols = max(cols/s.Zoom, screenLeast)
		at, pos = at+s.Off*float64(s.Valid), .5
	}
	return at, float64(cols) * s.Stretch(), pos
}
