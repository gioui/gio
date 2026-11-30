// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	stdcontext "context"
	"io"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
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
			if !e.Drop || e.Type != fileDropType || e.Position != pos {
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

func TestCancelDragCopy(t *testing.T) {
	for _, blocked := range []string{"read", "write"} {
		t.Run(blocked, func(t *testing.T) {
			src, producer := io.Pipe()
			consumer, dst := io.Pipe()
			defer producer.Close()
			defer consumer.Close()
			ctx, cancel := stdcontext.WithCancel(stdcontext.Background())
			defer cancel()
			done := make(chan struct{})
			go func() {
				copyDragData(ctx, dst, src)
				close(done)
			}()
			if _, err := producer.Write([]byte("ab")); err != nil {
				t.Fatal(err)
			}
			read := 2
			if blocked == "write" {
				read = 1
			}
			if _, err := io.ReadFull(consumer, make([]byte, read)); err != nil {
				t.Fatal(err)
			}
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("drag copy did not stop on cancellation")
			}
		})
	}
}
