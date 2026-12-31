// Lux's desktop app: the features of the lux command line in native UI.
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"

	"github.com/iawia002/lux/desktop/internal/lux"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == lux.WorkerArg {
		os.Exit(lux.RunWorker())
	}

	mygo.App.SetLanguages("zh-Hans")
	data, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	downloads, err := mygo.App.Path(mygo.PathDownloads)
	if err != nil {
		log.Fatal(err)
	}
	a := newApp(settingsPath(data), downloads, lux.Run)

	mygo.App.WhenReady(func() {
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Role: mygo.RoleEditMenu},
			{Role: mygo.RoleWindowMenu},
		}))
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "Lux",
			Width:     980,
			Height:    720,
			MinWidth:  820,
			MinHeight: 560,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
		a.confirmClose(win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// confirmClose asks before closing the window stops downloads.
func (a *app) confirmClose(win *mygo.Window) {
	confirmed, asking := false, false
	win.OnClose(func(e *mygo.CloseEvent) {
		n := a.activeTasks()
		if confirmed || n == 0 {
			return
		}
		e.PreventDefault()
		if asking {
			return
		}
		asking = true
		go func() {
			res, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:             win,
				Type:               mygo.MessageWarning,
				Message:            fmt.Sprintf("还有 %d 个任务未完成，确定退出吗？", n),
				Detail:             "已下载的部分会保留，下次下载同一视频时继续。",
				Buttons:            []string{"取消", "退出"},
				CancelButton:       0,
				DefaultButton:      0,
				DestructiveButtons: []int{1},
			})
			mygo.RunOnMain(func() {
				asking = false
				confirmed = err == nil && res.Button == 1
			})
			if err == nil && res.Button == 1 {
				mygo.App.Quit()
			}
		}()
	})
}
