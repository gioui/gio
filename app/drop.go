// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// fileDropType is the MIME type for file URI lists.
const fileDropType = "text/uri-list"

func (loop *eventLoop) drawTransferFrame() {
	if loop.delivering {
		panic("app: reentrant transfer frame")
	}
	win := loop.win.w
	loop.win.ProcessEvent(frameEvent{
		FrameEvent: FrameEvent{
			Now:    time.Now(),
			Size:   win.lastFrame.size,
			Metric: win.metric,
		},
		Sync: win.lastFrame.sync,
	})
	loop.FlushEvents()
}

// dropReader waits for the UI thread to fetch the data after the frame returns.
type dropReader struct {
	ready  chan io.ReadCloser
	reader io.ReadCloser
}

func (drop *dropReader) deliver(reader io.ReadCloser, err error) bool {
	if err != nil {
		reader = errReader{err}
	}
	drop.ready <- reader
	return err == nil
}

func (drop *dropReader) wait() io.ReadCloser {
	if drop.reader == nil {
		drop.reader = <-drop.ready
	}
	return drop.reader
}

func (drop *dropReader) Read(buf []byte) (int, error) { return drop.wait().Read(buf) }
func (drop *dropReader) Close() error                 { return drop.wait().Close() }

type errReader struct{ err error }

func (reader errReader) Read([]byte) (int, error) { return 0, reader.err }
func (reader errReader) Close() error             { return nil }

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
