// SPDX-License-Identifier: Unlicense OR MIT

// Package transfer contains operations and events for brokering data transfers.
//
// The transfer protocol is as follows:
//
//   - Data sources use [SourceFilter] to declare the MIME types they offer.
//   - When a drag begins, the active source receives an [InitiateSourceEvent].
//   - When a drop target requests data, the source receives a [SourceEvent].
//   - Drop targets receive an [InitiateTargetEvent] when a drag is offered.
//   - The target that receives the drop gets a [TargetEvent].
//   - A [CancelEvent] tells a source or target to clear its drag state.
package transfer

import (
	"io"

	"gioui.org/f32"
	"gioui.org/io/event"
)

// SourceFilter filters for [InitiateSourceEvent], [SourceEvent], and [CancelEvent].
// Use multiple filters to offer multiple types.
// Clipboard sources need not register an input area with [event.Op].
type SourceFilter struct {
	// Target is a tag included in a previous event.Op for drags or
	// clipboard.WriteCmd for clipboard copies.
	Target event.Tag
	// Type is the MIME type supported by this source.
	Type string
}

// TargetFilter filters for [TargetEvent], [InitiateTargetEvent] and [CancelEvent].
// Use multiple filters with the same tag to accept multiple MIME types.
// Clipboard receivers need not register an input area with [event.Op].
type TargetFilter struct {
	// Target is the tag passed to event.Op for drops or clipboard.ReadCmd for pastes.
	Target event.Tag
	// Type is the MIME type accepted by this target. Leave it empty to
	// receive all clipboard offers. Drops always require a matching type.
	Type string
}

// InitiateSourceEvent is sent to the active data source when a drag begins.
type InitiateSourceEvent struct{}

func (InitiateSourceEvent) ImplementsEvent() {}

// SourceEvent is sent to a data source when a drop target or clipboard reader
// requests the transfer data.
type SourceEvent struct {
	// Type is the MIME type of the requested data.
	Type string
	// Open returns a writer for the requested data.
	// Call Open at most once, in the frame that receives the event.
	// If Open isn't called in that frame, the transfer is canceled.
	// Write to and close the writer in a separate goroutine.
	Open func() io.WriteCloser
}

func (SourceEvent) ImplementsEvent() {}

// InitiateTargetEvent is sent to drop targets when a drag is offered.
type InitiateTargetEvent struct{}

func (InitiateTargetEvent) ImplementsEvent() {}

// CancelEvent ends a drag for a source or target, or tells a clipboard
// source that the platform no longer needs it.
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

// TargetEvent is sent to the target receiving the transfer.
type TargetEvent struct {
	// Method specifies the transfer method.
	Method DataMethod
	// Position is the drop location in window coordinates.
	// It is only meaningful when Method is Drop.
	Position f32.Point
	// Types lists the available MIME types. An empty list indicates that
	// the clipboard is empty or could not be read.
	Types []string
	// Open returns a reader for mime, or nil if mime is unavailable.
	// Call Open at most once, in the frame that receives the event.
	// The caller must close the returned reader.
	// Read and close the returned reader in a separate goroutine.
	// For file drops of type "text/uri-list", the reader returns file URIs
	// separated by newlines, not the contents of the files.
	Open func(mime string) io.ReadCloser
}

func (TargetEvent) ImplementsEvent() {}

func (SourceFilter) ImplementsFilter() {}
func (TargetFilter) ImplementsFilter() {}
