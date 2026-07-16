package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	mac "github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Create an instance of the app structure
	app := NewApp()

	// Create application with options
	err := wails.Run(&options.App{
		Title:            "octodb",
		Width:            1280,
		Height:           800,
		MinWidth:         960,
		MinHeight:        640,
		WindowStartState: options.Maximised, // 启动即最大化(填满屏幕);顶栏另有全屏切换按钮
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		// A 必须 255(0-255):原模板 A:1 几乎全透明,会让标题栏/未覆盖区域透出桌面。
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 255},
		// 显式提供 mac.Options:nil 会使 macOS 绿色全屏按钮(zoom)被禁用变灰(Wails issue #5519)。
		Mac:       &mac.Options{},
		OnStartup: app.startup,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
