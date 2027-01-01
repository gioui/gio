// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"io"
	"slices"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/input"
	"gioui.org/io/transfer"
)

// textMimeType is the MIME type for plain UTF-8 text.
const textMimeType = "text/plain"

func emptyClipboardEvent() transfer.TargetEvent {
	return transfer.TargetEvent{
		Method: transfer.Clipboard,
		Open:   func(string) io.ReadCloser { return nil },
	}
}

func clipboardEvent(content string) transfer.TargetEvent {
	return transfer.TargetEvent{
		Method: transfer.Clipboard,
		Types:  []string{textMimeType},
		Open: func(mime string) io.ReadCloser {
			if mime != textMimeType {
				return nil
			}
			return io.NopCloser(strings.NewReader(content))
		},
	}
}

type textClipboardWriter struct {
	buf    strings.Builder
	ready  chan string
	write  func(string)
	window *Window
}

func (writer *textClipboardWriter) Write(data []byte) (int, error) {
	if writer.window == nil {
		return 0, io.ErrClosedPipe
	}
	return writer.buf.Write(data)
}

func (writer *textClipboardWriter) Close() error {
	if writer.window != nil {
		writer.ready <- writer.buf.String()
		writer.window.Invalidate()
		writer.window = nil
	}
	return nil
}

func (c *callbacks) readClipboardText(req clipboard.WriteCmd, write func(string)) {
	if !slices.Contains(req.Types, textMimeType) {
		c.ClipboardEnded()
		return
	}
	writer := &textClipboardWriter{
		ready:  make(chan string, 1),
		write:  write,
		window: c.w,
	}
	c.clipboard = writer
	c.ProcessEvent(input.TransferRequestEvent{
		Target:  req.Tag,
		Type:    textMimeType,
		Open:    func() io.WriteCloser { return writer },
		Discard: func() { close(writer.ready) },
	})
}

func (c *callbacks) finishClipboardWrite() {
	select {
	case text, ok := <-c.clipboard.ready:
		writer := c.clipboard
		c.ClipboardEnded()
		if ok {
			writer.write(text)
		}
	default:
	}
}
