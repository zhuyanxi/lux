package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/iawia002/lux/desktop/internal/lux"
	"github.com/iawia002/lux/extractors"
)

const (
	pageDownload = "download"
	pageTasks    = "tasks"
	pageSettings = "settings"
)

func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	downloadIcon = icon(`<path d="M12 3v12M7 10l5 5 5-5M4 20h16"/>`)
	tasksIcon    = icon(`<path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01"/>`)
	settingsIcon = icon(`<path d="M4 7h9M19 7h1M4 17h1M11 17h9"/><circle cx="16" cy="7" r="3"/><circle cx="8" cy="17" r="3"/>`)
)

var (
	windowStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	sideStyle   = s.Of(s.Width(170), s.NoShrink(true), s.Padding(12, 0), s.Background(s.Palette.Surface))
	pageStyle   = s.Of(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(20), s.Gap(12))
	titleStyle  = s.Of(s.FontSize(20), s.FontWeight(s.Bold))
	mutedStyle  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	dangerStyle = s.Of(s.FontSize(12), s.TextColor(s.Palette.Danger))
	barStyle    = s.Of(s.Gap(8), s.Wrap(true))
	cardStyle   = s.Of(s.Padding(12), s.Gap(8), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface))
	emptyStyle  = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center))
)

type pageKey struct {
	page     string
	revision int
}

func (a *app) view() {
	a.post = ui.Current().Post
	ui.Row().Style(windowStyle).Children(func() {
		ui.Sidebar(a.page, func() {
			ui.SidebarItem(pageDownload, downloadIcon, "下载")
			ui.SidebarItem(pageTasks, tasksIcon, "任务").Children(func() {
				ui.Show(func() bool { return a.activeTasks() > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(a.activeTasks()) })
				})
			})
			ui.SidebarItem(pageSettings, settingsIcon, "设置")
		}).Label("页面").Style(sideStyle)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.DynamicOn(func() pageKey { return pageKey{a.page.Get(), a.revision.Get()} }, func(k pageKey) {
				switch k.page {
				case pageTasks:
					a.tasksPage()
				case pageSettings:
					a.settingsPage()
				default:
					a.downloadPage()
				}
			})
		})
	})
	ui.DialogFor(a.text, a.textDialog)
	ui.DialogFor(a.detail, a.detailDialog)
}

// bind returns a signal editing the setting at p, which it saves.
func bind[T comparable](a *app, p *T) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	ui.Watch(sig.Get, func(v, _ T) {
		if *p != v {
			*p = v
			a.save()
		}
	})
	return sig
}

func bindInt(a *app, p *int) *ui.Signal[float64] {
	sig := ui.NewSignal(float64(*p))
	ui.Watch(sig.Get, func(v, _ float64) {
		if *p != int(v) {
			*p = int(v)
			a.save()
		}
	})
	return sig
}

// choose runs a dialog off the main thread and gives done what was chosen.
func (a *app) choose(opts mygo.OpenDialogOptions, done func(path string)) {
	c, post := ui.Current(), a.post
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		post(func() {
			if err != nil {
				c.Toast(err.Error())
			} else if len(paths) > 0 {
				done(paths[0])
			}
		})
	}()
}

func (a *app) directoryField(dir *ui.Signal[string], label, placeholder string) {
	ui.Row().Style(s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
		ui.TextInput(dir).Placeholder(placeholder).Label(label).Style(s.Grow(1), s.MinWidth(0))
		ui.Button("选择…").Label("选择" + label).OnClick(func() {
			a.choose(mygo.OpenDialogOptions{Title: label, DefaultPath: dir.Peek(), Directory: true, CreateDirectories: true}, dir.Set)
		})
	})
}

func (a *app) downloadPage() {
	c := ui.Current()
	o := &a.settings.Options
	noURLs := func() bool { return len(splitURLs(a.urls.Get())) == 0 }
	ui.Column().Style(pageStyle).Children(func() {
		ui.Text("下载视频").Style(titleStyle)
		ui.TextArea(a.urls).Placeholder("粘贴视频链接，每行一个；也支持 B 站的 av / BV / ep 号").
			OnSubmit(a.parse).Label("视频链接").Style(s.Height(84), s.NoShrink(true))

		ui.Row().Style(barStyle, s.GapX(16)).Children(func() {
			caption := bind(a, &o.Caption)
			ui.Checkbox(bind(a, &o.Playlist), "播放列表")
			ui.Checkbox(bind(a, &o.AudioOnly), "仅音频")
			ui.Checkbox(caption, "下载字幕")
			ui.Checkbox(bind(a, &o.EmbedSubtitle), "嵌入字幕").Disabled(func() bool { return !caption.Get() }).
				Tooltip("将字幕写入视频，需要 ffmpeg")
			ui.Checkbox(bind(a, &o.MultiThread), "多线程")
		})
		ui.Row().Style(barStyle).Children(func() {
			ui.Text("范围").Tooltip("用于播放列表和导入的链接文件")
			items := bind(a, &o.Items)
			given := func() bool { return items.Get() != "" }
			ui.TextInput(items).Placeholder("指定条目，如 1,5,6,8-10").Label("指定条目").Style(s.Width(200))
			ui.Text("从")
			ui.NumberInput(bindInt(a, &o.ItemStart), 1, 99999, 1).Label("起始条目").Disabled(given).Style(s.Width(130))
			ui.Text("到")
			ui.NumberInput(bindInt(a, &o.ItemEnd), 0, 99999, 1).Label("结束条目").Disabled(given).Style(s.Width(130))
			ui.Text("0 表示到最后").Style(mutedStyle)
		})
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text("保存到")
			a.directoryField(bind(a, &o.OutputPath), "保存目录", "")
			ui.TextInput(bind(a, &o.OutputName)).Placeholder("文件名（默认用标题）").Label("文件名").Style(s.Width(180))
		})

		ui.Row().Style(barStyle).Children(func() {
			ui.PrimaryButton("解析").OnClick(a.parse).Disabled(func() bool { return noURLs() || a.parsing.Get() != "" })
			ui.Button("直接下载").Tooltip("不预览，直接下载默认清晰度").Disabled(noURLs).OnClick(func() {
				c.Toast(fmt.Sprintf("已添加 %d 个任务", a.downloadURLs()))
			})
			ui.Button("导入文件…").Tooltip("从文本文件导入链接，每行一个").OnClick(func() {
				a.choose(mygo.OpenDialogOptions{Title: "导入链接文件"}, func(path string) {
					n, err := a.importFile(path)
					if err != nil {
						c.Toast(err.Error())
						return
					}
					c.Toast(fmt.Sprintf("已导入 %d 个链接", n))
				})
			})
			ui.Button("清空").Disabled(noURLs).OnClick(func() { a.urls.Set("") })
			ui.Show(func() bool { return a.parseLog.Get() != "" }, func() {
				ui.Button("解析日志").OnClick(func() { a.text.Set(&textView{"解析日志", a.parseLog}) })
			})
		})
		ui.Show(func() bool { return a.parsing.Get() != "" }, func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Spinner()
				ui.Text(func() string { return "正在解析 " + a.parsing.Get() }).Style(mutedStyle, s.SingleLine(true), s.Grow(1))
				ui.Button("停止").OnClick(func() { a.stopParsing() })
			})
		})
		ui.Divider()
		a.resultList()
	})
}

func (a *app) resultList() {
	c := ui.Current()
	ui.Show(func() bool { return len(a.results.Get()) == 0 }, func() {
		ui.Column().Style(emptyStyle).Children(func() {
			ui.Text("解析后可在这里选择清晰度并下载").Style(mutedStyle)
		})
	}, func() {
		ui.Row().Style(barStyle).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("共 %d 项，已选 %d 项", len(a.results.Get()), len(a.selectedResults()))
			}).Style(s.Grow(1))
			all := func() bool {
				return !slices.ContainsFunc(a.results.Get(), func(r *result) bool {
					return r.item.Error == "" && !r.selected.Get()
				})
			}
			ui.Button(func() string {
				if all() {
					return "取消全选"
				}
				return "全选"
			}).OnClick(func() {
				on := !all()
				for _, r := range a.results.Peek() {
					r.selected.Set(on && r.item.Error == "")
				}
			})
			ui.Button("JSON").Tooltip("查看解析出的 JSON 数据").OnClick(func() {
				var items []*lux.Item
				for _, r := range a.results.Peek() {
					items = append(items, r.item)
				}
				text, err := lux.JSON(items)
				if err != nil {
					c.Toast(err.Error())
					return
				}
				a.text.Set(&textView{"JSON 数据", ui.NewSignal(text)})
			})
			ui.PrimaryButton("下载所选").Disabled(func() bool { return len(a.selectedResults()) == 0 }).OnClick(func() {
				chosen := a.selectedResults()
				a.downloadResults(chosen)
				c.Toast(fmt.Sprintf("已添加 %d 个任务", len(chosen)))
			})
		})
		ui.List(a.results, func(r *result) int { return r.id }, func(r *result, _ ui.ListRow) {
			a.resultRow(r)
		}).Label("解析结果").Style(s.Grow(1), s.MinHeight(0))
	})
}

func (a *app) resultRow(r *result) {
	c := ui.Current()
	d := r.item.Data
	ui.Column().Style(s.Padding(0, 0, 8, 0)).Children(func() {
		ui.Row().Style(cardStyle).Children(func() {
			if r.item.Error != "" {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(orDefault(d.Title, d.URL)).Style(s.SingleLine(true))
					ui.Text("解析失败："+r.item.Error).Style(dangerStyle, s.MaxLines(4)).Selectable()
				})
				return
			}
			ui.Checkbox(r.selected, "").Label("选择 " + d.Title)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(d.Title).Style(s.SingleLine(true), s.FontWeight(s.Medium)).TooltipTruncated()
				ui.Text(describe(r.item)).Style(mutedStyle, s.SingleLine(true))
			})
			var ids []string
			for _, st := range r.item.Streams() {
				ids = append(ids, st.ID)
			}
			ui.SelectNamed(r.stream, ids, func(id string) string { return streamName(d.Streams[id]) }).
				Label("清晰度").Style(s.Width(230), s.NoShrink(true))
			ui.Button("详情").Style(s.NoShrink(true)).OnClick(func() { a.detail.Set(r) })
			ui.Button("下载").Label("下载 " + d.Title).Style(s.NoShrink(true)).OnClick(func() {
				a.downloadResults([]*result{r})
				c.Toast("已添加 1 个任务")
			})
		})
	})
}

func describe(it *lux.Item) string {
	parts := []string{it.Data.Site, typeName(it.Data.Type)}
	if names := it.CaptionNames(); len(names) > 0 {
		parts = append(parts, "字幕 "+strings.Join(names, "、"))
	}
	return strings.Join(parts, " · ")
}

func typeName(t extractors.DataType) string {
	switch t {
	case extractors.DataTypeVideo:
		return "视频"
	case extractors.DataTypeImage:
		return "图片"
	case extractors.DataTypeAudio:
		return "音频"
	}
	return string(t)
}

func streamName(st *extractors.Stream) string {
	if st == nil {
		return ""
	}
	return fmt.Sprintf("%s · %s", orDefault(st.Quality, st.ID), formatSize(st.Size))
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func formatSize(n int64) string {
	switch {
	case n <= 0:
		return "未知大小"
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
}

func (a *app) detailDialog(r *result, panel ui.Element) {
	d := r.item.Data
	panel.Label("视频详情").Style(s.Width(620))
	ui.Text(d.Title).Style(s.FontSize(16), s.FontWeight(s.Bold)).Selectable()
	ui.Text(describe(r.item)).Style(mutedStyle)
	ui.Text(d.URL).Style(mutedStyle, s.MaxLines(2)).Selectable()
	ui.ScrollView().Style(s.MaxHeight(360), s.Gap(8)).Children(func() {
		for _, st := range r.item.Streams() {
			ui.Column().Style(cardStyle, s.Gap(4)).Children(func() {
				ui.Text(streamName(st)).Style(s.FontWeight(s.Medium))
				ui.Text(fmt.Sprintf("ID %s · 格式 %s · %d 个分段 · %d 字节", st.ID, orDefault(st.Ext, "—"), len(st.Parts), st.Size)).
					Style(mutedStyle).Selectable()
			})
		}
	})
	ui.Row().Style(s.Justify(s.End)).Children(func() {
		ui.Button("关闭").OnClick(func() { a.detail.Set(nil) })
	})
}

func (a *app) textDialog(v *textView, panel ui.Element) {
	c := ui.Current()
	panel.Label(v.title).Style(s.Width(720))
	ui.Text(v.title).Style(s.FontSize(16), s.FontWeight(s.Bold))
	ui.TextArea(v.text).ReadOnly(true).Label(v.title+"内容").Style(s.Height(380), s.Font("monospace"), s.FontSize(12))
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		ui.Button("复制").OnClick(func() {
			c.WriteClipboard(v.text.Peek())
			c.Toast("已复制")
		})
		ui.Button("导出…").OnClick(func() {
			text, post := v.text.Peek(), a.post
			go func() {
				path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "导出", DefaultPath: exportName(v.title)})
				if err == nil && path != "" {
					err = os.WriteFile(path, []byte(text), 0o600)
				}
				post(func() {
					if err != nil {
						c.Toast(err.Error())
					} else if path != "" {
						c.Toast("已导出")
					}
				})
			}()
		})
		ui.PrimaryButton("关闭").OnClick(func() { a.text.Set(nil) })
	})
}

func exportName(title string) string {
	if strings.HasPrefix(title, "JSON") {
		return "lux.json"
	}
	return "lux.log"
}
