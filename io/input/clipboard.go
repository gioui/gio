// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"io"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/transfer"
)

type clipboardText string

func (text *clipboardText) send(writer io.WriteCloser) {
	defer writer.Close()
	io.WriteString(writer, string(*text))
}

// clipboardState contains the state for clipboard event routing.
type clipboardState struct {
	receivers []event.Tag
	owner     event.Tag
}

func (state clipboardState) cancel(events []taggedEvent) []taggedEvent {
	if _, snapshot := state.owner.(*clipboardText); snapshot || state.owner == nil {
		return events
	}
	return append(events, taggedEvent{tag: state.owner, event: transfer.CancelEvent{}})
}

type clipboardQueue struct {
	// requested avoids reading the clipboard every frame while waiting.
	requested bool
	// write holds the latest pending clipboard ownership request.
	write clipboard.WriteCmd
}

// WriteClipboard returns the most recent clipboard ownership request, if any.
func (q *clipboardQueue) WriteClipboard() (clipboard.WriteCmd, bool) {
	write := q.write
	q.write = clipboard.WriteCmd{}
	return write, write.Tag != nil
}

// ClipboardRequested reports if any new handler is waiting
// to read the clipboard.
func (q *clipboardQueue) ClipboardRequested(state clipboardState) bool {
	req := len(state.receivers) > 0 && q.requested
	q.requested = false
	return req
}

func (q *clipboardQueue) Push(state clipboardState, e event.Event) (clipboardState, []taggedEvent) {
	var evts []taggedEvent
	for _, r := range state.receivers {
		evts = append(evts, taggedEvent{tag: r, event: e})
	}
	state.receivers = nil
	return state, evts
}

func (q *clipboardQueue) ProcessWriteClipboard(state clipboardState, req clipboard.WriteCmd) (clipboardState, []taggedEvent) {
	if req.Tag == nil && len(req.Types) == 0 {
		text := clipboardText(req.Text)
		req = clipboard.WriteCmd{Tag: &text, Types: []string{"text/plain"}, Sensitive: req.Sensitive}
	} else {
		var types []string
		for _, mime := range req.Types {
			if mime != "" {
				types = append(types, mime)
			}
		}
		if req.Tag == nil || len(types) == 0 || req.Text != "" {
			return state, nil
		}
		req.Types = unique(types)
	}
	var evts []taggedEvent
	if state.owner != req.Tag {
		evts = state.cancel(evts)
	}
	state.owner = req.Tag
	q.write = req
	return state, evts
}

func (q *clipboardQueue) ProcessReadClipboard(state clipboardState, tag event.Tag) clipboardState {
	n := len(state.receivers)
	state.receivers = append(state.receivers[:n:n], tag)
	q.requested = true
	return state
}
