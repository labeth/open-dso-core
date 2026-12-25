// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

//go:build !linux

package scopeapp

// keepProgram does nothing: only a scope's own system drops its program.
// TRLC-LINKS: REQ-DSO-294, REQ-DSO-295
func keepProgram(<-chan struct{}, func(string, ...any)) {}
