package widget

import (
	"image"
	"io"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
)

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
	if types := r.BeginDrag(0); len(types) != 1 || types[0] != drag.Type {
		t.Fatalf("unexpected drag types: %v", types)
	}
	var data io.ReadCloser
	r.RequestDragData(drag.Type, func(reader io.ReadCloser) { data = reader })
	mime, ok := drag.Update(gtx)
	if !ok || mime != drag.Type {
		t.Fatal("expected a request for the draggable's type")
	}
	reader := io.NopCloser(strings.NewReader("hello"))
	drag.Offer(gtx, mime, reader)
	r.Frame(gtx.Ops)
	if data != reader {
		t.Fatal("expected the offered reader")
	}
	data.Close()
	r.EndDrag()
}
