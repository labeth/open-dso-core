package session

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/webserver/wire"
)

// frameWaitMs is how long a frame request waits for a frame after the one
// it names.
const frameWaitMs = 2000

// rawFrame reads the scope's current record as it serves it for a page's
// own decoding.
// TRLC-LINKS: REQ-DSO-295
func rawFrame(ctx context.Context, c *Client, since uint64) (*sample.Frame, error) {
	b, _, err := c.Do(ctx, http.MethodGet, fmt.Sprintf("/api/frame.bin?raw=1&full=1&since=%d&waitms=%d", since, frameWaitMs), nil)
	if err != nil {
		return nil, err
	}
	return frameOfWire(b)
}

// maxTraces is the most channels a frame may name: more than any scope has.
const maxTraces = 16

// frameOfWire is a served raw frame as a sample frame: one trace per channel,
// in channel order.
// TRLC-LINKS: REQ-DSO-295
func frameOfWire(b []byte) (*sample.Frame, error) {
	wf, err := wire.DecodeFrame(b)
	if err != nil {
		return nil, err
	}
	h := wf.Header
	f := &sample.Frame{SampleS: h.SampleS, TriggerAt: h.TriggerAt, Seq: h.Seq}
	n := 0
	for _, t := range wf.Traces {
		if t.Ch < 0 || t.Ch >= maxTraces {
			return nil, fmt.Errorf("a trace of channel %d", t.Ch)
		}
		for len(f.Traces) <= t.Ch {
			f.Traces = append(f.Traces, sample.Trace{Ch: len(f.Traces)})
		}
		tr := &f.Traces[t.Ch]
		tr.Format = sampleFormat(t.Fmt)
		tr.Codes8, tr.Codes16 = t.Codes.U8, t.Codes.U16
		tr.Valid = t.Codes.Len()
		if n == 0 || (tr.Valid > 0 && tr.Valid < n) {
			n = tr.Valid
		}
	}
	if n == 0 {
		return nil, errors.New("the raw frame holds no samples")
	}
	f.SetLen(n)
	return f, nil
}

// sampleFormat is a wire code format as package sample's.
// TRLC-LINKS: REQ-DSO-295
func sampleFormat(w wire.CodeFormat) sample.CodeFormat {
	var st sample.StorageKind
	_ = st.UnmarshalText([]byte(w.Storage)) // an unknown storage leaves none: the trace then has no codes to read
	return sample.CodeFormat{Bits: w.Bits, Storage: st, Shift: w.Shift, Frac: w.Frac, Min: w.Min, Max: w.Max, Mid: w.Mid}
}

// decodePackets decodes f with the panel's decode settings as the scope's
// packet list does, and returns each packet as text.
// TRLC-LINKS: REQ-DSO-295
func decodePackets(f *sample.Frame, d uimodel.Display) []string {
	p := framecalc.Params(d.DecProto, d.DecBaud, d.DecDataBaud, d.DecChA, d.DecChB, d.DecCPOL, d.DecCPHA, d.DecLSB, d.DecFormat, d.DecDelayNs, d.DecParity, d.DecInverted)
	valid := framecalc.Valid(f)
	res := framecalc.Decode(f, p)
	var out []string
	for _, pk := range analysis.Packets(res, valid) {
		out = append(out, packetText(pk))
	}
	return out
}

// packetText is one packet as text: its address, its bytes in hex and,
// when they are printable, as quoted text; a cut packet is marked.
// TRLC-LINKS: REQ-DSO-295
func packetText(p analysis.Packet) string {
	var b strings.Builder
	if p.HasAddr {
		rw := "W"
		if p.Read {
			rw = "R"
		}
		fmt.Fprintf(&b, "@%02X%s ", p.Addr, rw)
	}
	b.WriteString(hex.EncodeToString(p.Bytes))
	if printable(p.Bytes) {
		fmt.Fprintf(&b, " %q", string(p.Bytes))
	}
	if !p.Complete {
		b.WriteString(" (cut)")
	}
	if p.Err != "" {
		b.WriteString(" err:" + p.Err)
	}
	return b.String()
}

// printable reports whether b is non-empty printable ASCII.
// TRLC-LINKS: REQ-DSO-295
func printable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return len(b) > 0
}

// packetBytesText is every complete packet's bytes run together, with
// unprintable bytes as \xNN, so an expectation can look for a message.
// TRLC-LINKS: REQ-DSO-295
func packetBytesText(f *sample.Frame, d uimodel.Display) string {
	p := framecalc.Params(d.DecProto, d.DecBaud, d.DecDataBaud, d.DecChA, d.DecChB, d.DecCPOL, d.DecCPHA, d.DecLSB, d.DecFormat, d.DecDelayNs, d.DecParity, d.DecInverted)
	var b strings.Builder
	for _, pk := range analysis.Packets(framecalc.Decode(f, p), framecalc.Valid(f)) {
		for _, c := range pk.Bytes {
			if c >= 0x20 && c <= 0x7e {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, `\x%02x`, c)
			}
		}
	}
	return b.String()
}
