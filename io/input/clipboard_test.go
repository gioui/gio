// SPDX-License-Identifier: Unlicense OR MIT

package input

import (
	"io"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/transfer"
	"gioui.org/op"
)

func TestClipboardDuplicateEvent(t *testing.T) {
	ops, r, handlers := new(op.Ops), new(Router), make([]int, 2)

	// Both must receive the event once.
	r.Source().Execute(clipboard.ReadCmd{Tag: &handlers[0]})
	r.Source().Execute(clipboard.ReadCmd{Tag: &handlers[1]})

	event := transfer.TargetEvent{
		Types: []string{"text/plain"},
		Open: func(string) io.ReadCloser {
			return io.NopCloser(strings.NewReader("Test"))
		},
	}
	r.Queue(event)
	for i := range handlers {
		f := transfer.TargetFilter{Target: &handlers[i], Type: "text/plain"}
		received := events(r, -1, f)
		assertEventTypeSequence(t, received, transfer.TargetEvent{})
		assertData(t, received[0], "Test")
	}
	assertClipboardReadCmd(t, r, 0)

	r.Source().Execute(clipboard.ReadCmd{Tag: &handlers[0]})

	r.Frame(ops)
	// No ClipboardEvent sent
	assertClipboardReadCmd(t, r, 1)
	for i := range handlers {
		f := transfer.TargetFilter{Target: &handlers[i]}
		assertEventTypeSequence(t, events(r, -1, f))
	}
}

func TestQueueProcessReadClipboard(t *testing.T) {
	ops, r, handler := new(op.Ops), new(Router), make([]int, 2)

	// Request read
	r.Source().Execute(clipboard.ReadCmd{Tag: &handler[0]})

	assertClipboardReadCmd(t, r, 1)
	ops.Reset()

	for range 3 {
		// No ReadCmd
		// One receiver must still wait for response

		r.Frame(ops)
		assertClipboardReadDuplicated(t, r, 1)
	}

	// Send the clipboard event
	event := transfer.TargetEvent{
		Types: []string{"text/plain"},
		Open: func(string) io.ReadCloser {
			return io.NopCloser(strings.NewReader("Text 2"))
		},
	}
	r.Queue(event)
	assertEventTypeSequence(t, events(r, -1, transfer.TargetFilter{Target: &handler[0], Type: "text/plain"}), transfer.TargetEvent{})
	assertClipboardReadCmd(t, r, 0)
}

func TestClipboardFormats(test *testing.T) {
	for _, scenario := range []struct {
		name   string
		filter string
		types  []string
	}{
		{"empty", "text/plain", nil},
		{"discover", "", []string{"text/plain", "image/png"}},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			var router Router
			tag := new(int)
			router.Source().Execute(clipboard.ReadCmd{Tag: tag})
			assertClipboardReadCmd(test, &router, 1)
			router.Queue(transfer.TargetEvent{Method: transfer.Clipboard, Types: scenario.types})
			filter := transfer.TargetFilter{Target: tag, Type: scenario.filter}
			received, ok := router.Event(filter)
			if !ok {
				test.Fatal("missing clipboard response")
			}
			if got := received.(transfer.TargetEvent).Types; !slices.Equal(got, scenario.types) {
				test.Fatalf("got formats %v, want %v", got, scenario.types)
			}
			assertClipboardReadCmd(test, &router, 0)
			if scenario.filter == "" {
				var ops op.Ops
				event.Op(&ops, tag)
				router.Frame(&ops)
				if types := router.TransferTargetTypes(); len(types) != 0 {
					test.Fatalf("clipboard query registered drop types %q", types)
				}
			}
		})
	}
}

func TestQueueProcessWriteClipboard(t *testing.T) {
	r := new(Router)
	var tag1, tag2 int

	const mime = "text/plain"
	r.Source().Execute(clipboard.WriteCmd{Tag: &tag1, Types: []string{mime, "", mime}})
	assertClipboardWriteCmd(t, r, []string{mime}, false)
	if _, ok := r.WriteClipboard(); ok {
		t.Error("duplicated write request")
	}

	// Same owner writing again does not emit CancelEvent.
	r.Source().Execute(clipboard.WriteCmd{Tag: &tag1, Types: []string{mime}, Sensitive: true})
	assertClipboardReadCmd(t, r, 0)
	assertClipboardWriteCmd(t, r, []string{mime}, true)
	assertEventSequence(t, events(r, -1, transfer.SourceFilter{Target: &tag1, Type: mime}))

	// Different owner cancels the previous owner.
	r.Source().Execute(clipboard.WriteCmd{Tag: &tag2, Types: []string{"image/png"}})
	r.Frame(new(op.Ops))
	assertClipboardWriteCmd(t, r, []string{"image/png"}, false)
	assertEventSequence(t, events(r, -1, transfer.SourceFilter{Target: &tag1, Type: mime}), transfer.CancelEvent{})

	// EndClipboard cancels the active owner.
	if !r.EndClipboard() {
		t.Fatal("expected active clipboard owner")
	}
	assertEventSequence(t, events(r, -1, transfer.SourceFilter{Target: &tag2, Type: "image/png"}), transfer.CancelEvent{})
	if r.EndClipboard() {
		t.Fatal("expected no active clipboard owner")
	}
}

func TestClipboardTextReplacement(test *testing.T) {
	var router Router
	owner := new(int)
	router.Source().Execute(clipboard.WriteCmd{Tag: owner, Types: []string{"text/plain"}})
	router.Source().Execute(clipboard.WriteCmd{Text: "same"})
	first, ok := router.WriteClipboard()
	if !ok {
		test.Fatal("missing first write")
	}
	assertEventSequence(test, events(&router, -1, transfer.SourceFilter{Target: owner, Type: "text/plain"}), transfer.CancelEvent{})
	router.Source().Execute(clipboard.WriteCmd{Text: "same", Sensitive: true})
	assertClipboardWriteCmd(test, &router, []string{"text/plain"}, true)
	discarded := false
	router.Queue(TransferRequestEvent{
		Target: first.Tag,
		Type:   "text/plain",
		Open: func() io.WriteCloser {
			test.Fatal("opened superseded copy")
			return nil
		},
		Discard: func() { discarded = true },
	})
	if !discarded {
		test.Fatal("superseded request not discarded")
	}
}

func assertClipboardReadCmd(t *testing.T, router *Router, expected int) {
	t.Helper()
	if got := len(router.state().receivers); got != expected {
		t.Errorf("unexpected %d receivers, got %d", expected, got)
	}
	if router.ClipboardRequested() != (expected > 0) {
		t.Error("missing requests")
	}
}

func assertClipboardReadDuplicated(t *testing.T, router *Router, expected int) {
	t.Helper()
	if len(router.state().receivers) != expected {
		t.Error("receivers removed")
	}
	if router.ClipboardRequested() != false {
		t.Error("duplicated requests")
	}
}

func assertClipboardWriteCmd(t *testing.T, router *Router, wantTypes []string, wantSensitive bool) {
	t.Helper()
	write, ok := router.WriteClipboard()
	if !ok {
		t.Fatal("missing clipboard write request")
	}
	if !slices.Equal(write.Types, wantTypes) {
		t.Errorf("got MIME types %v, expected %v", write.Types, wantTypes)
	}
	if write.Sensitive != wantSensitive {
		t.Errorf("got sensitive %v, expected %v", write.Sensitive, wantSensitive)
	}
}
