package main

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/iawia002/lux/desktop/internal/lux"
)

func section(title string, fn func()) {
	ui.Column().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(s.FontWeight(s.Semibold))
		ui.Column().Style(cardStyle, s.Gap(12)).Children(fn)
	})
}

// setting lays out a control beside its name and what it does.
func setting(label, hint string, control func()) {
	ui.Row().Style(s.Gap(16)).Children(func() {
		ui.Column().Style(s.Width(220), s.NoShrink(true), s.Gap(2)).Children(func() {
			ui.Text(label)
			if hint != "" {
				ui.Text(hint).Style(mutedStyle)
			}
		})
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.End)).Children(control)
	})
}

func (a *app) toggle(label, hint string, p *bool) {
	setting(label, hint, func() { ui.Switch(bind(a, p), "").Label(label) })
}

func (a *app) input(label, hint, placeholder string, p *string) {
	setting(label, hint, func() {
		ui.TextInput(bind(a, p)).Placeholder(placeholder).Label(label).Style(s.Grow(1), s.MinWidth(0))
	})
}

func (a *app) secret(label, hint string, p *string) {
	setting(label, hint, func() {
		ui.TextInput(bind(a, p)).Password(true).Label(label).Style(s.Grow(1), s.MinWidth(0))
	})
}

func (a *app) number(label, hint string, p *int, lo, hi float64) {
	setting(label, hint, func() {
		ui.NumberInput(bindInt(a, p), lo, hi, 1).Label(label)
	})
}

func (a *app) settingsPage() {
	o := &a.settings.Options
	ui.ScrollView().Style(s.Grow(1), s.Padding(20), s.Gap(20)).Children(func() {
		ui.Row().Children(func() {
			ui.Text("设置").Style(titleStyle, s.Grow(1))
			ui.Button("恢复默认").OnClick(a.resetSettings)
		})

		section("输出", func() {
			setting("保存目录", "", func() { a.directoryField(bind(a, &o.OutputPath), "保存目录", "") })
			a.input("文件名", "留空则使用视频标题", "", &o.OutputName)
			a.number("文件名最大长度", "0 表示不限制", &o.FileNameLength, 0, 9999)
			a.toggle("B 站分集仅用分集标题", "文件名不包含播放列表标题", &o.EpisodeTitleOnly)
			ffmpeg := bind(a, &o.FFmpegDir)
			setting("ffmpeg 所在目录", "合并分段和嵌入字幕时使用", func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					a.directoryField(ffmpeg, "ffmpeg 所在目录", "自动查找")
					ui.Text(func() string {
						if path := lux.FindFFmpeg(ffmpeg.Get()); path != "" {
							return "已找到 " + path
						}
						return "未找到 ffmpeg，分段视频将无法合并"
					}).Style(mutedStyle)
				})
			})
		})

		section("下载", func() {
			a.number("同时下载的任务数", "", &a.settings.MaxTasks, 1, 10)
			a.input("默认视频流", "视频流 ID，留空则选择最大的", "如 80-7", &o.StreamFormat)
			a.toggle("多线程下载单个视频", "", &o.MultiThread)
			a.number("下载线程数", "", &o.Threads, 1, 128)
			a.number("失败重试次数", "", &o.Retry, 0, 999)
			a.number("分块大小（MB）", "0 表示不分块", &o.ChunkSizeMB, 0, 1024)
		})

		section("网络请求", func() {
			cookie := bind(a, &o.Cookie)
			setting("Cookie", "Cookie 内容，或 Cookie 文件的路径", func() {
				ui.Row().Style(s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.TextInput(cookie).Password(true).Label("Cookie").Style(s.Grow(1), s.MinWidth(0))
					ui.Button("选择文件…").OnClick(func() {
						a.choose(mygo.OpenDialogOptions{Title: "选择 Cookie 文件", ShowHiddenFiles: true}, cookie.Set)
					})
				})
			})
			a.input("User-Agent", "", "默认", &o.UserAgent)
			a.input("Referer", "", "默认", &o.Refer)
			a.input("代理", "留空则使用环境变量", "http://127.0.0.1:7890", &o.Proxy)
		})

		section("Aria2", func() {
			a.toggle("使用 Aria2 RPC 下载", "任务交给 Aria2，进度在 Aria2 中查看", &o.Aria2)
			a.input("地址", "", "localhost:6800", &o.Aria2Addr)
			setting("协议", "", func() {
				ui.Select(bind(a, &o.Aria2Method), []string{"http", "https"}).Label("Aria2 协议").Style(s.Width(120))
			})
			a.secret("Token", "", &o.Aria2Token)
		})

		section("优酷", func() {
			a.input("ccode", "", "", &o.YoukuCcode)
			a.input("ckey", "", "", &o.YoukuCkey)
			a.secret("视频密码", "", &o.YoukuPassword)
		})

		section("日志", func() {
			a.toggle("调试模式", "在日志中记录每个请求，包含 Cookie", &o.Debug)
			a.toggle("静默模式", "不记录日志", &o.Silent)
		})

		ui.Text("Lux " + orDefault(mygo.App.Version(), "开发版")).Style(mutedStyle)
	})
}

func (a *app) resetSettings() {
	c, before := ui.Current(), a.settings
	use := func(st settings) {
		a.settings = st
		a.save()
		a.revision.Update(func(n int) int { return n + 1 })
	}
	use(defaultSettings(a.downloads))
	c.ToastAction("已恢复默认设置", "撤销", func() { use(before) })
}
