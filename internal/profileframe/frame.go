// Package profileframe defines the common in-memory model consumed by the
// Profiler UI. Both the live PlayerConnection stream and offline .data captures
// are normalized into Frame before reaching the session store.
package profileframe

import "unityperf/internal/protocol"

// Frame is one fully decoded Unity Profiler frame.
//
// Summary carries the module counters exposed to the frame list and charts.
// MainThread contains the unmerged CPU sample forest for the Main Thread; the
// frontend performs Unity-style hierarchy merging only when rendering it.
type Frame struct {
	Summary       protocol.FrameData
	MainThread    []protocol.SampleNode
	Timeline      *Timeline
	PlayerStartNS int64
	PlayerEndNS   int64
	ClockEpoch    int

	// Detail is set when the sample trees still live in an archive on disk.
	// MainThread and Timeline are then empty until Load is called.
	Detail Detail
}

// Detail reads one frame's sample trees on demand. Implementations must be
// safe for concurrent use, and callers must treat the result as read-only.
type Detail interface {
	Load() (Frame, error)
}

// Archived returns the frame without its sample trees, which detail can load.
func (frame Frame) Archived(detail Detail) Frame {
	frame.MainThread, frame.Timeline, frame.Detail = nil, nil, detail
	return frame
}

// Load returns the frame with its sample trees in memory.
func (frame Frame) Load() (Frame, error) {
	if frame.Detail == nil {
		return frame, nil
	}
	return frame.Detail.Load()
}

// New combines a frame summary and its Main Thread samples into the common
// in-memory representation.
func New(summary protocol.FrameData, mainThread []protocol.SampleNode) Frame {
	return Frame{Summary: summary, MainThread: mainThread}
}
