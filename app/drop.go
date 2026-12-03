// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"bytes"
	stdcontext "context"
	"io"
	"net/url"
	"path/filepath"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
)

// fileDropType is the MIME type for file URI lists.
const fileDropType = "text/uri-list"

func (c *callbacks) beginDrag(id pointer.ID) []string {
	return c.w.queue.BeginDrag(id)
}

func (c *callbacks) requestDragData(mime string, reply func(io.ReadCloser)) {
	c.w.queue.RequestDragData(mime, reply)
}

func (c *callbacks) bindDropTarget(data transfer.DataEvent) event.Event {
	return c.w.queue.BindDropTarget(data)
}

func (c *callbacks) requestDragDataSync(mime string, frame func()) io.ReadCloser {
	var data io.ReadCloser
	waiting := true
	c.requestDragData(mime, func(reader io.ReadCloser) {
		if waiting {
			data = reader
		} else if reader != nil {
			reader.Close()
		}
	})
	frame()
	waiting = false
	return data
}

type nativeDropReader struct {
	io.Reader
	release func()
}

func copyDragData(ctx stdcontext.Context, dst io.WriteCloser, src io.ReadCloser) {
	closeBoth := func() {
		dst.Close()
		src.Close()
	}
	stop := stdcontext.AfterFunc(ctx, closeBoth)
	io.Copy(dst, src)
	if stop() {
		closeBoth()
	}
}

func (reader *nativeDropReader) Close() error {
	if reader.release != nil {
		reader.Reader = bytes.NewReader(nil)
		reader.release()
		reader.release = nil
	}
	return nil
}

func platformDrop(pos f32.Point, mime string, reader io.ReadCloser) transfer.DataEvent {
	return transfer.DataEvent{
		Drop:     true,
		Position: pos,
		Type:     mime,
		Open:     func() io.ReadCloser { return reader },
	}
}

func fileDropEvent(pos f32.Point, paths []string) transfer.DataEvent {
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
	return platformDrop(pos, fileDropType, io.NopCloser(strings.NewReader(data.String())))
}
