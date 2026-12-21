//go:build !race

// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

// raceBuild is false without the race detector (race_on_test.go).
const raceBuild = false
