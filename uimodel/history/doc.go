// Package history holds the contracts of the touch layout's undo list:
// every change of a setting by touch, knob or key is one named step that can
// be undone and redone. The package is pure: a step brings its own functions
// to take it back and to do it again.
//
// Who fills it, by the slices of the touch design's build plan:
//
//   - types.go: slice A, these contracts. A change goes through the
//     coordinator, because the other slices build on them.
//   - everything else: slice 5, the list itself, with the joining of a
//     knob's turns and the limit on its length.
//
// The controller (slice 10, uimodel/panel) adds the steps.
//
// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL
package history
