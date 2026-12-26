// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The Bus workspace of the touch layout: the list, the bytes under the trace
// and the plot's window are all made from the one packet that is chosen.

// hdBusWindow is how many packets the view lists about the chosen one; the
// list shows about six at once.
const hdBusWindow = 48

// hdRowBytes is how many bytes of a packet its row writes out.
const hdRowBytes = 16

// hdRowCells is how many cells a packet has at the most: past it they are
// narrower than a column even when the packet fills the plot.
const hdRowCells = 1024

// hdBusKey is what the listed packets depend on.
type hdBusKey struct {
	first, live *Packet
	n, nLive    int
	ana         frameKey
	proto       int
	layer       string
	part        bool
}

// hdBusRows are the packets the view lists. What stands on all of them (facts)
// is made once a list, the rows once a choice.
type hdBusRows struct {
	made   bool
	key    hdBusKey
	errs   []int32 // the packets with an error, by their place in the list
	live   []int32 // the packet of the record that each of the list is, -1 none
	cuts   int     // how many of the list the record cuts
	sorted bool    // the decode's spans are in the record's order
	rate   float64 // the bus's, in bits a sample; 0: not measured

	rowsMade bool
	sel      int
	only     bool
	format   int
	edge     float64
	smplS    float64
	valid    int
	drawn    bool
	of       geom // the record the places are of
	rows     []touchui.BusRow
	starts   []int // the rows' first samples, -1: not in this record
	cells    []touchui.BusCell
	chosen   int
	picked   int // the chosen packet's place in the list of all, -1 none
	first    int // where a finger moved the list (HDState.First)
	off      int // the place among all that are listed of a row in sight, less its place in rows
	listed   int // how many are listed
	text     hdText
	match    hdMatch // the condition the chosen packet offers
	label    string  // its key's words
}

// hdText is room for a view's texts. A text is good until the next but one
// time the room is emptied: the view before may still be on the screen. A copy
// of the picture, which another goroutine reads for as long as it likes, is
// given room of its own each time.
type hdText struct {
	room [2][]byte
	now  int
}

// empty starts the texts of another view.
// TRLC-LINKS: REQ-DSO-416
func (t *hdText) empty(own bool) {
	t.now = 1 - t.now
	if own {
		t.room[t.now] = nil
		return
	}
	t.room[t.now] = t.room[t.now][:0]
}

// from is what was appended since the room had n bytes. Room that grows leaves
// the texts made before in the old one, which they keep.
// TRLC-LINKS: REQ-DSO-416
func (t *hdText) from(b []byte, n int) string {
	t.room[t.now] = b
	if len(b) == n {
		return ""
	}
	return unsafe.String(&b[n], len(b)-n) //nolint:gosec // G103: empty's comment says how long it stays as it is
}

// hdPacketError is what is wrong with a packet, "" nothing.
// TRLC-LINKS: REQ-DSO-403
func hdPacketError(p *Packet) string {
	switch p.Err {
	case "":
	case analysis.FaultNAK:
		return "No answer"
	case analysis.FaultNoStop:
		return "No stop"
	case analysis.FaultCRC:
		return "Wrong CRC"
	case analysis.FaultPID:
		return "Wrong PID"
	case analysis.FaultStuff:
		return "Wrong bit stuffing"
	case analysis.FaultCoding:
		return "Wrong coding"
	case analysis.FaultParity:
		return "Wrong parity"
	case analysis.FaultRate:
		return "Unknown data rate"
	case analysis.FaultLength:
		return "Wrong length"
	default:
		return p.Err
	}
	switch {
	case slices.Contains(p.ByteErr, true):
		return "Byte error"
	case p.NoteErr:
		return "Not valid here"
	}
	return ""
}

// busNow fills the packets, before the plot's window is: that follows the
// chosen one.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (h *hdFill) busNow() {
	if h.v.State.Workspace != touchui.Bus {
		return
	}
	h.c.amu.Lock()
	defer h.c.amu.Unlock()
	h.anaKey, h.anaAt = h.c.ana.busKey, h.c.ana.busAt
	if h.f == nil {
		h.anaKey = h.key
	}
	h.bus(&h.c.ana)
}

// bus fills the packets of the decoded bus (c.amu held).
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413, REQ-DSO-416
func (h *hdFill) bus(a *anaState) {
	b, s := &h.v.Bus, h.s
	if !busDecoding(s) {
		b.Empty = "No bus is set up"
		b.Actions = append(b.Actions, touchui.Control{Row: hdRowDetect, Kind: touchui.Action, Label: "Auto-detect", Off: h.whyNoDetect()})
		return
	}
	b.Protocol, b.ErrorsOnly = hdProtoWord(s.decProto), h.u.ErrorsOnly
	rows, partial := busRows(a)
	l := &h.u.cache.bus
	k := hdBusKey{n: len(rows), nLive: len(a.live), ana: a.busKey, proto: s.decProto, layer: s.decLayer, part: partial}
	if len(rows) > 0 {
		k.first = &rows[0]
	}
	if len(a.live) > 0 {
		k.live = &a.live[0]
	}
	if !l.made || l.key != k {
		l.key, l.made, l.rowsMade = k, true, false
		l.facts(a, rows)
	}
	sel, drawn := busSelected(a, rows, partial), !h.late() && h.f != nil
	if !l.rowsMade || l.sel != sel || l.only != b.ErrorsOnly || l.format != s.decFormat || l.edge != h.edge() ||
		l.first != h.u.First[touchui.Bus] || l.smplS != h.g.sampleS || l.valid != h.g.valid || l.drawn != drawn || l.of != a.busG {
		l.sel, l.only, l.format, l.edge, l.smplS, l.valid, l.drawn, l.of = sel, b.ErrorsOnly, s.decFormat, h.edge(), h.g.sampleS, h.g.valid, drawn, a.busG
		l.first, l.rowsMade = h.u.First[touchui.Bus], true
		h.busRows(l, a, rows)
	}
	for i := range l.rows {
		r := l.rows[i]
		at, why := math.NaN(), hdNotInRecord
		if x := l.starts[i]; x >= 0 && a.busG.sampleS > 0 {
			at, why = (float64(x)-a.busG.edge())*a.busG.sampleS, ""
		}
		r.At = h.analysed(r.At.ID, at, hdUnitS, hdDigits, why)
		b.Rows = append(b.Rows, r)
	}
	b.Cells = append(b.Cells, l.cells...)
	b.Chosen, b.Total, b.Errors = l.chosen, len(rows), len(l.errs)
	if l.first > 0 && len(b.Rows) > 0 {
		b.First = clampInt(l.first-l.off, 1, len(b.Rows))
	}
	if partial {
		b.Cut = "Cut by the record's ends"
	} else {
		b.Cut = join(choose(l.cuts > 0, join(itoa(l.cuts), " cut"), ""), choose(l.cuts > 0 && a.busClip != "", ", ", ""),
			choose(a.busClip != "", a.busClip+" clipped", ""))
	}
	if part := a.covers(); part != "" {
		b.Cut = join(choose(b.Cut == "", "", b.Cut+", "), part)
	}
	if len(b.Rows) == 0 && b.Total == 0 {
		b.Actions = append(b.Actions, touchui.Control{Row: hdRowDetect, Kind: touchui.Action, Label: "Auto-detect", Off: h.whyNoDetect()})
	}
	switch {
	case len(b.Rows) > 0:
		h.busActions(&rows[l.picked])
	case !a.res.OK && a.res.Error != "":
		b.Empty = h.busWhy(a)
	case b.ErrorsOnly && b.Total > 0:
		b.Empty = "No packet has an error"
	default:
		b.Empty = "No packets in this record"
	}
}

// busWhy is why nothing was decoded, in words about what the owner can set.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (h *hdFill) busWhy(a *anaState) string {
	e := a.res.Error
	switch {
	case tooFewSamples(a.res):
		if t := decodeTdiv(h.c.tdivs, e, h.s.st.TdivSet()); t > 0 {
			return join("Time/div too long: use ", qty(t, hdUnitS, 1), " or shorter")
		}
		return "Time/div too long: use a shorter one"
	case strings.Contains(e, "amplitude"):
		return "The signal is too small: use fewer V/div"
	case strings.Contains(e, "needs both lines"):
		return "Both lines are needed: choose two channels"
	case strings.Contains(e, "too few"), strings.Contains(e, "no bits"), strings.Contains(e, "no bit time"), strings.Contains(e, "no/too"):
		return "Too few edges in this record"
	case strings.HasPrefix(e, "no "): // "no LIN break"
		return join(hdFront(e), " in this record")
	}
	return hdFront(e)
}

// facts makes what stands on all of the list.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (l *hdBusRows) facts(a *anaState, rows []Packet) {
	l.errs, l.live, l.cuts = l.errs[:0], l.live[:0], 0
	for i := range rows {
		if hdPacketError(&rows[i]) != "" {
			l.errs = append(l.errs, int32(i))
		}
		l.live = append(l.live, -1)
		l.cuts += b2ic(!rows[i].Complete)
	}
	for i, at := range listedAt(a.list.Rows(), a.live) {
		if at >= 0 && at < len(l.live) {
			l.live[at] = int32(i)
		}
	}
	l.rate = busRate(&a.res)
	l.sorted = slices.IsSortedFunc(a.res.Spans, func(x, y decode.Span) int { return x.I0 - y.I0 })
}

// inRecord is listed packet i as the record that was decoded last holds it, nil
// when it does not: the list stands still while captures go on (rowStart).
// TRLC-LINKS: REQ-DSO-403
func (l *hdBusRows) inRecord(a *anaState, rows []Packet, i int) *Packet {
	if l.key.part {
		return &rows[i]
	}
	if l.live[i] < 0 {
		return nil
	}
	p, q := &a.live[l.live[i]], &rows[i]
	if !slices.Equal(p.Bytes, q.Bytes) || !slices.Equal(p.ByteErr, q.ByteErr) || p.Addr != q.Addr || p.Read != q.Read || p.Err != q.Err {
		return nil
	}
	return p
}

// busRows makes the listed packets: those about the chosen one or, when a finger
// moved the list, about those in sight, and the chosen one before or after them;
// each with its place in the record that is drawn. Among the errors only, the
// chosen one is the last error up to it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413, REQ-DSO-416
func (h *hdFill) busRows(l *hdBusRows, a *anaState, rows []Packet) {
	l.rows, l.starts, l.cells, l.chosen, l.picked = l.rows[:0], l.starts[:0], l.cells[:0], 0, -1
	l.text.empty(h.u.copied)
	listed, at := len(rows), l.sel // how many there are to list, the chosen one's place among them
	if l.only {
		listed = len(l.errs)
		at = max(sort.Search(listed, func(k int) bool { return int(l.errs[k]) > l.sel })-1, 0)
	}
	l.off, l.listed = 0, listed
	if listed == 0 {
		return
	}
	about := at
	if l.first > 0 {
		about = min(l.first, listed) - 1
	}
	from := clampInt(about-hdBusWindow/2, 0, max(0, listed-hdBusWindow))
	to := min(from+hdBusWindow, listed)
	l.off = from - b2ic(at < from)
	for k := from - 1; k <= to; k++ {
		n := k
		switch {
		case k == from-1 && at < from, k == to && at >= to: // the chosen one is far away
			n = at
		case k == from-1, k == to:
			continue
		}
		i := n
		if l.only {
			i = int(l.errs[n])
		}
		r := h.busRow(&l.text, a, &rows[i], i)
		start := -1
		r.Cell = len(l.cells)
		if p := l.inRecord(a, rows, i); p != nil && l.drawn && h.g.valid > 0 {
			start = p.I0
			r.Part = [2]float64{h.busPart(l, start), h.busPart(l, start+max(p.I1-p.I0, 0)+1)}
			if t := h.busCells(l, a, p, r.Error); r.Meaning[1] == "" {
				r.Meaning[1] = t
			}
		}
		r.Next = len(l.cells)
		l.rows, l.starts = append(l.rows, r), append(l.starts, start)
		if n == at {
			l.chosen, l.picked = len(l.rows), i
		}
	}
	l.match = hdMatchOf(a.res.Proto, h.s.decProto, &rows[l.picked])
	b := l.text.room[l.text.now]
	l.label = l.text.from(l.match.write(append(b, "Trigger on "...), h.s.decFormat == 1, len(rows[l.picked].Bytes) > l.match.n), len(b))
}

// busRow is packet p, number i of the list.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413, REQ-DSO-416
func (h *hdFill) busRow(t *hdText, a *anaState, p *Packet, i int) touchui.BusRow {
	b := t.room[t.now]
	n := len(b)
	b = append(strconv.AppendInt(append(b, "bus."...), int64(i+1), 10), ".at"...)
	r := touchui.BusRow{Num: i + 1, At: touchui.Value{ID: t.from(b, n)}, Error: hdPacketError(p)}
	n = len(b)
	b = hdAddress(b, a.res.Proto, p)
	r.Address = t.from(b, n)
	if a.res.Proto == hdI2C && p.HasAddr {
		r.Direction = choose(p.Read, "read", "write")
	}
	n = len(b)
	format := hdFormats[clampInt(h.s.decFormat, 0, len(hdFormats)-1)]
	for j, x := range p.Bytes[:min(len(p.Bytes), hdRowBytes)] {
		if j > 0 {
			b = append(b, ' ')
		}
		b = append(b, decode.FmtByte(int(x), format)...)
	}
	if len(p.Bytes) > hdRowBytes {
		b = append(b, " …"...)
	}
	r.Data = t.from(b, n)
	if h.s.decLayer != "" {
		if l, ok := analysis.LayerByID(h.s.decLayer); ok {
			r.Meaning = [2]string{l.Name, p.Note}
		}
	}
	if !p.Complete && r.Meaning[1] == "" {
		r.Meaning[1] = "cut by the record's end"
	}
	if a.res.Proto == hdI2C && p.Err == analysis.FaultNAK && p.HasAddr {
		n = len(b)
		b = hdAppendHex(append(b, "no device at 0x"...), p.Addr, 2)
		r.Meaning[1] = t.from(b, n)
	}
	return r
}

// The decoders the view treats in their own way, by their results' names.
const (
	hdI2C = "i2c"
	hdSPI = "spi"

	hdStopKind = "stop" // of a decoder's span
)

// hdFormats are the row "Numbers"' choices as the decoders name them.
var hdFormats = [3]string{"hex", "ascii", "both"}

// hdAppendHex appends v in hexadecimal with at least so many digits.
// TRLC-LINKS: REQ-DSO-416
func hdAppendHex(b []byte, v, digits int) []byte {
	const d = "0123456789ABCDEF"
	for k := 7; k >= 0; k-- {
		if x := v >> (4 * k) & 15; k < digits || v>>(4*k) != 0 {
			b = append(b, d[x])
		}
	}
	return b
}

// hdAddress appends a packet's address as its protocol writes one
// (analysis.AddrText), without the direction.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func hdAddress(b []byte, proto string, p *Packet) []byte {
	if !p.HasAddr {
		return b
	}
	switch proto {
	case "canfd":
		return hdAppendHex(b, p.Addr, 3)
	case "arinc429":
		for k := 6; k >= 0; k -= 3 {
			b = append(b, byte('0'+p.Addr>>k&7))
		}
		return b
	case "mil1553":
		return strconv.AppendInt(append(b, "RT"...), int64(p.Addr), 10)
	}
	return hdAppendHex(b, p.Addr, 2)
}

// busPart is where sample x of the decoded record is on the drawn one, as a part
// of it: at the same time from the trigger.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (h *hdFill) busPart(l *hdBusRows, x int) float64 {
	if l.of == h.g || !(h.g.sampleS > 0) {
		return h.part(float64(x))
	}
	return h.part(h.edge() + (float64(x)-l.of.edge())*l.of.sampleS/h.g.sampleS)
}

// busCells appends the cells of packet p of the record: what the decoder read,
// where it read it. Only a packet that the list calls faulty has a bad cell. A
// text over cells there are already is what they mean together: it is given back
// ("12.34mm" over a caliper's bits).
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413, REQ-DSO-416
func (h *hdFill) busCells(l *hdBusRows, a *anaState, p *Packet, fault string) (meaning string) {
	sp, first := a.res.Spans, len(l.cells)
	k := 0
	if l.sorted {
		k = sort.Search(len(sp), func(i int) bool { return sp[i].I0 >= p.I0 })
	}
	var faults decode.Faults
	for ; k < len(sp); k++ {
		x := &sp[k]
		if x.I0 > p.I1 {
			if l.sorted {
				break
			}
			continue
		}
		if x.I0 < p.I0 || x.I1 > p.I1 {
			continue
		}
		kind, ok := hdCellKind(x, faults.Of(x) && fault != "")
		if !ok {
			continue
		}
		c := touchui.BusCell{Text: x.Text, Kind: kind, Part: [2]float64{h.busPart(l, x.I0), h.busPart(l, x.I1+1)}}
		if n := len(l.cells); n > first && kind != touchui.CellBad && c.Part[0] < l.cells[n-1].Part[0] {
			meaning = c.Text
			continue
		}
		if n := len(l.cells); n > first && c.Part[0] < l.cells[n-1].Part[1] { // two at once: JTAG's data in and out
			e := &l.cells[n-1]
			if c.Part[0]-e.Part[0] < (e.Part[1]-e.Part[0])/8 {
				b := l.text.room[l.text.now]
				e.Text = l.text.from(append(append(append(b, e.Text...), ' '), c.Text...), len(b))
				e.Part[1] = max(e.Part[1], c.Part[1])
				continue
			}
			e.Part[1] = c.Part[0] // the later one hides the end of the one before
		}
		if len(l.cells)-first == hdRowCells { // the last cell covers the rest
			e := &l.cells[len(l.cells)-1]
			e.Text, e.Part[1] = "…", c.Part[1]
			continue
		}
		l.cells = append(l.cells, c)
	}
	hdBits(l.cells[first:])
	return meaning
}

// hdBits gives the one-bit cells, which a clocked bus's decoder notes at a
// point, their width: up to the next cell, or as wide as the one before. A byte
// is none, however narrow: a CAN FD frame's data runs at several times the rate
// of its identifier.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func hdBits(l []touchui.BusCell) {
	bit := 0.0
	for i := range l {
		if w := l[i].Part[1] - l[i].Part[0]; l[i].Kind == touchui.CellData || l[i].Kind == touchui.CellAddress {
			bit = max(bit, w/8)
		}
	}
	for i := range l {
		c := &l[i]
		if w := c.Part[1] - c.Part[0]; w >= bit/2 || i == 0 || w > 0 && c.Kind == touchui.CellData && len(c.Text) > 1 {
			continue
		}
		c.Part[0] = l[i-1].Part[1]
		end := c.Part[0] + bit
		if i+1 < len(l) && l[i+1].Part[1]-l[i+1].Part[0] >= bit/2 {
			end = min(end, l[i+1].Part[0])
		}
		c.Part[1] = max(end, c.Part[1])
	}
}

// hdCellKind is what a decoder's span is in the lane; none for a mark of the
// frame's shape, and for what a CAN identifier says beside itself. fault: the
// span is read wrong or refused, in a packet the list calls faulty.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func hdCellKind(x *decode.Span, fault bool) (k touchui.CellKind, ok bool) {
	switch x.Kind {
	case "start", hdStopKind, "sof", "sync", "gap", "ide", "rtr", "fd":
		return 0, false
	case "addr", "id":
		return touchui.CellAddress, true
	case "rw":
		return touchui.CellDirection, true
	case "ack":
		return touchui.CellAck, true
	case "nak":
		if fault {
			return touchui.CellNoAnswer, true
		}
		return touchui.CellDirection, true // the reader ends its reading so
	case "frame-error", "parity-error", "crc-error":
		if fault {
			return touchui.CellBad, true
		}
	}
	return touchui.CellData, true
}

// ---- the trigger on a packet ----

// hdMatch is the condition that the chosen packet offers: what the button
// says is what is set.
type hdMatch struct {
	proto int
	addr  int // -1: any
	rw    int // 0 write, 1 read, 2 either
	n     int
	bytes [hdMatchBytes]byte
	err   bool // any error the decoder reports
}

// hdMatchBytes is how many bytes the condition has at the most: as many as
// its button has room for beside an I²C address, or without one.
const (
	hdMatchBytes    = 4
	hdMatchI2CBytes = 2
)

// hdMatchOf is the condition of packet p.
// TRLC-LINKS: REQ-DSO-413
func hdMatchOf(proto string, id int, p *Packet) hdMatch {
	m := hdMatch{proto: id, addr: -1, rw: 2}
	most := hdMatchBytes
	if proto == hdI2C && p.HasAddr {
		m.addr, m.rw, most = p.Addr, b2ic(p.Read), hdMatchI2CBytes
	}
	for i, x := range p.Bytes {
		if m.n == most || i < len(p.ByteErr) && p.ByteErr[i] { // a byte read wrong is none to look for
			break
		}
		m.bytes[m.n] = x
		m.n++
	}
	m.n = wholeUnits(proto, m.n, len(p.Bytes)) // no condition the trigger cannot meet
	return m
}

// empty reports a condition that any packet meets.
// TRLC-LINKS: REQ-DSO-413
func (m *hdMatch) empty() bool { return m.addr < 0 && m.n == 0 && !m.err }

// append writes the condition: "W 50 00 20", "0x51 write", "48 65 6C 6C".
// TRLC-LINKS: REQ-DSO-413
func (m *hdMatch) append(b []byte) []byte {
	switch {
	case m.err:
		return append(b, "any error"...)
	case m.addr >= 0 && m.n == 0:
		return append(hdAppendHex(append(b, "0x"...), m.addr, 2), choose(m.rw == 1, " read", " write")...)
	case m.addr >= 0:
		b = hdAppendHex(append(b, choose(m.rw == 1, "R ", "W ")...), m.addr, 2)
	}
	for i := range m.n {
		if i > 0 || m.addr >= 0 {
			b = append(b, ' ')
		}
		b = append(b, hexTok[m.bytes[i]]...)
	}
	return b
}

// write is append in the list's own terms: as text where the list has the bytes
// as text, and with dots where the packet has more bytes than are compared.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func (m *hdMatch) write(b []byte, text, more bool) []byte {
	for _, x := range m.bytes[:m.n] {
		text = text && x > ' ' && x < 0x7f
	}
	switch {
	case m.n == 0:
		return m.append(b)
	case text && m.addr < 0 && !m.err:
		b = append(append(append(b, '"'), m.bytes[:m.n]...), '"')
	default:
		b = m.append(b)
	}
	if more && !m.err {
		b = append(b, "…"...)
	}
	return b
}

// fits reports whether packet p meets the condition.
// TRLC-LINKS: REQ-DSO-413
func (m *hdMatch) fits(p *Packet) bool {
	if m.err {
		return hdPacketError(p) != ""
	}
	if m.addr >= 0 && (!p.HasAddr || p.Addr != m.addr || m.rw < 2 && p.Read != (m.rw == 1)) {
		return false
	}
	return bytesIn(p, m.bytes[:m.n])
}

// bytesIn reports whether want stands in a packet's bytes, all of them read
// well.
// TRLC-LINKS: REQ-DSO-413
func bytesIn(p *Packet, want []byte) bool {
	for at := 0; at+len(want) <= len(p.Bytes); at++ {
		ok := true
		for k, x := range want {
			ok = ok && p.Bytes[at+k] == x && (at+k >= len(p.ByteErr) || !p.ByteErr[at+k])
		}
		if ok {
			return true
		}
	}
	return false
}

// The rows of the chosen packet's keys: hd.trigger sets the condition of the
// packet, hd.trigger.error that of its fault, hd.next goes on.
const (
	hdRowTrigger = "hd.trigger"
	hdRowFault   = "hd.trigger.error"
	hdRowNext    = "hd.next"
	hdRowDetect  = "bus.auto_detect"
)

// busActions are the keys of the chosen packet p.
// TRLC-LINKS: REQ-DSO-413
func (h *hdFill) busActions(p *Packet) {
	l, c := &h.v.Bus, &h.u.cache.bus
	if !c.match.empty() {
		ct := touchui.Control{Row: hdRowTrigger, Kind: touchui.Action, Label: c.label}
		h.busArmed(&ct, &c.match)
		l.Actions = append(l.Actions, ct)
	}
	if bad := hdPacketError(p); bad != "" {
		ct := touchui.Control{Row: hdRowFault, Kind: touchui.Action, Label: "Trigger on any error"}
		if p.Err == analysis.FaultNAK {
			ct.Label, ct.Off = "Trigger on no answer", "It looks for bytes only"
		} else {
			h.busArmed(&ct, &hdMatch{proto: h.s.decProto, addr: -1, rw: 2, err: true})
		}
		l.Actions = append(l.Actions, ct)
	}
	l.Actions = append(l.Actions, touchui.Control{Row: hdRowNext, Kind: touchui.Action, Label: "Next like this"})
}

// busArmed marks the key whose condition the trigger has now, and says why
// none can be set.
// TRLC-LINKS: REQ-DSO-413
func (h *hdFill) busArmed(ct *touchui.Control, m *hdMatch) {
	s := h.s
	if !s.hasSerial {
		ct.Off = "This scope has no bus trigger"
		return
	}
	if m.err {
		if ct.Off = engine.SerialRefusal(engine.SerialParams{Proto: m.proto - 1, Pattern: []engine.PatternElem{{Kind: engine.PatternError}}}); ct.Off != "" {
			return
		}
	}
	if s.st.SerialMode != 0 && m.is(s) {
		if ct.Off = hdSerialRefused(&s.st); ct.Off == "" {
			ct.On = 1
		}
	}
}

// is reports whether the trigger has this condition.
// TRLC-LINKS: REQ-DSO-413
func (m *hdMatch) is(s *sv) bool {
	p := &s.serial
	if s.decProto != m.proto {
		return false
	}
	if m.err {
		return len(p.Pattern) == 1 && p.Pattern[0].Kind == 4
	}
	if len(p.Pattern) != 0 || len(p.Bytes) != m.n || m.addr >= 0 && (p.Addr != m.addr || p.RW != m.rw) {
		return false
	}
	for i := range m.n {
		if p.Bytes[i] != int(m.bytes[i]) {
			return false
		}
	}
	return true
}

// whyNoDetect is why the bus cannot be looked for now.
// TRLC-LINKS: REQ-DSO-413
func (h *hdFill) whyNoDetect() string {
	if h.s.ui.busDetecting {
		return hdDimWhy[hdRowDetect]
	}
	return ""
}

// ---- the window ----

// hdNear is the plot's window about the chosen packet. It is no setting: the
// record, the trigger and the list's times stay as they are.
type hdNear struct {
	On   bool
	Step int     // the place in hdNearFactors, 0: as far as the packet fits
	Pan  float64 // from the packet's middle, as a part of the record
}

// hdNearFactors are how many times narrower than the record's window it is.
var hdNearFactors = []int{1, 2, 5, 10, 20, 50, 100, 200, 500, 1000}

// hdNearFill is how much of the window a packet takes at the most, unless it
// was made narrower by hand.
const hdNearFill = .8

// near moves the window to the chosen packet and says its time/div and its
// centre as values of their own. A record that does not hold the packet leaves
// the window where it was.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (h *hdFill) near() {
	v, u, l := h.v, h.u, &h.u.cache.bus
	if v.State.Workspace != touchui.Bus || !u.Near.On || h.f == nil || l.chosen == 0 || v.Bus.Chosen == 0 {
		return
	}
	full := v.Window[1] - v.Window[0]
	part := v.Bus.Rows[v.Bus.Chosen-1].Part
	if part == ([2]float64{}) {
		if part = u.cache.nearAt; part == ([2]float64{}) {
			return
		}
	}
	u.cache.nearAt = part
	k := hdNearStep(u.Near.Step, (part[1]-part[0])/full)
	if k == 0 && part[0] >= v.Window[0] && part[1] <= v.Window[1] {
		return
	}
	w := full / float64(hdNearFactors[k])
	at := (part[0] + part[1]) / 2
	// anywhere in the record: the list has packets that the time axis leaves out
	mid := clampF(at+u.Near.Pan, min(w/2, v.Window[0]+w/2), max(1-w/2, v.Window[1]-w/2))
	u.cache.nearStep, u.cache.nearPan = k, mid-at
	v.Window = [2]float64{mid - w/2, mid + w/2}
	v.Time.Zoomed = v.Time.Div
	v.Time.Zoomed.ID, v.Time.Zoomed.V = hdZoomedID, v.Time.Div.V/float64(hdNearFactors[k])
	v.Time.Delay = touchui.Value{ID: hdNearID, V: (mid - v.Trigger.At) * float64(h.g.valid) * h.g.sampleS, Unit: hdUnitS, Digits: hdDigits, Seq: v.Seq}
}

// The values of the window about a packet: its time/div, its centre from the
// trigger.
const (
	hdZoomedID = "time.zoomed"
	hdNearID   = "time.near"
)

// hdNearStep is the place in hdNearFactors that is used: the one set by hand,
// else the narrowest that a packet of this part of the window fits.
// TRLC-LINKS: REQ-DSO-413
func hdNearStep(set int, part float64) int {
	if set > 0 {
		return min(set, len(hdNearFactors)-1)
	}
	k := 0
	for i, f := range hdNearFactors {
		if part*float64(f) <= hdNearFill {
			k = i
		}
	}
	return k
}

// ---- the dock ----

// extraBus is the decoded bus: its packets and errors as the list counts
// them, and its bit rate where the decoder measured one.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (h *hdFill) extraBus(x *touchui.Extra, a *anaState) {
	b := &h.v.Bus
	if b.Protocol == "" {
		return
	}
	x.ID, x.Badge, x.Title, x.Colour = "bus", "B", b.Protocol, "bus"
	why := ""
	if b.Total == 0 {
		why = "no packets"
	}
	k := 0
	if r := h.u.cache.bus.rate; r > 0 && a.busG.sampleS > 0 && b.Total > 0 && len(a.live) > 0 {
		x.Values[0], k = touchui.Labelled{Value: h.analysed("bus.rate", r/a.busG.sampleS, "bit/s", hdDigitsSet, "")}, 1
	}
	x.Values[k] = touchui.Labelled{Label: "Packets", Value: h.analysed("bus.packets", float64(b.Total), "", hdDigitsCount, why)}
	x.Values[k+1] = touchui.Labelled{Label: "Errors", Value: h.analysed("bus.errors", float64(b.Errors), "", hdDigitsCount, why)}
	x.Bad = b.Errors > 0
}

// hdRateBytes is how many bytes a bus's rate is the middle one of.
const hdRateBytes = 65

// busRate is the bit rate of a clocked bus in bits a sample, as its bytes show
// it: from the first clock of a byte to its last are seven periods, and the
// pauses between bytes do not count. 0 where the decoder reads no clock line:
// its Baud is then the setting, or the protocol's own number. (Result.SPB is
// the shortest period, not the usual one.)
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func busRate(r *decode.Result) float64 {
	if !r.OK || r.Proto != hdI2C && r.Proto != hdSPI {
		return 0
	}
	var w [hdRateBytes]int
	n := 0
	for i := range r.Spans {
		if x := &r.Spans[i]; x.Kind == "data" && x.I1 > x.I0 {
			w[n] = x.I1 - x.I0
			if n++; n == len(w) {
				break
			}
		}
	}
	if n == 0 {
		return 0
	}
	slices.Sort(w[:n])
	return 7 / float64(w[n/2])
}

// hdBusLevel says at which level the bus's lines are read: the decoder finds
// it itself in each record, and there is none to set. It is in the volts shown, as the
// trigger's level: of the other sign on an inverted channel, whose codes the decoder
// reads as they are.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func hdBusLevel(h *hdFill, ct *touchui.Control) {
	if !busDecoding(h.s) {
		return
	}
	h.c.amu.Lock()
	ok, thr, key := h.c.ana.resOK, h.c.ana.res.Thr, h.c.ana.busKey
	h.c.amu.Unlock()
	ct.Label = "Threshold: found in each record"
	if ch := h.s.chOf(h.s.decChA); ok && h.f != nil && key == h.key && thr > 0 {
		var t [256]float64
		h.voltTable(&t, ch)
		ct.Label = join("Threshold ", qty(t[clampInt(int(math.Round(thr)), 0, 255)], hdUnitV, hdDigitsSet), ", found")
	}
}

// keepsBus reports a record whose picture is an envelope that cannot be
// decoded: the bus keeps its last result, of the record it says, while the
// samples are fetched. A list for other settings is not kept.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (c *Controller) keepsBus(a *anaState, s *sv, f *sample.Frame) bool {
	return c.hd.Load() != nil && a.resOK && a.listKey == busListKey(s) &&
		(f.Content == sample.PeakPairs || f.Flags.Has(sample.Envelope))
}

// oldBus is a record without a packet while the list has some: they are of the
// record they were decoded from, before, and are shown as old. A stopped scope
// shows the record on its screen, and other settings another bus: then there
// are none.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (a *anaState) oldBus(before frameKey, s *sv) {
	if a.listKey != busListKey(s) || !s.st.Running {
		a.list.Reset()
	}
	if len(a.list.Rows()) > 0 {
		a.busKey = before
	}
}
