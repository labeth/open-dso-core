package hal

import "errors"

// Refusal is a setting or feature the board cannot serve, with the real
// reason. It is never answered by substituting something else.
type Refusal struct { //nolint:errname // the HAL contract's word for a refused setting; the boards and the web layer match on hal.Refusal
	Feature string // what was asked for: "trigger zone", "2 mV/div at 10x"
	Reason  string // why it cannot be served, for the user
	Passes  bool   // what is short comes back by itself (memory): asked again, it may be served
}

// Error returns "feature: reason".
// TRLC-LINKS: REQ-DSO-1001
func (r *Refusal) Error() string { return r.Feature + ": " + r.Reason }

// ModeRefusal is the feature a planner's refusal names when the board does not
// do the acquisition mode asked for: the engine then takes normal records, and
// works on them or says that the mode is not in effect.
const ModeRefusal = "acquisition mode"

// Refuse returns a *Refusal as an error.
// TRLC-LINKS: REQ-DSO-1001
func Refuse(feature, reason string) error { return &Refusal{Feature: feature, Reason: reason} }

// RefuseNow is Refuse for what passes by itself (Refusal.Passes).
// TRLC-LINKS: REQ-DSO-1001
func RefuseNow(feature, reason string) error {
	return &Refusal{Feature: feature, Reason: reason, Passes: true}
}

// Passes reports a refusal in err's chain that passes by itself: who was refused
// asks again.
// TRLC-LINKS: REQ-DSO-1001
func Passes(err error) bool {
	r, ok := AsRefusal(err)
	return ok && r.Passes
}

// AsRefusal returns the *Refusal in err's chain, if there is one.
// TRLC-LINKS: REQ-DSO-1001
func AsRefusal(err error) (*Refusal, bool) {
	var r *Refusal
	ok := errors.As(err, &r)
	return r, ok
}

// ErrNotTaken is Platform.BringUp's answer when this firmware must not take
// the unit (its identity cannot be read, or the vendor's processes would not
// stop): the app exits and leaves the unit to the vendor firmware. It is not
// a fault to retry.
var ErrNotTaken = errors.New("hal: unit not taken")

// ErrTimeout is Acquirer.Wait's timeout: no record became ready in time.
// It is not a fault.
var ErrTimeout = errors.New("hal: wait timed out")
