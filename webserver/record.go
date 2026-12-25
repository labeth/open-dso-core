// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/webserver/wire"
)

// recordWaitMax bounds /api/record.bin's wait for a record.
const recordWaitMax = 10 * time.Second

// recordKeep is the largest record sent while the next is taken: longer ones
// are held in memory one at a time.
const recordKeep = 2 << 20

// RecordNever is the refusal no retry changes: this acquisition serves no
// sampled records (the page's Live audio stops on it).
const RecordNever = "this acquisition cannot serve sampled records"

// hRecord serves one whole sampled record of both channels, taken every
// ?sample_s or finer, captured after the request (?wait_ms, at most 10 s,
// 4 s by default): the BUS Visual view decodes digital audio from it (the
// live frames carry a screen's few thousand values, the record up to the
// memory's half million a channel). The reply is a little-endian uint32
// header length, the JSON header (wire.RecordReply) and the codes, C1's
// then C2's (or, as the header's chans names them, each channel's in turn). One record is taken at a time. A record refused (another under
// way, none in time, none this acquisition can serve) is a 409 naming why.
// TRLC-LINKS: REQ-DSO-280
func (s *Server) hRecord(w http.ResponseWriter, r *http.Request) {
	want, err := strconv.ParseFloat(r.URL.Query().Get("sample_s"), 64)
	if err != nil || !(want >= 2e-9) || want > 1 {
		http.Error(w, "sample_s: the sample interval wanted, in seconds (2e-9 or more)", http.StatusBadRequest)
		return
	}
	if !s.recordBusy.CompareAndSwap(false, true) {
		w.Header().Set("Retry-After", "1")
		recordRefused(w, "another record is being taken: one at a time")
		return
	}
	var free sync.Once
	release := func() { free.Do(func() { s.recordBusy.Store(false) }) }
	defer release()
	wait := 4 * time.Second
	if ms, err := strconv.Atoi(r.URL.Query().Get("wait_ms")); err == nil && ms > 0 {
		wait = min(time.Duration(ms)*time.Millisecond, recordWaitMax)
	}
	rs, ok := s.sc.Records()
	if !ok {
		recordRefused(w, RecordNever)
		return
	}
	rec, err := rs.Take(r.Context(), want, wait)
	if err != nil {
		// the scope's state, not the server, keeps the record from coming: a conflict, said why
		recordRefused(w, err.Error())
		return
	}
	if rec.Release != nil {
		defer rec.Release()
	}
	hdr, codes := recordChans(rec)
	if len(rec.Chans) == 0 {
		n := min(len(rec.C1), len(rec.C2))
		hdr = wire.RecordReply{
			Seq: rec.Seq, N: n, SampleS: rec.SampleS, TdivS: rec.TdivS,
			Vpc1: rec.Vpc[0], Vpc2: rec.Vpc[1], Off1V: rec.Off[0], Off2V: rec.Off[1],
		}
		codes = [][]byte{rec.C1[:n], rec.C2[:n]}
	}
	head := wire.RecordHead(hdr)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	if rec.Release == nil && len(codes)*hdr.N <= recordKeep {
		release() // on its way it holds up no other; one in the scope's own memory does
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(head)+len(codes)*hdr.N))
	// a piece at a time from the scope's own memory: a program that stops
	// reading holds it no longer than one piece's time
	if !writeWithin(w, head, longPieceTime) {
		return
	}
	for _, c := range codes {
		for p := range slices.Chunk(c, longPiece) {
			if !writeWithin(w, p, longPieceTime) {
				return // net/http ends the connection of a reply cut short
			}
		}
	}
}

// recordRefused answers a record refused for the scope's state: 409 and why.
// TRLC-LINKS: REQ-DSO-280
func recordRefused(w http.ResponseWriter, why string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(wire.RecordReply{Err: why})
}

// recordChans are the header and the codes of a record of any channels, none
// without Chans: the header names them
// (chans) with their scales, vpc1/off1_v and vpc2/off2_v those of C1 and C2
// where the record has them.
// TRLC-LINKS: REQ-DSO-280
func recordChans(rec wire.Record) (wire.RecordReply, [][]byte) {
	if len(rec.Chans) == 0 {
		return wire.RecordReply{}, nil
	}
	n := len(rec.Chans[0].Codes)
	for _, c := range rec.Chans {
		n = min(n, len(c.Codes))
	}
	hdr := wire.RecordReply{Seq: rec.Seq, N: n, SampleS: rec.SampleS, TdivS: rec.TdivS}
	codes := make([][]byte, 0, len(rec.Chans))
	for _, c := range rec.Chans {
		hdr.Chans = append(hdr.Chans, c.Ch)
		hdr.Vpc = append(hdr.Vpc, c.Vpc)
		hdr.Off = append(hdr.Off, c.Off)
		switch c.Ch {
		case 0:
			hdr.Vpc1, hdr.Off1V = c.Vpc, c.Off
		case 1:
			hdr.Vpc2, hdr.Off2V = c.Vpc, c.Off
		}
		codes = append(codes, c.Codes[:n])
	}
	return hdr, codes
}
