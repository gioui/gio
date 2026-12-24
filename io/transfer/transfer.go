// Package transfer contains operations and events for brokering data transfers.
//
// The transfer protocol is as follows:
//
//   - Data sources use [SourceFilter] to receive a [RequestEvent] when data is
//     requested. Sources respond to requests with [OfferCmd].
//   - Data targets use [TargetFilter] to receive data through a [DataEvent].
//     The target must close the reader returned by [DataEvent.Open] after use.
//
// When a user initiates a pointer-guided drag and drop transfer, the
// potential targets receive an InitiateEvent.
// Potential targets are targets with at least one MIME type in common
// with the source. When a drag gesture completes, a CancelEvent is sent
// to the source and all potential targets.
//
// The RequestEvent is sent to the source upon drop.
//
// Files dropped from another application use the MIME type "text/uri-list".
// [DataEvent.Open] returns file URIs separated by CRLF, not file contents.
// The platform supplies the data.
//
// File drops are currently supported on Windows and macOS. These implementations
// report the drop after the files are released. Targets receive [InitiateEvent]
// and [CancelEvent] at that point; the selected target also receives [DataEvent].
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

// RequestEvent requests data from a data source. The source must
// respond with an OfferCmd.
type RequestEvent struct {
	// Type is the first matched type between the source and the target.
	Type string
}

func (RequestEvent) ImplementsEvent() {}

// InitiateEvent is sent to potential data targets when a drag-and-drop
// transfer gesture is initiated.
type InitiateEvent struct{}

func (InitiateEvent) ImplementsEvent() {}

// CancelEvent is sent to data sources and targets to cancel the
// effects of an InitiateEvent.
type CancelEvent struct{}

func (CancelEvent) ImplementsEvent() {}

// DataMethod specifies the method used to transfer data.
type DataMethod int

const (
	// Clipboard indicates data from the clipboard.
	Clipboard DataMethod = iota
	// Drop indicates data from a drag-and-drop operation.
	Drop
)

// DataEvent is sent to the target receiving the transfer.
type DataEvent struct {
	// Method specifies the transfer method.
	Method DataMethod
	// Position is the drop location in window coordinates.
	// It is only meaningful when Method is Drop.
	Position f32.Point
	// Type is the MIME type of Data.
	Type string
	// Open returns the transfer data. It is only valid to call Open in the frame
	// the DataEvent is received. The caller must close the return value after use.
	// For file drops of type "text/uri-list", the reader returns file URIs
	// separated by newlines, not the contents of the files.
	Open func() io.ReadCloser
}

func (DataEvent) ImplementsEvent() {}

func (SourceFilter) ImplementsFilter() {}
func (TargetFilter) ImplementsFilter() {}
