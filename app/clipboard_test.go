package app

import (
	"io"
	"testing"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/transfer"
)

func TestClipboardEmptyResponse(test *testing.T) {
	empty := emptyClipboardEvent()
	if len(empty.Types) != 0 || empty.Open(textMimeType) != nil {
		test.Fatal("unavailable clipboard offered text")
	}
	if clipboardEvent("").Open("image/png") != nil {
		test.Fatal("opened an unlisted format")
	}
	reader := clipboardEvent("").Open(textMimeType)
	if reader == nil {
		test.Fatal("empty text has no reader")
	}
	defer reader.Close()
	if data, err := io.ReadAll(reader); err != nil || len(data) != 0 {
		test.Fatalf("empty text: got %q, %v", data, err)
	}
}

type clipboardTestDriver struct {
	dropTestDriver
	wakeup chan struct{}
}

func (driver clipboardTestDriver) Invalidate() { driver.wakeup <- struct{}{} }

func TestClipboardTextSnapshot(test *testing.T) {
	for _, text := range []string{"", "copied"} {
		driver := clipboardTestDriver{wakeup: make(chan struct{}, 1)}
		win := Window{driver: driver}
		platform := callbacks{w: &win}
		win.queue.Source().Execute(clipboard.WriteCmd{Text: text})
		write, ok := win.queue.WriteClipboard()
		if !ok {
			test.Fatal("missing snapshot")
		}
		var copies []string
		platform.readClipboardText(write, func(value string) { copies = append(copies, value) })
		platform.nextEvent()
		if len(copies) == 0 {
			select {
			case <-driver.wakeup:
				platform.nextEvent()
			case <-time.After(2 * time.Second):
				test.Fatal("clipboard writer did not wake the window")
			}
		}
		platform.nextEvent()
		if len(copies) != 1 || copies[0] != text || win.queue.EndClipboard() {
			test.Fatalf("got %q, want one completed copy of %q", copies, text)
		}
	}
}

func TestClipboardWriteDuringDelivery(test *testing.T) {
	win := Window{driver: dropTestDriver{}}
	platform := callbacks{w: &win}
	filter := transfer.SourceFilter{Target: new(int), Type: textMimeType}
	win.queue.Event(filter)
	win.queue.Frame(nil)
	win.queue.Source().Execute(clipboard.WriteCmd{Tag: filter.Target, Types: []string{textMimeType}})
	write, _ := win.queue.WriteClipboard()
	platform.readClipboardText(write, func(string) {
		win.queue.Source().Execute(clipboard.WriteCmd{Text: "next"})
	})
	request, _ := win.queue.Event(filter)
	request.(transfer.SourceEvent).Open().Close()
	platform.nextEvent()
	if _, ok := win.queue.WriteClipboard(); !ok {
		test.Fatal("completing the previous copy canceled the next one")
	}
	if event, _ := win.queue.Event(filter); event != (transfer.CancelEvent{}) {
		test.Fatalf("got %T, want CancelEvent", event)
	}
	if _, ok := win.queue.Event(filter); ok {
		test.Fatal("duplicate cancellation")
	}
}

func TestClipboardTextSource(test *testing.T) {
	for _, scenario := range []string{"write", "discard", "replace", "close", "unsupported"} {
		test.Run(scenario, func(test *testing.T) {
			win := Window{driver: dropTestDriver{}}
			callbacks := callbacks{w: &win}
			filter := transfer.SourceFilter{Target: new(int), Type: textMimeType}
			win.queue.Event(filter)
			win.queue.Frame(nil)
			var copied string
			request := func(mime string) {
				win.queue.Source().Execute(clipboard.WriteCmd{Tag: filter.Target, Types: []string{mime}})
				write, ok := win.queue.WriteClipboard()
				if !ok {
					test.Fatal("missing clipboard request")
				}
				callbacks.readClipboardText(write, func(text string) { copied = text })
			}
			if scenario == "unsupported" {
				request("image/png")
			} else {
				request(textMimeType)
				if scenario == "discard" {
					win.queue.Frame(nil)
				} else {
					event, _ := win.queue.Event(filter)
					writer := event.(transfer.SourceEvent).Open()
					if scenario == "close" {
						callbacks.ProcessEvent(DestroyEvent{})
					} else if scenario == "replace" {
						request(textMimeType)
						win.queue.Frame(nil)
					}
					io.WriteString(writer, "copied")
					writer.Close()
				}
			}
			callbacks.nextEvent()
			if (copied == "copied") != (scenario == "write") {
				test.Fatalf("unexpected clipboard content %q", copied)
			}
			if win.queue.EndClipboard() {
				test.Fatal("clipboard source still active")
			}
		})
	}
}
