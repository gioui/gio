// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"io"
	"net/url"
	"path/filepath"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/transfer"
)

// fileDropType is the MIME type for file URI lists.
const fileDropType = "text/uri-list"

func platformDrop(pos f32.Point, mime string, reader io.ReadCloser) transfer.DataEvent {
	return transfer.DataEvent{
		Method:   transfer.Drop,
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
