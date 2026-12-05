package desktop

import "github.com/wailsapp/wails/v2/pkg/options"

// DragAndDrop keeps native local-file uploads and WebKit's internal text drops
// enabled together. Disabling WebViewDrop on macOS swallows the DOM drop event,
// including remote SFTP path drags that contain no local file URLs.
func DragAndDrop() *options.DragAndDrop {
	return &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: false}
}
