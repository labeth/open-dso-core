package hal

import "github.com/labeth/open-dso-core/sample"

// The frame's vocabulary lives in package sample, which the HAL's Readout
// fills and every consumer reads; these aliases let board and server code
// name it through the HAL.
type (
	// Content is sample.Content.
	Content = sample.Content
	// ContentSet is sample.ContentSet.
	ContentSet = sample.ContentSet
	// ContentFlag is sample.ContentFlag.
	ContentFlag = sample.ContentFlag
	// CodeFormat is sample.CodeFormat.
	CodeFormat = sample.CodeFormat
	// Scale is sample.Scale.
	Scale = sample.Scale
	// RecordID is sample.RecordID.
	RecordID = sample.RecordID
	// Status is sample.Status.
	Status = sample.Status
	// Counters is sample.Counters.
	Counters = sample.Counters
	// Role is sample.Role.
	Role = sample.Role
)

// The window roles, as in package sample.
const (
	Main    = sample.Main
	Zoom    = sample.Zoom
	Edge    = sample.Edge
	EdgeOpp = sample.EdgeOpp
	Stretch = sample.Stretch
)

// RoleView is the n-th magnified view's detail window.
// TRLC-LINKS: REQ-DSO-1001
func RoleView(n int) Role { return sample.RoleView(n) }

// The content kinds, as in package sample.
const (
	RawFullRate   = sample.RawFullRate
	RawDecimated  = sample.RawDecimated
	PeakPairs     = sample.PeakPairs
	Resampled     = sample.Resampled
	DisplayDomain = sample.DisplayDomain
)
