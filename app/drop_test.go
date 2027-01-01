// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"errors"
	"image"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

type dropTestDriver struct{ driver }

func (dropTestDriver) SetDropTypes([]string) {}
func (dropTestDriver) SetAnimating(bool)     {}
func (dropTestDriver) ShowTextInput(bool)    {}

type registrationDriver struct {
	dropTestDriver
	registered bool
}

func (driver *registrationDriver) SetDropTypes(types []string) {
	driver.registered = len(types) > 0
}

func TestDropTargetReregistered(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	var ops op.Ops
	event.Op(&ops, target.Target)
	win.queue.Event(target)
	win.queue.Frame(&ops)
	win.updateState()

	start := input.TransferOfferEvent{Types: []string{target.Type}, Position: f32.Pt(5, 5)}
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

func TestDragTargetUpdatedPerFrame(t *testing.T) {
	driver := new(registrationDriver)
	win := Window{driver: driver}
	platform := callbacks{w: &win}
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	buildOps := func(rect image.Rectangle) *op.Ops {
		var ops op.Ops
		area := clip.Rect(rect).Push(&ops)
		event.Op(&ops, target.Target)
		area.Pop()
		return &ops
	}
	ops := buildOps(image.Rect(0, 0, 100, 100))
	win.queue.Event(target)
	win.queue.Frame(ops)
	win.updateState()

	changed := platform.UpdateDrag([]string{target.Type}, f32.Pt(50, 50))
	if mime := platform.DragMime(); mime != target.Type || !changed {
		t.Fatalf("frame 1: got mime=%q changed=%v; want %q, true", mime, changed, target.Type)
	}
	if ev, _ := win.queue.Event(target); ev != (transfer.InitiateTargetEvent{}) {
		t.Fatalf("frame 1: got %T, want InitiateTargetEvent", ev)
	}

	// Remove the target while the drag is still hovering.
	win.queue.Frame(nil)
	win.updateState()
	if !driver.registered {
		t.Fatal("unregistered before the drag left the window")
	}
	if got := platform.DragMime(); got != "" {
		t.Fatalf("frame 2: got MIME %q, want empty", got)
	}
	if ev, _ := win.queue.Event(target); ev != (transfer.CancelEvent{}) {
		t.Fatalf("frame 2: got %T, want CancelEvent", ev)
	}

	// Re-register the same target under the stationary drag position.
	win.queue.Event(target)
	win.queue.Frame(ops)
	win.updateState()
	if got := platform.DragMime(); got != target.Type {
		t.Fatalf("frame 3: got MIME %q, want %q", got, target.Type)
	}
	if ev, _ := win.queue.Event(target); ev != (transfer.InitiateTargetEvent{}) {
		t.Fatalf("frame 3: got %T, want InitiateTargetEvent", ev)
	}

	// Move the target away from the stationary drag position.
	movedOps := buildOps(image.Rect(200, 200, 300, 300))
	win.queue.Event(target)
	win.queue.Frame(movedOps)
	win.updateState()
	if got := platform.DragMime(); got != "" {
		t.Fatalf("frame 4: got MIME %q, want empty", got)
	}
	if ev, _ := win.queue.Event(target); ev != (transfer.CancelEvent{}) {
		t.Fatalf("frame 4: got %T, want CancelEvent", ev)
	}
	win.queue.Frame(nil)
	win.updateState()
	platform.CancelDrag()
	if driver.registered {
		t.Fatal("still registered after the drag left the window")
	}
	win.queue.Event(target)
	win.queue.Frame(ops)
	win.updateState()
	if evt, ok := win.queue.Event(target); ok {
		t.Fatalf("restored target got %T after drag exit", evt)
	}
}

func TestUnmatchedDragDoesNotRedraw(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	platform := callbacks{w: &win}
	target := transfer.TargetFilter{Target: new(int), Type: "image/png"}
	var ops op.Ops
	event.Op(&ops, target.Target)
	win.queue.Event(target)
	win.queue.Frame(&ops)
	win.updateState()
	if platform.UpdateDrag([]string{"text/plain"}, f32.Pt(5, 5)) {
		test.Fatal("entering an unmatched target triggered a frame")
	}
	if platform.CancelDrag() {
		test.Fatal("leaving an unmatched target triggered a frame")
	}
	target.Type = "text/plain"
	win.queue.Event(target)
	win.queue.Frame(&ops)
	if evt, ok := win.queue.Event(target); ok {
		test.Fatalf("after drag exit: got %T", evt)
	}
}

func TestDragMimePriority(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	platform := callbacks{w: &win}
	text := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	png := transfer.TargetFilter{Target: text.Target, Type: "image/png"}
	var ops op.Ops
	event.Op(&ops, text.Target)
	win.queue.Event(text, png)
	win.queue.Frame(&ops)
	pos := f32.Pt(5, 5)
	platform.UpdateDrag([]string{text.Type, png.Type}, pos)
	if got := platform.DragMime(); got != text.Type {
		test.Fatalf("got %q, want %q", got, text.Type)
	}
	if evt, _ := win.queue.Event(text, png); evt != (transfer.InitiateTargetEvent{}) {
		test.Fatalf("got %T, want InitiateTargetEvent", evt)
	}
	if platform.UpdateDrag([]string{png.Type, text.Type}, pos) {
		test.Fatal("reordering formats restarted the target")
	}
	if got := platform.DragMime(); got != png.Type {
		test.Fatalf("got %q, want %q", got, png.Type)
	}
}

func TestDragMimeSkipsEmptyTypes(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	platform := callbacks{w: &win}
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	var ops op.Ops
	event.Op(&ops, target.Target)
	win.queue.Event(target)
	win.queue.Frame(&ops)
	platform.UpdateDrag([]string{"", target.Type}, f32.Pt(5, 5))
	if got := platform.DragMime(); got != target.Type {
		test.Fatalf("got %q, want %q", got, target.Type)
	}
}

func TestDragTargetReplacement(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	platform := callbacks{w: &win}
	first := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	other := transfer.TargetFilter{Target: new(int), Type: "image/png"}
	var ops op.Ops
	event.Op(&ops, first.Target)
	win.queue.Event(first)
	win.queue.Frame(&ops)
	win.updateState()
	offered := []string{first.Type, other.Type}
	platform.UpdateDrag(offered, f32.Pt(5, 5))
	if evt, _ := win.queue.Event(first); evt != (transfer.InitiateTargetEvent{}) {
		test.Fatalf("first target got %T, want InitiateTargetEvent", evt)
	}
	if platform.UpdateDrag(offered, f32.Pt(10, 5)) {
		test.Fatal("moving within the same target triggered a frame")
	}

	outside := clip.Rect(image.Rect(100, 0, 200, 100))
	area := outside.Push(&ops)
	event.Op(&ops, other.Target)
	area.Pop()
	win.queue.Event(other)
	win.queue.Frame(&ops)
	win.updateState()
	if evt, ok := win.queue.Event(first); ok {
		test.Fatalf("adding another format restarted the first target: %T", evt)
	}

	ops.Reset()
	area = outside.Push(&ops)
	event.Op(&ops, other.Target)
	area.Pop()
	if evt, ok := win.queue.Event(other); ok {
		test.Fatalf("target outside the drag got %T", evt)
	}
	win.queue.Frame(&ops)
	win.updateState()
	if evt, _ := win.queue.Event(first); evt != (transfer.CancelEvent{}) {
		test.Fatalf("removed target got %T, want CancelEvent", evt)
	}
	if evt, ok := win.queue.Event(other); ok {
		test.Fatalf("target outside the drag got %T", evt)
	}
	changed := platform.UpdateDrag(offered, f32.Pt(110, 5))
	if mime := platform.DragMime(); mime != other.Type || !changed {
		test.Fatalf("moving onto second target got %q, %v", mime, changed)
	}
	if evt, _ := win.queue.Event(other); evt != (transfer.InitiateTargetEvent{}) {
		test.Fatalf("second target got %T, want InitiateTargetEvent", evt)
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

type transferTestDriver struct {
	dropTestDriver
	*eventLoop
}

func TestTransferFrame(test *testing.T) {
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	focus := key.FocusFilter{Target: target.Target}
	pos := f32.Pt(5, 5)
	var ops op.Ops
	event.Op(&ops, target.Target)
	for _, scenario := range []string{"deferred", "destroyed", "destroyed without frame"} {
		test.Run(scenario, func(test *testing.T) {
			win := Window{nocontext: true}
			loop := newEventLoop(&callbacks{w: &win}, func() {})
			loop.win.SetDriver(transferTestDriver{eventLoop: loop})
			win.lastFrame.size = image.Pt(100, 100)
			win.queue.Event(target, focus)
			win.queue.Frame(&ops)
			loop.win.UpdateDrag([]string{target.Type}, pos)
			win.queue.Event(target)
			var opened, discarded bool
			loop.win.ProcessEvent(input.TransferDropEvent{
				Position: pos,
				Open: func(string) io.ReadCloser {
					opened = true
					return io.NopCloser(strings.NewReader("drop"))
				},
				Discard: func() { discarded = true },
			})
			go func() {
				defer close(loop.events)
				for !opened && !discarded {
					loop.drawTransferFrame()
				}
			}()

			frame := win.Event().(FrameEvent)
			if scenario != "deferred" {
				win.Run(func() { loop.win.ProcessEvent(DestroyEvent{}) })
				if scenario == "destroyed" {
					frame.Frame(&ops)
				}
				if win.driver != nil || win.eventSource == nil {
					test.Fatal("expected only the event source to remain after destruction")
				}
				if _, ok := win.Event().(DestroyEvent); !ok || opened || !discarded {
					test.Fatal("window destruction did not discard the drop")
				}
				return
			}
			frame.Source.Event(focus)
			frame.Source.Execute(key.FocusCmd{Tag: target.Target})
			if evt, ok := frame.Source.Event(target); ok {
				test.Errorf("expected deferred drop, got %T", evt)
			}
			frame.Frame(&ops)
			frame = win.Event().(FrameEvent)
			evt, _ := frame.Source.Event(target)
			evt.(transfer.TargetEvent).Open(target.Type).Close()
			frame.Frame(&ops)
			if loop.Event() != nil || !opened || discarded {
				test.Fatal("drop did not complete on the second frame")
			}
		})
	}
}

func TestDropReader(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		drop := &dropReader{ready: make(chan io.ReadCloser, 1)}
		done := make(chan string, 1)
		go func() {
			defer drop.Close()
			data, err := io.ReadAll(drop)
			if err != nil {
				t.Errorf("ReadAll: %v", err)
			}
			done <- string(data)
		}()
		drop.deliver(io.NopCloser(strings.NewReader("hello")), nil)
		if got := <-done; got != "hello" {
			t.Fatalf("got %q, want hello", got)
		}
	})
	t.Run("unavailable", func(t *testing.T) {
		drop := &dropReader{ready: make(chan io.ReadCloser, 1)}
		want := errors.New("failed to read drop")
		if drop.deliver(nil, want) {
			t.Fatal("reported a successful drop")
		}
		var buf [4]byte
		if _, err := drop.Read(buf[:]); !errors.Is(err, want) {
			t.Fatalf("got err %v, want %v", err, want)
		}
		if err := drop.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
	t.Run("close before read", func(test *testing.T) {
		drop := &dropReader{ready: make(chan io.ReadCloser, 1)}
		reader, writer := io.Pipe()
		defer writer.Close()
		drop.deliver(reader, nil)
		if err := drop.Close(); err != nil {
			test.Fatal(err)
		}
		if _, err := writer.Write(nil); !errors.Is(err, io.ErrClosedPipe) {
			test.Fatalf("write after close: %v", err)
		}
	})
}
