// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestUSBPDMessageNamesByRevision: a PD 3 message is named by its five-bit
// type and its extended bit, a PD 2.0 one by four bits and no extended bit;
// an extended message sent in one piece is read to the length its own header
// gives. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-235, REQ-DSO-073
func TestUSBPDMessageNamesByRevision(t *testing.T) {
	const pd2, pd3, ext = 1 << 6, 2 << 6, 1 << 15
	var js jsVecs
	for _, tc := range []struct {
		head int
		objs []uint32
		want string
	}{
		{pd3 | 0x01, nil, "GoodCRC"},
		{pd3 | 0x11, nil, "GetSrcCapExt"},
		{pd3 | 0x13, nil, "FR_Swap"},
		{pd3 | 0x14, nil, "GetPPSStatus"},
		{pd3 | 0x10, nil, "NotSupported"},
		{pd3 | 0x18, nil, "GetRevision"},
		{pd3 | 0x1F, nil, "9F"}, // no such type: the byte
		{pd3 | 0x01 | 1<<12, []uint32{0x0801912C}, "SrcCap"},
		{pd3 | 0x09 | 2<<12, []uint32{0x0801912C, 0x1234}, "EPRRequest"},
		{pd3 | 0x0C | 1<<12, []uint32{0x31000000}, "Revision"},
		{pd3 | ext | 0x01 | 1<<12, []uint32{0x00008002}, "SrcCapExt"}, // chunked, 2 bytes
		{pd3 | ext | 0x11 | 1<<12, []uint32{0x00008002}, "EPRSrcCap"},
		{pd3 | ext | 0x1E | 1<<12, []uint32{0x00008002}, "VDMExt"},
		{pd2 | 0x03, nil, "Accept"},
		{pd2 | 0x13, nil, "Accept"}, // reserved bits set: not PD 3's names
		{pd2 | ext | 0x04 | 1<<12, []uint32{0x0801912C}, "SnkCap"},
	} {
		w := synth.NewLine(6e6)
		w.Add(0, 100e-6)
		synth.PDMessage(w, synth.PDSOP, tc.head, tc.objs, false)
		c := w.Codes()
		r := js.add(c, nil, 1/6e6, nil, USBPD(c, 1/6e6, USBPDCfg{}))
		if !r.OK || !strings.HasPrefix(r.Text, "SOP "+tc.want+" ") || strings.Contains(r.Text, "!") || !strings.HasSuffix(r.Text, " EOP") {
			t.Errorf("header %04X: ok %v %q, want %s", tc.head, r.OK, r.Text, tc.want)
		}
	}
	// six bytes in one piece: the extended header 0006 and the bytes are two
	// objects' worth here, the header's object count 0
	w := synth.NewLine(6e6)
	w.Add(0, 100e-6)
	synth.PDMessage(w, synth.PDSOP, pd3|ext|0x02, []uint32{0x22110006, 0x66554433}, false)
	c := w.Codes()
	r := js.add(c, nil, 1/6e6, nil, USBPD(c, 1/6e6, USBPDCfg{}))
	if !strings.HasPrefix(r.Text, "SOP Status 80 06 00 11 22 33 44 55 66 ") || strings.Contains(r.Text, "!") || !strings.HasSuffix(r.Text, " EOP") {
		t.Errorf("one piece: %q", r.Text)
	}
	js.check(t)
}
