package desktop

import "testing"

func TestNativeUploadsAndInternalDropsCoexist(t *testing.T) {
	config := DragAndDrop()
	if !config.EnableFileDrop || config.DisableWebViewDrop {
		t.Fatal("native uploads and internal WebView drops must both remain enabled")
	}
}
