// SPDX-License-Identifier: Unlicense OR MIT

//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"structs"
	"sync"
	stdsyscall "syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	syscall "golang.org/x/sys/windows"
)

type CompositionForm struct {
	_            structs.HostLayout
	dwStyle      uint32
	ptCurrentPos Point
	rcArea       Rect
}

type CandidateForm struct {
	_            structs.HostLayout
	dwIndex      uint32
	dwStyle      uint32
	ptCurrentPos Point
	rcArea       Rect
}

type Rect struct {
	_                        structs.HostLayout
	Left, Top, Right, Bottom int32
}

// Interface IDs from unknwn.h and oleidl.h in the Windows SDK.
var (
	iidIUnknown         = syscall.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDropTarget      = syscall.GUID{Data1: 0x122, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDataObject      = syscall.GUID{Data1: 0x10e, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	clsidDragDropHelper = syscall.GUID{Data1: 0x4657278a, Data2: 0x411b, Data3: 0x11d2, Data4: [8]byte{0x83, 0x9a, 0, 0xc0, 0x4f, 0xd9, 0x18, 0xd0}}
	iidDropTargetHelper = syscall.GUID{Data1: 0x4657278b, Data2: 0x411b, Data3: 0x11d2, Data4: [8]byte{0x83, 0x9a, 0, 0xc0, 0x4f, 0xd9, 0x18, 0xd0}}
)

type FormatEtc struct {
	_      structs.HostLayout
	Format uint16
	Device unsafe.Pointer
	Aspect uint32
	Index  int32
	Tymed  uint32
}

type StgMedium struct {
	_             structs.HostLayout
	Tymed         uint32
	Handle        syscall.Handle
	UnkForRelease uintptr
}

type dataObjectVtbl struct {
	_                                  structs.HostLayout
	QueryInterface, AddRef, Release    uintptr
	GetData, GetDataHere, QueryGetData uintptr
	GetCanonicalFormatEtc, SetData     uintptr
	EnumFormatEtc                      uintptr
	DAdvise, DUnadvise, EnumDAdvise    uintptr
}

type DataObject struct {
	_    structs.HostLayout
	vtbl *dataObjectVtbl
}

type enumFormatEtcVtbl struct {
	_                               structs.HostLayout
	QueryInterface, AddRef, Release uintptr
	Next, Skip, Reset, Clone        uintptr
}

type enumFormatEtc struct {
	_    structs.HostLayout
	vtbl *enumFormatEtcVtbl
}

type dropTargetVtbl struct {
	_                                    structs.HostLayout
	QueryInterface, AddRef, Release      uintptr
	DragEnter, DragOver, DragLeave, Drop uintptr
}

type DropTargetHandler interface {
	DragEnter(data *DataObject, pt Point, effect *uint32) uintptr
	DragOver(pt Point, effect *uint32) uintptr
	DragLeave() uintptr
	Drop(data *DataObject, pt Point, effect *uint32) uintptr
}

type dropTargetHelperVtbl struct {
	_                                          structs.HostLayout
	QueryInterface, AddRef, Release            uintptr
	DragEnter, DragLeave, DragOver, Drop, Show uintptr
}

type dropTargetHelper struct {
	_    structs.HostLayout
	vtbl *dropTargetHelperVtbl
}

type WndClassEx struct {
	_             structs.HostLayout
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CnClsExtra    int32
	CbWndExtra    int32
	HInstance     syscall.Handle
	HIcon         syscall.Handle
	HCursor       syscall.Handle
	HbrBackground syscall.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       syscall.Handle
}

type Margins struct {
	CxLeftWidth    int32
	CxRightWidth   int32
	CyTopHeight    int32
	CyBottomHeight int32
}

type Msg struct {
	_        structs.HostLayout
	Hwnd     syscall.Handle
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       Point
	LPrivate uint32
}

type Point struct {
	_    structs.HostLayout
	X, Y int32
}

type MinMaxInfo struct {
	_              structs.HostLayout
	PtReserved     Point
	PtMaxSize      Point
	PtMaxPosition  Point
	PtMinTrackSize Point
	PtMaxTrackSize Point
}

type NCCalcSizeParams struct {
	_     structs.HostLayout
	Rgrc  [3]Rect
	LpPos *WindowPos
}

type WindowPos struct {
	_               structs.HostLayout
	HWND            syscall.Handle
	HWNDInsertAfter syscall.Handle
	x               int32
	y               int32
	cx              int32
	cy              int32
	flags           uint32
}

type WindowPlacement struct {
	_                structs.HostLayout
	length           uint32
	flags            uint32
	showCmd          uint32
	ptMinPosition    Point
	ptMaxPosition    Point
	rcNormalPosition Rect
	rcDevice         Rect
}

type MonitorInfo struct {
	_        structs.HostLayout
	cbSize   uint32
	Monitor  Rect
	WorkArea Rect
	Flags    uint32
}

type CopyDataStruct struct {
	_      structs.HostLayout
	DwData uintptr
	CbData uint32
	LpData uintptr
}

type POINTER_INPUT_TYPE int32

const (
	PT_POINTER  POINTER_INPUT_TYPE = 1
	PT_TOUCH    POINTER_INPUT_TYPE = 2
	PT_PEN      POINTER_INPUT_TYPE = 3
	PT_MOUSE    POINTER_INPUT_TYPE = 4
	PT_TOUCHPAD POINTER_INPUT_TYPE = 5
)

type POINTER_INFO_POINTER_FLAGS int32

const (
	POINTER_FLAG_NEW            POINTER_INFO_POINTER_FLAGS = 0x00000001
	POINTER_FLAG_INRANGE        POINTER_INFO_POINTER_FLAGS = 0x00000002
	POINTER_FLAG_INCONTACT      POINTER_INFO_POINTER_FLAGS = 0x00000004
	POINTER_FLAG_FIRSTBUTTON    POINTER_INFO_POINTER_FLAGS = 0x00000010
	POINTER_FLAG_SECONDBUTTON   POINTER_INFO_POINTER_FLAGS = 0x00000020
	POINTER_FLAG_THIRDBUTTON    POINTER_INFO_POINTER_FLAGS = 0x00000040
	POINTER_FLAG_FOURTHBUTTON   POINTER_INFO_POINTER_FLAGS = 0x00000080
	POINTER_FLAG_FIFTHBUTTON    POINTER_INFO_POINTER_FLAGS = 0x00000100
	POINTER_FLAG_PRIMARY        POINTER_INFO_POINTER_FLAGS = 0x00002000
	POINTER_FLAG_CONFIDENCE     POINTER_INFO_POINTER_FLAGS = 0x00004000
	POINTER_FLAG_CANCELED       POINTER_INFO_POINTER_FLAGS = 0x00008000
	POINTER_FLAG_DOWN           POINTER_INFO_POINTER_FLAGS = 0x00010000
	POINTER_FLAG_UPDATE         POINTER_INFO_POINTER_FLAGS = 0x00020000
	POINTER_FLAG_UP             POINTER_INFO_POINTER_FLAGS = 0x00040000
	POINTER_FLAG_WHEEL          POINTER_INFO_POINTER_FLAGS = 0x00080000
	POINTER_FLAG_HWHEEL         POINTER_INFO_POINTER_FLAGS = 0x00100000
	POINTER_FLAG_CAPTURECHANGED POINTER_INFO_POINTER_FLAGS = 0x00200000
	POINTER_FLAG_HASTRANSFORM   POINTER_INFO_POINTER_FLAGS = 0x00400000
)

type POINTER_BUTTON_CHANGE_TYPE int32

const (
	POINTER_CHANGE_NONE              POINTER_BUTTON_CHANGE_TYPE = 0
	POINTER_CHANGE_FIRSTBUTTON_DOWN  POINTER_BUTTON_CHANGE_TYPE = 1
	POINTER_CHANGE_FIRSTBUTTON_UP    POINTER_BUTTON_CHANGE_TYPE = 2
	POINTER_CHANGE_SECONDBUTTON_DOWN POINTER_BUTTON_CHANGE_TYPE = 3
	POINTER_CHANGE_SECONDBUTTON_UP   POINTER_BUTTON_CHANGE_TYPE = 4
	POINTER_CHANGE_THIRDBUTTON_DOWN  POINTER_BUTTON_CHANGE_TYPE = 5
	POINTER_CHANGE_THIRDBUTTON_UP    POINTER_BUTTON_CHANGE_TYPE = 6
	POINTER_CHANGE_FOURTHBUTTON_DOWN POINTER_BUTTON_CHANGE_TYPE = 7
	POINTER_CHANGE_FOURTHBUTTON_UP   POINTER_BUTTON_CHANGE_TYPE = 8
	POINTER_CHANGE_FIFTHBUTTON_DOWN  POINTER_BUTTON_CHANGE_TYPE = 9
	POINTER_CHANGE_FIFTHBUTTON_UP    POINTER_BUTTON_CHANGE_TYPE = 10
)

type PointerInfo struct {
	_                     structs.HostLayout
	PointerType           POINTER_INPUT_TYPE
	PointerId             uint32
	FrameId               uint32
	PointerFlags          POINTER_INFO_POINTER_FLAGS
	SourceDevice          syscall.Handle
	HwndTarget            syscall.Handle
	PtPixelLocation       Point
	PtHimetricLocation    Point
	PtPixelLocationRaw    Point
	PtHimetricLocationRaw Point
	DwTime                uint32
	HistoryCount          uint32
	InputData             int32
	DwKeyStates           uint32
	PerformanceCount      uint64
	ButtonChangeType      POINTER_BUTTON_CHANGE_TYPE
}

const (
	TRUE = 1

	CPS_CANCEL = 0x0004

	CS_HREDRAW     = 0x0002
	CS_INSERTCHAR  = 0x2000
	CS_NOMOVECARET = 0x4000
	CS_VREDRAW     = 0x0001
	CS_OWNDC       = 0x0020

	CW_USEDEFAULT = -2147483648

	DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = ^uintptr(3) // -4

	GWL_STYLE = ^(uintptr(16) - 1) // -16

	GCS_COMPSTR       = 0x0008
	GCS_COMPREADSTR   = 0x0001
	GCS_CURSORPOS     = 0x0080
	GCS_DELTASTART    = 0x0100
	GCS_RESULTREADSTR = 0x0200
	GCS_RESULTSTR     = 0x0800

	CFS_POINT   = 0x0002
	CFS_EXCLUDE = 0x0080

	HWND_TOP       = syscall.Handle(0)
	HWND_TOPMOST   = ^(syscall.Handle(1) - 1) // -1
	HWND_NOTOPMOST = ^(syscall.Handle(2) - 1) // -2

	HTCAPTION     = 2
	HTCLIENT      = 1
	HTLEFT        = 10
	HTRIGHT       = 11
	HTTOP         = 12
	HTTOPLEFT     = 13
	HTTOPRIGHT    = 14
	HTBOTTOM      = 15
	HTBOTTOMLEFT  = 16
	HTBOTTOMRIGHT = 17

	IACE_DEFAULT = 0x0010

	IDC_APPSTARTING = 32650 // Standard arrow and small hourglass
	IDC_ARROW       = 32512 // Standard arrow
	IDC_CROSS       = 32515 // Crosshair
	IDC_HAND        = 32649 // Hand
	IDC_HELP        = 32651 // Arrow and question mark
	IDC_IBEAM       = 32513 // I-beam
	IDC_NO          = 32648 // Slashed circle
	IDC_SIZEALL     = 32646 // Four-pointed arrow pointing north, south, east, and west
	IDC_SIZENESW    = 32643 // Double-pointed arrow pointing northeast and southwest
	IDC_SIZENS      = 32645 // Double-pointed arrow pointing north and south
	IDC_SIZENWSE    = 32642 // Double-pointed arrow pointing northwest and southeast
	IDC_SIZEWE      = 32644 // Double-pointed arrow pointing west and east
	IDC_UPARROW     = 32516 // Vertical arrow
	IDC_WAIT        = 32514 // Hour

	IDI_APPLICATION = 32512 // Default application icon

	INFINITE = 0xFFFFFFFF

	LOGPIXELSX = 88

	MDT_EFFECTIVE_DPI = 0

	MONITOR_DEFAULTTONULL    = 0
	MONITOR_DEFAULTTOPRIMARY = 1

	NI_COMPOSITIONSTR = 0x0015

	SIZE_MAXIMIZED = 2
	SIZE_MINIMIZED = 1
	SIZE_RESTORED  = 0

	SCS_SETSTR = GCS_COMPREADSTR | GCS_COMPSTR

	SM_CXSIZEFRAME = 32
	SM_CYSIZEFRAME = 33

	SW_SHOWDEFAULT   = 10
	SW_SHOWMINIMIZED = 2
	SW_SHOWMAXIMIZED = 3
	SW_SHOWNORMAL    = 1
	SW_SHOW          = 5
	SW_RESTORE       = 9

	SWP_FRAMECHANGED  = 0x0020
	SWP_NOACTIVATE    = 0x0010
	SWP_NOMOVE        = 0x0002
	SWP_NOOWNERZORDER = 0x0200
	SWP_NOSIZE        = 0x0001
	SWP_NOZORDER      = 0x0004
	SWP_SHOWWINDOW    = 0x0040

	USER_TIMER_MINIMUM = 0x0000000A

	VK_CONTROL = 0x11
	VK_LWIN    = 0x5B
	VK_MENU    = 0x12
	VK_RWIN    = 0x5C
	VK_SHIFT   = 0x10

	VK_BACK   = 0x08
	VK_DELETE = 0x2e
	VK_DOWN   = 0x28
	VK_END    = 0x23
	VK_ESCAPE = 0x1b
	VK_HOME   = 0x24
	VK_INSERT = 0x2d
	VK_LEFT   = 0x25
	VK_NEXT   = 0x22
	VK_PRIOR  = 0x21
	VK_RIGHT  = 0x27
	VK_RETURN = 0x0d
	VK_SPACE  = 0x20
	VK_TAB    = 0x09
	VK_UP     = 0x26

	VK_NUMPAD0  = 0x60
	VK_NUMPAD1  = 0x61
	VK_NUMPAD2  = 0x62
	VK_NUMPAD3  = 0x63
	VK_NUMPAD4  = 0x64
	VK_NUMPAD5  = 0x65
	VK_NUMPAD6  = 0x66
	VK_NUMPAD7  = 0x67
	VK_NUMPAD8  = 0x68
	VK_NUMPAD9  = 0x69
	VK_MULTIPLY = 0x6A
	VK_ADD      = 0x6B
	VK_SUBTRACT = 0x6D
	VK_DECIMAL  = 0x6E
	VK_DIVIDE   = 0x6F

	VK_F1  = 0x70
	VK_F2  = 0x71
	VK_F3  = 0x72
	VK_F4  = 0x73
	VK_F5  = 0x74
	VK_F6  = 0x75
	VK_F7  = 0x76
	VK_F8  = 0x77
	VK_F9  = 0x78
	VK_F10 = 0x79
	VK_F11 = 0x7A
	VK_F12 = 0x7B

	VK_OEM_1      = 0xba
	VK_OEM_PLUS   = 0xbb
	VK_OEM_COMMA  = 0xbc
	VK_OEM_MINUS  = 0xbd
	VK_OEM_PERIOD = 0xbe
	VK_OEM_2      = 0xbf
	VK_OEM_3      = 0xc0
	VK_OEM_4      = 0xdb
	VK_OEM_5      = 0xdc
	VK_OEM_6      = 0xdd
	VK_OEM_7      = 0xde
	VK_OEM_102    = 0xe2

	UNICODE_NOCHAR = 65535

	WM_CANCELMODE            = 0x001F
	WM_CHAR                  = 0x0102
	WM_CLOSE                 = 0x0010
	WM_COPYDATA              = 0x004A
	WM_CREATE                = 0x0001
	WM_DPICHANGED            = 0x02E0
	WM_DESTROY               = 0x0002
	WM_RENDERFORMAT          = 0x0305
	WM_RENDERALLFORMATS      = 0x0306
	WM_DESTROYCLIPBOARD      = 0x0307
	WM_ERASEBKGND            = 0x0014
	WM_GETMINMAXINFO         = 0x0024
	WM_IME_COMPOSITION       = 0x010F
	WM_IME_ENDCOMPOSITION    = 0x010E
	WM_IME_STARTCOMPOSITION  = 0x010D
	WM_KEYDOWN               = 0x0100
	WM_KEYUP                 = 0x0101
	WM_KILLFOCUS             = 0x0008
	WM_LBUTTONDOWN           = 0x0201
	WM_LBUTTONUP             = 0x0202
	WM_MBUTTONDOWN           = 0x0207
	WM_MBUTTONUP             = 0x0208
	WM_MOUSEMOVE             = 0x0200
	WM_MOUSEWHEEL            = 0x020A
	WM_MOUSEHWHEEL           = 0x020E
	WM_NCACTIVATE            = 0x0086
	WM_NCHITTEST             = 0x0084
	WM_NCCALCSIZE            = 0x0083
	WM_NCPOINTERUPDATE       = 0x0241
	WM_NCPOINTERDOWN         = 0x0242
	WM_NCPOINTERUP           = 0x0243
	WM_PAINT                 = 0x000F
	WM_POINTERCAPTURECHANGED = 0x024C
	WM_POINTERDOWN           = 0x0246
	WM_POINTERLEAVE          = 0x024A
	WM_POINTERUP             = 0x0247
	WM_POINTERUPDATE         = 0x0245
	WM_POINTERWHEEL          = 0x024E
	WM_POINTERHWHEEL         = 0x024F
	WM_QUIT                  = 0x0012
	WM_RBUTTONDOWN           = 0x0204
	WM_RBUTTONUP             = 0x0205
	WM_SETCURSOR             = 0x0020
	WM_SETFOCUS              = 0x0007
	WM_SHOWWINDOW            = 0x0018
	WM_SIZE                  = 0x0005
	WM_STYLECHANGED          = 0x007D
	WM_SYSKEYDOWN            = 0x0104
	WM_SYSKEYUP              = 0x0105
	WM_TIMER                 = 0x0113
	WM_UNICHAR               = 0x0109
	WM_USER                  = 0x0400
	WM_WINDOWPOSCHANGED      = 0x0047

	WS_CLIPCHILDREN     = 0x02000000
	WS_CLIPSIBLINGS     = 0x04000000
	WS_MAXIMIZE         = 0x01000000
	WS_ICONIC           = 0x20000000
	WS_VISIBLE          = 0x10000000
	WS_OVERLAPPED       = 0x00000000
	WS_OVERLAPPEDWINDOW = WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_THICKFRAME |
		WS_MINIMIZEBOX | WS_MAXIMIZEBOX
	WS_CAPTION     = 0x00C00000
	WS_SYSMENU     = 0x00080000
	WS_THICKFRAME  = 0x00040000
	WS_MINIMIZEBOX = 0x00020000
	WS_MAXIMIZEBOX = 0x00010000

	WS_EX_APPWINDOW  = 0x00040000
	WS_EX_WINDOWEDGE = 0x00000100

	QS_ALLINPUT = 0x04FF

	MWMO_WAITALL        = 0x0001
	MWMO_INPUTAVAILABLE = 0x0004

	WAIT_OBJECT_0 = 0

	PM_REMOVE   = 0x0001
	PM_NOREMOVE = 0x0000

	GHND = 0x0042

	CF_UNICODETEXT   = 13
	CF_HDROP         = 15
	DVASPECT_CONTENT = 1
	TYMED_HGLOBAL    = 1
	DROPEFFECT_COPY  = 1
	DATADIR_GET      = 1

	IMAGE_BITMAP = 0
	IMAGE_ICON   = 1
	IMAGE_CURSOR = 2

	LR_CREATEDIBSECTION = 0x00002000
	LR_DEFAULTCOLOR     = 0x00000000
	LR_DEFAULTSIZE      = 0x00000040
	LR_LOADFROMFILE     = 0x00000010
	LR_LOADMAP3DCOLORS  = 0x00001000
	LR_LOADTRANSPARENT  = 0x00000020
	LR_MONOCHROME       = 0x00000001
	LR_SHARED           = 0x00008000
	LR_VGACOLOR         = 0x00000080
)

var (
	kernel32          = syscall.NewLazySystemDLL("kernel32.dll")
	_GetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	_GlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	_GlobalReAlloc    = kernel32.NewProc("GlobalReAlloc")
	_GlobalFree       = kernel32.NewProc("GlobalFree")
	_GlobalLock       = kernel32.NewProc("GlobalLock")
	_GlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	_SetLastError     = kernel32.NewProc("SetLastError")

	user32                        = syscall.NewLazySystemDLL("user32.dll")
	_AdjustWindowRectExForDpi     = user32.NewProc("AdjustWindowRectExForDpi")
	_CallMsgFilter                = user32.NewProc("CallMsgFilterW")
	_CloseClipboard               = user32.NewProc("CloseClipboard")
	_CreateWindowEx               = user32.NewProc("CreateWindowExW")
	_DefWindowProc                = user32.NewProc("DefWindowProcW")
	_DestroyWindow                = user32.NewProc("DestroyWindow")
	_DispatchMessage              = user32.NewProc("DispatchMessageW")
	_FindWindow                   = user32.NewProc("FindWindowW")
	_EmptyClipboard               = user32.NewProc("EmptyClipboard")
	_EnumClipboardFormats         = user32.NewProc("EnumClipboardFormats")
	_EnableMouseInPointer         = user32.NewProc("EnableMouseInPointer")
	_GetWindowRect                = user32.NewProc("GetWindowRect")
	_GetClientRect                = user32.NewProc("GetClientRect")
	_GetClipboardData             = user32.NewProc("GetClipboardData")
	_GetClipboardOwner            = user32.NewProc("GetClipboardOwner")
	_GetDC                        = user32.NewProc("GetDC")
	_GetDpiForWindow              = user32.NewProc("GetDpiForWindow")
	_GetKeyState                  = user32.NewProc("GetKeyState")
	_GetMessage                   = user32.NewProc("GetMessageW")
	_GetMessageTime               = user32.NewProc("GetMessageTime")
	_GetMonitorInfo               = user32.NewProc("GetMonitorInfoW")
	_GetPointerInfo               = user32.NewProc("GetPointerInfo")
	_GetSystemMetrics             = user32.NewProc("GetSystemMetrics")
	_GetWindowLong                = user32.NewProc("GetWindowLongPtrW")
	_GetWindowLong32              = user32.NewProc("GetWindowLongW")
	_GetWindowPlacement           = user32.NewProc("GetWindowPlacement")
	_KillTimer                    = user32.NewProc("KillTimer")
	_LoadCursor                   = user32.NewProc("LoadCursorW")
	_LoadImage                    = user32.NewProc("LoadImageW")
	_MonitorFromPoint             = user32.NewProc("MonitorFromPoint")
	_MonitorFromRect              = user32.NewProc("MonitorFromRect")
	_MoveWindow                   = user32.NewProc("MoveWindow")
	_MsgWaitForMultipleObjectsEx  = user32.NewProc("MsgWaitForMultipleObjectsEx")
	_OpenClipboard                = user32.NewProc("OpenClipboard")
	_PeekMessage                  = user32.NewProc("PeekMessageW")
	_PostMessage                  = user32.NewProc("PostMessageW")
	_PostQuitMessage              = user32.NewProc("PostQuitMessage")
	_RegisterClassExW             = user32.NewProc("RegisterClassExW")
	_RegisterClipboardFormat      = user32.NewProc("RegisterClipboardFormatW")
	_GetClipboardFormatName       = user32.NewProc("GetClipboardFormatNameW")
	_RegisterTouchWindow          = user32.NewProc("RegisterTouchWindow")
	_ReleaseDC                    = user32.NewProc("ReleaseDC")
	_ScreenToClient               = user32.NewProc("ScreenToClient")
	_ShowWindow                   = user32.NewProc("ShowWindow")
	_IsIconic                     = user32.NewProc("IsIconic")
	_SendMessage                  = user32.NewProc("SendMessageW")
	_SetCursor                    = user32.NewProc("SetCursor")
	_SetClipboardData             = user32.NewProc("SetClipboardData")
	_SetForegroundWindow          = user32.NewProc("SetForegroundWindow")
	_SetFocus                     = user32.NewProc("SetFocus")
	_SetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
	_SetTimer                     = user32.NewProc("SetTimer")
	_SetWindowLong                = user32.NewProc("SetWindowLongPtrW")
	_SetWindowLong32              = user32.NewProc("SetWindowLongW")
	_SetWindowPlacement           = user32.NewProc("SetWindowPlacement")
	_SetWindowPos                 = user32.NewProc("SetWindowPos")
	_SetWindowText                = user32.NewProc("SetWindowTextW")
	_TranslateMessage             = user32.NewProc("TranslateMessage")
	_UnregisterClass              = user32.NewProc("UnregisterClassW")
	_UpdateWindow                 = user32.NewProc("UpdateWindow")

	shcore            = syscall.NewLazySystemDLL("shcore")
	_GetDpiForMonitor = shcore.NewProc("GetDpiForMonitor")

	gdi32          = syscall.NewLazySystemDLL("gdi32")
	_GetDeviceCaps = gdi32.NewProc("GetDeviceCaps")

	imm32                    = syscall.NewLazySystemDLL("imm32")
	_ImmAssociateContextEx   = imm32.NewProc("ImmAssociateContextEx")
	_ImmGetContext           = imm32.NewProc("ImmGetContext")
	_ImmGetCompositionString = imm32.NewProc("ImmGetCompositionStringW")
	_ImmNotifyIME            = imm32.NewProc("ImmNotifyIME")
	_ImmReleaseContext       = imm32.NewProc("ImmReleaseContext")
	_ImmSetCandidateWindow   = imm32.NewProc("ImmSetCandidateWindow")
	_ImmSetCompositionWindow = imm32.NewProc("ImmSetCompositionWindow")

	dwmapi                        = syscall.NewLazySystemDLL("dwmapi")
	_DwmExtendFrameIntoClientArea = dwmapi.NewProc("DwmExtendFrameIntoClientArea")

	shell32                = syscall.NewLazySystemDLL("shell32")
	_DragQueryFileW        = shell32.NewProc("DragQueryFileW")
	_SHCreateStdEnumFmtEtc = shell32.NewProc("SHCreateStdEnumFmtEtc")
	_SHDoDragDrop          = shell32.NewProc("SHDoDragDrop")
	_GlobalSize            = kernel32.NewProc("GlobalSize")

	ole32             = syscall.NewLazySystemDLL("ole32")
	_OleInitialize    = ole32.NewProc("OleInitialize")
	_OleUninitialize  = ole32.NewProc("OleUninitialize")
	_RegisterDragDrop = ole32.NewProc("RegisterDragDrop")
	_RevokeDragDrop   = ole32.NewProc("RevokeDragDrop")
	_ReleaseStgMedium = ole32.NewProc("ReleaseStgMedium")
	_CoCreateInstance = ole32.NewProc("CoCreateInstance")
)

func OleInitialize() error {
	r, _, _ := _OleInitialize.Call(0)
	if int32(r) < 0 {
		return fmt.Errorf("OleInitialize: %#x", uint32(r))
	}
	return nil
}

func OleUninitialize() {
	_OleUninitialize.Call()
}

func registerDragDrop(hwnd syscall.Handle, target unsafe.Pointer) error {
	r, _, _ := _RegisterDragDrop.Call(uintptr(hwnd), uintptr(target))
	if int32(r) < 0 {
		return fmt.Errorf("RegisterDragDrop: %#x", uint32(r))
	}
	return nil
}

func RevokeDragDrop(hwnd syscall.Handle) error {
	r, _, _ := _RevokeDragDrop.Call(uintptr(hwnd))
	if int32(r) < 0 {
		return fmt.Errorf("RevokeDragDrop: %#x", uint32(r))
	}
	return nil
}

func newDropTargetHelper() *dropTargetHelper {
	var helper *dropTargetHelper
	r, _, _ := _CoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidDragDropHelper)),
		0,
		1,
		uintptr(unsafe.Pointer(&iidDropTargetHelper)),
		uintptr(unsafe.Pointer(&helper)),
	)
	if int32(r) < 0 {
		return nil
	}
	return helper
}

func (h *dropTargetHelper) dragEnter(hwnd syscall.Handle, data *DataObject, pt *Point, effect uint32) {
	callCOM(h.vtbl.DragEnter, uintptr(unsafe.Pointer(h)), uintptr(hwnd), uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(pt)), uintptr(effect))
}

func (h *dropTargetHelper) dragOver(pt *Point, effect uint32) {
	callCOM(h.vtbl.DragOver, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(pt)), uintptr(effect))
}

func (h *dropTargetHelper) dragLeave() {
	callCOM(h.vtbl.DragLeave, uintptr(unsafe.Pointer(h)))
}

func (h *dropTargetHelper) drop(data *DataObject, pt *Point, effect uint32) {
	callCOM(h.vtbl.Drop, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(pt)), uintptr(effect))
}

func (h *dropTargetHelper) release() {
	callCOM(h.vtbl.Release, uintptr(unsafe.Pointer(h)))
}

func ReleaseStgMedium(medium *StgMedium) {
	_ReleaseStgMedium.Call(uintptr(unsafe.Pointer(medium)))
}

//go:uintptrescapes
func callCOM(method uintptr, args ...uintptr) int32 {
	result, _, _ := stdsyscall.SyscallN(method, args...)
	return int32(result)
}

func (d *DataObject) QueryGetData(format *FormatEtc) bool {
	return callCOM(d.vtbl.QueryGetData, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(format))) == 0
}

func (d *DataObject) Formats() []uint16 {
	var enum *enumFormatEtc
	if callCOM(d.vtbl.EnumFormatEtc, uintptr(unsafe.Pointer(d)), DATADIR_GET, uintptr(unsafe.Pointer(&enum))) != 0 || enum == nil {
		return nil
	}
	defer callCOM(enum.vtbl.Release, uintptr(unsafe.Pointer(enum)))
	var formats []uint16
	var format FormatEtc
	for callCOM(enum.vtbl.Next, uintptr(unsafe.Pointer(enum)), 1, uintptr(unsafe.Pointer(&format)), 0) == 0 {
		if format.Device != nil {
			syscall.CoTaskMemFree(format.Device)
			format.Device = nil
		}
		formats = append(formats, format.Format)
	}
	return formats
}

func (d *DataObject) GetData(format *FormatEtc) (StgMedium, error) {
	var medium StgMedium
	result := callCOM(d.vtbl.GetData, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(format)), uintptr(unsafe.Pointer(&medium)))
	if result < 0 {
		return medium, fmt.Errorf("IDataObject.GetData: %#x", uint32(result))
	}
	return medium, nil
}

type comHandle uintptr

// OLE retains the address of this Go allocation, so it and its vtable stay
// pinned until the last Release. The handle keeps other Go pointers out of
// the object itself.
type comObject struct {
	_      structs.HostLayout
	vtbl   unsafe.Pointer
	handle comHandle
	refs   int32
}

type comEntry struct {
	value  any
	pin    runtime.Pinner
	onFree func()
}

var comHandles struct {
	mu      sync.Mutex
	next    comHandle
	entries map[comHandle]*comEntry
}

func newCOMObject(vtbl unsafe.Pointer, value any, onFree func()) (*comObject, func() uintptr) {
	comHandles.mu.Lock()
	defer comHandles.mu.Unlock()
	if comHandles.entries == nil {
		comHandles.entries = make(map[comHandle]*comEntry)
	}
	comHandles.next++
	handle := comHandles.next
	obj := &comObject{vtbl: vtbl, handle: handle, refs: 1}
	entry := &comEntry{
		value:  value,
		onFree: onFree,
	}
	entry.pin.Pin(obj)
	entry.pin.Pin(vtbl)
	comHandles.entries[handle] = entry
	return obj, obj.release
}

func (obj *comObject) entry() *comEntry {
	comHandles.mu.Lock()
	defer comHandles.mu.Unlock()
	return comHandles.entries[obj.handle]
}

func (obj *comObject) addRef() uintptr {
	comHandles.mu.Lock()
	defer comHandles.mu.Unlock()
	obj.refs++
	return uintptr(obj.refs)
}

func (obj *comObject) release() uintptr {
	var onFree func()
	comHandles.mu.Lock()
	obj.refs--
	refs := obj.refs
	if refs == 0 {
		entry := comHandles.entries[obj.handle]
		delete(comHandles.entries, obj.handle)
		entry.pin.Unpin()
		onFree = entry.onFree
	}
	comHandles.mu.Unlock()
	if onFree != nil {
		onFree()
	}
	return uintptr(refs)
}

func queryCOMInterface(obj *comObject, iid *syscall.GUID, out **comObject, want syscall.GUID) uintptr {
	if out == nil {
		return uintptr(syscall.E_POINTER)
	}
	*out = nil
	if *iid != iidIUnknown && *iid != want {
		return uintptr(syscall.E_NOINTERFACE)
	}
	*out = obj
	obj.addRef()
	return 0
}

var (
	dragDataOnce     sync.Once
	dragDataVtblInst dataObjectVtbl
)

func dragDataVtblAddr() unsafe.Pointer {
	dragDataOnce.Do(func() {
		check := func(obj *comObject, requested *FormatEtc) uintptr {
			if requested == nil {
				return uintptr(syscall.E_POINTER)
			}
			d := obj.entry().value.(*DragData)
			for _, format := range d.formats {
				if format.Format == requested.Format && requested.Device == nil && format.Index == requested.Index && format.Aspect == requested.Aspect && format.Tymed&requested.Tymed != 0 {
					return 0
				}
			}
			return uintptr(syscall.DV_E_FORMATETC)
		}
		get := func(obj *comObject, format *FormatEtc, medium *StgMedium) uintptr {
			if medium == nil {
				return uintptr(syscall.E_POINTER)
			}
			*medium = StgMedium{}
			if result := check(obj, format); result != 0 {
				return result
			}
			mem := obj.entry().value.(*DragData).render(format.Format)
			if mem == 0 {
				return uintptr(syscall.DV_E_FORMATETC)
			}
			*medium = StgMedium{Tymed: TYMED_HGLOBAL, Handle: mem}
			return 0
		}
		enum := func(obj *comObject, direction uintptr, out *uintptr) uintptr {
			if out == nil {
				return uintptr(syscall.E_POINTER)
			}
			*out = 0
			if direction != DATADIR_GET {
				return uintptr(syscall.E_NOTIMPL)
			}
			d := obj.entry().value.(*DragData)
			result, _, _ := _SHCreateStdEnumFmtEtc.Call(uintptr(len(d.formats)), uintptr(unsafe.Pointer(unsafe.SliceData(d.formats))), uintptr(unsafe.Pointer(out)))
			return result
		}
		unsupported := func(uintptr, uintptr, uintptr) uintptr { return uintptr(syscall.E_NOTIMPL) }
		dragDataVtblInst = dataObjectVtbl{
			QueryInterface: syscall.NewCallback(func(obj *comObject, iid *syscall.GUID, out **comObject) uintptr {
				return queryCOMInterface(obj, iid, out, iidIDataObject)
			}),
			AddRef:                syscall.NewCallback((*comObject).addRef),
			Release:               syscall.NewCallback((*comObject).release),
			GetData:               syscall.NewCallback(get),
			GetDataHere:           syscall.NewCallback(unsupported),
			QueryGetData:          syscall.NewCallback(check),
			GetCanonicalFormatEtc: syscall.NewCallback(unsupported),
			SetData: syscall.NewCallback(func(uintptr, uintptr, uintptr, uintptr) uintptr {
				return uintptr(syscall.E_NOTIMPL)
			}),
			EnumFormatEtc: syscall.NewCallback(enum),
			DAdvise: syscall.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr {
				return uintptr(syscall.OLE_E_ADVISENOTSUPPORTED)
			}),
			DUnadvise: syscall.NewCallback(func(uintptr, uintptr) uintptr {
				return uintptr(syscall.OLE_E_ADVISENOTSUPPORTED)
			}),
			EnumDAdvise: syscall.NewCallback(func(uintptr, uintptr) uintptr {
				return uintptr(syscall.OLE_E_ADVISENOTSUPPORTED)
			}),
		}
	})
	return unsafe.Pointer(&dragDataVtblInst)
}

type DragData struct {
	formats []FormatEtc
	render  func(format uint16) syscall.Handle
}

func NewDragData(formats []FormatEtc, render func(format uint16) syscall.Handle) *DragData {
	return &DragData{formats: formats, render: render}
}

func (d *DragData) DataObject() (*DataObject, func() uintptr) {
	dataObj, release := newCOMObject(dragDataVtblAddr(), d, nil)
	return (*DataObject)(unsafe.Pointer(dataObj)), release
}

func (d *DragData) SHDoDragDrop(hwnd syscall.Handle) {
	dataObj, release := d.DataObject()
	defer release()
	var effect uint32
	_SHDoDragDrop.Call(uintptr(hwnd), uintptr(unsafe.Pointer(dataObj)), 0, DROPEFFECT_COPY, uintptr(unsafe.Pointer(&effect)))
}

type dropTargetWithHelper struct {
	hwnd    syscall.Handle
	helper  *dropTargetHelper
	handler DropTargetHandler
}

var (
	dropTargetOnce     sync.Once
	dropTargetVtblInst dropTargetVtbl
)

func dropTargetVtblAddr() unsafe.Pointer {
	dropTargetOnce.Do(func() {
		var dragEnter, dragOver, drop uintptr
		if unsafe.Sizeof(uintptr(0)) == 8 {
			dragEnter = syscall.NewCallback(func(obj *comObject, data *DataObject, keys uintptr, p Point, effect *uint32) uintptr {
				return obj.entry().value.(DropTargetHandler).DragEnter(data, p, effect)
			})
			dragOver = syscall.NewCallback(func(obj *comObject, keys uintptr, p Point, effect *uint32) uintptr {
				return obj.entry().value.(DropTargetHandler).DragOver(p, effect)
			})
			drop = syscall.NewCallback(func(obj *comObject, data *DataObject, keys uintptr, p Point, effect *uint32) uintptr {
				return obj.entry().value.(DropTargetHandler).Drop(data, p, effect)
			})
		} else {
			// On 64-bit Windows, an 8-byte POINTL is packed into one argument slot,
			// whereas 32-bit Windows passes it as two 32-bit stack words.
			// syscall.NewCallback on 32-bit also rejects arguments wider than uintptr.
			dragEnter = syscall.NewCallback(func(obj *comObject, data *DataObject, keys uintptr, x, y int32, effect *uint32) uintptr {
				return obj.entry().value.(DropTargetHandler).DragEnter(data, Point{X: x, Y: y}, effect)
			})
			dragOver = syscall.NewCallback(func(obj *comObject, keys uintptr, x, y int32, effect *uint32) uintptr {
				return obj.entry().value.(DropTargetHandler).DragOver(Point{X: x, Y: y}, effect)
			})
			drop = syscall.NewCallback(func(obj *comObject, data *DataObject, keys uintptr, x, y int32, effect *uint32) uintptr {
				return obj.entry().value.(DropTargetHandler).Drop(data, Point{X: x, Y: y}, effect)
			})
		}
		dropTargetVtblInst = dropTargetVtbl{
			QueryInterface: syscall.NewCallback(func(obj *comObject, iid *syscall.GUID, out **comObject) uintptr {
				return queryCOMInterface(obj, iid, out, iidIDropTarget)
			}),
			AddRef:    syscall.NewCallback((*comObject).addRef),
			Release:   syscall.NewCallback((*comObject).release),
			DragEnter: dragEnter,
			DragOver:  dragOver,
			DragLeave: syscall.NewCallback(func(obj *comObject) uintptr {
				return obj.entry().value.(DropTargetHandler).DragLeave()
			}),
			Drop: drop,
		}
	})
	return unsafe.Pointer(&dropTargetVtblInst)
}

func (target *dropTargetWithHelper) DragEnter(data *DataObject, pt Point, effect *uint32) uintptr {
	res := target.handler.DragEnter(data, pt, effect)
	target.helper.dragEnter(target.hwnd, data, &pt, *effect)
	return res
}

func (target *dropTargetWithHelper) DragOver(pt Point, effect *uint32) uintptr {
	res := target.handler.DragOver(pt, effect)
	target.helper.dragOver(&pt, *effect)
	return res
}

func (target *dropTargetWithHelper) DragLeave() uintptr {
	target.helper.dragLeave()
	return target.handler.DragLeave()
}

func (target *dropTargetWithHelper) Drop(data *DataObject, pt Point, effect *uint32) uintptr {
	res := target.handler.Drop(data, pt, effect)
	target.helper.drop(data, &pt, *effect)
	return res
}

func RegisterDropTarget(hwnd syscall.Handle, target DropTargetHandler) error {
	var onFree func()
	if helper := newDropTargetHelper(); helper != nil {
		target = &dropTargetWithHelper{hwnd: hwnd, helper: helper, handler: target}
		onFree = helper.release
	}
	obj, release := newCOMObject(dropTargetVtblAddr(), target, onFree)
	defer release()
	return registerDragDrop(hwnd, unsafe.Pointer(obj))
}

func GlobalSize(handle syscall.Handle) uintptr {
	size, _, _ := _GlobalSize.Call(uintptr(handle))
	return size
}

func AdjustWindowRectExForDpi(r *Rect, dwStyle uint32, bMenu int, dwExStyle uint32, dpi int) {
	_AdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(r)), uintptr(dwStyle), uintptr(bMenu), uintptr(dwExStyle), uintptr(dpi))
}

func DragQueryFile(hDrop syscall.Handle, index uint32, buf []uint16) uint32 {
	r, _, _ := _DragQueryFileW.Call(
		uintptr(hDrop),
		uintptr(index),
		uintptr(unsafe.Pointer(unsafe.SliceData(buf))),
		uintptr(len(buf)),
	)
	return uint32(r)
}

func CallMsgFilter(m *Msg, nCode uintptr) bool {
	r, _, _ := _CallMsgFilter.Call(uintptr(unsafe.Pointer(m)), nCode)
	return r != 0
}

func CloseClipboard() error {
	r, _, err := _CloseClipboard.Call()
	if r == 0 {
		return fmt.Errorf("CloseClipboard: %v", err)
	}
	return nil
}

func CreateWindowEx(dwExStyle uint32, lpClassName uint16, lpWindowName string, dwStyle uint32, x, y, w, h int32, hWndParent, hMenu, hInstance syscall.Handle, lpParam uintptr) (syscall.Handle, error) {
	wname, err := syscall.UTF16PtrFromString(lpWindowName)
	if err != nil {
		return 0, fmt.Errorf("CreateWindowEx failed: %v", err)
	}
	hwnd, _, err := _CreateWindowEx.Call(
		uintptr(dwExStyle),
		uintptr(lpClassName),
		uintptr(unsafe.Pointer(wname)),
		uintptr(dwStyle),
		uintptr(x), uintptr(y),
		uintptr(w), uintptr(h),
		uintptr(hWndParent),
		uintptr(hMenu),
		uintptr(hInstance),
		uintptr(lpParam))
	if hwnd == 0 {
		return 0, fmt.Errorf("CreateWindowEx failed: %v", err)
	}
	return syscall.Handle(hwnd), nil
}

func GetPointerInfo(pointerId uint32) (PointerInfo, error) {
	var info PointerInfo
	r1, _, err := _GetPointerInfo.Call(uintptr(pointerId), uintptr(unsafe.Pointer(&info)))
	if r1 == 0 {
		return PointerInfo{}, fmt.Errorf("GetPointerInfo failed: %v", err)
	}
	return info, nil
}

func RegisterTouchWindow(hwnd syscall.Handle, flags uint32) error {
	r1, _, err := _RegisterTouchWindow.Call(uintptr(hwnd), uintptr(flags))
	if r1 == 0 {
		return fmt.Errorf("RegisterTouchWindow failed: %v", err)
	}
	return nil
}

func EnableMouseInPointer(enable uint) error {
	r1, _, err := _EnableMouseInPointer.Call(uintptr(enable))
	if r1 == 0 {
		return fmt.Errorf("EnableMouseInPointer failed: %v", err)
	}
	return nil
}

func DefWindowProc(hwnd syscall.Handle, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := _DefWindowProc.Call(uintptr(hwnd), uintptr(msg), wparam, lparam)
	return r
}

func DestroyWindow(hwnd syscall.Handle) {
	_DestroyWindow.Call(uintptr(hwnd))
}

func DispatchMessage(m *Msg) {
	_DispatchMessage.Call(uintptr(unsafe.Pointer(m)))
}

func DwmExtendFrameIntoClientArea(hwnd syscall.Handle, margins Margins) error {
	r, _, _ := _DwmExtendFrameIntoClientArea.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&margins)))
	if r != 0 {
		return fmt.Errorf("DwmExtendFrameIntoClientArea: %#x", r)
	}
	return nil
}

func EmptyClipboard() error {
	r, _, err := _EmptyClipboard.Call()
	if r == 0 {
		return fmt.Errorf("EmptyClipboard: %v", err)
	}
	return nil
}

func FindWindow(lpClassName string) (syscall.Handle, error) {
	className, err := syscall.UTF16PtrFromString(lpClassName)
	if err != nil {
		return 0, fmt.Errorf("FindWindow failed: %v", err)
	}
	hwnd, _, err := _FindWindow.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("FindWindow failed: %v", err)
	}
	return syscall.Handle(hwnd), nil
}

func GetWindowRect(hwnd syscall.Handle) Rect {
	var r Rect
	_GetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r)))
	return r
}

func GetClientRect(hwnd syscall.Handle) Rect {
	var r Rect
	_GetClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r)))
	return r
}

func GetClipboardOwner() syscall.Handle {
	owner, _, _ := _GetClipboardOwner.Call()
	return syscall.Handle(owner)
}

func GetClipboardData(format uint32) (syscall.Handle, error) {
	r, _, err := _GetClipboardData.Call(uintptr(format))
	if r == 0 {
		return 0, fmt.Errorf("GetClipboardData: %v", err)
	}
	return syscall.Handle(r), nil
}

func GetDC(hwnd syscall.Handle) (syscall.Handle, error) {
	hdc, _, err := _GetDC.Call(uintptr(hwnd))
	if hdc == 0 {
		return 0, fmt.Errorf("GetDC failed: %v", err)
	}
	return syscall.Handle(hdc), nil
}

func GetModuleHandle() (syscall.Handle, error) {
	h, _, err := _GetModuleHandleW.Call(uintptr(0))
	if h == 0 {
		return 0, fmt.Errorf("GetModuleHandleW failed: %v", err)
	}
	return syscall.Handle(h), nil
}

func getDeviceCaps(hdc syscall.Handle, index int32) int {
	c, _, _ := _GetDeviceCaps.Call(uintptr(hdc), uintptr(index))
	return int(c)
}

func getDpiForMonitor(hmonitor syscall.Handle, dpiType uint32) int {
	var dpiX, dpiY uintptr
	_GetDpiForMonitor.Call(uintptr(hmonitor), uintptr(dpiType), uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
	return int(dpiX)
}

// GetSystemDPI returns the effective DPI of the system.
func GetSystemDPI() int {
	// Check for GetDpiForMonitor, introduced in Windows 8.1.
	if _GetDpiForMonitor.Find() == nil {
		hmon := monitorFromPoint(Point{}, MONITOR_DEFAULTTOPRIMARY)
		return getDpiForMonitor(hmon, MDT_EFFECTIVE_DPI)
	} else {
		// Fall back to the physical device DPI.
		screenDC, err := GetDC(0)
		if err != nil {
			return 96
		}
		defer ReleaseDC(0, screenDC)
		return getDeviceCaps(screenDC, LOGPIXELSX)
	}
}

func GetKeyState(nVirtKey int32) int16 {
	c, _, _ := _GetKeyState.Call(uintptr(nVirtKey))
	return int16(c)
}

func GetMessage(m *Msg, hwnd syscall.Handle, wMsgFilterMin, wMsgFilterMax uint32) int32 {
	r, _, _ := _GetMessage.Call(uintptr(unsafe.Pointer(m)),
		uintptr(hwnd),
		uintptr(wMsgFilterMin),
		uintptr(wMsgFilterMax))
	return int32(r)
}

func GetMessageTime() time.Duration {
	r, _, _ := _GetMessageTime.Call()
	return time.Duration(r) * time.Millisecond
}

func GetSystemMetrics(nIndex int) int {
	r, _, _ := _GetSystemMetrics.Call(uintptr(nIndex))
	return int(r)
}

// GetWindowDPI returns the effective DPI of the window.
func GetWindowDPI(hwnd syscall.Handle) int {
	// Check for GetDpiForWindow, introduced in Windows 10.
	if _GetDpiForWindow.Find() == nil {
		dpi, _, _ := _GetDpiForWindow.Call(uintptr(hwnd))
		return int(dpi)
	} else {
		return GetSystemDPI()
	}
}

func GetWindowPlacement(hwnd syscall.Handle) WindowPlacement {
	var wp WindowPlacement
	wp.length = uint32(unsafe.Sizeof(wp))
	_GetWindowPlacement.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wp)))
	return wp
}

func GetMonitorInfo(r Rect, flags uint32) (MonitorInfo, bool) {
	monitor, _, _ := _MonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), uintptr(flags))
	if monitor == 0 {
		return MonitorInfo{}, false
	}
	var mi MonitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	_GetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&mi)))
	return mi, true
}

func GetWindowLong(hwnd syscall.Handle, index uintptr) (val uintptr) {
	if runtime.GOARCH == "386" {
		val, _, _ = _GetWindowLong32.Call(uintptr(hwnd), index)
	} else {
		val, _, _ = _GetWindowLong.Call(uintptr(hwnd), index)
	}
	return
}

func ImmAssociateContextEx(hwnd, imc syscall.Handle, flags uint32) bool {
	r, _, _ := _ImmAssociateContextEx.Call(uintptr(hwnd), uintptr(imc), uintptr(flags))
	return r != 0
}

func ImmGetContext(hwnd syscall.Handle) syscall.Handle {
	h, _, _ := _ImmGetContext.Call(uintptr(hwnd))
	return syscall.Handle(h)
}

func ImmReleaseContext(hwnd, imc syscall.Handle) {
	_ImmReleaseContext.Call(uintptr(hwnd), uintptr(imc))
}

func ImmNotifyIME(imc syscall.Handle, action, index, value int) {
	_ImmNotifyIME.Call(uintptr(imc), uintptr(action), uintptr(index), uintptr(value))
}

func ImmGetCompositionString(imc syscall.Handle, key int) string {
	size, _, _ := _ImmGetCompositionString.Call(uintptr(imc), uintptr(key), 0, 0)
	if int32(size) <= 0 {
		return ""
	}
	u16 := make([]uint16, size/unsafe.Sizeof(uint16(0)))
	_ImmGetCompositionString.Call(uintptr(imc), uintptr(key), uintptr(unsafe.Pointer(unsafe.SliceData(u16))), size)
	return string(utf16.Decode(u16))
}

func ImmGetCompositionValue(imc syscall.Handle, key int) int {
	val, _, _ := _ImmGetCompositionString.Call(uintptr(imc), uintptr(key), 0, 0)
	return int(int32(val))
}

func ImmSetCompositionWindow(imc syscall.Handle, x, y int) {
	f := CompositionForm{
		dwStyle: CFS_POINT,
		ptCurrentPos: Point{
			X: int32(x), Y: int32(y),
		},
	}
	_ImmSetCompositionWindow.Call(uintptr(imc), uintptr(unsafe.Pointer(&f)))
}

func ImmSetCandidateWindow(imc syscall.Handle, x, y int, r Rect) {
	f := CandidateForm{
		dwStyle: CFS_EXCLUDE,
		ptCurrentPos: Point{
			X: int32(x), Y: int32(y),
		},
		rcArea: r,
	}
	_ImmSetCandidateWindow.Call(uintptr(imc), uintptr(unsafe.Pointer(&f)))
}

func SetWindowLong(hwnd syscall.Handle, idx uintptr, style uintptr) {
	if runtime.GOARCH == "386" {
		_SetWindowLong32.Call(uintptr(hwnd), idx, style)
	} else {
		_SetWindowLong.Call(uintptr(hwnd), idx, style)
	}
}

func SetWindowPlacement(hwnd syscall.Handle, wp *WindowPlacement) {
	_SetWindowPlacement.Call(uintptr(hwnd), uintptr(unsafe.Pointer(wp)))
}

func SetWindowPos(hwnd, hwndInsertAfter syscall.Handle, x, y, dx, dy int32, style uintptr) {
	_SetWindowPos.Call(uintptr(hwnd), uintptr(hwndInsertAfter),
		uintptr(x), uintptr(y),
		uintptr(dx), uintptr(dy),
		style,
	)
}

func SetWindowText(hwnd syscall.Handle, title string) {
	wname, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		panic(err)
	}
	_SetWindowText.Call(uintptr(hwnd), uintptr(unsafe.Pointer(wname)))
}

func GlobalAlloc(size int) (syscall.Handle, error) {
	r, _, err := _GlobalAlloc.Call(GHND, uintptr(size))
	if r == 0 {
		return 0, fmt.Errorf("GlobalAlloc: %v", err)
	}
	return syscall.Handle(r), nil
}

func GlobalFree(h syscall.Handle) {
	_GlobalFree.Call(uintptr(h))
}

func GlobalReAlloc(handle syscall.Handle, size int) (syscall.Handle, error) {
	result, _, err := _GlobalReAlloc.Call(uintptr(handle), uintptr(size), GHND)
	if result == 0 {
		return 0, fmt.Errorf("GlobalReAlloc: %w", err)
	}
	return syscall.Handle(result), nil
}

func GlobalLock(h syscall.Handle) (unsafe.Pointer, error) {
	r, _, err := _GlobalLock.Call(uintptr(h))
	if r == 0 {
		return nil, fmt.Errorf("GlobalLock: %v", err)
	}
	return unsafe.Pointer(r), nil
}

func GlobalUnlock(h syscall.Handle) {
	_GlobalUnlock.Call(uintptr(h))
}

func KillTimer(hwnd syscall.Handle, nIDEvent uintptr) error {
	r, _, err := _KillTimer.Call(uintptr(hwnd), uintptr(nIDEvent))
	if r == 0 {
		return fmt.Errorf("KillTimer failed: %v", err)
	}
	return nil
}

func LoadCursor(curID uint16) (syscall.Handle, error) {
	h, _, err := _LoadCursor.Call(0, uintptr(curID))
	if h == 0 {
		return 0, fmt.Errorf("LoadCursorW failed: %v", err)
	}
	return syscall.Handle(h), nil
}

func LoadImage(hInst syscall.Handle, res uint32, typ uint32, cx, cy int, fuload uint32) (syscall.Handle, error) {
	h, _, err := _LoadImage.Call(uintptr(hInst), uintptr(res), uintptr(typ), uintptr(cx), uintptr(cy), uintptr(fuload))
	if h == 0 {
		return 0, fmt.Errorf("LoadImageW failed: %v", err)
	}
	return syscall.Handle(h), nil
}

func MoveWindow(hwnd syscall.Handle, x, y, width, height int32, repaint bool) {
	var paint uintptr
	if repaint {
		paint = TRUE
	}
	_MoveWindow.Call(uintptr(hwnd), uintptr(x), uintptr(y), uintptr(width), uintptr(height), paint)
}

func monitorFromPoint(pt Point, flags uint32) syscall.Handle {
	r, _, _ := _MonitorFromPoint.Call(uintptr(pt.X), uintptr(pt.Y), uintptr(flags))
	return syscall.Handle(r)
}

func MsgWaitForMultipleObjectsEx(nCount uint32, pHandles uintptr, millis, mask, flags uint32) (uint32, error) {
	r, _, err := _MsgWaitForMultipleObjectsEx.Call(uintptr(nCount), pHandles, uintptr(millis), uintptr(mask), uintptr(flags))
	res := uint32(r)
	if res == 0xFFFFFFFF {
		return 0, fmt.Errorf("MsgWaitForMultipleObjectsEx failed: %v", err)
	}
	return res, nil
}

func OpenClipboard(hwnd syscall.Handle) error {
	r, _, err := _OpenClipboard.Call(uintptr(hwnd))
	if r == 0 {
		return fmt.Errorf("OpenClipboard: %v", err)
	}
	return nil
}

func PeekMessage(m *Msg, hwnd syscall.Handle, wMsgFilterMin, wMsgFilterMax, wRemoveMsg uint32) bool {
	r, _, _ := _PeekMessage.Call(uintptr(unsafe.Pointer(m)), uintptr(hwnd), uintptr(wMsgFilterMin), uintptr(wMsgFilterMax), uintptr(wRemoveMsg))
	return r != 0
}

func PostQuitMessage(exitCode uintptr) {
	_PostQuitMessage.Call(exitCode)
}

func PostMessage(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) error {
	r, _, err := _PostMessage.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	if r == 0 {
		return fmt.Errorf("PostMessage failed: %v", err)
	}
	return nil
}

func RegisterClassEx(cls *WndClassEx) (uint16, error) {
	a, _, err := _RegisterClassExW.Call(uintptr(unsafe.Pointer(cls)))
	if a == 0 {
		return 0, fmt.Errorf("RegisterClassExW failed: %v", err)
	}
	return uint16(a), nil
}

func GetClipboardFormatName(format uint16) string {
	var name [256]uint16
	length, _, _ := _GetClipboardFormatName.Call(uintptr(format), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	return syscall.UTF16ToString(name[:length])
}

func RegisterClipboardFormat(name string) (uint32, error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, err := _RegisterClipboardFormat.Call(uintptr(unsafe.Pointer(n)))
	if r == 0 {
		return 0, fmt.Errorf("RegisterClipboardFormatW: %v", err)
	}
	return uint32(r), nil
}

func ReleaseDC(hwnd, hdc syscall.Handle) {
	_ReleaseDC.Call(uintptr(hwnd), uintptr(hdc))
}

func SendMessage(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) error {
	r, _, err := _SendMessage.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	if r == 0 {
		return fmt.Errorf("SendMessage failed: %v", err)
	}
	return nil
}

func SetForegroundWindow(hwnd syscall.Handle) {
	_SetForegroundWindow.Call(uintptr(hwnd))
}

func SetFocus(hwnd syscall.Handle) {
	_SetFocus.Call(uintptr(hwnd))
}

func SetThreadDpiAwarenessContext() {
	_SetThreadDpiAwarenessContext.Call(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)
}

func SetClipboardData(format uint32, mem syscall.Handle) error {
	if mem == 0 {
		// Delayed rendering returns NULL on success too; clear LastError
		// first so GetLastError distinguishes failure from success.
		_SetLastError.Call(0)
	}
	r, _, err := _SetClipboardData.Call(uintptr(format), uintptr(mem))
	if r == 0 && (mem != 0 || err != syscall.ERROR_SUCCESS) {
		return fmt.Errorf("SetClipboardData: %v", err)
	}
	return nil
}

func EnumClipboardFormats(format uint32) uint32 {
	r, _, _ := _EnumClipboardFormats.Call(uintptr(format))
	return uint32(r)
}

func SetCursor(h syscall.Handle) {
	_SetCursor.Call(uintptr(h))
}

func SetTimer(hwnd syscall.Handle, nIDEvent uintptr, uElapse uint32, timerProc uintptr) error {
	r, _, err := _SetTimer.Call(uintptr(hwnd), uintptr(nIDEvent), uintptr(uElapse), timerProc)
	if r == 0 {
		return fmt.Errorf("SetTimer failed: %v", err)
	}
	return nil
}

func ScreenToClient(hwnd syscall.Handle, p *Point) {
	_ScreenToClient.Call(uintptr(hwnd), uintptr(unsafe.Pointer(p)))
}

func ShowWindow(hwnd syscall.Handle, nCmdShow int32) {
	_ShowWindow.Call(uintptr(hwnd), uintptr(nCmdShow))
}

// IsIconic reports whether the window is minimized.
func IsIconic(hwnd syscall.Handle) bool {
	r, _, _ := _IsIconic.Call(uintptr(hwnd))
	return r != 0
}

func TranslateMessage(m *Msg) {
	_TranslateMessage.Call(uintptr(unsafe.Pointer(m)))
}

func UnregisterClass(cls uint16, hInst syscall.Handle) {
	_UnregisterClass.Call(uintptr(cls), uintptr(hInst))
}

func UpdateWindow(hwnd syscall.Handle) {
	_UpdateWindow.Call(uintptr(hwnd))
}

func (p WindowPlacement) Rect() Rect {
	return p.rcNormalPosition
}

func (p WindowPlacement) IsMinimized() bool {
	return p.showCmd == SW_SHOWMINIMIZED
}

func (p WindowPlacement) IsMaximized() bool {
	return p.showCmd == SW_SHOWMAXIMIZED
}

func (p *WindowPlacement) Set(Left, Top, Right, Bottom int) {
	p.rcNormalPosition.Left = int32(Left)
	p.rcNormalPosition.Top = int32(Top)
	p.rcNormalPosition.Right = int32(Right)
	p.rcNormalPosition.Bottom = int32(Bottom)
}
