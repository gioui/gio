// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"bytes"
	"image"
	"io"
	"slices"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

func TestNoFilterAllocs(t *testing.T) {
	b := testing.Benchmark(func(b *testing.B) {
		var r Router
		s := r.Source()
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			s.Event(pointer.Filter{})
		}
	})
	if allocs := b.AllocsPerOp(); allocs != 0 {
		t.Fatalf("expected 0 AllocsPerOp, got %d", allocs)
	}
}

func TestRouterWakeup(t *testing.T) {
	r := new(Router)
	r.Source().Execute(op.InvalidateCmd{})
	r.Frame(new(op.Ops))
	if _, wake := r.WakeupTime(); !wake {
		t.Errorf("InvalidateCmd did not trigger a redraw")
	}
}

func TestRouterAcceptsTransfer(t *testing.T) {
	var r Router
	var ops op.Ops
	var tag int
	for _, test := range []struct {
		name   string
		filter event.Filter
		area   bool
		want   bool
	}{
		{name: "empty"},
		{name: "source", filter: transfer.SourceFilter{Target: &tag, Type: "text/uri-list"}, area: true},
		{name: "target without area", filter: transfer.TargetFilter{Target: &tag, Type: "text/uri-list"}},
		{name: "file target", filter: transfer.TargetFilter{Target: &tag, Type: "text/uri-list"}, area: true, want: true},
		{name: "text target", filter: transfer.TargetFilter{Target: &tag, Type: "text/plain"}, area: true},
		{name: "file target returns", filter: transfer.TargetFilter{Target: &tag, Type: "text/uri-list"}, area: true, want: true},
		{name: "filter removed", area: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ops.Reset()
			if test.filter != nil {
				r.Event(test.filter)
			}
			if test.area {
				event.Op(&ops, &tag)
			}
			r.Frame(&ops)
			if got := r.AcceptsTransfer("text/uri-list"); got != test.want {
				t.Errorf("AcceptsTransfer = %v, want %v", got, test.want)
			}
		})
	}
}

func TestTransferOfferSnapshot(t *testing.T) {
	var router Router
	var ops op.Ops
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	area := clip.Rect(image.Rect(0, 0, 50, 50)).Push(&ops)
	event.Op(&ops, target.Target)
	area.Pop()
	router.Event(target)
	router.Frame(&ops)

	offer := TransferOfferEvent{Types: []string{target.Type}, Position: f32.Pt(5, 5)}
	router.Queue(offer)
	offer.Types[0] = "image/png"
	offer.Position = f32.Pt(60, 5)
	router.Source().Execute(op.InvalidateCmd{})
	assertEventSequence(t, events(&router, -1, target), transfer.InitiateTargetEvent{})

	router.Frame(&ops)
	assertEventSequence(t, events(&router, -1, target))
}

func TestDropTypesAtDuringDrag(t *testing.T) {
	var router Router
	var ops op.Ops
	text := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	png := transfer.TargetFilter{Target: text.Target, Type: "image/png"}
	area := clip.Rect(image.Rect(0, 0, 50, 50)).Push(&ops)
	event.Op(&ops, text.Target)
	area.Pop()
	router.Event(text, png)
	router.Frame(&ops)
	pos := f32.Pt(5, 5)
	router.Queue(TransferOfferEvent{Types: []string{text.Type}, Position: pos})
	if got, want := router.DropTypesAt(pos), []string{png.Type, text.Type}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := router.DropTypesAt(f32.Pt(60, 5)); len(got) != 0 {
		t.Fatalf("outside the target: got %v", got)
	}
	router.Event(text)
	router.Frame(&ops)
	if got := router.DropTypesAt(pos); !slices.Equal(got, []string{text.Type}) {
		t.Fatalf("after removing image support: got %v, want [%s]", got, text.Type)
	}
}

// drop returns the events a platform queues when data of type mime
// is dropped at pos from another application.
func drop(pos f32.Point, mime string, open func(string) io.ReadCloser) []event.Event {
	return []event.Event{
		TransferOfferEvent{Types: []string{mime}, Position: pos},
		TransferDropEvent{Position: pos, Open: open},
	}
}

func TestExternalDrop(t *testing.T) {
	for _, test := range []struct {
		name       string
		position   f32.Point
		overlap    bool
		pass       bool
		secondType string
		want       int
	}{
		{name: "left", position: f32.Pt(30, 30), want: 0},
		{name: "right", position: f32.Pt(80, 30), want: 1},
		{name: "outside", position: f32.Pt(130, 30), want: -1},
		{name: "clipped", position: f32.Pt(110, 30), want: -1},
		{name: "mismatch", position: f32.Pt(80, 30), secondType: "text/plain", want: -1},
		{name: "overlap", position: f32.Pt(30, 30), overlap: true, want: 1},
		{name: "pass matching", position: f32.Pt(30, 30), overlap: true, pass: true, want: 1},
		{name: "opaque mismatch", position: f32.Pt(30, 30), overlap: true, secondType: "text/plain", want: -1},
		{name: "pass mismatch", position: f32.Pt(30, 30), overlap: true, pass: true, secondType: "text/plain", want: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var r Router
			var ops op.Ops
			var tags [2]int
			filters := [2]transfer.TargetFilter{
				{Target: &tags[0], Type: "text/uri-list"},
				{Target: &tags[1], Type: "text/uri-list"},
			}
			if test.secondType != "" {
				filters[1].Type = test.secondType
			}
			// Drop positions are in window coordinates, even inside an offset clip.
			offset := op.Offset(image.Pt(20, 20)).Push(&ops)
			parent := clip.Rect(image.Rect(0, 0, 80, 50)).Push(&ops)
			for i := range tags {
				x := i * 50
				if test.overlap {
					x = 0
				}
				var pass pointer.PassStack
				if i == 1 && test.pass {
					pass = pointer.PassOp{}.Push(&ops)
				}
				area := clip.Rect(image.Rect(x, 0, x+50, 50)).Push(&ops)
				event.Op(&ops, &tags[i])
				area.Pop()
				if i == 1 && test.pass {
					pass.Pop()
				}
				r.Event(filters[i])
			}
			parent.Pop()
			offset.Pop()
			r.Frame(&ops)
			const content = "file:///tmp/a.txt\r\nfile:///tmp/b.png\r\n"
			opened := 0
			if got, want := slices.Contains(r.DropTypesAt(test.position), "text/uri-list"), test.want >= 0; got != want {
				t.Errorf("DropTypesAt(%v) contains text/uri-list = %v, want %v", test.position, got, want)
			}
			r.Queue(drop(test.position, "text/uri-list", func(string) io.ReadCloser {
				opened++
				return io.NopCloser(strings.NewReader(content))
			})...)
			for i, filter := range filters {
				evs := events(&r, -1, filter)
				if i != test.want {
					if test.pass && i == 0 && test.want == 1 {
						assertEventSequence(t, evs, transfer.InitiateTargetEvent{}, transfer.CancelEvent{})
					} else {
						assertEventSequence(t, evs)
					}
					continue
				}
				if len(evs) != 3 {
					t.Fatalf("target %d received %v; want initiate, data, cancel", i, evs)
				}
				assertEventSequence(t, evs[:1], transfer.InitiateTargetEvent{})
				assertEventSequence(t, evs[2:], transfer.CancelEvent{})
				de, ok := evs[1].(transfer.TargetEvent)
				if !ok || de.Method != transfer.Drop || de.Position != test.position || !slices.Equal(de.Types, []string{filter.Type}) {
					t.Fatalf("unexpected event: %#v", evs[1])
				}
				reader := de.Open(filter.Type)
				data, err := io.ReadAll(reader)
				if err := reader.Close(); err != nil {
					t.Fatal(err)
				}
				if err != nil || string(data) != content {
					t.Fatalf("unexpected data: %q, %v", data, err)
				}
			}
			wantOpened := 0
			if test.want >= 0 {
				wantOpened = 1
			}
			if opened != wantOpened {
				t.Fatalf("opened %d readers, want %d", opened, wantOpened)
			}
		})
	}
}

func TestExternalDropUnclaimed(t *testing.T) {
	var r Router
	var ops op.Ops
	var tag int
	filter := transfer.TargetFilter{Target: &tag, Type: "text/uri-list"}
	area := clip.Rect(image.Rect(0, 0, 50, 50)).Push(&ops)
	event.Op(&ops, &tag)
	area.Pop()
	r.Event(filter)
	r.Frame(&ops)
	discarded := 0
	r.Queue(TransferOfferEvent{Types: []string{filter.Type}, Position: f32.Pt(10, 10)}, TransferDropEvent{
		Position: f32.Pt(10, 10),
		Open: func(string) io.ReadCloser {
			t.Fatal("unclaimed drop opened")
			return nil
		},
		Discard: func() { discarded++ },
	})
	if discarded != 0 {
		t.Fatal("drop discarded before the receiving frame")
	}
	evs := events(&r, -1, filter) // Leave the data unread.
	if len(evs) != 3 {
		t.Fatalf("received %v; want initiate, data, cancel", evs)
	}
	r.Frame(&ops)
	r.CloseTransfers()
	if discarded != 1 {
		t.Fatalf("discarded %d times, want once", discarded)
	}
}

func TestDropSelectMIME(test *testing.T) {
	const plain, html, png = "text/plain", "text/html", "image/png"
	var router Router
	var operations op.Ops
	target := new(int)
	filters := []event.Filter{
		transfer.TargetFilter{Target: target, Type: html},
		transfer.TargetFilter{Target: target, Type: plain},
	}
	event.Op(&operations, target)
	router.Event(filters...)
	router.Frame(&operations)
	var selected string
	router.Queue(TransferOfferEvent{Types: []string{html, plain, png, plain}, Position: f32.Pt(5, 5)}, TransferDropEvent{
		Position: f32.Pt(5, 5),
		Open: func(mime string) io.ReadCloser {
			selected = mime
			return io.NopCloser(strings.NewReader(mime))
		},
		Discard: func() { test.Error("claimed drop discarded") },
	})
	received := events(&router, -1, filters...)
	assertEventTypeSequence(test, received, transfer.InitiateTargetEvent{}, transfer.TargetEvent{}, transfer.CancelEvent{})
	data := received[1].(transfer.TargetEvent)
	if !slices.Equal(data.Types, []string{html, plain}) || selected != "" {
		test.Fatalf("types %v, selected %q before Open", data.Types, selected)
	}
	if data.Open(png) != nil || selected != "" {
		test.Fatal("opened an unaccepted MIME type")
	}
	assertReader(test, data.Open(plain), plain)
	if selected != plain || data.Open(html) != nil {
		test.Fatal("expected only the selected MIME type to be opened")
	}
	router.Frame(&operations)
}

func TestDropFormatsNarrowed(test *testing.T) {
	const plain, html = "text/plain", "text/html"
	var router Router
	var operations op.Ops
	target := new(int)
	filters := []event.Filter{
		transfer.TargetFilter{Target: target, Type: plain},
		transfer.TargetFilter{Target: target, Type: html},
	}
	event.Op(&operations, target)
	router.Event(filters...)
	router.Frame(&operations)
	router.Queue(
		TransferOfferEvent{Types: []string{plain, html}, Position: f32.Pt(5, 5)},
		transfer.TargetEvent{Method: transfer.Drop, Types: []string{plain}, Open: payload("text")},
	)
	received := events(&router, -1, filters...)
	assertEventTypeSequence(test, received, transfer.InitiateTargetEvent{}, transfer.TargetEvent{}, transfer.CancelEvent{})
	data := received[1].(transfer.TargetEvent)
	if !slices.Equal(data.Types, []string{plain}) {
		test.Fatalf("drop types = %v, want only %q", data.Types, plain)
	}
	if reader := data.Open(html); reader != nil {
		reader.Close()
		test.Fatal("opened a MIME type no longer offered at drop time")
	}
}

func TestExternalDropReplay(t *testing.T) {
	var r Router
	var ops op.Ops
	var tag int
	filter := transfer.TargetFilter{Target: &tag, Type: "text/uri-list"}
	event.Op(&ops, &tag)
	r.Event(filter)
	r.Frame(&ops)
	var readers []*dropReader
	r.Queue(drop(f32.Pt(0, 0), filter.Type, func(string) io.ReadCloser {
		reader := &dropReader{Reader: strings.NewReader("file:///tmp/a.txt\r\n")}
		readers = append(readers, reader)
		return reader
	})...)
	// Executing a command reprocesses pending input before it is consumed.
	r.Source().Execute(op.InvalidateCmd{})
	evs := events(&r, -1, filter)
	if len(evs) != 3 {
		t.Fatalf("received %v; want initiate, data, cancel", evs)
	}
	assertEventSequence(t, evs[:1], transfer.InitiateTargetEvent{})
	assertEventSequence(t, evs[2:], transfer.CancelEvent{})
	reader := evs[1].(transfer.TargetEvent).Open(filter.Type)
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != "file:///tmp/a.txt\r\n" {
		t.Fatalf("unexpected replayed data: %q, %v", data, err)
	}
	if _, ok := r.Event(filter); ok {
		t.Fatal("replayed drop delivered twice")
	}
	r.Frame(&ops)
	if len(readers) != 1 || readers[0].closed {
		t.Fatal("replay must preserve the claimed reader")
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExternalTransferReplayWithoutTargets(t *testing.T) {
	for _, test := range []struct {
		name    string
		initial []string
		update  event.Event
		want    bool
	}{
		{
			name:   "initiate",
			update: TransferOfferEvent{Types: []string{"text/plain"}, Position: f32.Pt(5, 5)},
			want:   true,
		},
		{
			name:    "types changed",
			initial: []string{"text/plain"},
			update:  TransferOfferEvent{Types: []string{"image/png"}, Position: f32.Pt(5, 5)},
			want:    true,
		},
		{
			name:    "cancel",
			initial: []string{"text/plain"},
			update:  transfer.CancelEvent{},
		},
		{
			name:    "drop",
			initial: []string{"text/plain"},
			update: TransferDropEvent{
				Position: f32.Pt(5, 5),
				Open:     payload("drop"),
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, command := range []struct {
				name     string
				deferred bool
			}{
				{name: "immediate"},
				{name: "deferred", deferred: true},
			} {
				t.Run(command.name, func(t *testing.T) {
					var r Router
					var ops op.Ops
					var target int
					pointerFilter := pointer.Filter{Target: &target, Kinds: pointer.Enter | pointer.Move}
					focusFilter := key.FocusFilter{Target: &target}
					event.Op(&ops, &target)
					events(&r, -1, pointerFilter, focusFilter)
					r.Frame(&ops)
					r.Queue(TransferOfferEvent{Types: test.initial, Position: f32.Pt(5, 5)})
					r.Frame(&ops)
					events(&r, -1, pointerFilter, focusFilter)
					r.Queue(
						pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(5, 5)},
						test.update,
					)
					if command.deferred {
						r.Source().Execute(key.FocusCmd{Tag: &target})
					} else {
						r.Source().Execute(op.InvalidateCmd{})
					}
					filters := []event.Filter{
						transfer.TargetFilter{Target: &target, Type: "text/plain"},
						transfer.TargetFilter{Target: &target, Type: "image/png"},
					}
					assertEventSequence(t, events(&r, -1, filters...))
					r.Frame(&ops)
					evts := events(&r, -1, filters...)
					if !test.want {
						assertEventSequence(t, evts)
					} else {
						assertEventSequence(t, evts, transfer.InitiateTargetEvent{})
					}
				})
			}
		})
	}
}

func TestExternalDropDeferred(t *testing.T) {
	var r Router
	var ops op.Ops
	var tag int
	filter := transfer.TargetFilter{Target: &tag, Type: "text/uri-list"}
	focus := key.FocusFilter{Target: &tag}
	event.Op(&ops, &tag)
	events(&r, -1, filter, focus)
	r.Frame(&ops)
	events(&r, -1, focus)
	var readers []*dropReader
	r.Queue(drop(f32.Pt(0, 0), filter.Type, func(string) io.ReadCloser {
		reader := &dropReader{Reader: strings.NewReader("file:///tmp/a.txt\r\n")}
		readers = append(readers, reader)
		return reader
	})...)
	// Focus was already polled, so this command must wait for the next frame.
	r.Source().Execute(key.FocusCmd{Tag: &tag})
	assertEventSequence(t, events(&r, -1, filter))
	r.Frame(&ops)
	evs := events(&r, -1, filter)
	if len(evs) != 3 {
		t.Fatalf("received %v; want initiate, data, cancel", evs)
	}
	assertEventSequence(t, evs[:1], transfer.InitiateTargetEvent{})
	assertEventSequence(t, evs[2:], transfer.CancelEvent{})
	reader := evs[1].(transfer.TargetEvent).Open(filter.Type)
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != "file:///tmp/a.txt\r\n" {
		t.Fatalf("deferred data = %q, %v", data, err)
	}
	if len(readers) != 1 || readers[0].closed {
		t.Fatal("deferral must preserve the claimed reader")
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestClipboardDuringExternalDrag(t *testing.T) {
	var r Router
	var ops op.Ops
	var target, receiver int
	const mime = "text/uri-list"
	dropFilter := transfer.TargetFilter{Target: &target, Type: mime}
	clipFilter := transfer.TargetFilter{Target: &receiver, Type: mime}
	event.Op(&ops, &target)
	events(&r, -1, dropFilter)
	r.Frame(&ops)
	r.Source().Execute(clipboard.ReadCmd{Tag: &receiver})
	r.Queue(
		TransferOfferEvent{Types: []string{mime}, Position: f32.Pt(5, 5)},
		transfer.TargetEvent{Types: []string{mime}, Open: payload("clipboard")},
		transfer.TargetEvent{Method: transfer.Drop, Position: f32.Pt(5, 5), Types: []string{mime}, Open: payload("drop")},
	)
	clip := events(&r, -1, clipFilter)
	assertEventTypeSequence(t, clip, transfer.TargetEvent{})
	dropped := events(&r, -1, dropFilter)
	assertEventTypeSequence(t, dropped, transfer.InitiateTargetEvent{}, transfer.TargetEvent{}, transfer.CancelEvent{})
	if t.Failed() {
		return
	}
	assertData(t, clip[0], "clipboard")
	assertData(t, dropped[1], "drop")
}

func TestExternalTransferCancel(t *testing.T) {
	var r Router
	var ops op.Ops
	var target int
	const mime = "text/uri-list"
	targetFilter := transfer.TargetFilter{Target: &target, Type: mime}
	hoverFilter := pointer.Filter{Target: &target, Kinds: pointer.Enter | pointer.Leave | pointer.Drag}
	area := clip.Rect(image.Rect(0, 0, 10, 10)).Push(&ops)
	event.Op(&ops, &target)
	area.Pop()
	events(&r, -1, targetFilter, hoverFilter)
	r.Frame(&ops)
	start := TransferOfferEvent{Types: []string{mime}, Position: f32.Pt(5, 5)}
	move := pointer.Event{Kind: pointer.Drag, Source: pointer.Mouse, Position: f32.Pt(5, 5)}
	leave := pointer.Event{Kind: pointer.Drag, Source: pointer.Mouse, Position: f32.Pt(15, 5)}
	r.Queue(start, move, leave, transfer.CancelEvent{})
	assertEventTypeSequence(t, events(&r, -1, targetFilter), transfer.InitiateTargetEvent{}, transfer.CancelEvent{})
	assertEventSequence(t, events(&r, -1, hoverFilter))
	// Platform drag events don't enter pointer routing.
	r.Queue(move)
	assertEventSequence(t, events(&r, -1, hoverFilter))
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(5, 5)})
	assertEventPointerTypeSequence(t, events(&r, -1, hoverFilter), pointer.Enter)
	r.Queue(start, move)
	assertEventTypeSequence(t, events(&r, -1, targetFilter), transfer.InitiateTargetEvent{})
	assertEventSequence(t, events(&r, -1, hoverFilter))
}

func TestTextInputStatePreservesQueuedDragCancel(test *testing.T) {
	var router Router
	var ops op.Ops
	target := transfer.TargetFilter{Target: new(int), Type: "text/plain"}
	event.Op(&ops, target.Target)
	router.Event(target)
	router.Frame(&ops)
	start := TransferOfferEvent{Types: []string{target.Type}, Position: f32.Pt(5, 5)}
	router.Queue(start)
	assertEventSequence(test, events(&router, -1, target), transfer.InitiateTargetEvent{})
	router.Queue(transfer.CancelEvent{})
	router.TextInputState()
	router.Queue(start)
	assertEventSequence(test, events(&router, -1, target), transfer.CancelEvent{}, transfer.InitiateTargetEvent{})
}

func TestExternalTransferMIMEIntersection(t *testing.T) {
	var r Router
	var ops op.Ops
	var imageTarget, textTarget int
	imageFilter := transfer.TargetFilter{Target: &imageTarget, Type: "image/png"}
	textFilter := transfer.TargetFilter{Target: &textTarget, Type: "text/plain"}
	event.Op(&ops, &imageTarget)
	event.Op(&ops, &textTarget)
	events(&r, -1, imageFilter, textFilter)
	r.Frame(&ops)
	r.Queue(TransferOfferEvent{Types: []string{"text/plain", "image/png", "image/png"}, Position: f32.Pt(5, 5)})
	assertEventSequence(t, events(&r, -1, imageFilter), transfer.InitiateTargetEvent{})
	assertEventSequence(t, events(&r, -1, textFilter), transfer.InitiateTargetEvent{})
	r.Queue(transfer.CancelEvent{})
	assertEventTypeSequence(t, events(&r, -1, imageFilter), transfer.CancelEvent{})
	assertEventTypeSequence(t, events(&r, -1, textFilter), transfer.CancelEvent{})
}

type writeBuffer struct {
	bytes.Buffer
	closed bool
}

func (b *writeBuffer) Close() error {
	b.closed = true
	return nil
}

func TestPlatformDrag(t *testing.T) {
	const mime = "text/plain"
	for _, test := range []string{"same window", "another window", "release before handoff", "source removed", "cancel"} {
		t.Run(test, func(t *testing.T) {
			sourceWindow, receiver, source, target, ops := platformDragSetup(test == "another window", mime)
			sourceWindow.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)}, pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(15, 5)})
			assertEventSequence(t, events(sourceWindow, -1, source))
			assertEventSequence(t, events(receiver, -1, target))
			if test == "release before handoff" {
				sourceWindow.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(25, 5)})
			}
			if test == "source removed" {
				ops.Reset()
			}
			sourceWindow.Frame(ops)
			tag, types := sourceWindow.BeginDrag(0)
			if test == "release before handoff" || test == "source removed" {
				if tag != nil || types != nil {
					t.Fatalf("started drag after %s: %v", test, types)
				}
				return
			}
			if tag == nil || !slices.Equal(types, []string{mime}) {
				t.Fatal("expected a single platform handoff")
			}
			if nextTag, nextTypes := sourceWindow.BeginDrag(0); nextTag != nil || nextTypes != nil {
				t.Fatal("expected a single platform handoff")
			}
			assertEventSequence(t, events(sourceWindow, -1, source), transfer.InitiateSourceEvent{})
			if test != "cancel" {
				pipeR, pipeW := io.Pipe()
				sourceWindow.Queue(TransferRequestEvent{
					Target:  tag,
					Type:    mime,
					Open:    func() io.WriteCloser { return pipeW },
					Discard: func() { pipeW.Close() },
				})
				reqs := events(sourceWindow, -1, source)
				assertEventTypeSequence(t, reqs, transfer.SourceEvent{})
				w := reqs[0].(transfer.SourceEvent).Open()
				go func() {
					defer w.Close()
					io.WriteString(w, "hello")
				}()
				receiver.Queue(drop(f32.Pt(25, 5), mime, func(string) io.ReadCloser { return pipeR })...)
				evts := events(receiver, -1, target)
				assertEventTypeSequence(t, evts, transfer.InitiateTargetEvent{}, transfer.TargetEvent{}, transfer.CancelEvent{})
				assertData(t, evts[1], "hello")
			}
			if !sourceWindow.EndDrag() {
				t.Fatal("expected EndDrag to report active drag")
			}
			if sourceWindow.EndDrag() {
				t.Fatal("expected second EndDrag to report inactive drag")
			}
			assertEventSequence(t, events(sourceWindow, -1, source), transfer.CancelEvent{})
			assertEventSequence(t, events(receiver, -1, target))
		})
	}
}

func platformDragSetup(anotherWindow bool, mime string) (*Router, *Router, transfer.SourceFilter, transfer.TargetFilter, *op.Ops) {
	sourceWindow := new(Router)
	receiver := sourceWindow
	if anotherWindow {
		receiver = new(Router)
	}
	source := transfer.SourceFilter{
		Target: new(int),
		Type:   mime,
	}
	target := transfer.TargetFilter{Target: new(int), Type: mime}
	sourceOps := new(op.Ops)
	area := clip.Rect(image.Rect(0, 0, 10, 10)).Push(sourceOps)
	event.Op(sourceOps, source.Target)
	area.Pop()
	targetOps := sourceOps
	if anotherWindow {
		targetOps = new(op.Ops)
	}
	receiver.Event(target)
	area = clip.Rect(image.Rect(20, 0, 30, 10)).Push(targetOps)
	event.Op(targetOps, target.Target)
	area.Pop()
	if anotherWindow {
		receiver.Frame(targetOps)
	}
	sourceWindow.Event(source)
	sourceWindow.Frame(sourceOps)
	return sourceWindow, receiver, source, target, sourceOps
}

func TestExternalTransferTargetsUpdateWithFrames(t *testing.T) {
	var r Router
	var ops op.Ops
	var first, second int
	firstFilter := transfer.TargetFilter{Target: &first, Type: "file"}
	secondFilter := transfer.TargetFilter{Target: &second, Type: "file"}
	event.Op(&ops, &first)
	r.Event(firstFilter)
	r.Frame(&ops)
	r.Queue(TransferOfferEvent{Types: []string{"file"}, Position: f32.Pt(5, 5)})
	assertEventTypeSequence(t, events(&r, -1, firstFilter), transfer.InitiateTargetEvent{})

	ops.Reset()
	event.Op(&ops, &second)
	r.Event(firstFilter)
	r.Event(secondFilter)
	r.Frame(&ops)
	assertEventTypeSequence(t, events(&r, -1, firstFilter), transfer.CancelEvent{})
	assertEventTypeSequence(t, events(&r, -1, secondFilter), transfer.InitiateTargetEvent{})

	r.Queue(transfer.CancelEvent{})
	assertEventTypeSequence(t, events(&r, -1, secondFilter), transfer.CancelEvent{})
}

func TestExternalDropDoesNotRoutePointerEvents(t *testing.T) {
	var r Router
	var ops op.Ops
	var target int
	const mime = "text/uri-list"
	filter := transfer.TargetFilter{Target: &target, Type: mime}
	hoverFilter := pointer.Filter{Target: &target, Kinds: pointer.Enter | pointer.Leave | pointer.Drag}
	area := clip.Rect(image.Rect(0, 0, 10, 10)).Push(&ops)
	event.Op(&ops, &target)
	area.Pop()
	events(&r, -1, filter, hoverFilter)
	r.Frame(&ops)
	evts := drop(f32.Pt(5, 5), mime, payload("file"))
	r.Queue(evts...)
	evs := events(&r, -1, filter)
	assertEventTypeSequence(t, evs, transfer.InitiateTargetEvent{}, transfer.TargetEvent{}, transfer.CancelEvent{})
	if !t.Failed() {
		assertData(t, evs[1], "file")
	}
	assertEventSequence(t, events(&r, -1, hoverFilter))
}

// payload returns a TargetEvent.Open function for data.
func payload(data string) func(string) io.ReadCloser {
	return func(string) io.ReadCloser {
		return io.NopCloser(strings.NewReader(data))
	}
}

func assertData(t *testing.T, e event.Event, want string) {
	t.Helper()
	data := e.(transfer.TargetEvent)
	assertReader(t, data.Open(data.Types[0]), want)
}

func assertReader(test *testing.T, reader io.ReadCloser, want string) {
	test.Helper()
	if reader == nil {
		test.Fatalf("missing reader for %q", want)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != want {
		test.Errorf("data = %q, %v; want %q", data, err, want)
	}
}

type dropReader struct {
	*strings.Reader
	closed bool
}

func TestCloseDragTransfers(t *testing.T) {
	const mime = "text/plain"
	router, _, source, _, _ := platformDragSetup(false, mime)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)})
	tag, types := router.BeginDrag(0)
	if len(types) == 0 {
		t.Fatal("drag did not start")
	}
	assertEventSequence(t, events(router, -1, source), transfer.InitiateSourceEvent{})
	unclaimed := &dropReader{Reader: strings.NewReader("unclaimed")}
	router.Queue(TransferOfferEvent{Types: []string{mime}, Position: f32.Pt(25, 5)}, TransferDropEvent{
		Position: f32.Pt(25, 5),
		Open:     func(string) io.ReadCloser { return unclaimed },
		Discard:  func() { unclaimed.Close() },
	})
	var discarded bool
	srcBuf := new(writeBuffer)
	router.Queue(TransferRequestEvent{
		Target:  tag,
		Type:    mime,
		Open:    func() io.WriteCloser { return srcBuf },
		Discard: func() { discarded = true },
	})
	router.CloseTransfers()
	router.CloseTransfers()
	assertEventSequence(t, events(router, -1, source), transfer.CancelEvent{})
	if !unclaimed.closed {
		t.Fatal("unclaimed reader was not closed")
	}
	if !discarded {
		t.Fatal("unclaimed source request did not invoke Discard")
	}
}

func (r *dropReader) Close() error {
	r.closed = true
	return nil
}

func TestOpenedDropSurvivesWindowClose(test *testing.T) {
	const mime = "text/plain"
	sender, receiver, source, target, ops := platformDragSetup(true, mime)
	pipe, writer := io.Pipe()
	defer pipe.Close()
	defer writer.Close()
	sender.Event(source)
	sender.Frame(ops)
	sender.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)})
	tag, types := sender.BeginDrag(0)
	if len(types) == 0 {
		test.Fatal("drag did not start")
	}
	sender.Queue(TransferRequestEvent{Target: tag, Type: mime, Open: func() io.WriteCloser { return writer }})
	reqs := events(sender, -1, source)
	assertEventTypeSequence(test, reqs, transfer.InitiateSourceEvent{}, transfer.SourceEvent{})
	srcWriter := reqs[1].(transfer.SourceEvent).Open()
	if srcWriter == nil {
		test.Fatal("missing source writer")
	}
	receiver.Queue(drop(f32.Pt(25, 5), mime, func(string) io.ReadCloser { return pipe })...)
	received := events(receiver, -1, target)
	assertEventTypeSequence(test, received, transfer.InitiateTargetEvent{}, transfer.TargetEvent{}, transfer.CancelEvent{})
	if test.Failed() {
		return
	}
	data := received[1].(transfer.TargetEvent).Open(mime)
	done := make(chan error, 1)
	go func() {
		defer data.Close()
		var content strings.Builder
		_, err := io.Copy(&content, data)
		if err == nil && content.String() != "before and after" {
			test.Errorf("unexpected drop content: %q", content.String())
		}
		done <- err
	}()
	if _, err := io.WriteString(srcWriter, "before"); err != nil {
		test.Fatal(err)
	}
	sender.CloseTransfers()
	receiver.CloseTransfers()
	if _, err := io.WriteString(srcWriter, " and after"); err != nil {
		test.Fatal(err)
	}
	srcWriter.Close()
	if err := <-done; err != nil {
		test.Fatal(err)
	}
}

func TestDragDataRequest(t *testing.T) {
	const mime = "text/plain"
	router, _, _, _, ops := platformDragSetup(false, mime)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)})
	tag, types := router.BeginDrag(0)
	if len(types) == 0 {
		t.Fatal("drag did not start")
	}
	const other = "application/octet-stream"
	// Keep an active transfer so changeState would preserve queued events for replay.
	router.Queue(TransferOfferEvent{Types: []string{mime}, Position: f32.Pt(25, 5)})
	var discarded, opened bool
	router.Queue(TransferRequestEvent{
		Target: tag,
		Type:   other,
		Open: func() io.WriteCloser {
			opened = true
			return new(writeBuffer)
		},
		Discard: func() { discarded = true },
	})
	if !discarded {
		t.Fatal("expected unsupported MIME type to invoke Discard")
	}
	otherFilter := transfer.SourceFilter{Target: tag, Type: other}
	router.Event(otherFilter)
	router.Source().Execute(op.InvalidateCmd{})
	for _, ev := range events(router, -1, otherFilter) {
		if _, ok := ev.(transfer.SourceEvent); ok {
			t.Fatal("rejected request was replayed")
		}
	}
	if opened {
		t.Fatal("rejected request called Open")
	}
	// Requesting data still works after EndDrag if the source handler remains registered.
	router.EndDrag()
	discarded = false
	afterEnd := new(writeBuffer)
	router.Queue(TransferRequestEvent{
		Target:  tag,
		Type:    mime,
		Open:    func() io.WriteCloser { return afterEnd },
		Discard: func() { discarded = true },
	})
	if discarded {
		t.Fatal("unexpected Discard for registered source after EndDrag")
	}
	// Unclaimed requests invoke Discard on Frame.
	router.Frame(ops)
	if !discarded {
		t.Fatal("expected unclaimed request to invoke Discard on Frame")
	}
	// Removing the source handler discards subsequent requests immediately.
	ops.Reset()
	router.Frame(ops)
	discarded = false
	removed := new(writeBuffer)
	router.Queue(TransferRequestEvent{
		Target:  tag,
		Type:    mime,
		Open:    func() io.WriteCloser { return removed },
		Discard: func() { discarded = true },
	})
	if !discarded {
		t.Fatal("expected request for removed source to invoke Discard")
	}
	// Nil Discard does not call Open or panic.
	opened = false
	router.Queue(TransferRequestEvent{
		Target: tag,
		Type:   mime,
		Open: func() io.WriteCloser {
			opened = true
			return new(writeBuffer)
		},
	})
	if opened {
		t.Fatal("expected request for removed source without Discard not to call Open")
	}
}

func TestTransferRequestDeferred(t *testing.T) {
	const mime = "text/plain"
	for _, removeSource := range []bool{false, true} {
		name := "delivered"
		if removeSource {
			name = "source removed"
		}
		t.Run(name, func(t *testing.T) {
			router, _, source, _, ops := platformDragSetup(false, mime)
			focus := key.FocusFilter{Target: source.Target}
			events(router, -1, source, focus)
			router.Frame(ops)
			events(router, -1, focus)
			router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)})
			tag, types := router.BeginDrag(0)
			if len(types) == 0 {
				t.Fatal("drag did not start")
			}
			assertEventSequence(t, events(router, -1, source), transfer.InitiateSourceEvent{})
			buf := new(writeBuffer)
			var opened, discarded bool
			router.Queue(TransferRequestEvent{
				Target: tag,
				Type:   mime,
				Open: func() io.WriteCloser {
					opened = true
					return buf
				},
				Discard: func() { discarded = true },
			})
			// Focus was already polled, so event delivery is deferred to the next frame.
			router.Source().Execute(key.FocusCmd{Tag: source.Target})
			assertEventSequence(t, events(router, -1, source))
			if removeSource {
				ops.Reset()
				router.Frame(ops)
				router.Frame(ops)
				if !discarded || opened {
					t.Fatalf("after removing source: opened=%v discarded=%v; want false, true", opened, discarded)
				}
				return
			}
			router.Frame(ops)
			if discarded {
				t.Fatal("deferred request was prematurely discarded on Frame")
			}
			evs := events(router, -1, source)
			assertEventTypeSequence(t, evs, transfer.SourceEvent{})
			w := evs[0].(transfer.SourceEvent).Open()
			if w == nil || !opened {
				t.Fatal("expected Open to return writer for deferred request")
			}
			io.WriteString(w, "deferred")
			w.Close()
			if buf.String() != "deferred" {
				t.Fatalf("got %q, want deferred", buf.String())
			}
		})
	}
}

func TestDragDataMultipleSources(t *testing.T) {
	var router Router
	var ops op.Ops
	var src int
	area := clip.Rect(image.Rect(0, 0, 10, 10)).Push(&ops)
	event.Op(&ops, &src)
	area.Pop()
	filters := []event.Filter{
		transfer.SourceFilter{Target: &src, Type: "text/plain"},
		transfer.SourceFilter{Target: &src, Type: "text/html"},
		transfer.SourceFilter{Target: &src, Type: ""},
	}
	router.Event(filters...)
	router.Frame(&ops)
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)})
	tag, types := router.BeginDrag(0)
	if !slices.Equal(types, []string{"text/html", "text/plain"}) {
		t.Fatalf("unexpected drag types: %v", types)
	}
	assertEventSequence(t, events(&router, -1, filters...), transfer.InitiateSourceEvent{})
	for _, tc := range []struct {
		mime string
		want string
	}{
		{mime: "text/plain", want: "plain"},
		{mime: "text/html", want: "<b>html</b>"},
	} {
		buf := new(writeBuffer)
		router.Queue(TransferRequestEvent{
			Target: tag,
			Type:   tc.mime,
			Open:   func() io.WriteCloser { return buf },
		})
		ev, ok := router.Event(filters...)
		if !ok {
			t.Fatalf("expected SourceEvent for %s", tc.mime)
		}
		se, ok := ev.(transfer.SourceEvent)
		if !ok || se.Type != tc.mime {
			t.Fatalf("got %#v, want SourceEvent for %s", ev, tc.mime)
		}
		w := se.Open()
		io.WriteString(w, tc.want)
		w.Close()
		if buf.String() != tc.want {
			t.Fatalf("%s = %q; want %q", tc.mime, buf.String(), tc.want)
		}
	}
	router.EndDrag()
}

func TestDiscardTransfers(t *testing.T) {
	const mime = "text/plain"
	t.Run("source", func(t *testing.T) {
		router, _, source, _, ops := platformDragSetup(false, mime)
		focus := key.FocusFilter{Target: source.Target}
		events(router, -1, source, focus)
		router.Frame(ops)
		events(router, -1, focus)
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(5, 5)})
		tag, types := router.BeginDrag(0)
		if len(types) == 0 {
			t.Fatal("drag did not start")
		}
		assertEventSequence(t, events(router, -1, source), transfer.InitiateSourceEvent{})

		var opened, discarded bool
		router.Queue(TransferRequestEvent{
			Target: tag,
			Type:   mime,
			Open: func() io.WriteCloser {
				opened = true
				return new(writeBuffer)
			},
			Discard: func() { discarded = true },
		})
		// Defer delivery to the next frame.
		router.Source().Execute(key.FocusCmd{Tag: source.Target})
		assertEventSequence(t, events(router, -1, source))
		router.Frame(ops)
		router.DiscardTransfers()
		if !discarded || opened {
			t.Fatalf("after DiscardTransfers: opened=%v discarded=%v; want false, true", opened, discarded)
		}
		assertEventSequence(t, events(router, -1, source))

		if !router.EndDrag() {
			t.Fatal("DiscardTransfers ended the drag")
		}
	})
	t.Run("drop", func(t *testing.T) {
		router, _, _, target, ops := platformDragSetup(false, mime)
		focus := key.FocusFilter{Target: target.Target}
		events(router, -1, target, focus)
		router.Frame(ops)
		events(router, -1, focus)
		router.Queue(TransferOfferEvent{Types: []string{mime}, Position: f32.Pt(25, 5)})
		assertEventSequence(t, events(router, -1, target), transfer.InitiateTargetEvent{})

		var opened, discarded bool
		router.Queue(TransferDropEvent{
			Position: f32.Pt(25, 5),
			Open: func(string) io.ReadCloser {
				opened = true
				return io.NopCloser(strings.NewReader("drop"))
			},
			Discard: func() { discarded = true },
		})
		// Defer delivery to the next frame.
		router.Source().Execute(key.FocusCmd{Tag: target.Target})
		assertEventSequence(t, events(router, -1, target))
		router.Frame(ops)
		router.DiscardTransfers()
		if !discarded || opened {
			t.Fatalf("after DiscardTransfers: opened=%v discarded=%v; want false, true", opened, discarded)
		}
		assertEventSequence(t, events(router, -1, target), transfer.CancelEvent{})
	})
}
