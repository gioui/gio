// Package transfer contains operations and events for brokering data transfers.
//
// The transfer protocol is as follows:
//
//   - Data sources use [SourceFilter] to receive a [RequestEvent] when data is
//     requested. Sources respond to requests with [OfferCmd].
//   - Data targets use [TargetFilter] to receive data through a [DataEvent].
//     The target must close the reader returned by [DataEvent.Open] after use.
//
// Potential drop targets receive an [InitiateEvent] when a drag is offered.
// The target that receives the drop gets a [DataEvent]. A [CancelEvent] tells
// a source or target to clear its drag state.
package transfer

import (
	"io"

	"gioui.org/f32"
	"gioui.org/io/event"
)

// OfferCmd is used by data sources as a response to a RequestEvent.
type OfferCmd struct {
	Tag event.Tag
	// Type is the MIME type of Data.
	// It must be the Type from the corresponding RequestEvent.
	Type string
	// Data contains the offered data. It is closed when the
	// transfer is complete or cancelled.
	// Data must be kept valid until closed, and it may be used from
	// a goroutine separate from the one processing the frame.
	// Close may run concurrently with Read to cancel a transfer. A blocking
	// Read should return when Data is closed.
	Data io.ReadCloser
}

func (OfferCmd) ImplementsCommand() {}

// SourceFilter filters for any [RequestEvent] that match a MIME type
// as well as [InitiateEvent] and [CancelEvent].
// Use multiple filters to offer multiple types.
type SourceFilter struct {
	// Target is a tag included in a previous event.Op.
	Target event.Tag
	// Type is the MIME type supported by this source.
	Type string
}

// TargetFilter filters for any [DataEvent] whose type matches a MIME type
// as well as [InitiateEvent] and [CancelEvent]. Use multiple filters to accept
// multiple types.
type TargetFilter struct {
	// Target is a tag included in a previous event.Op.
	Target event.Tag
	// Type is the MIME type accepted by this target.
	Type string
}

// RequestEvent requests data from a data source. To supply the data, the
// source must respond with an [OfferCmd] in the frame that receives the event.
type RequestEvent struct {
	// Type is the MIME type requested from the source.
	Type string
}

func (RequestEvent) ImplementsEvent() {}

// InitiateEvent is sent to potential drop targets when a drag is offered.
type InitiateEvent struct {
	// Types lists the offered MIME types. When delivered to a target, it
	// contains only types listed in the target's current [TargetFilter] values.
	Types []string
}

func (InitiateEvent) ImplementsEvent() {}

// CancelEvent is sent to data sources and targets to cancel the
// effects of an InitiateEvent.
type CancelEvent struct{}

func (CancelEvent) ImplementsEvent() {}

// DataEvent is sent to the target receiving the transfer.
type DataEvent struct {
	// Drop reports whether the data came from a drag-and-drop operation.
	Drop bool
	// Position is the drop location in window coordinates, measured in pixels.
	// It is only meaningful when Drop is true.
	Position f32.Point
	// Type is the MIME type of Data.
	Type string
	// Open returns the transfer data. It is only valid to call Open in the frame
	// the DataEvent is received. The caller must close the return value after use.
	// For file drops of type "text/uri-list", the reader returns file URIs
	// separated by CRLF, not the contents of the files.
	Open func() io.ReadCloser
}

func (DataEvent) ImplementsEvent() {}

func (SourceFilter) ImplementsFilter() {}
func (TargetFilter) ImplementsFilter() {}
