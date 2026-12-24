// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/op"
)

type dropTestDriver struct{ driver }

func (dropTestDriver) SetDropTypes([]string) {}
func (dropTestDriver) SetAnimating(bool)     {}

func TestDropTargetReregistered(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	var ops op.Ops
	event.Op(&ops, target.Target)
	win.queue.Event(target)
	win.queue.Frame(&ops)
	win.updateState()

	start := input.TransferOfferEvent{Types: []string{target.Type}}
	win.queue.Queue(start)
	first, _ := win.queue.Event(target)
	if _, ok := first.(transfer.InitiateTargetEvent); !ok {
		test.Fatalf("first drag produced %T, want InitiateTargetEvent", first)
	}
	win.queue.Frame(nil)
	win.updateState()
	if ev, _ := win.queue.Event(target); ev != (transfer.CancelEvent{}) {
		test.Fatalf("removing the target produced %T, want CancelEvent", ev)
	}
	win.queue.Frame(&ops)
	win.updateState()
	if ev, ok := win.queue.Event(target); ok {
		test.Fatalf("restoring the target without a new drag produced %T", ev)
	}
	win.queue.Queue(start)
	ev, _ := win.queue.Event(target)
	if _, ok := ev.(transfer.InitiateTargetEvent); !ok {
		test.Fatalf("next drag produced %T, want InitiateTargetEvent", ev)
	}
}

func TestFileDropReader(t *testing.T) {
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
			reader := fileDropReader(test.paths)
			defer reader.Close()
			data, err := io.ReadAll(reader)
			if err != nil || string(data) != test.want {
				t.Fatalf("got %q, %v; want %q", data, err, test.want)
			}
		})
	}
}

func TestDragWriterDeferredDelivery(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		skipDraw bool
	}{
		{name: "deferred"},
		{name: "draw skipped", skipDraw: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			win := Window{driver: dropTestDriver{}}
			srcTag := new(int)
			source := transfer.SourceFilter{Target: srcTag, Type: "text/plain"}
			focus := key.FocusFilter{Target: srcTag}
			var ops op.Ops
			event.Op(&ops, srcTag)
			win.queue.Event(source, focus)
			win.queue.Frame(&ops)
			win.queue.Queue(pointer.Event{
				Kind:     pointer.Press,
				Source:   pointer.Mouse,
				Buttons:  pointer.ButtonPrimary,
				Position: f32.Pt(5, 5),
			})
			tag, types := win.queue.BeginDrag(0)
			if len(types) == 0 {
				t.Fatal("drag did not start")
			}
			win.queue.Event(source)
			loop := newEventLoop(&callbacks{w: &win}, func() {})
			frames := 0
			draw := func() {
				frames++
				if frames > 2 {
					t.Fatal("drag request still pending after the second frame")
				}
				if scenario.skipDraw {
					return
				}
				if frames == 1 {
					win.queue.Event(focus)
					win.queue.Source().Execute(key.FocusCmd{Tag: srcTag})
				}
				for {
					ev, ok := win.queue.Event(source)
					if !ok {
						break
					}
					if se, ok := ev.(transfer.SourceEvent); ok {
						if frames != 2 {
							t.Fatalf("request delivered on frame %d, want 2", frames)
						}
						writer := se.Open()
						go func() {
							defer writer.Close()
							io.WriteString(writer, "deferred")
						}()
					}
				}
				win.queue.Frame(&ops)
			}
			data, ok := loop.requestDragData(tag, source.Type, draw)
			if scenario.skipDraw {
				if ok {
					t.Fatalf("got %q, true; want false", data)
				}
				for {
					ev, ok := win.queue.Event(source)
					if !ok {
						break
					}
					if _, ok := ev.(transfer.SourceEvent); ok {
						t.Fatal("skipped draw left a stale SourceEvent for the next frame")
					}
				}
				return
			}
			if !ok || string(data) != "deferred" {
				t.Fatalf("got %q, %v; want deferred, true", data, ok)
			}
		})
	}
}

func TestReceiveDrop(test *testing.T) {
	const plain, html = "text/plain", "text/html"
	for _, scenario := range []struct {
		name       string
		claim      bool
		wantFrames int
		skipDraw   bool
	}{
		{name: "selected format", claim: true, wantFrames: 1},
		{name: "unclaimed", wantFrames: 1},
		{name: "deferred", claim: true, wantFrames: 2},
		{name: "draw skipped", wantFrames: 2, skipDraw: true},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			win := Window{driver: dropTestDriver{}}
			loop := newEventLoop(&callbacks{w: &win}, func() {})
			var operations op.Ops
			tag := new(int)
			focus := key.FocusFilter{Target: tag}
			filters := []event.Filter{
				transfer.TargetFilter{Target: tag, Type: plain},
				transfer.TargetFilter{Target: tag, Type: html},
			}
			event.Op(&operations, tag)
			win.queue.Event(focus)
			win.queue.Event(filters...)
			win.queue.Frame(&operations)
			win.queue.Queue(input.TransferOfferEvent{Types: []string{plain, html}})
			var reader io.ReadCloser
			frames := 0
			draw := func() {
				frames++
				if frames > scenario.wantFrames {
					test.Fatal("drop still pending after expected draw")
				}
				if scenario.skipDraw {
					return
				}
				if scenario.wantFrames > 1 && frames == 1 {
					win.queue.Event(focus)
					win.queue.Source().Execute(key.FocusCmd{Tag: tag})
				}
				for {
					queued, ok := win.queue.Event(filters...)
					if !ok {
						break
					}
					if data, ok := queued.(transfer.TargetEvent); ok {
						if frames != scenario.wantFrames {
							test.Fatalf("drop delivered on frame %d, want %d", frames, scenario.wantFrames)
						}
						if scenario.claim {
							reader = data.Open(html)
						}
					}
				}
				win.queue.Frame(&operations)
			}
			accepted := loop.receiveDrop(f32.Pt(10, 10), draw, func(mime string) io.ReadCloser {
				if reader == nil || mime != html {
					test.Fatalf("unexpected native request for %q", mime)
				}
				return io.NopCloser(strings.NewReader("<p>hello</p>"))
			})
			if accepted != scenario.claim {
				test.Fatalf("accepted = %v, want %v", accepted, scenario.claim)
			}
			if frames != scenario.wantFrames {
				test.Fatalf("draw called %d times, want %d", frames, scenario.wantFrames)
			}
			if scenario.skipDraw {
				for {
					queued, ok := win.queue.Event(filters...)
					if !ok {
						break
					}
					if _, ok := queued.(transfer.TargetEvent); ok {
						test.Fatal("skipped draw left a stale TargetEvent for the next frame")
					}
				}
			}
			if reader != nil {
				defer reader.Close()
				data, err := io.ReadAll(reader)
				if err != nil || string(data) != "<p>hello</p>" {
					test.Fatalf("data = %q, error = %v", data, err)
				}
			}
		})
	}
}
