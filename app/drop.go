// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"bytes"
	"io"
	"net/url"
	"path/filepath"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/input"
)

// fileDropType is the MIME type of dropped files: a list of their URIs.
const fileDropType = "text/uri-list"

func fileDropEvent(pos f32.Point, paths []string) input.DropEvent {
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
	return uriListDropEvent(pos, []byte(data.String()))
}

// uriListDropEvent is the drop of a text/uri-list as another application
// sent it.
func uriListDropEvent(pos f32.Point, list []byte) input.DropEvent {
	return input.DropEvent{
		Position: pos,
		Type:     fileDropType,
		Open: func() io.ReadCloser {
			return io.NopCloser(bytes.NewReader(list))
		},
	}
}
