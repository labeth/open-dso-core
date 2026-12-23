// Package gesture holds the contracts of the touch layout's gesture
// recogniser: finger contacts and the targets under them go in, events come
// out. An event says what the fingers did; what that means is the
// controller's to decide. The package knows nothing of the panel, the
// renderer or a board.
//
// Who fills it, by the slices of the touch design's build plan:
//
//   - types.go: slice A, these contracts and the thresholds. A change goes through the
//     coordinator, because the other slices build on them.
//   - everything else: slice 4, the recogniser itself with its rules against
//     stray contacts. The design names the test cases it has to bring
//     (section 12, "Named test cases of slice 4").
//
// The renderer (slice 7) lists the targets, the board (slice 11) delivers
// the contacts, and the controller (slice 10, uimodel/panel) takes the
// events.
//
// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL
package gesture
