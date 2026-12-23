// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import "time"

// FalseTrigger is one hardware edge trigger counted in Stats.FalseTriggers:
// its record shows no edge through the level where the board says it fired.
// It holds what explains it: the trigger, the capture, and what the record
// shows instead. Codes are on the 8-bit view.
type FalseTrigger struct {
	At         time.Time `json:"at"`
	Count      uint64    `json:"count"`       // Stats.FalseTriggers with this one
	CaptureGen uint64    `json:"capture_gen"` // the settings the capture was made with
	Channel    int       `json:"channel"`     // 0: C1
	Rising     bool      `json:"rising"`
	LevelV     float64   `json:"level_v"`
	Auto       bool      `json:"auto"` // the sweep: AUTO, else NORMAL or SINGLE
	TdivS      float64   `json:"tdiv_s"`
	SampleS    float64   `json:"sample_s"` // a frame value's time
	Envelope   bool      `json:"envelope"` // the frame holds (min, max) pairs
	Channels   []int     `json:"channels"` // captured
	Index      float64   `json:"index"`    // the board's trigger point, in frame values
	LevelCode  float64   `json:"level_code"`
	AtCode     float64   `json:"at_code"` // the record there
	MinCode    float64   `json:"min_code"`
	MaxCode    float64   `json:"max_code"` // the extremes over the span the check looks at
	// EdgeS is the time from the board's trigger point to the nearest edge
	// through the level in the trigger's direction, when EdgeFound.
	EdgeS     float64 `json:"edge_s"`
	EdgeFound bool    `json:"edge_found"`
}

// falseTrigKeep is how many of the last false triggers are kept.
const falseTrigKeep = 16

// NoteFalseTrigger counts a hardware edge trigger whose record has no edge
// at the index (NoteTrigger) and keeps what it was (OWNER).
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func (m *Model) NoteFalseTrigger(e FalseTrigger) {
	m.NoteTrigger(true)
	m.mu.Lock()
	defer m.mu.Unlock()
	e.Count = m.trig.falses
	if len(m.trig.kept) == falseTrigKeep {
		m.trig.kept = append(m.trig.kept[:0], m.trig.kept[1:]...)
	}
	m.trig.kept = append(m.trig.kept, e)
}

// FalseTriggers are the last ones counted, the oldest first.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func (m *Model) FalseTriggers() []FalseTrigger {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]FalseTrigger{}, m.trig.kept...)
}
