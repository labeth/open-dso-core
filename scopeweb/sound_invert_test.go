// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/scopeweb"
	"github.com/labeth/open-dso-core/webserver"
)

// oneTake is an audio stream and its take: a rising mark of each channel.
type oneTake struct{ marks []engine.SoundMark }

// TRLC-LINKS: REQ-DSO-265
func (oneTake) LeaseSound(time.Duration) {}

// TRLC-LINKS: REQ-DSO-265
func (oneTake) SoundInfo() engine.SoundInfo { return engine.SoundInfo{} }

// TRLC-LINKS: REQ-DSO-265
func (oneTake) SoundWait(uint64, time.Duration) uint64 { return 0 }

// TRLC-LINKS: REQ-DSO-265
func (s oneTake) SoundRead(uint64, int, []uint16, []uint16) engine.SoundBlock {
	return engine.SoundBlock{Scales: []engine.SoundScale{{VdivV: [2]float64{1, 1}, OffV: [2]float64{.5, .5}}}, Marks: s.marks}
}

// TRLC-LINKS: REQ-DSO-265
func (s oneTake) SoundTake() *engine.SoundTake {
	return &engine.SoundTake{SoundBlock: s.SoundRead(0, 0, nil, nil), ID: 1, HasTrig: true, TrigCh: 1, TrigRising: true}
}

// The pages hear and draw an inverted channel as the scope shows it: its volts
// turned over, its edges with them, and the engine's own marks untouched.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-275, REQ-DSO-020
func TestSoundOfAnInvertedChannel(t *testing.T) {
	s := oneTake{[]engine.SoundMark{{At: 1, Ch: 0, Rising: true}, {At: 2, Ch: 1, Rising: true}}}
	src, ok := scopeweb.New(scopeweb.Config{Scales: turnedScales{}, Parts: scopeweb.Parts{Sound: s, SoundTakes: s}}).Sound()
	if !ok {
		t.Fatal("no stream")
	}
	takes, ok := src.(webserver.SoundTakes)
	if !ok {
		t.Fatal("no takes")
	}
	tk := takes.Take()
	c := tk.Scales[0]
	if !(c.VPC[0] > 0) || c.VPC[1] != -c.VPC[0] || c.Off[1] != -c.Off[0] || c.Off[0] == 0 {
		t.Errorf("C2 is inverted: the scales are %+v", c)
	}
	if !tk.Marks[0].Rising || tk.Marks[1].Rising || tk.TrigRising {
		t.Errorf("C2 is inverted: marks %+v, the trigger rises %v", tk.Marks, tk.TrigRising)
	}
	if !s.marks[1].Rising {
		t.Error("the engine's marks were turned")
	}
}
