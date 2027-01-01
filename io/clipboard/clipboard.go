// SPDX-License-Identifier: Unlicense OR MIT

package clipboard

import "gioui.org/io/event"

// WriteCmd copies Text or offers data on demand through Tag.
// For an on-demand copy, leave Text empty and specify Tag and Types.
// Handle [gioui.org/io/transfer.SourceEvent] with a matching
// [gioui.org/io/transfer.SourceFilter] until [gioui.org/io/transfer.CancelEvent]
// signals that the platform no longer needs the source.
type WriteCmd struct {
	Text  string
	Tag   event.Tag
	Types []string
	// Sensitive marks the offered content as a secret, such as a password. Where the
	// platform has a convention for it, the clipboard content is marked so
	// that clipboard managers and system features do not keep or show it:
	//
	//   - X11 and Wayland offer the x-kde-passwordManagerHint type with the
	//     data "secret", which KDE's Klipper honours.
	//   - macOS adds the org.nspasteboard.ConcealedType and
	//     org.nspasteboard.TransientType types of the nspasteboard.org
	//     convention.
	//   - Windows adds the registered formats
	//     ExcludeClipboardContentFromMonitorProcessing,
	//     CanIncludeInClipboardHistory (0) and CanUploadToCloudClipboard
	//     (0), which keep the content out of clipboard monitors, the
	//     clipboard history and the cloud clipboard.
	//   - Android sets the android.content.extra.IS_SENSITIVE extra of the
	//     clip, which hides the content in the clipboard preview of Android
	//     13 and later.
	//   - iOS writes the content with UIPasteboardOptionLocalOnly, which
	//     keeps it out of Universal Clipboard.
	//   - The browser's clipboard API has no such mark, so Sensitive has no
	//     effect in a browser.
	//
	// Sensitive does not clear the clipboard later; that is up to the app.
	Sensitive bool
}

// ReadCmd requests the available clipboard formats, delivered to
// Tag in a [gioui.org/io/transfer.TargetEvent].
type ReadCmd struct {
	Tag event.Tag
}

func (WriteCmd) ImplementsCommand() {}
func (ReadCmd) ImplementsCommand()  {}
