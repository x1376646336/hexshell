package main

import (
	"embed"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func newApplicationMenu(app *App) *menu.Menu {
	shortcut := func(label string, accelerator *keys.Accelerator, action string) *menu.MenuItem {
		item := menu.Text(label, accelerator, func(_ *menu.CallbackData) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, "app:shortcut", action)
			}
		})
		app.nativeShortcutAccelerators[item] = accelerator
		return item
	}

	tabsMenu := menu.NewMenu()
	tabsMenu.Append(shortcut("新建标签", keys.CmdOrCtrl("t"), "new-tab"))
	tabsMenu.Append(shortcut("关闭当前标签或分屏", keys.CmdOrCtrl("w"), "close-current"))
	tabsMenu.AddSeparator()
	tabsMenu.Append(shortcut("上一个标签", keys.Combo("[", keys.CmdOrCtrlKey, keys.ShiftKey), "previous-tab"))
	tabsMenu.Append(shortcut("下一个标签", keys.Combo("]", keys.CmdOrCtrlKey, keys.ShiftKey), "next-tab"))
	tabNumbers := tabsMenu.AddSubmenu("切换到标签")
	for i := 1; i <= 9; i++ {
		tabNumbers.Append(shortcut("标签 "+string(rune('0'+i)), keys.CmdOrCtrl(string(rune('0'+i))), "tab-"+string(rune('0'+i))))
	}
	tabsMenu.AddSeparator()
	tabsMenu.Append(shortcut("设置", keys.CmdOrCtrl(","), "settings"))

	terminalMenu := menu.NewMenu()
	terminalMenu.Append(shortcut("搜索终端内容", keys.CmdOrCtrl("f"), "search"))
	terminalMenu.Append(shortcut("清除本地回滚", keys.CmdOrCtrl("k"), "clear"))
	terminalMenu.AddSeparator()
	terminalMenu.Append(shortcut("垂直分屏", keys.CmdOrCtrl("d"), "split-vertical"))
	terminalMenu.Append(shortcut("水平分屏", keys.Combo("d", keys.CmdOrCtrlKey, keys.ShiftKey), "split-horizontal"))

	viewMenu := menu.NewMenu()
	viewMenu.Append(shortcut("放大终端字体", keys.CmdOrCtrl("+"), "font-increase"))
	viewMenu.Append(shortcut("缩小终端字体", keys.CmdOrCtrl("-"), "font-decrease"))
	viewMenu.Append(shortcut("恢复终端字体", keys.CmdOrCtrl("0"), "font-reset"))

	return menu.NewMenuFromItems(
		menu.AppMenu(),
		menu.SubMenu("标签", tabsMenu),
		menu.SubMenu("终端", terminalMenu),
		menu.SubMenu("显示", viewMenu),
		menu.EditMenu(),
		menu.WindowMenu(),
	)
}

func main() {
	app := NewApp()
	app.handleExternalArgs(os.Args[1:], "", "命令行")

	err := wails.Run(&options.App{
		Title:     "HexShell — SSH 终端",
		Width:     1440,
		Height:    900,
		MinWidth:  1024,
		MinHeight: 640,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 18, G: 20, B: 24, A: 1},
		Menu:             newApplicationMenu(app),
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "com.hexshell.desktop",
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				app.handleExternalArgs(data.Args, data.WorkingDirectory, "本地兼容适配器")
			},
		},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: mac.DefaultAppearance,
			About: &mac.AboutInfo{
				Title:   "关于 HexShell",
				Message: "HexShell 0.2.0\nmacOS 本地 SSH 客户端",
			},
			OnUrlOpen: func(rawURL string) {
				app.handleExternalURL(rawURL, "URL 协议")
			},
		},
		DragAndDrop: &options.DragAndDrop{
			// WKWebView never exposes local file paths to JavaScript, so dropping
			// files onto the window has to be handled natively by Wails; the
			// frontend receives real paths through runtime.OnFileDrop.
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
