// Package touchui holds the contracts of the touch layout (a scope with a
// touch screen and no F-keys): what the layout may depend on (State), where
// everything stands (Frame) and what one picture shows (View). The panel
// builds a View, the renderer draws it, and the renderer, the hit test and
// the board all read their places from one Frame. It is plain data and knows
// nothing of the panel, the renderer or a board.
//
// Who fills it, by the slices of the touch design's build plan:
//
//   - types.go, view.go: the contracts, slice A and the integration after
//     it. A change goes through the coordinator, because the other slices
//     build on them.
//   - layout.go: slice 3, LayoutOf(State) Frame, one pure function and the
//     only place that asks which DrawerFit applies.
//   - grips.go: the integration, GripsOf and CutMark: what can be dragged on
//     the plot and where the cut mark stands beside it. These depend on values
//     and are therefore no part of a Frame.
//
// The targets of a picture are the Frame's cells and keys, the drawer's rows
// and the list's, CutMark, GripsOf and at last the Plot. The renderer lists
// them (slice 7), the recogniser of uimodel/gesture takes them.
//
// The View is built by slice 9 (uimodel/panel) and drawn by slices 7, 8, 12
// and 13 (render). It is used only where wsview.Layout.HD is set.
//
// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL
package touchui
