// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"io"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/transfer"
)

func TestFileDropEvent(t *testing.T) {
	for _, test := range []struct {
		name  string
		paths []string
		want  string
	}{
		{
			name:  "unix",
			paths: []string{"/tmp/a b.txt", "/tmp/文件#%.png"},
			want:  "file:///tmp/a%20b.txt\r\nfile:///tmp/%E6%96%87%E4%BB%B6%23%25.png\r\n",
		},
		{
			name:  "windows",
			paths: []string{filepath.FromSlash("C:/Users/example/a b.txt")},
			want:  "file:///C:/Users/example/a%20b.txt\r\n",
		},
		{
			name:  "unc",
			paths: []string{filepath.FromSlash("//server/share/a.txt")},
			want:  "file://server/share/a.txt\r\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			pos := f32.Pt(12, 34)
			e := fileDropEvent(pos, test.paths)
			if e.Method != transfer.Drop || e.Type != fileDropType || e.Position != pos {
				t.Fatalf("unexpected drop: %#v", e)
			}
			reader := e.Open()
			defer reader.Close()
			data, err := io.ReadAll(reader)
			if err != nil || string(data) != test.want {
				t.Fatalf("got %q, %v; want %q", data, err, test.want)
			}
		})
	}
}
