package widget

import (
	"bytes"
	"image"
	"io"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
)

type writeBuffer struct {
	bytes.Buffer
	closed bool
}

func (b *writeBuffer) Close() error {
	b.closed = true
	return nil
}

func TestDraggable(t *testing.T) {
	var r input.Router
	gtx := layout.Context{
		Constraints: layout.Exact(image.Pt(100, 100)),
		Source:      r.Source(),
		Ops:         new(op.Ops),
	}

	drag := &Draggable{
		Type: "file",
	}
	drag.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}, nil)

	drag.Update(gtx)
	r.Frame(gtx.Ops)
	r.Queue(
		pointer.Event{
			Source:   pointer.Mouse,
			Buttons:  pointer.ButtonPrimary,
			Position: f32.Pt(5, 5),
			Kind:     pointer.Press,
		},
		pointer.Event{
			Source:   pointer.Mouse,
			Buttons:  pointer.ButtonPrimary,
			Position: f32.Pt(6, 5),
			Kind:     pointer.Move,
		},
	)
	tag, types := r.BeginDrag(0)
	if len(types) != 1 || types[0] != drag.Type {
		t.Fatalf("unexpected drag types: %v", types)
	}
	drag.Update(gtx)
	if !drag.Dragging() {
		t.Fatal("expected Dragging to be true after BeginDrag")
	}
	buf := new(writeBuffer)
	r.Queue(input.TransferRequestEvent{
		Target: tag,
		Type:   drag.Type,
		Open:   func() io.WriteCloser { return buf },
	})
	r.EndDrag()
	var gotRequest bool
	for {
		req, ok := drag.Update(gtx)
		if !ok {
			break
		}
		if req.Type != drag.Type {
			t.Fatalf("expected SourceEvent for %q, got %#v", drag.Type, req)
		}
		gotRequest = true
		w := req.Open()
		io.WriteString(w, "hello")
		w.Close()
	}
	if !gotRequest {
		t.Fatalf("expected SourceEvent for %q", drag.Type)
	}
	if buf.String() != "hello" || !buf.closed {
		t.Fatalf("got %q (closed=%v), want hello (closed=true)", buf.String(), buf.closed)
	}
	if drag.Dragging() {
		t.Fatal("expected Dragging to be false after EndDrag")
	}
}
