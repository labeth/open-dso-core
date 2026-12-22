//go:build race

// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

// raceBuild: the race detector's sync.Pool drops a share of what it is
// given on purpose, so the buffer-reuse figures do not hold under it.
const raceBuild = true
