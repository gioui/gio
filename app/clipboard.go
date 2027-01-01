package app

import (
	"io"

	"gioui.org/io/transfer"
)

func emptyClipboardEvent() transfer.TargetEvent {
	return transfer.TargetEvent{
		Method: transfer.Clipboard,
		Open:   func(string) io.ReadCloser { return nil },
	}
}
