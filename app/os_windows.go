// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	syscall "golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"image"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	textunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"gioui.org/app/internal/windows"
	"gioui.org/op"
	"gioui.org/unit"
	gowindows "golang.org/x/sys/windows"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/io/transfer"
)

type Win32ViewEvent struct {
	HWND uintptr
}

type window struct {
	hwnd       syscall.Handle
	hdc        syscall.Handle
	w          *callbacks
	dropTarget *dropTarget
	dropTypes  []string
	dragTypes  []string
	dragging   bool

	// cursorIn tracks whether the cursor was inside the window according
	// to the most recent WM_SETCURSOR.
	cursorIn bool
	cursor   syscall.Handle

	animating bool

	// highSurrogate holds the first half of a UTF-16 surrogate pair until
	// the WM_CHAR with its second half arrives.
	highSurrogate rune

	// Clipboard work waiting for another program to close the clipboard.
	clipboard struct {
		read  bool
		write *clipboardContent
		tries int
	}

	borderSize image.Point
	config     Config
	// frameDims stores the last seen window frame width and height.
	frameDims image.Point
	loop      *eventLoop
}

const _WM_WAKEUP = windows.WM_USER

// UTF-16 surrogate ranges, from unicode/utf16.
const (
	surr1 = 0xd800
	surr2 = 0xdc00
	surr3 = 0xe000
)

const copyDataURLType = 0xffffff00

type gpuAPI struct {
	priority    int
	initializer func(w *window) (context, error)
}

// drivers is the list of potential Context implementations.
var drivers []gpuAPI

// winMap maps win32 HWNDs to *windows.
var winMap sync.Map

// iconID is the ID of the icon in the resource file.
const iconID = 1

var resources struct {
	once sync.Once
	// handle is the module handle from GetModuleHandle.
	handle syscall.Handle
	// class is the Gio window class from RegisterClassEx.
	class uint16
	// cursor is the arrow cursor resource.
	cursor syscall.Handle
}

func osMain() {
	processURLEvent(startupURI())
	select {}
}

func newWindow(win *callbacks, options []Option) {
	done := make(chan struct{})
	go func() {
		// GetMessage and PeekMessage can filter on a window HWND, but
		// then thread-specific messages such as WM_QUIT are ignored.
		// Instead lock the thread so window messages arrive through
		// unfiltered GetMessage calls.
		//
		// Don't call UnLockOSThread, so that the Go runtime doesn't
		// reuse a thread with thread-specific settings such as DPI
		// awareness.
		runtime.LockOSThread()
		windows.SetThreadDpiAwarenessContext()

		w := &window{
			w: win,
		}
		w.loop = newEventLoop(w.w, w.wakeup)
		w.w.SetDriver(w)
		// Without OLE, file drops are unavailable but the window works.
		if windows.OleInitialize() == nil {
			defer windows.OleUninitialize()
		}
		err := w.init()
		done <- struct{}{}
		if err != nil {
			w.ProcessEvent(DestroyEvent{Err: err})
			return
		}
		winMap.Store(w.hwnd, w)
		defer winMap.Delete(w.hwnd)
		w.Configure(options)
		w.ProcessEvent(Win32ViewEvent{HWND: uintptr(w.hwnd)})
		windows.SetForegroundWindow(w.hwnd)
		windows.SetFocus(w.hwnd)
		// Since the window class for the cursor is null,
		// set it here to show the cursor.
		w.SetCursor(pointer.CursorDefault)
		w.runLoop()
	}()
	<-done
}

// initResources initializes the resources global.
func initResources() error {
	hInst, err := windows.GetModuleHandle()
	if err != nil {
		return err
	}
	resources.handle = hInst
	c, err := windows.LoadCursor(windows.IDC_ARROW)
	if err != nil {
		return err
	}
	resources.cursor = c
	// Prefer an icon supplied at IDI_APPLICATION, which is where a
	// resource author puts an icon meant for the window and title bar.
	// Fall back to the first icon group for resources built without
	// one, which is the previous behavior. A binary with no icon
	// resources at all keeps an icon-less window class, as before.
	var icon syscall.Handle
	for _, id := range []uint32{windows.IDI_APPLICATION, iconID} {
		h, err := windows.LoadImage(hInst, id, windows.IMAGE_ICON, 0, 0, windows.LR_DEFAULTSIZE|windows.LR_SHARED)
		if err == nil {
			icon = h
			break
		}
	}

	appid, err := syscall.UTF16PtrFromString(ID)
	if err != nil {
		return err
	}

	wcls := windows.WndClassEx{
		CbSize:        uint32(unsafe.Sizeof(windows.WndClassEx{})),
		Style:         windows.CS_HREDRAW | windows.CS_VREDRAW | windows.CS_OWNDC,
		LpfnWndProc:   syscall.NewCallback(windowProc),
		HInstance:     hInst,
		HIcon:         icon,
		LpszClassName: appid,
	}
	cls, err := windows.RegisterClassEx(&wcls)
	if err != nil {
		return err
	}
	resources.class = cls
	return nil
}

const dwExStyle = windows.WS_EX_APPWINDOW | windows.WS_EX_WINDOWEDGE

func (w *window) init() error {
	var resErr error
	resources.once.Do(func() {
		resErr = initResources()
	})
	if resErr != nil {
		return resErr
	}
	const dwStyle = windows.WS_OVERLAPPEDWINDOW

	hwnd, err := windows.CreateWindowEx(
		dwExStyle,
		resources.class,
		"",
		dwStyle|windows.WS_CLIPSIBLINGS|windows.WS_CLIPCHILDREN,
		windows.CW_USEDEFAULT, windows.CW_USEDEFAULT,
		windows.CW_USEDEFAULT, windows.CW_USEDEFAULT,
		0,
		0,
		resources.handle,
		0)
	if err != nil {
		return err
	}
	if err := windows.RegisterTouchWindow(hwnd, 0); err != nil {
		return err
	}
	if err := windows.EnableMouseInPointer(1); err != nil {
		return err
	}
	w.hdc, err = windows.GetDC(hwnd)
	if err != nil {
		windows.DestroyWindow(hwnd)
		return err
	}
	w.hwnd = hwnd
	w.ShowTextInput(false)
	return nil
}

// update handles changes done by the user, and updates the configuration.
// It reads the window style and size/position and updates w.config.
// If anything has changed it emits a ConfigEvent to notify the application.
func (w *window) update() {
	p := windows.GetWindowPlacement(w.hwnd)
	if !p.IsMinimized() {
		r := windows.GetWindowRect(w.hwnd)
		cr := windows.GetClientRect(w.hwnd)
		w.config.Size = image.Point{
			X: int(cr.Right - cr.Left),
			Y: int(cr.Bottom - cr.Top),
		}
		w.frameDims = image.Point{
			X: int(r.Right - r.Left),
			Y: int(r.Bottom - r.Top),
		}.Sub(w.config.Size)
	}

	w.borderSize = image.Pt(
		windows.GetSystemMetrics(windows.SM_CXSIZEFRAME),
		windows.GetSystemMetrics(windows.SM_CYSIZEFRAME),
	)
	style := windows.GetWindowLong(w.hwnd, windows.GWL_STYLE)
	switch {
	case p.IsMaximized() && style&windows.WS_OVERLAPPEDWINDOW != 0:
		w.config.Mode = Maximized
	case p.IsMaximized():
		w.config.Mode = Fullscreen
	default:
		w.config.Mode = Windowed
	}
	w.ProcessEvent(ConfigEvent{Config: w.config})
	w.draw(true)
}

func windowProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	win, exists := winMap.Load(hwnd)
	if !exists {
		return windows.DefWindowProc(hwnd, msg, wParam, lParam)
	}

	w := win.(*window)

	switch msg {
	case windows.WM_UNICHAR:
		if wParam == windows.UNICODE_NOCHAR {
			// Tell the system that we accept WM_UNICHAR messages.
			return windows.TRUE
		}
		fallthrough
	case windows.WM_CHAR:
		// Surrogate pairs arrive as two WM_CHAR messages, high bits first.
		r := rune(wParam)
		switch {
		// Handle first half of a surrogate pair.
		case surr1 <= r && r < surr2:
			w.highSurrogate = r
			return windows.TRUE
		// Handle second half of a surrogate pair.
		case surr2 <= r && r < surr3:
			r = utf16.DecodeRune(w.highSurrogate, r)
		}
		w.highSurrogate = 0
		if unicode.IsPrint(r) {
			w.w.EditorInsert(string(r))
		}
		// The message is processed.
		return windows.TRUE
	case windows.WM_DPICHANGED:
		// Windows provides a rectangle scaled for the new monitor DPI.
		r := (*windows.Rect)(unsafe.Pointer(lParam))
		windows.SetWindowPos(
			w.hwnd,
			0,
			r.Left,
			r.Top,
			r.Right-r.Left,
			r.Bottom-r.Top,
			windows.SWP_NOACTIVATE|windows.SWP_NOZORDER,
		)
		return 0
	case windows.WM_ERASEBKGND:
		// Avoid flickering between GPU content and background color.
		return windows.TRUE
	case windows.WM_KEYDOWN, windows.WM_KEYUP, windows.WM_SYSKEYDOWN, windows.WM_SYSKEYUP:
		if n, ok := convertKeyCode(wParam); ok {
			e := key.Event{
				Name:      n,
				Modifiers: getModifiers(),
				State:     key.Press,
			}
			if msg == windows.WM_KEYUP || msg == windows.WM_SYSKEYUP {
				e.State = key.Release
			}

			w.ProcessEvent(e)

			if (wParam == windows.VK_F10) && (msg == windows.WM_SYSKEYDOWN || msg == windows.WM_SYSKEYUP) {
				// Reserve F10 for ourselves, and don't let it open the system menu. Other Windows programs
				// such as cmd.exe and graphical debuggers also reserve F10.
				return 0
			}
		}
	case windows.WM_POINTERDOWN, windows.WM_POINTERUP, windows.WM_POINTERUPDATE,
		windows.WM_POINTERLEAVE, windows.WM_POINTERCAPTURECHANGED,
		windows.WM_NCPOINTERUPDATE, windows.WM_NCPOINTERDOWN, windows.WM_NCPOINTERUP:
		pid := getPointerIDwParam(wParam)
		pi, err := windows.GetPointerInfo(uint32(pid))
		if err != nil {
			panic(err)
		}

		w.pointerUpdate(pi, pid, pointerKind(msg, pi), lParam)
	case windows.WM_CANCELMODE:
		if !w.dragging {
			w.ProcessEvent(pointer.Event{Kind: pointer.Cancel})
		}
	case windows.WM_SETFOCUS:
		w.config.Focused = true
		w.ProcessEvent(ConfigEvent{Config: w.config})
	case windows.WM_KILLFOCUS:
		w.config.Focused = false
		w.ProcessEvent(ConfigEvent{Config: w.config})
	case windows.WM_NCHITTEST:
		if w.config.Decorated {
			// Let the system handle it.
			break
		}
		x, y := coordsFromlParam(lParam)
		np := windows.Point{X: int32(x), Y: int32(y)}
		windows.ScreenToClient(w.hwnd, &np)
		return w.hitTest(int(np.X), int(np.Y))
	case windows.WM_CLOSE:
		e := &ClosingEvent{}
		w.ProcessEvent(e)
		if e.abort {
			return 0
		}
	case windows.WM_POINTERWHEEL:
		w.scrollEvent(wParam, lParam, false, getModifiers())
	case windows.WM_POINTERHWHEEL:
		w.scrollEvent(wParam, lParam, true, getModifiers())
	case windows.WM_DESTROY:
		w.SetDropTypes(nil)
		w.ProcessEvent(Win32ViewEvent{})
		w.ProcessEvent(DestroyEvent{})
		w.w = nil
		if w.hdc != 0 {
			// ReleaseDC has no effect on this window's CS_OWNDC device context.
			windows.ReleaseDC(w.hwnd, w.hdc)
			w.hdc = 0
		}
		// The system destroys the HWND for us.
		w.hwnd = 0
		windows.PostQuitMessage(0)
		return 0
	case windows.WM_NCCALCSIZE:
		if w.config.Decorated {
			// Let Windows handle decorations.
			break
		}
		// No client areas; we draw decorations ourselves.
		if wParam != 1 {
			return 0
		}
		// lParam contains an NCCALCSIZE_PARAMS for us to adjust.
		place := windows.GetWindowPlacement(w.hwnd)
		if !place.IsMaximized() {
			// Nothing do adjust.
			return 0
		}
		// Adjust window position to avoid the extra padding in maximized
		// state. See https://devblogs.microsoft.com/oldnewthing/20150304-00/?p=44543.
		// Note that trying to do the adjustment in WM_GETMINMAXINFO is ignored by Windows.
		szp := (*windows.NCCalcSizeParams)(unsafe.Pointer(lParam))
		mi, ok := windows.GetMonitorInfo(szp.Rgrc[0], windows.MONITOR_DEFAULTTONULL)
		if !ok {
			return 0
		}
		szp.Rgrc[0] = mi.WorkArea
		return 0
	case windows.WM_PAINT:
		w.draw(true)
	case windows.WM_STYLECHANGED:
		w.update()
	case windows.WM_WINDOWPOSCHANGED:
		w.update()
		return 0
	case windows.WM_GETMINMAXINFO:
		mm := (*windows.MinMaxInfo)(unsafe.Pointer(lParam))

		var frameDims image.Point
		if w.config.Decorated {
			frameDims = w.frameDims
		}
		if p := w.config.MinSize; p.X > 0 || p.Y > 0 {
			p = p.Add(frameDims)
			mm.PtMinTrackSize = windows.Point{
				X: int32(p.X),
				Y: int32(p.Y),
			}
		}
		if p := w.config.MaxSize; p.X > 0 || p.Y > 0 {
			p = p.Add(frameDims)
			mm.PtMaxTrackSize = windows.Point{
				X: int32(p.X),
				Y: int32(p.Y),
			}
		}
		return 0
	case windows.WM_SETCURSOR:
		w.cursorIn = (lParam & 0xffff) == windows.HTCLIENT
		if w.cursorIn {
			windows.SetCursor(w.cursor)
			return windows.TRUE
		}
	case _WM_WAKEUP:
		w.loop.Wakeup()
		w.loop.FlushEvents()
	case windows.WM_TIMER:
		if wParam == clipboardTimer {
			windows.KillTimer(w.hwnd, clipboardTimer)
			w.flushClipboard()
			return 0
		}
	case windows.WM_IME_STARTCOMPOSITION:
		imc := windows.ImmGetContext(w.hwnd)
		if imc == 0 {
			return windows.TRUE
		}
		defer windows.ImmReleaseContext(w.hwnd, imc)
		w.updateIMEWindows(imc)
		return windows.TRUE
	case windows.WM_IME_COMPOSITION:
		imc := windows.ImmGetContext(w.hwnd)
		if imc == 0 {
			return windows.TRUE
		}
		defer windows.ImmReleaseContext(w.hwnd, imc)
		defer w.updateIMEWindows(imc)
		state := w.w.EditorState()
		if lParam&windows.GCS_RESULTSTR != 0 {
			// RESULTSTR is committed text. Keep it separate from COMPSTR so a
			// preedit update never looks like a commit.
			rng := imeRange(state)
			result := windows.ImmGetCompositionString(imc, windows.GCS_RESULTSTR)
			start := rng.Start
			w.w.EditorReplace(rng, result)
			end := start + utf8.RuneCountInString(result)
			w.w.SetComposingRegion(key.Range{Start: -1, End: -1})
			w.w.SetEditorSelection(key.Range{Start: end, End: end})
			if lParam&windows.GCS_COMPSTR == 0 {
				return windows.TRUE
			}
			state = w.w.EditorState()
		}
		if lParam&windows.GCS_COMPSTR != 0 {
			// COMPSTR is still preedit text, so keep the composing range alive.
			rng := imeRange(state)
			replacement := windows.ImmGetCompositionString(imc, windows.GCS_COMPSTR)
			end := rng.Start + utf8.RuneCountInString(replacement)
			w.w.EditorReplace(rng, replacement)
			state = w.w.EditorState()
			comp := key.Range{
				Start: rng.Start,
				End:   end,
			}
			if lParam&windows.GCS_DELTASTART != 0 {
				start := windows.ImmGetCompositionValue(imc, windows.GCS_DELTASTART)
				comp.Start = state.RunesIndex(state.UTF16Index(comp.Start) + start)
			}
			w.w.SetComposingRegion(comp)
			pos := end
			if lParam&windows.GCS_CURSORPOS != 0 {
				rel := windows.ImmGetCompositionValue(imc, windows.GCS_CURSORPOS)
				pos = state.RunesIndex(state.UTF16Index(rng.Start) + rel)
			}
			w.w.SetEditorSelection(key.Range{Start: pos, End: pos})
			return windows.TRUE
		}
		if lParam&(windows.GCS_DELTASTART|windows.GCS_CURSORPOS) == 0 || state.compose.Start == -1 {
			return windows.TRUE
		}
		// Some composition messages only move the IME cursor or clause start.
		rng := normRange(state.compose)
		comp := rng
		if lParam&windows.GCS_DELTASTART != 0 {
			start := windows.ImmGetCompositionValue(imc, windows.GCS_DELTASTART)
			comp.Start = state.RunesIndex(state.UTF16Index(comp.Start) + start)
			w.w.SetComposingRegion(comp)
		}
		if lParam&windows.GCS_CURSORPOS != 0 {
			rel := windows.ImmGetCompositionValue(imc, windows.GCS_CURSORPOS)
			pos := state.RunesIndex(state.UTF16Index(rng.Start) + rel)
			w.w.SetEditorSelection(key.Range{Start: pos, End: pos})
		}
		return windows.TRUE
	case windows.WM_IME_ENDCOMPOSITION:
		w.w.SetComposingRegion(key.Range{Start: -1, End: -1})
		return windows.TRUE
	case windows.WM_COPYDATA:
		data := (*windows.CopyDataStruct)(unsafe.Pointer(lParam))
		switch data.DwData {
		case copyDataURLType:
			if schemesURI == "" {
				return windows.TRUE
			}

			uri := syscall.UTF16PtrToString((*uint16)(unsafe.Pointer(data.LpData)))
			if processURLEvent(uri) {
				w.Perform(system.ActionRaise)
			}
			return windows.TRUE
		}
	}

	return windows.DefWindowProc(hwnd, msg, wParam, lParam)
}

func dragQueryFiles(hDrop syscall.Handle) []string {
	count := windows.DragQueryFile(hDrop, 0xffffffff, nil)
	paths := make([]string, 0, count)
	for i := range count {
		size := windows.DragQueryFile(hDrop, i, nil)
		if size == 0 {
			continue
		}
		// The returned length excludes the NUL; the buffer needs room for it.
		buf := make([]uint16, size+1)
		if windows.DragQueryFile(hDrop, i, buf) == 0 {
			continue
		}
		if path := syscall.UTF16ToString(buf); path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

func (w *window) SetDropTypes(types []string) {
	w.dropTypes = types
	enabled := len(types) != 0
	if enabled == (w.dropTarget != nil) {
		return
	}
	if !enabled {
		windows.RevokeDragDrop(w.hwnd)
		w.dropTarget.release()
		w.dropTarget = nil
		w.w.ProcessEvent(transfer.CancelEvent{})
		return
	}
	dropTargetOnce.Do(initDropTarget)
	helper := windows.NewDropTargetHelper()
	t := &dropTarget{vtbl: &dropTargetVtbl, hwnd: w.hwnd, refs: 1, helper: helper}
	t.pin.Pin(t)
	pinnedDropTargets.Store(t, true)
	if err := windows.RegisterDragDrop(w.hwnd, unsafe.Pointer(t)); err != nil {
		t.release()
		return
	}
	w.dropTarget = t
}

func (w *window) dropTypeAt(pos f32.Point) string {
	for _, mime := range w.dragTypes {
		if w.w.AcceptsTransferAt(mime, pos) {
			return mime
		}
	}
	return ""
}

func dragFormats(mime string) []windows.FormatEtc {
	if mime == "" {
		return nil
	}
	var formats []windows.FormatEtc
	if mime == fileDropType {
		formats = append(formats, fileDropFormat)
	}
	format := fileDropFormat
	if mime == "text/plain" || strings.EqualFold(mime, "text/plain;charset=utf-8") {
		format.Format = windows.CF_UNICODETEXT
		formats = append(formats, format)
	}
	if id, err := windows.RegisterClipboardFormat("Gio MIME: " + mime); err == nil {
		format.Format = uint16(id)
		formats = append(formats, format)
	}
	return formats
}

func readOLEDrop(obj *windows.DataObject, format windows.FormatEtc, mime string, pos f32.Point) (transfer.DataEvent, bool) {
	medium, err := obj.GetData(&format)
	if err != nil {
		return transfer.DataEvent{}, false
	}
	if medium.Tymed != windows.TYMED_HGLOBAL || medium.Handle == 0 {
		windows.ReleaseStgMedium(&medium)
		return transfer.DataEvent{}, false
	}
	if format.Format == windows.CF_HDROP {
		paths := dragQueryFiles(medium.Handle)
		windows.ReleaseStgMedium(&medium)
		if len(paths) != 0 {
			return fileDropEvent(pos, paths), true
		}
		return transfer.DataEvent{}, false
	}
	size := windows.GlobalSize(medium.Handle)
	if size > uintptr(^uint(0)>>1) {
		windows.ReleaseStgMedium(&medium)
		return transfer.DataEvent{}, false
	}
	mem, err := windows.GlobalLock(medium.Handle)
	if err != nil {
		windows.ReleaseStgMedium(&medium)
		return transfer.DataEvent{}, false
	}
	release := func() {
		windows.GlobalUnlock(medium.Handle)
		windows.ReleaseStgMedium(&medium)
	}
	buf := unsafe.Slice((*byte)(mem), int(size))
	if format.Format == windows.CF_UNICODETEXT {
		text := unsafe.Slice((*uint16)(mem), int(size/2))
		if end := slices.Index(text, 0); end >= 0 {
			text = text[:end]
		}
		buf = buf[:2*len(text)]
	} else {
		if len(buf) < 8 || binary.LittleEndian.Uint64(buf) > uint64(len(buf)-8) {
			release()
			return transfer.DataEvent{}, false
		}
		buf = buf[8 : 8+binary.LittleEndian.Uint64(buf)]
	}
	if medium.UnkForRelease != 0 {
		buf = slices.Clone(buf)
		release()
		release = nil
	}
	var reader io.Reader = bytes.NewReader(buf)
	if format.Format == windows.CF_UNICODETEXT {
		reader = dragUTF16.NewDecoder().Reader(reader)
	}
	return platformDrop(pos, mime, &nativeDropReader{Reader: reader, release: release}), true
}

func (w *window) runDrag(types []string) {
	var formats []windows.FormatEtc
	mimes := make(map[uint16]string)
	for _, mime := range types {
		for _, format := range dragFormats(mime) {
			if _, exists := mimes[format.Format]; !exists {
				formats = append(formats, format)
				mimes[format.Format] = mime
			}
		}
	}
	active := true
	defer func() { active = false }()
	obj := windows.NewDragData(formats, func(format uint16) syscall.Handle {
		if !active || w.w == nil || w.loop.delivering {
			return 0
		}
		reader := w.w.requestDragDataSync(mimes[format], func() { w.draw(false) })
		if reader == nil {
			return 0
		}
		defer reader.Close()
		return renderDragMedium(format, reader)
	})
	defer obj.Release()
	if slices.Contains(types, fileDropType) {
		obj.ShellDoDragDrop(w.hwnd)
	} else {
		obj.DoDragDrop()
	}
}

var dragUTF16 = textunicode.UTF16(textunicode.LittleEndian, textunicode.IgnoreBOM)

func renderDragMedium(format uint16, reader io.Reader) syscall.Handle {
	var buffer dragBuffer
	var err error
	switch format {
	case windows.CF_HDROP:
		err = writeDragFiles(&buffer, reader)
	case windows.CF_UNICODETEXT:
		_, err = io.Copy(&buffer, transform.NewReader(reader, dragUTF16.NewEncoder()))
		if err == nil {
			_, err = buffer.Write([]byte{0, 0})
		}
	default:
		buffer.used = 8
		var count int64
		count, err = io.Copy(&buffer, struct{ io.Reader }{reader})
		if err == nil {
			buffer.used = 0
			_, err = buffer.Write(binary.LittleEndian.AppendUint64(nil, uint64(count)))
		}
	}
	if err != nil {
		if buffer.handle != 0 {
			windows.GlobalFree(buffer.handle)
		}
		return 0
	}
	return buffer.handle
}

type dragBuffer struct {
	handle         syscall.Handle
	used, capacity int
}

func (buffer *dragBuffer) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	if len(data) > math.MaxInt-buffer.used {
		return 0, errors.New("drag data too large")
	}
	end := buffer.used + len(data)
	if end > buffer.capacity {
		size := max(end, buffer.capacity*2)
		var handle syscall.Handle
		var err error
		if buffer.handle == 0 {
			handle, err = windows.GlobalAlloc(size)
		} else {
			handle, err = windows.GlobalReAlloc(buffer.handle, size)
		}
		if err != nil {
			return 0, err
		}
		buffer.handle, buffer.capacity = handle, size
	}
	mem, err := windows.GlobalLock(buffer.handle)
	if err != nil {
		return 0, err
	}
	copy(unsafe.Slice((*byte)(mem), end)[buffer.used:], data)
	windows.GlobalUnlock(buffer.handle)
	buffer.used = end
	return len(data), nil
}

func writeDragFiles(dst io.Writer, src io.Reader) error {
	if _, err := dst.Write([]byte{0: 20, 16: 1, 19: 0}); err != nil {
		return err
	}
	lines := bufio.NewReader(src)
	var found bool
	for {
		line, err := lines.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if line == "" && err == io.EOF {
			break
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		uri, err := url.Parse(line)
		if err != nil || uri.Scheme != "file" {
			return errors.New("invalid file URI")
		}
		path := uri.Path
		if uri.Host != "" && !strings.EqualFold(uri.Host, "localhost") {
			path = "//" + uri.Host + path
		} else if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		path = filepath.FromSlash(path)
		if !filepath.IsAbs(path) {
			return errors.New("expected an absolute file path")
		}
		wide, err := syscall.UTF16FromString(path)
		if err != nil {
			return err
		}
		if err := binary.Write(dst, binary.LittleEndian, wide); err != nil {
			return err
		}
		found = true
	}
	if !found {
		return errors.New("empty file list")
	}
	_, err := dst.Write([]byte{0, 0})
	return err
}

// dropTarget implements IDropTarget.
type dropTarget struct {
	vtbl   *[7]uintptr
	pin    runtime.Pinner
	hwnd   syscall.Handle
	refs   int32
	helper *windows.DropTargetHelper
}

var (
	pinnedDropTargets sync.Map
	dropTargetOnce    sync.Once
	dropTargetVtbl    [7]uintptr
	fileDropFormat    = windows.FormatEtc{
		Format: windows.CF_HDROP,
		Aspect: windows.DVASPECT_CONTENT,
		Index:  -1,
		Tymed:  windows.TYMED_HGLOBAL,
	}
)

func initDropTarget() {
	queryInterface := func(t *dropTarget, iid *syscall.GUID, out **dropTarget) uintptr {
		if out == nil {
			return uintptr(syscall.E_POINTER)
		}
		if *iid != windows.IID_IUnknown && *iid != windows.IID_IDropTarget {
			*out = nil
			return uintptr(syscall.E_NOINTERFACE)
		}
		*out = t
		t.addRef()
		return 0
	}
	// POINTL is passed by value: in one register on 64-bit Windows and as
	// two arguments on 32-bit Windows.
	var dragEnter, dragOver, drop uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		pt := func(p uintptr) windows.Point {
			return windows.Point{X: int32(p), Y: int32(uint64(p) >> 32)}
		}
		dragEnter = syscall.NewCallback(func(t *dropTarget, data *windows.DataObject, keys, p uintptr, effect *uint32) uintptr {
			return t.dragEnter(data, pt(p), effect)
		})
		dragOver = syscall.NewCallback(func(t *dropTarget, keys, p uintptr, effect *uint32) uintptr {
			return t.dragOver(pt(p), effect)
		})
		drop = syscall.NewCallback(func(t *dropTarget, data *windows.DataObject, keys, p uintptr, effect *uint32) uintptr {
			return t.drop(data, pt(p), effect)
		})
	} else {
		dragEnter = syscall.NewCallback(func(t *dropTarget, data *windows.DataObject, keys, x, y uintptr, effect *uint32) uintptr {
			return t.dragEnter(data, windows.Point{X: int32(x), Y: int32(y)}, effect)
		})
		dragOver = syscall.NewCallback(func(t *dropTarget, keys, x, y uintptr, effect *uint32) uintptr {
			return t.dragOver(windows.Point{X: int32(x), Y: int32(y)}, effect)
		})
		drop = syscall.NewCallback(func(t *dropTarget, data *windows.DataObject, keys, x, y uintptr, effect *uint32) uintptr {
			return t.drop(data, windows.Point{X: int32(x), Y: int32(y)}, effect)
		})
	}
	dropTargetVtbl = [7]uintptr{
		syscall.NewCallback(queryInterface),
		syscall.NewCallback((*dropTarget).addRef),
		syscall.NewCallback((*dropTarget).release),
		dragEnter,
		dragOver,
		syscall.NewCallback((*dropTarget).dragLeave),
		drop,
	}
}

func (t *dropTarget) addRef() uintptr {
	return uintptr(atomic.AddInt32(&t.refs, 1))
}

func (t *dropTarget) release() uintptr {
	refs := atomic.AddInt32(&t.refs, -1)
	if refs == 0 {
		if t.helper != nil {
			t.helper.Release()
		}
		t.pin.Unpin()
		pinnedDropTargets.Delete(t)
	}
	return uintptr(refs)
}

// window returns the window t is registered for, or nil if t was revoked.
func (t *dropTarget) window() *window {
	if w, ok := winMap.Load(t.hwnd); ok && w.(*window).dropTarget == t {
		return w.(*window)
	}
	return nil
}

func (t *dropTarget) dragEnter(data *windows.DataObject, pt windows.Point, effect *uint32) uintptr {
	if w := t.window(); w != nil {
		w.dragTypes = nil
		for _, mime := range w.dropTypes {
			for _, format := range dragFormats(mime) {
				if data.QueryGetData(&format) {
					w.dragTypes = append(w.dragTypes, mime)
					break
				}
			}
		}
		w.platformDragEvent(transfer.InitiateEvent{Types: w.dragTypes})
	}
	t.updateDrag(pt, effect)
	if t.helper != nil {
		t.helper.DragEnter(t.hwnd, data, &pt, *effect)
	}
	return 0
}

func (t *dropTarget) dragOver(pt windows.Point, effect *uint32) uintptr {
	t.updateDrag(pt, effect)
	if t.helper != nil {
		t.helper.DragOver(&pt, *effect)
	}
	return 0
}

func (t *dropTarget) updateDrag(pt windows.Point, effect *uint32) {
	allowed := *effect
	*effect = 0
	w := t.window()
	if w == nil || len(w.dragTypes) == 0 {
		return
	}
	clientPoint := pt
	windows.ScreenToClient(w.hwnd, &clientPoint)
	pos := f32.Pt(float32(clientPoint.X), float32(clientPoint.Y))
	if allowed&windows.DROPEFFECT_COPY != 0 && w.dropTypeAt(pos) != "" {
		*effect = windows.DROPEFFECT_COPY
	}
}

func (t *dropTarget) dragLeave() uintptr {
	if t.helper != nil {
		t.helper.DragLeave()
	}
	t.endDrag()
	return 0
}

func (t *dropTarget) endDrag() {
	if w := t.window(); w != nil {
		w.dragTypes = nil
		w.platformDragEvent(transfer.CancelEvent{})
	}
}

// drop delivers the dropped files. OLE doesn't call DragLeave after Drop,
// so drop ends the drag itself.
func (t *dropTarget) drop(data *windows.DataObject, pt windows.Point, effect *uint32) uintptr {
	t.updateDrag(pt, effect)
	w := t.window()
	allowed := *effect
	*effect = 0
	if allowed != 0 && w != nil {
		clientPoint := pt
		windows.ScreenToClient(w.hwnd, &clientPoint)
		pos := f32.Pt(float32(clientPoint.X), float32(clientPoint.Y))
		mime := w.dropTypeAt(pos)
		for _, format := range dragFormats(mime) {
			if evt, ok := readOLEDrop(data, format, mime, pos); ok {
				w.platformDragEvent(evt)
				*effect = windows.DROPEFFECT_COPY
				break
			}
		}
	}
	if t.helper != nil {
		t.helper.Drop(data, &pt, *effect)
	}
	t.endDrag()
	return 0
}

func (w *window) platformDragEvent(e event.Event) {
	w.ProcessEvent(e)
	// OLE runs its own message loop during the drag, so draw here.
	if w.animating && w.hwnd != 0 {
		w.draw(false)
	}
}

// getModifiers reports the currently pressed modifier keys.
// GetKeyState uses the high-order bit for the pressed state:
// https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getkeystate
func getModifiers() key.Modifiers {
	var kmods key.Modifiers
	if windows.GetKeyState(windows.VK_LWIN) < 0 || windows.GetKeyState(windows.VK_RWIN) < 0 {
		kmods |= key.ModSuper
	}
	if windows.GetKeyState(windows.VK_MENU) < 0 {
		kmods |= key.ModAlt
	}
	if windows.GetKeyState(windows.VK_CONTROL) < 0 {
		kmods |= key.ModCtrl
	}
	if windows.GetKeyState(windows.VK_SHIFT) < 0 {
		kmods |= key.ModShift
	}
	return kmods
}

// updateIMEWindows keeps the Windows IME popup near the text being edited.
func (w *window) updateIMEWindows(imc syscall.Handle) {
	sel := w.w.EditorState().Selection
	top := sel.Transform.Transform(sel.Caret.Pos.Add(f32.Pt(0, -sel.Caret.Ascent)))
	base := sel.Transform.Transform(sel.Caret.Pos)
	bottom := sel.Transform.Transform(sel.Caret.Pos.Add(f32.Pt(0, sel.Caret.Descent)))

	itop := image.Pt(int(top.X+.5), int(top.Y+.5))
	ibase := image.Pt(int(base.X+.5), int(base.Y+.5))
	ibottom := image.Pt(int(bottom.X+.5), int(bottom.Y+.5))
	if ibottom.Y <= itop.Y {
		ibottom.Y = itop.Y + 1
	}
	exclude := windows.Rect{
		Left:   int32(ibase.X),
		Top:    int32(itop.Y),
		Right:  int32(ibase.X + 1),
		Bottom: int32(ibottom.Y),
	}
	x, y := ibottom.X, ibottom.Y
	if !sel.CompositionBounds.Empty() {
		exclude = transformRect(sel.Transform, sel.CompositionBounds)
		x = int(exclude.Left)
		y = int(exclude.Bottom)
	}
	windows.ImmSetCompositionWindow(imc, x, y)
	windows.ImmSetCandidateWindow(imc, x, y, exclude)
}

// transformRect maps a local rectangle to window coordinates. Transform all
// corners because an affine transform may flip or rotate the rectangle.
func transformRect(t f32.Affine2D, r image.Rectangle) windows.Rect {
	p0 := t.Transform(f32.Pt(float32(r.Min.X), float32(r.Min.Y)))
	p1 := t.Transform(f32.Pt(float32(r.Max.X), float32(r.Min.Y)))
	p2 := t.Transform(f32.Pt(float32(r.Max.X), float32(r.Max.Y)))
	p3 := t.Transform(f32.Pt(float32(r.Min.X), float32(r.Max.Y)))

	minX := min(min(p0.X, p1.X), min(p2.X, p3.X))
	minY := min(min(p0.Y, p1.Y), min(p2.Y, p3.Y))
	maxX := max(max(p0.X, p1.X), max(p2.X, p3.X))
	maxY := max(max(p0.Y, p1.Y), max(p2.Y, p3.Y))
	left := int32(math.Floor(float64(minX)))
	top := int32(math.Floor(float64(minY)))
	right := int32(math.Ceil(float64(maxX)))
	bottom := int32(math.Ceil(float64(maxY)))
	if right <= left {
		right = left + 1
	}
	if bottom <= top {
		bottom = top + 1
	}
	return windows.Rect{
		Left:   left,
		Top:    top,
		Right:  right,
		Bottom: bottom,
	}
}

// hitTest returns the non-client area hit by the point, needed to
// process WM_NCHITTEST.
func (w *window) hitTest(x, y int) uintptr {
	if w.config.Mode == Windowed {
		// Check for resize handle before system actions; otherwise it can be impossible to
		// resize a custom-decorations window when the system move area is flush with the
		// edge of the window.
		top := y <= w.borderSize.Y
		bottom := y >= w.config.Size.Y-w.borderSize.Y
		left := x <= w.borderSize.X
		right := x >= w.config.Size.X-w.borderSize.X
		switch {
		case top && left:
			return windows.HTTOPLEFT
		case top && right:
			return windows.HTTOPRIGHT
		case bottom && left:
			return windows.HTBOTTOMLEFT
		case bottom && right:
			return windows.HTBOTTOMRIGHT
		case top:
			return windows.HTTOP
		case bottom:
			return windows.HTBOTTOM
		case left:
			return windows.HTLEFT
		case right:
			return windows.HTRIGHT
		}
	}
	p := f32.Pt(float32(x), float32(y))
	if a, ok := w.w.ActionAt(p); ok && a == system.ActionMove {
		return windows.HTCAPTION
	}
	return windows.HTCLIENT
}

func pointerKind(msg uint32, pi windows.PointerInfo) pointer.Kind {
	if pi.PointerFlags&windows.POINTER_FLAG_CANCELED != 0 || msg == windows.WM_POINTERCAPTURECHANGED {
		return pointer.Cancel
	}
	switch msg {
	case windows.WM_POINTERLEAVE, windows.WM_NCPOINTERUPDATE, windows.WM_NCPOINTERDOWN, windows.WM_NCPOINTERUP:
		// Treat non-client input as leaving the client area.
		return pointer.Leave
	}
	switch pi.ButtonChangeType {
	case windows.POINTER_CHANGE_FIRSTBUTTON_DOWN, windows.POINTER_CHANGE_SECONDBUTTON_DOWN,
		windows.POINTER_CHANGE_THIRDBUTTON_DOWN, windows.POINTER_CHANGE_FOURTHBUTTON_DOWN,
		windows.POINTER_CHANGE_FIFTHBUTTON_DOWN:
		return pointer.Press
	case windows.POINTER_CHANGE_FIRSTBUTTON_UP, windows.POINTER_CHANGE_SECONDBUTTON_UP,
		windows.POINTER_CHANGE_THIRDBUTTON_UP, windows.POINTER_CHANGE_FOURTHBUTTON_UP,
		windows.POINTER_CHANGE_FIFTHBUTTON_UP:
		return pointer.Release
	default:
		return pointer.Move
	}
}

func (w *window) pointerUpdate(pi windows.PointerInfo, pid pointer.ID, kind pointer.Kind, lParam uintptr) {
	if !w.config.Focused && kind != pointer.Leave {
		windows.SetFocus(w.hwnd)
	}

	src := pointer.Touch
	if pi.PointerType == windows.PT_MOUSE {
		src = pointer.Mouse
	}

	x, y := coordsFromlParam(lParam)
	np := windows.Point{X: int32(x), Y: int32(y)}
	windows.ScreenToClient(w.hwnd, &np)
	p := f32.Point{X: float32(np.X), Y: float32(np.Y)}
	if src == pointer.Mouse && w.dragging {
		return
	}
	if src == pointer.Mouse && kind == pointer.Move && getPointerButtons(pi) == pointer.ButtonPrimary {
		if types := w.w.beginDrag(pid); len(types) > 0 {
			w.dragging = true
			w.runDrag(types)
			w.dragging = false
			if w.w != nil {
				w.w.DragEnded()
			}
			return
		}
	}
	w.ProcessEvent(pointer.Event{
		Kind:      kind,
		Source:    src,
		Position:  p,
		PointerID: pid,
		Buttons:   getPointerButtons(pi),
		Time:      windows.GetMessageTime(),
		Modifiers: getModifiers(),
	})
}

func coordsFromlParam(lParam uintptr) (int, int) {
	x := int(int16(lParam & 0xffff))
	y := int(int16((lParam >> 16) & 0xffff))
	return x, y
}

func (w *window) scrollEvent(wParam, lParam uintptr, horizontal bool, kmods key.Modifiers) {
	pid := getPointerIDwParam(wParam)
	pi, err := windows.GetPointerInfo(uint32(pid))
	if err != nil {
		panic(err)
	}

	x, y := coordsFromlParam(lParam)
	// The WM_MOUSEWHEEL coordinates are in screen coordinates, in contrast
	// to other mouse events.
	np := windows.Point{X: int32(x), Y: int32(y)}
	windows.ScreenToClient(w.hwnd, &np)
	p := f32.Point{X: float32(np.X), Y: float32(np.Y)}
	dist := float32(int16(wParam >> 16))
	var sp f32.Point
	if horizontal {
		sp.X = dist
	} else {
		// support horizontal scroll (shift + mousewheel)
		if kmods == key.ModShift {
			sp.X = -dist
		} else {
			sp.Y = -dist
		}
	}
	w.ProcessEvent(pointer.Event{
		Kind:      pointer.Scroll,
		Source:    pointer.Mouse,
		Position:  p,
		Buttons:   getPointerButtons(pi),
		Scroll:    sp,
		Modifiers: kmods,
		Time:      windows.GetMessageTime(),
	})
}

// Adapted from https://blogs.msdn.microsoft.com/oldnewthing/20060126-00/?p=32513/
func (w *window) runLoop() {
	msg := new(windows.Msg)
loop:
	for {
		anim := w.animating
		p := windows.GetWindowPlacement(w.hwnd)
		if anim && !p.IsMinimized() && !windows.PeekMessage(msg, 0, 0, 0, windows.PM_NOREMOVE) {
			w.draw(false)
			continue
		}
		switch ret := windows.GetMessage(msg, 0, 0, 0); ret {
		case -1:
			panic(errors.New("GetMessage failed"))
		case 0:
			// WM_QUIT received.
			break loop
		}
		windows.TranslateMessage(msg)
		windows.DispatchMessage(msg)
	}
}

func (w *window) EditorStateChanged(old, new editorState) {
	imc := windows.ImmGetContext(w.hwnd)
	if imc == 0 {
		return
	}
	defer windows.ImmReleaseContext(w.hwnd, imc)
	if old.Selection.Caret != new.Selection.Caret ||
		old.Selection.Transform != new.Selection.Transform ||
		old.Selection.CompositionBounds != new.Selection.CompositionBounds {
		w.updateIMEWindows(imc)
	}
	if shouldCancelComposition(old, new) {
		windows.ImmNotifyIME(imc, windows.NI_COMPOSITIONSTR, windows.CPS_CANCEL, 0)
	}
}

func (w *window) SetAnimating(anim bool) {
	w.animating = anim
}

func (w *window) ProcessEvent(e event.Event) {
	w.w.ProcessEvent(e)
	w.loop.FlushEvents()
}

func (w *window) Event() event.Event {
	return w.loop.Event()
}

func (w *window) Invalidate() {
	w.loop.Invalidate()
}

func (w *window) Run(f func()) {
	w.loop.Run(f)
}

func (w *window) Frame(frame *op.Ops) {
	w.loop.Frame(frame)
}

func (w *window) wakeup() {
	if err := windows.PostMessage(w.hwnd, _WM_WAKEUP, 0, 0); err != nil {
		panic(err)
	}
}

func (w *window) draw(sync bool) {
	if w.config.Size.X == 0 || w.config.Size.Y == 0 {
		return
	}
	dpi := windows.GetWindowDPI(w.hwnd)
	cfg := configForDPI(dpi)
	w.ProcessEvent(frameEvent{
		FrameEvent: FrameEvent{
			Now:    time.Now(),
			Size:   w.config.Size,
			Metric: cfg,
		},
		Sync: sync,
	})
}

func (w *window) NewContext() (context, error) {
	sort.Slice(drivers, func(i, j int) bool {
		return drivers[i].priority < drivers[j].priority
	})
	var errs []string
	for _, b := range drivers {
		ctx, err := b.initializer(w)
		if err == nil {
			return ctx, nil
		}
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("NewContext: failed to create a GPU device, tried: %s", strings.Join(errs, ", "))
	}
	return nil, errors.New("NewContext: no available GPU drivers")
}

func (w *window) ReadClipboard() {
	w.clipboard.read = true
	w.flushClipboard()
}

func (w *window) readClipboard() (string, error) {
	mem, err := windows.GetClipboardData(windows.CF_UNICODETEXT)
	if err != nil {
		return "", err
	}
	ptr, err := windows.GlobalLock(mem)
	if err != nil {
		return "", err
	}
	defer windows.GlobalUnlock(mem)
	return gowindows.UTF16PtrToString((*uint16)(unsafe.Pointer(ptr))), nil
}

const clipboardTimer = 1

// flushClipboard does the pending clipboard work. While another program has
// the clipboard open, it retries with backoff for a few seconds.
func (w *window) flushClipboard() {
	if !w.clipboard.read && w.clipboard.write == nil {
		return
	}
	err := windows.OpenClipboard(w.hwnd)
	if err != nil && w.clipboard.tries < 7 {
		w.clipboard.tries++
		windows.SetTimer(w.hwnd, clipboardTimer, 10<<w.clipboard.tries, 0)
		return
	}
	w.clipboard.tries = 0
	var content string
	if err == nil {
		if c := w.clipboard.write; c != nil {
			w.writeClipboard(string(c.data), c.sensitive)
		}
		if w.clipboard.read {
			content, _ = w.readClipboard()
		}
		windows.CloseClipboard()
	}
	w.clipboard.write = nil
	if w.clipboard.read {
		w.clipboard.read = false
		w.processDataEvent(content)
	}
}

func (w *window) processDataEvent(content string) {
	w.ProcessEvent(transfer.DataEvent{
		Type: "application/text",
		Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader(content))
		},
	})
}

func (w *window) Configure(options []Option) {
	dpi := windows.GetWindowDPI(w.hwnd)
	metric := configForDPI(dpi)
	cnf := w.config
	cnf.apply(metric, options)
	decorated := w.config.Decorated
	w.config.Title = cnf.Title
	w.config.Decorated = cnf.Decorated
	w.config.MinSize = cnf.MinSize
	w.config.MaxSize = cnf.MaxSize
	windows.SetWindowText(w.hwnd, cnf.Title)

	oldStyle := windows.GetWindowLong(w.hwnd, windows.GWL_STYLE)
	style := oldStyle
	var showMode int32
	var x, y, width, height int32
	swpStyle := uintptr(windows.SWP_NOMOVE | windows.SWP_NOSIZE)
	if cnf.TopMost == w.config.TopMost {
		// Don't change the z-order if TopMost didn't change.
		swpStyle |= windows.SWP_NOZORDER
	}
	hwndAfter := windows.HWND_NOTOPMOST
	if cnf.TopMost {
		hwndAfter = windows.HWND_TOPMOST
	}
	w.config.TopMost = cnf.TopMost
	winStyle := uintptr(windows.WS_OVERLAPPEDWINDOW)
	style &^= winStyle
	switch cnf.Mode {
	case Minimized:
		style |= winStyle
		showMode = windows.SW_SHOWMINIMIZED

	case Maximized:
		style |= winStyle
		showMode = windows.SW_SHOWMAXIMIZED

	case Windowed:
		style |= winStyle
		showMode = windows.SW_SHOWNORMAL
		// Get target for client area size.
		width = int32(cnf.Size.X)
		height = int32(cnf.Size.Y)
		// Get the current window size and position.
		wr := windows.GetWindowRect(w.hwnd)
		x = wr.Left
		y = wr.Top
		if cnf.Decorated {
			// Compute client size and position. Note that the client size is
			// equal to the window size when we are in control of decorations.
			r := windows.Rect{
				Right:  width,
				Bottom: height,
			}
			windows.AdjustWindowRectExForDpi(&r, uint32(style), 0, dwExStyle, dpi)
			width = r.Right - r.Left
			height = r.Bottom - r.Top
		} else {
			// Enable drop shadows when we draw decorations.
			windows.DwmExtendFrameIntoClientArea(w.hwnd, windows.Margins{-1, -1, -1, -1})
		}
		if wr.Right-wr.Left != width || wr.Bottom-wr.Top != height {
			swpStyle &^= windows.SWP_NOMOVE | windows.SWP_NOSIZE
		}

	case Fullscreen:
		showMode = windows.SW_SHOWMAXIMIZED
	}

	// Disable the maximize button if MaxSize is set.
	if cnf.MaxSize != (image.Point{}) {
		style &^= windows.WS_MAXIMIZEBOX
		// Disable window resizing if MinSize and MaxSize are equal.
		if cnf.MinSize == cnf.MaxSize {
			style &^= windows.WS_THICKFRAME
		}
	}

	// Note: these invocation all trigger the windows callback method which may process a pending system.ActionCenter
	// action, so SetWindowPos should come first so as to not "overwrite" system.ActionCenter.
	if style != oldStyle || cnf.Decorated != decorated {
		swpStyle |= windows.SWP_FRAMECHANGED
	}
	windows.SetWindowPos(w.hwnd, hwndAfter, x, y, width, height, swpStyle)
	windows.SetWindowLong(w.hwnd, windows.GWL_STYLE, style)
	// ShowWindow(SW_SHOWNORMAL) moves a snapped window back to its unsnapped
	// position, so skip it when the window is already in the requested state.
	p := windows.GetWindowPlacement(w.hwnd)
	shown := int32(windows.SW_SHOWNORMAL)
	switch {
	case p.IsMinimized():
		shown = windows.SW_SHOWMINIMIZED
	case p.IsMaximized():
		shown = windows.SW_SHOWMAXIMIZED
	}
	// GetWindowPlacement reports SW_SHOWNORMAL for a window not yet shown.
	if oldStyle&windows.WS_VISIBLE == 0 || shown != showMode {
		windows.ShowWindow(w.hwnd, showMode)
	}
}

func (w *window) WriteClipboard(c clipboardContent) {
	w.clipboard.write = &c
	w.flushClipboard()
}

func (w *window) writeClipboard(s string, sensitive bool) error {
	if err := windows.EmptyClipboard(); err != nil {
		return err
	}
	u16, err := gowindows.UTF16FromString(s)
	if err != nil {
		return err
	}
	if sensitive {
		// These registered formats with the DWORD 0 keep the content out of
		// clipboard monitors, the clipboard history (Win+V) and the cloud
		// clipboard. They are set before the content itself. A format that
		// cannot be set leaves the content unmarked for that purpose only.
		formats := [...]string{
			"ExcludeClipboardContentFromMonitorProcessing",
			"CanIncludeInClipboardHistory",
			"CanUploadToCloudClipboard",
		}
		for _, name := range formats {
			format, err := windows.RegisterClipboardFormat(name)
			if err != nil {
				continue
			}
			var v uint32
			setClipboardData(format, unsafe.Slice((*byte)(unsafe.Pointer(&v)), unsafe.Sizeof(v)))
		}
	}
	n := len(u16) * int(unsafe.Sizeof(u16[0]))
	text := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(u16))), n)
	return setClipboardData(windows.CF_UNICODETEXT, text)
}

// setClipboardData puts a copy of data on the open clipboard in format.
func setClipboardData(format uint32, data []byte) error {
	mem, err := windows.GlobalAlloc(len(data))
	if err != nil {
		return err
	}
	ptr, err := windows.GlobalLock(mem)
	if err != nil {
		windows.GlobalFree(mem)
		return err
	}
	copy(unsafe.Slice((*byte)(ptr), len(data)), data)
	windows.GlobalUnlock(mem)
	if err := windows.SetClipboardData(format, mem); err != nil {
		windows.GlobalFree(mem)
		return err
	}
	return nil
}

func (w *window) SetCursor(cursor pointer.Cursor) {
	c, err := loadCursor(cursor)
	if err != nil {
		c = resources.cursor
	}
	w.cursor = c
	if w.cursorIn {
		windows.SetCursor(w.cursor)
	}
}

// windowsCursor contains mapping from pointer.Cursor to an IDC.
var windowsCursor = [...]uint16{
	pointer.CursorDefault:                  windows.IDC_ARROW,
	pointer.CursorNone:                     0,
	pointer.CursorText:                     windows.IDC_IBEAM,
	pointer.CursorVerticalText:             windows.IDC_IBEAM,
	pointer.CursorPointer:                  windows.IDC_HAND,
	pointer.CursorCrosshair:                windows.IDC_CROSS,
	pointer.CursorAllScroll:                windows.IDC_SIZEALL,
	pointer.CursorColResize:                windows.IDC_SIZEWE,
	pointer.CursorRowResize:                windows.IDC_SIZENS,
	pointer.CursorGrab:                     windows.IDC_SIZEALL,
	pointer.CursorGrabbing:                 windows.IDC_SIZEALL,
	pointer.CursorNotAllowed:               windows.IDC_NO,
	pointer.CursorWait:                     windows.IDC_WAIT,
	pointer.CursorProgress:                 windows.IDC_APPSTARTING,
	pointer.CursorNorthWestResize:          windows.IDC_SIZENWSE,
	pointer.CursorNorthEastResize:          windows.IDC_SIZENESW,
	pointer.CursorSouthWestResize:          windows.IDC_SIZENESW,
	pointer.CursorSouthEastResize:          windows.IDC_SIZENWSE,
	pointer.CursorNorthSouthResize:         windows.IDC_SIZENS,
	pointer.CursorEastWestResize:           windows.IDC_SIZEWE,
	pointer.CursorWestResize:               windows.IDC_SIZEWE,
	pointer.CursorEastResize:               windows.IDC_SIZEWE,
	pointer.CursorNorthResize:              windows.IDC_SIZENS,
	pointer.CursorSouthResize:              windows.IDC_SIZENS,
	pointer.CursorNorthEastSouthWestResize: windows.IDC_SIZENESW,
	pointer.CursorNorthWestSouthEastResize: windows.IDC_SIZENWSE,
}

func loadCursor(cursor pointer.Cursor) (syscall.Handle, error) {
	switch cursor {
	case pointer.CursorDefault:
		return resources.cursor, nil
	case pointer.CursorNone:
		return 0, nil
	default:
		return windows.LoadCursor(windowsCursor[cursor])
	}
}

func (w *window) ShowTextInput(show bool) {
	if show {
		windows.ImmAssociateContextEx(w.hwnd, 0, windows.IACE_DEFAULT)
		return
	}
	imc := windows.ImmGetContext(w.hwnd)
	if imc == 0 {
		return
	}
	// Close the candidate window before detaching the input context.
	windows.ImmNotifyIME(imc, windows.NI_COMPOSITIONSTR, windows.CPS_CANCEL, 0)
	windows.ImmReleaseContext(w.hwnd, imc)
	windows.ImmAssociateContextEx(w.hwnd, 0, 0)
}

func (w *window) SetInputHint(_ key.InputHint) {}

func (w *window) HDC() syscall.Handle {
	return w.hdc
}

func (w *window) HWND() (syscall.Handle, int, int) {
	return w.hwnd, w.config.Size.X, w.config.Size.Y
}

func (w *window) Perform(acts system.Action) {
	walkActions(acts, func(a system.Action) {
		switch a {
		case system.ActionCenter:
			if w.config.Mode != Windowed {
				break
			}
			r := windows.GetWindowRect(w.hwnd)
			dx := r.Right - r.Left
			dy := r.Bottom - r.Top
			// Center in the usable area of the current monitor.
			mi, ok := windows.GetMonitorInfo(r, windows.MONITOR_DEFAULTTONULL)
			if !ok {
				break
			}
			area := mi.WorkArea
			x := (area.Right + area.Left - dx) / 2
			y := (area.Bottom + area.Top - dy) / 2
			windows.SetWindowPos(w.hwnd, 0, x, y, dx, dy, windows.SWP_NOZORDER|windows.SWP_FRAMECHANGED)
		case system.ActionRaise:
			// A minimized window has to be restored before it can be
			// brought to the front; SetForegroundWindow on its own
			// leaves it minimized, so raising an iconified window did
			// nothing at all.
			if windows.IsIconic(w.hwnd) {
				windows.ShowWindow(w.hwnd, windows.SW_RESTORE)
			}
			windows.SetForegroundWindow(w.hwnd)
			windows.SetWindowPos(w.hwnd, windows.HWND_TOP, 0, 0, 0, 0,
				windows.SWP_NOMOVE|windows.SWP_NOSIZE|windows.SWP_SHOWWINDOW)
		case system.ActionClose:
			windows.PostMessage(w.hwnd, windows.WM_CLOSE, 0, 0)
		}
	})
}

func convertKeyCode(code uintptr) (key.Name, bool) {
	if '0' <= code && code <= '9' || 'A' <= code && code <= 'Z' {
		return key.Name(rune(code)), true
	}
	if windows.VK_NUMPAD0 <= code && code <= windows.VK_NUMPAD9 {
		return key.Name('0' + rune(code-windows.VK_NUMPAD0)), true
	}
	var r key.Name

	switch code {
	case windows.VK_ADD:
		r = "+"
	case windows.VK_SUBTRACT:
		r = "-"
	case windows.VK_MULTIPLY:
		r = "*"
	case windows.VK_DIVIDE:
		r = "/"
	case windows.VK_DECIMAL:
		r = "."
	case windows.VK_ESCAPE:
		r = key.NameEscape
	case windows.VK_LEFT:
		r = key.NameLeftArrow
	case windows.VK_RIGHT:
		r = key.NameRightArrow
	case windows.VK_RETURN:
		r = key.NameReturn
	case windows.VK_UP:
		r = key.NameUpArrow
	case windows.VK_DOWN:
		r = key.NameDownArrow
	case windows.VK_HOME:
		r = key.NameHome
	case windows.VK_END:
		r = key.NameEnd
	case windows.VK_BACK:
		r = key.NameDeleteBackward
	case windows.VK_DELETE:
		r = key.NameDeleteForward
	case windows.VK_PRIOR:
		r = key.NamePageUp
	case windows.VK_NEXT:
		r = key.NamePageDown
	case windows.VK_INSERT:
		r = key.NameInsert
	case windows.VK_F1:
		r = key.NameF1
	case windows.VK_F2:
		r = key.NameF2
	case windows.VK_F3:
		r = key.NameF3
	case windows.VK_F4:
		r = key.NameF4
	case windows.VK_F5:
		r = key.NameF5
	case windows.VK_F6:
		r = key.NameF6
	case windows.VK_F7:
		r = key.NameF7
	case windows.VK_F8:
		r = key.NameF8
	case windows.VK_F9:
		r = key.NameF9
	case windows.VK_F10:
		r = key.NameF10
	case windows.VK_F11:
		r = key.NameF11
	case windows.VK_F12:
		r = key.NameF12
	case windows.VK_TAB:
		r = key.NameTab
	case windows.VK_SPACE:
		r = key.NameSpace
	case windows.VK_OEM_1:
		r = ";"
	case windows.VK_OEM_PLUS:
		r = "+"
	case windows.VK_OEM_COMMA:
		r = ","
	case windows.VK_OEM_MINUS:
		r = "-"
	case windows.VK_OEM_PERIOD:
		r = "."
	case windows.VK_OEM_2:
		r = "/"
	case windows.VK_OEM_3:
		r = "`"
	case windows.VK_OEM_4:
		r = "["
	case windows.VK_OEM_5, windows.VK_OEM_102:
		r = "\\"
	case windows.VK_OEM_6:
		r = "]"
	case windows.VK_OEM_7:
		r = "'"
	case windows.VK_CONTROL:
		r = key.NameCtrl
	case windows.VK_SHIFT:
		r = key.NameShift
	case windows.VK_MENU:
		r = key.NameAlt
	case windows.VK_LWIN, windows.VK_RWIN:
		r = key.NameSuper
	default:
		return "", false
	}
	return r, true
}

func configForDPI(dpi int) unit.Metric {
	const inchPrDp = 1.0 / 96.0
	ppdp := float32(dpi) * inchPrDp
	return unit.Metric{
		PxPerDp: ppdp,
		PxPerSp: ppdp,
	}
}

func (Win32ViewEvent) implementsViewEvent() {}
func (Win32ViewEvent) ImplementsEvent()     {}
func (w Win32ViewEvent) Valid() bool {
	return w != (Win32ViewEvent{})
}

// LOWORD (minwindef.h)
func loWord(val uint32) uint16 {
	return uint16(val & 0xFFFF)
}

// GET_POINTERID_WPARAM (winuser.h)
func getPointerIDwParam(wParam uintptr) pointer.ID {
	return pointer.ID(loWord(uint32(wParam)))
}

func getPointerButtons(pi windows.PointerInfo) pointer.Buttons {
	var btns pointer.Buttons

	if pi.PointerFlags&windows.POINTER_FLAG_FIRSTBUTTON != 0 {
		btns |= pointer.ButtonPrimary
	} else {
		btns &^= pointer.ButtonPrimary
	}
	if pi.PointerFlags&windows.POINTER_FLAG_SECONDBUTTON != 0 {
		btns |= pointer.ButtonSecondary
	} else {
		btns &^= pointer.ButtonSecondary
	}
	if pi.PointerFlags&windows.POINTER_FLAG_THIRDBUTTON != 0 {
		btns |= pointer.ButtonTertiary
	} else {
		btns &^= pointer.ButtonTertiary
	}
	if pi.PointerFlags&windows.POINTER_FLAG_FOURTHBUTTON != 0 {
		btns |= pointer.ButtonQuaternary
	} else {
		btns &^= pointer.ButtonQuaternary
	}
	if pi.PointerFlags&windows.POINTER_FLAG_FIFTHBUTTON != 0 {
		btns |= pointer.ButtonQuinary
	} else {
		btns &^= pointer.ButtonQuinary
	}

	return btns
}

// schemesURI is a list of schemes, comma separated, that must be
// defined using -X compiler ldflag, that used in gogio.
var schemesURI string

func init() {
	if schemesURI == "" {
		return
	}

	currentSchemes := strings.Split(schemesURI, ",")
	oldSchemes := registeredSchemes(ID)

	for _, s := range currentSchemes {
		for i, o := range oldSchemes {
			if s == o {
				oldSchemes = append(oldSchemes[:i], oldSchemes[i+1:]...)
				break
			}
		}
	}

	if len(oldSchemes) > 0 {
		go unregisterSchemes(ID, oldSchemes)
	}

	if len(currentSchemes) == 0 {
		return
	}

	// On Windows, launching the app using a URI will start a new instance of the app,
	// a new window. That behavior, by default, doesn't align with iOS/Android/macOS, where
	// the deeplink sends the event to the running app (if any). We are emulating it.
	if hwnd, _ := windows.FindWindow(ID); hwnd != 0 {
		if u := startupURI(); u != "" {
			broadcastURI(hwnd, u)
		}
		os.Exit(0)
		return
	}

	go registerSchemes(ID, currentSchemes)
}

func startupURI() string {
	if len(os.Args) == 3 && os.Args[1] == "-gio_launch_url" {
		return os.Args[2]
	}
	return ""
}

func processURLEvent(rawurl string) bool {
	if rawurl == "" {
		return false
	}

	evt, err := newURLEvent(rawurl)
	if err != nil {
		return false
	}

	for _, scheme := range strings.Split(schemesURI, ",") {
		if strings.EqualFold(scheme, evt.URL.Scheme) {
			processGlobalEvent(evt)
			return true
		}
	}

	return false
}

func broadcastURI(hwnd syscall.Handle, uri string) {
	data, err := syscall.UTF16FromString(uri)
	if err != nil {
		return // Only happens if uri contains NULL character.
	}

	pinner := new(runtime.Pinner)
	defer pinner.Unpin()
	pinner.Pin(unsafe.Pointer(unsafe.SliceData(data)))

	msg := &windows.CopyDataStruct{
		DwData: copyDataURLType,
		CbData: uint32(len(data) * int(unsafe.Sizeof(data[0]))),
		LpData: uintptr(unsafe.Pointer(unsafe.SliceData(data))),
	}
	pinner.Pin(unsafe.Pointer(msg))

	// SendMessage blocks until the message is processed.
	windows.SendMessage(hwnd, windows.WM_COPYDATA, 0, uintptr(unsafe.Pointer(msg)))
}

func registeredSchemes(appid string) []string {
	meta, err := registry.OpenKey(registry.CURRENT_USER, `Software\\`+appid, registry.ALL_ACCESS)
	if err != nil {
		return nil
	}
	defer meta.Close()

	schemes, _, _ := meta.GetStringsValue("URISchemes")
	return schemes
}

func registerSchemes(appid string, schemes []string) error {
	reg := func(scheme string) error {
		key, existent, err := registry.CreateKey(registry.CURRENT_USER, `Software\\Classes\\`+scheme, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		defer key.Close()

		if existent {
			// Check if the existent key belongs to the current application
			id, _, err := key.GetStringValue("appid")
			if err != nil || id != appid {
				return fmt.Errorf("scheme %s already registered by another application", scheme)
			}
		}

		path, err := os.Executable()
		if err != nil {
			return err
		}

		if err = key.SetStringValue("", "URL:"+scheme+" Protocol"); err != nil {
			return err
		}
		if err = key.SetStringValue("URL Protocol", ""); err != nil {
			return err
		}
		if err = key.SetStringValue("appid", appid); err != nil {
			return err
		}

		icon, _, err := registry.CreateKey(key, `DefaultIcon`, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		defer icon.Close()

		if err = icon.SetStringValue("", `"`+path+`",1`); err != nil {
			return err
		}

		cmd, _, err := registry.CreateKey(key, `shell\\open\\command`, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		defer cmd.Close()

		if err = cmd.SetStringValue("", `"`+path+`" -gio_launch_url "%1"`); err != nil {
			return err
		}

		return nil
	}

	for _, scheme := range schemes {
		if scheme == "" {
			continue // just in case
		}
		if err := reg(scheme); err != nil {
			return err
		}
	}

	meta, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\\`+appid, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer meta.Close()

	if err = meta.SetStringsValue("URISchemes", schemes); err != nil {
		return err
	}

	return nil
}

func unregisterSchemes(appid string, schemes []string) {
	classes, err := registry.OpenKey(registry.CURRENT_USER, `Software\\Classes`, registry.ALL_ACCESS)
	if err != nil {
		return
	}
	defer classes.Close()

	for _, scheme := range schemes {
		if scheme == "" {
			continue // just in case
		}

		key, err := registry.OpenKey(classes, scheme, registry.ALL_ACCESS)
		if err != nil {
			continue
		}

		id, _, err := key.GetStringValue("appid")
		if err == nil && id != appid {
			continue
		}

		for _, k := range []string{`DefaultIcon`, `shell\\open\\command`, `shell\\open`, `shell`} {
			registry.DeleteKey(key, k)
		}

		if err := key.Close(); err != nil {
			continue
		}

		registry.DeleteKey(classes, scheme)
	}
}
