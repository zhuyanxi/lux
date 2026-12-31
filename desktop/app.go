package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/iawia002/lux/desktop/internal/lux"
	"github.com/iawia002/lux/extractors"
	"github.com/iawia002/lux/utils"
)

const maxLog = 64 << 10

// settings are kept between runs.
type settings struct {
	lux.Options
	MaxTasks int `json:"maxTasks"`
}

// result is a video found by parsing, and what the user chose of it.
type result struct {
	id       int
	item     *lux.Item
	selected *ui.Signal[bool]
	stream   *ui.Signal[string]
}

type taskStatus int

const (
	taskQueued taskStatus = iota
	taskRunning
	taskDone
	taskFailed
	taskCanceled
)

type progress struct {
	index, count int
	value, total int64
	speed        float64 // bytes per second
	finished     bool
}

type task struct {
	id       int
	job      lux.Job
	title    *ui.Signal[string]
	status   *ui.Signal[taskStatus]
	progress *ui.Signal[progress]
	err      *ui.Signal[string]
	file     *ui.Signal[string]
	log      *ui.Signal[string]
	cancel   context.CancelFunc

	sampleAt    time.Time
	sampleValue int64
}

// textView is a text shown in a dialog.
type textView struct {
	title string
	text  *ui.Signal[string]
}

type runFunc func(ctx context.Context, job lux.Job, onEvent func(lux.Event), onLog func(string)) error

type app struct {
	settings  settings
	path      string // of the settings, "" to not save them
	downloads string // the default output directory
	run       runFunc
	post      func(func())

	page     *ui.Signal[string]
	revision *ui.Signal[int] // changes to make the page anew
	urls     *ui.Signal[string]
	parsing  *ui.Signal[string] // progress of the parsing, "" while there is none
	parseLog *ui.Signal[string]
	results  *ui.Signal[[]*result]
	tasks    *ui.Signal[[]*task]
	text     *ui.Signal[*textView]
	detail   *ui.Signal[*result]

	stopParsing context.CancelFunc
	nextID      int
}

func newApp(path, downloads string, run runFunc) *app {
	a := &app{
		path:      path,
		downloads: downloads,
		run:       run,
		page:      ui.NewSignal(pageDownload),
		revision:  ui.NewSignal(0),
		urls:      ui.NewSignal(""),
		parsing:   ui.NewSignal(""),
		parseLog:  ui.NewSignal(""),
		results:   ui.NewSignalFunc([]*result(nil), nil),
		tasks:     ui.NewSignalFunc([]*task(nil), nil),
		text:      ui.NewSignal[*textView](nil),
		detail:    ui.NewSignal[*result](nil),
	}
	a.settings = defaultSettings(downloads)
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &a.settings) != nil {
			a.settings = defaultSettings(downloads)
		}
	}
	if a.settings.OutputPath == "" {
		a.settings.OutputPath = downloads
	}
	return a
}

func defaultSettings(downloads string) settings {
	st := settings{Options: lux.DefaultOptions(), MaxTasks: 1}
	st.OutputPath = downloads
	return st
}

func (a *app) save() {
	if a.path == "" {
		return
	}
	b, err := json.MarshalIndent(a.settings, "", "  ")
	if err != nil {
		return
	}
	// Holds cookies and passwords.
	tmp := a.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, a.path) // nolint
	}
}

func (a *app) id() int {
	a.nextID++
	return a.nextID
}

func splitURLs(text string) []string {
	var urls []string
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(urls, line) {
			urls = append(urls, line)
		}
	}
	return urls
}

// importFile adds the URLs of a file, those the range of items chooses.
func (a *app) importFile(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close() // nolint
	o := a.settings.Options
	urls := splitURLs(strings.Join(utils.ParseInputFile(f, o.Items, o.ItemStart, o.ItemEnd), "\n"))
	all := splitURLs(a.urls.Peek() + "\n" + strings.Join(urls, "\n"))
	a.urls.Set(strings.Join(all, "\n"))
	return len(urls), nil
}

func appendLog(log *ui.Signal[string], text string) {
	text = log.Peek() + text
	if len(text) > maxLog {
		text = strings.ToValidUTF8(text[len(text)-maxLog:], "")
	}
	log.Set(text)
}

// parse extracts the URLs one after the other, replacing the results.
func (a *app) parse() {
	urls := splitURLs(a.urls.Peek())
	if len(urls) == 0 || a.parsing.Peek() != "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.stopParsing = cancel
	a.results.Set(nil)
	a.parseLog.Set("")
	a.parsing.Set(urls[0])
	opts, post := a.settings.Options, a.post
	go func() {
		defer cancel()
		for _, u := range urls {
			post(func() { a.parsing.Set(u) })
			err := a.run(ctx, lux.Job{URL: u, Options: opts}, func(e lux.Event) {
				if e.Type == lux.EventExtracted {
					post(func() { a.addResults(e.Items, opts.StreamFormat) })
				}
			}, func(s string) {
				post(func() { appendLog(a.parseLog, s) })
			})
			if ctx.Err() != nil {
				break
			}
			if err != nil {
				failed := &lux.Item{Data: extractors.EmptyData(u, nil), Error: err.Error()}
				post(func() { a.addResults([]*lux.Item{failed}, "") })
			}
		}
		post(func() { a.parsing.Set("") })
	}()
}

func (a *app) addResults(items []*lux.Item, streamFormat string) {
	results := slices.Clone(a.results.Peek())
	for _, it := range items {
		streams := it.Streams()
		if it.Error == "" && len(streams) == 0 {
			it.Error = "没有可下载的视频流"
		}
		stream := ""
		if len(streams) > 0 {
			stream = streams[0].ID
		}
		if it.Data.Streams[streamFormat] != nil {
			stream = streamFormat
		}
		results = append(results, &result{
			id:       a.id(),
			item:     it,
			selected: ui.NewSignal(it.Error == ""),
			stream:   ui.NewSignal(stream),
		})
	}
	a.results.Set(results)
}

// selectedResults returns the results to download, following the choice.
func (a *app) selectedResults() []*result {
	var out []*result
	for _, r := range a.results.Get() {
		if r.selected.Get() && r.item.Error == "" {
			out = append(out, r)
		}
	}
	return out
}

func (a *app) downloadResults(results []*result) {
	for _, r := range results {
		o := a.settings.Options
		o.StreamFormat = r.stream.Peek()
		a.addTask(lux.Job{Download: true, URL: r.item.Data.URL, Item: r.item, Options: o}, r.item.Data.Title)
	}
	a.schedule()
}

// downloadURLs downloads the URLs without showing what they hold first.
func (a *app) downloadURLs() int {
	urls := splitURLs(a.urls.Peek())
	for _, u := range urls {
		a.addTask(lux.Job{Download: true, URL: u, Options: a.settings.Options}, u)
	}
	a.schedule()
	return len(urls)
}

func (a *app) addTask(job lux.Job, title string) {
	a.tasks.Set(append(slices.Clone(a.tasks.Peek()), &task{
		id:       a.id(),
		job:      job,
		title:    ui.NewSignal(title),
		status:   ui.NewSignal(taskQueued),
		progress: ui.NewSignal(progress{}),
		err:      ui.NewSignal(""),
		file:     ui.NewSignal(""),
		log:      ui.NewSignal(""),
	}))
}

// sameFile reports whether two tasks may write to the same file.
func sameFile(x, y *task) bool {
	name := func(t *task) string {
		if t.job.Options.OutputName != "" {
			return t.job.Options.OutputName
		}
		return t.title.Peek()
	}
	return x.job.Options.OutputPath == y.job.Options.OutputPath && name(x) == name(y)
}

func (a *app) schedule() {
	var running []*task
	for _, t := range a.tasks.Peek() {
		if t.status.Peek() == taskRunning {
			running = append(running, t)
		}
	}
	for _, t := range a.tasks.Peek() {
		if len(running) >= a.settings.MaxTasks {
			return
		}
		if t.status.Peek() != taskQueued || slices.ContainsFunc(running, func(r *task) bool { return sameFile(r, t) }) {
			continue
		}
		a.start(t)
		running = append(running, t)
	}
}

func (a *app) start(t *task) {
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.sampleAt = time.Time{}
	t.progress.Set(progress{})
	t.err.Set("")
	t.file.Set("")
	t.log.Set("")
	t.status.Set(taskRunning)
	job, post := t.job, a.post
	go func() {
		defer cancel()
		err := a.run(ctx, job, func(e lux.Event) {
			now := time.Now()
			post(func() { t.apply(e, now) })
		}, func(s string) {
			post(func() { appendLog(t.log, s) })
		})
		post(func() {
			switch {
			case err == nil:
				t.status.Set(taskDone)
			case errors.Is(err, context.Canceled):
				t.status.Set(taskCanceled)
			default:
				t.err.Set(err.Error())
				t.status.Set(taskFailed)
			}
			a.schedule()
		})
	}()
}

func (t *task) apply(e lux.Event, now time.Time) {
	switch e.Type {
	case lux.EventItem:
		if e.Title != "" {
			t.title.Set(e.Title)
		}
		t.sampleAt = time.Time{}
		t.progress.Set(progress{index: e.Index, count: e.Count})
	case lux.EventProgress:
		p := t.progress.Peek()
		p.value, p.total, p.finished = e.Value, e.Total, e.Finished
		if t.sampleAt.IsZero() {
			t.sampleAt, t.sampleValue = now, e.Value
		} else if d := now.Sub(t.sampleAt).Seconds(); d >= 0.5 {
			speed := float64(e.Value-t.sampleValue) / d
			if p.speed > 0 {
				speed = 0.6*p.speed + 0.4*speed
			}
			p.speed = speed
			t.sampleAt, t.sampleValue = now, e.Value
		}
		t.progress.Set(p)
	case lux.EventFile:
		t.file.Set(e.File)
	}
}

func (a *app) cancelTask(t *task) {
	switch t.status.Peek() {
	case taskQueued:
		t.status.Set(taskCanceled)
	case taskRunning:
		t.cancel()
	}
}

func (a *app) retryTask(t *task) {
	t.status.Set(taskQueued)
	a.schedule()
}

func (a *app) removeTasks(remove func(*task) bool) {
	a.tasks.Set(slices.DeleteFunc(slices.Clone(a.tasks.Peek()), remove))
}

// ended reports whether t is neither running nor waiting, following it.
func (t *task) ended() bool {
	st := t.status.Get()
	return st != taskQueued && st != taskRunning
}

// activeTasks counts the tasks running or waiting, following them.
func (a *app) activeTasks() int {
	n := 0
	for _, t := range a.tasks.Get() {
		if !t.ended() {
			n++
		}
	}
	return n
}

func settingsPath(dir string) string { return filepath.Join(dir, "settings.json") }
