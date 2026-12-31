package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) tasksPage() {
	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(barStyle).Children(func() {
			ui.Text("任务").Style(titleStyle, s.Grow(1))
			ui.Button("全部取消").Disabled(func() bool { return a.activeTasks() == 0 }).OnClick(func() {
				// Queued tasks first, so that none starts as another stops.
				for _, st := range []taskStatus{taskQueued, taskRunning} {
					for _, t := range a.tasks.Peek() {
						if t.status.Peek() == st {
							a.cancelTask(t)
						}
					}
				}
			})
			ui.Button("清除已结束").Disabled(func() bool { return a.activeTasks() == len(a.tasks.Get()) }).
				OnClick(func() { a.removeTasks((*task).ended) })
		})
		ui.Show(func() bool { return len(a.tasks.Get()) == 0 }, func() {
			ui.Column().Style(emptyStyle).Children(func() {
				ui.Text("还没有下载任务").Style(mutedStyle)
			})
		}, func() {
			ui.List(a.tasks, func(t *task) int { return t.id }, func(t *task, _ ui.ListRow) {
				a.taskRow(t)
			}).Label("任务列表").Style(s.Grow(1), s.MinHeight(0))
		})
	})
}

func (a *app) taskRow(t *task) {
	c := ui.Current()
	ui.Column().Style(s.Padding(0, 0, 8, 0)).Children(func() {
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(t.title).Style(s.Grow(1), s.SingleLine(true), s.FontWeight(s.Medium)).TooltipTruncated()
				ui.Show(func() bool { return t.log.Get() != "" }, func() {
					ui.Button("日志").OnClick(func() { a.text.Set(&textView{"任务日志", t.log}) })
				})
				ui.Show(func() bool { return t.status.Get() == taskDone && !t.job.Options.Aria2 }, func() {
					ui.Button("打开位置").OnClick(func() {
						file, dir, post := t.file.Peek(), t.job.Options.OutputPath, a.post
						go func() {
							var err error
							if file != "" {
								err = mygo.Shell.RevealItem(file)
							} else {
								err = mygo.Shell.OpenPath(dir)
							}
							if err != nil {
								post(func() { c.Toast(err.Error()) })
							}
						}()
					})
				})
				ui.Show(t.ended, func() {
					ui.Show(func() bool { return t.status.Get() != taskDone }, func() {
						ui.Button("重试").OnClick(func() { a.retryTask(t) })
					})
					ui.Button("移除").OnClick(func() { a.removeTasks(func(x *task) bool { return x == t }) })
				}, func() {
					ui.Button("取消").OnClick(func() { a.cancelTask(t) })
				})
			})
			ui.ProgressBar(t.fraction).Label("下载进度")
			ui.Text(t.describe).Style(mutedStyle, s.MaxLines(4), s.When(func() bool { return t.status.Get() == taskFailed }, dangerStyle)).Selectable()
		})
	})
}

func (t *task) fraction() float64 {
	switch t.status.Get() {
	case taskQueued:
		return 0
	case taskDone:
		return 1
	}
	p := t.progress.Get()
	if p.total > 0 && !(p.finished && t.status.Get() == taskRunning) {
		return float64(p.value) / float64(p.total)
	}
	if t.status.Get() == taskRunning {
		return -1
	}
	return 0
}

func (t *task) describe() string {
	switch t.status.Get() {
	case taskQueued:
		return "等待中"
	case taskDone:
		if t.job.Options.Aria2 {
			return "已发送到 Aria2"
		}
		return "已完成"
	case taskFailed:
		return "失败：" + t.err.Get()
	case taskCanceled:
		return "已取消，重试可继续下载"
	}
	p := t.progress.Get()
	if p.count == 0 {
		return "准备中…"
	}
	prefix := ""
	if p.count > 1 {
		prefix = fmt.Sprintf("%d/%d · ", p.index, p.count)
	}
	switch {
	case p.finished:
		return prefix + "正在合并处理…"
	case p.total <= 0 && p.value == 0:
		return prefix + "准备下载…"
	case p.total <= 0:
		return prefix + "已下载 " + formatSize(p.value)
	}
	text := fmt.Sprintf("%s%.1f%% · %s / %s", prefix, 100*float64(p.value)/float64(p.total), formatSize(max(p.value, 1)), formatSize(p.total))
	if p.speed > 0 {
		left := time.Duration(float64(p.total-p.value) / p.speed * float64(time.Second))
		text += fmt.Sprintf(" · %s/s · 剩余 %s", formatSize(int64(p.speed)), max(left, 0).Round(time.Second))
	}
	return text
}
