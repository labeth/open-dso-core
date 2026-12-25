// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// The gaps between an SWD bus's transfers read as a SENT frame of five data
// nibbles whose CRC checks by chance, beside one that does not: no name.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestOneShortFrameIsNoSENT(t *testing.T) {
	bus, err := synth.Make(synth.Variants("swd")[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range sweepScopes {
		if l, _ := sweepLookOn(busWaves(bus), "swd", sc, 10e-6, 135); l.found && l.res.Proto == "sent" {
			t.Errorf("on the %s an SWD bus is named SENT: %s", sc.name, l.res.Text)
		}
	}
}

// Nor do an SPI clock's bursts, read as one frame with the status nibble, which
// no CRC covers, 7 or 6 by a sample's place, beside others that do not check.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestAStatusNibbleMakesNoSecondFrame(t *testing.T) {
	bus, err := synth.Make(synth.Variants("spi")[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	waves := busWaves(bus)
	for _, sc := range sweepScopes {
		for _, place := range []int{6, 29, 48, 105, 138, 144, 154, 162} {
			if l, _ := sweepLookOn(waves, "spi", sc, 50e-6, place); l.found && l.res.Proto == "sent" {
				t.Errorf("on the %s, place %d, an SPI bus is named SENT: %s", sc.name, place, l.res.Text)
			}
		}
	}
}

// A long record of a SENT sensor is named though a few of its many frames do not
// read: its valid ones are of the usual length. (Counted over all the frames, 637
// nibbles of 640 made it a line of short ones, which one bad frame refuses.)
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestALongSENTRecordWithBadFramesIsNamed(t *testing.T) {
	bus, err := synth.Make(synth.Variants("sent")[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	waves := busWaves(bus)
	for _, place := range []int{0, 1, 4, 5, 8, 9, 13} {
		if l, _ := sweepLookOn(waves, "sent", sweepScopes[0], 5e-3, place); !l.found || l.res.Proto != "sent" {
			t.Errorf("place %d: named %q: %s", place, l.res.Proto, l.res.Error)
		}
	}
}

// A USB packet that reads whole keeps its name beside two short SENT frames, unlike
// one another, that check by chance.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestTwoShortFramesAreNoSENT(t *testing.T) {
	bus, err := synth.Make(synth.Variants("usbls")[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	waves := busWaves(bus)
	for place, want := range map[int]string{98: "usbls", 132: "usbls"} {
		if l, _ := sweepLookOn(waves, "usbls", sweepScopes[1], 10e-6, place); l.res.Proto != want {
			t.Errorf("place %d: named %q (%s), want %q", place, l.res.Proto, l.res.Text, want)
		}
	}
}
