// dragcheck runs the real Vue file panel and terminal in a native Wails window,
// but replaces SSH writes with an on-screen recorder. It never loads user data.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"hexshell/internal/desktop"
)

func main() {
	ui := flag.String("ui", "build/bin/dragcheck-ui", "compiled fixture directory")
	block := flag.Bool("block-webview-drop", false, "reproduce the previous broken configuration")
	flag.Parse()
	drag := desktop.DragAndDrop()
	if *block {
		drag.DisableWebViewDrop = true
	}
	if err := wails.Run(&options.App{
		Title: "HexShell Drag Check (no SSH)", Width: 1100, Height: 780,
		AssetServer: &assetserver.Options{Assets: os.DirFS(*ui)},
		DragAndDrop: drag,
	}); err != nil {
		log.Fatal(err)
	}
}
