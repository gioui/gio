// SPDX-License-Identifier: Unlicense OR MIT

package widget_test

import (
	"fmt"
	"image"
	"io"
	"sync"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
)

func ExampleClickable_passthrough() {
	// When laying out clickable widgets on top of each other,
	// pointer events can be passed down for the underlying
	// widgets to pick them up.
	var button1, button2 widget.Clickable
	var r input.Router
	gtx := layout.Context{
		Ops:         new(op.Ops),
		Constraints: layout.Exact(image.Pt(100, 100)),
		Source:      r.Source(),
	}

	// widget lays out two buttons on top of each other.
	widget := func() {
		content := func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Min} }
		button1.Layout(gtx, content)
		// button2 completely covers button1, but pass-through allows pointer
		// events to pass through to button1.
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		button2.Layout(gtx, content)
	}

	// The first layout and call to Frame declare the Clickable handlers
	// to the input router, so the following pointer events are propagated.
	widget()
	r.Frame(gtx.Ops)
	// Simulate one click on the buttons by sending a Press and Release event.
	r.Queue(
		pointer.Event{
			Source:   pointer.Mouse,
			Buttons:  pointer.ButtonPrimary,
			Kind:     pointer.Press,
			Position: f32.Pt(50, 50),
		},
		pointer.Event{
			Source:   pointer.Mouse,
			Buttons:  pointer.ButtonPrimary,
			Kind:     pointer.Release,
			Position: f32.Pt(50, 50),
		},
	)

	if button1.Clicked(gtx) {
		fmt.Println("button1 clicked!")
	}
	if button2.Clicked(gtx) {
		fmt.Println("button2 clicked!")
	}

	// Output:
	// button1 clicked!
	// button2 clicked!
}

func ExampleDraggable_Layout() {
	var r input.Router
	gtx := layout.Context{
		Ops:         new(op.Ops),
		Constraints: layout.Exact(image.Pt(100, 100)),
		Source:      r.Source(),
	}
	const mime = "text/plain"
	drag := &widget.Draggable{
		Type: mime,
	}
	var drop int
	var transfers sync.WaitGroup
	// widget lays out the drag and drop handlers and processes
	// the transfer events.
	widget := func() {
		// Setup the draggable widget.
		w := func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(10, 10) // drag area
			return layout.Dimensions{Size: sz}
		}
		drag.Layout(gtx, w, w)
		for {
			req, ok := drag.Update(gtx)
			if !ok {
				break
			}
			writer := req.Open()
			transfers.Add(1)
			go func() {
				defer transfers.Done()
				defer writer.Close()
				io.WriteString(writer, "hello world")
			}()
		}

		// Setup the area for drops.
		ds := clip.Rect{
			Min: image.Pt(20, 20),
			Max: image.Pt(40, 40),
		}.Push(gtx.Ops)
		event.Op(gtx.Ops, &drop)
		ds.Pop()

		// Check for the received data.
		for {
			ev, ok := gtx.Event(transfer.TargetFilter{Target: &drop, Type: mime})
			if !ok {
				break
			}
			switch e := ev.(type) {
			case transfer.TargetEvent:
				data := e.Open(mime)
				if data == nil {
					continue
				}
				transfers.Add(1)
				go func() {
					defer transfers.Done()
					defer data.Close()
					if content, err := io.ReadAll(data); err == nil {
						fmt.Println(string(content))
					}
				}()
			}
		}
	}
	// Register and lay out the widget.
	widget()
	r.Frame(gtx.Ops)

	// Start a platform drag from the draggable.
	r.Queue(
		pointer.Event{
			Source:   pointer.Mouse,
			Buttons:  pointer.ButtonPrimary,
			Kind:     pointer.Press,
			Position: f32.Pt(5, 5), // in the drag area
		},
		pointer.Event{
			Source:   pointer.Mouse,
			Buttons:  pointer.ButtonPrimary,
			Kind:     pointer.Move,
			Position: f32.Pt(6, 5), // start dragging
		},
	)
	// Let the widget process the events.
	tag, types := r.BeginDrag(0)
	if len(types) == 0 {
		return
	}
	pipeR, pipeW := io.Pipe()
	r.Queue(input.TransferRequestEvent{
		Target:  tag,
		Type:    mime,
		Open:    func() io.WriteCloser { return pipeW },
		Discard: func() { pipeW.Close() },
	})
	widget()

	// The platform reports the drop, including a drop in the same window.
	r.Queue(
		input.TransferOfferEvent{Types: []string{mime}, Position: f32.Pt(30, 30)},
		input.TransferDropEvent{
			Position: f32.Pt(30, 30),
			Open:     func(string) io.ReadCloser { return pipeR },
			Discard:  func() { pipeR.Close() },
		},
	)
	widget()
	transfers.Wait()

	// Output:
	// hello world
}
