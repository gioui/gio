// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"bytes"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/transfer"
)

// fileDropType is the MIME type for file URI lists.
const fileDropType = "text/uri-list"

type dragWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	done   chan struct{}
	closed bool
}

func (w *dragWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, io.ErrClosedPipe
	}
	return w.buf.Write(p)
}

func (w *dragWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.closed = true
		close(w.done)
	}
	return nil
}

type dropTarget []string

func (target *dropTarget) update(win *callbacks, types []string, pos f32.Point, send func(event.Event)) int {
	index := slices.IndexFunc(types, func(mime string) bool {
		return win.AcceptsTransferAt(mime, pos)
	})
	if index < 0 {
		target.cancel(send)
	} else if !slices.Equal(*target, types) {
		*target = types
		send(input.TransferOfferEvent{Types: types})
	}
	return index
}

func (target *dropTarget) cancel(send func(event.Event)) {
	if *target != nil {
		*target = nil
		send(transfer.CancelEvent{})
	}
}

// The target selects a MIME type during the frame. The native drop
// callback fetches the data once the frame returns.
type dropReader struct {
	ready  chan struct{}
	reader io.ReadCloser
}

func (drop *dropReader) Read(buf []byte) (int, error) {
	<-drop.ready
	if drop.reader == nil {
		return 0, io.ErrUnexpectedEOF
	}
	return drop.reader.Read(buf)
}

func (drop *dropReader) Close() error {
	<-drop.ready
	if drop.reader == nil {
		return nil
	}
	return drop.reader.Close()
}

func (loop *eventLoop) requestDragData(tag event.Tag, mime string, draw func()) ([]byte, bool) {
	if loop.delivering {
		return nil, false
	}
	var writer *dragWriter
	request := &input.TransferRequestEvent{
		Target: tag,
		Type:   mime,
		Open: func() io.WriteCloser {
			writer = &dragWriter{done: make(chan struct{})}
			return writer
		},
	}
	loop.win.ProcessEvent(request)
	for range 2 {
		if request.Open == nil {
			break
		}
		draw()
	}
	request.Open = nil
	if writer == nil {
		return nil, false
	}
	<-writer.done
	return writer.buf.Bytes(), true
}

func (loop *eventLoop) receiveDrop(pos f32.Point, draw func(), open func(string) io.ReadCloser) bool {
	if loop.delivering {
		loop.win.ProcessEvent(transfer.CancelEvent{})
		return false
	}
	drop := &dropReader{ready: make(chan struct{})}
	defer close(drop.ready)
	var selected string
	request := &input.TransferDropEvent{
		Position: pos,
		Open: func(mime string) io.ReadCloser {
			selected = mime
			return drop
		},
	}
	loop.win.ProcessEvent(request)
	for range 2 {
		if request.Open == nil {
			break
		}
		draw()
	}
	request.Open = nil
	if selected == "" {
		return false
	}
	drop.reader = open(selected)
	return drop.reader != nil
}

func fileDropReader(paths []string) io.ReadCloser {
	var data strings.Builder
	for _, path := range paths {
		path = filepath.ToSlash(path)
		u := url.URL{Scheme: "file"}
		switch {
		case strings.HasPrefix(path, "//"):
			// UNC paths use the server name as the URI authority.
			host, rest, _ := strings.Cut(path[2:], "/")
			u.Host, u.Path = host, "/"+rest
		case len(path) >= 2 && path[1] == ':':
			u.Path = "/" + path
		default:
			u.Path = path
		}
		data.WriteString(u.String())
		data.WriteString("\r\n")
	}
	return io.NopCloser(strings.NewReader(data.String()))
}
