package main

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/iawia002/lux/desktop/internal/lux"
	"github.com/iawia002/lux/extractors"
)

func video(title string) *lux.Item {
	return &lux.Item{Data: &extractors.Data{
		URL: "https://example.com/" + title, Site: "示例 example.com", Title: title, Type: extractors.DataTypeVideo,
		Streams: map[string]*extractors.Stream{
			"hd": {ID: "hd", Quality: "1080P", Size: 90 << 20, Ext: "mp4", Parts: []*extractors.Part{{Size: 90 << 20, Ext: "mp4"}}},
			"sd": {ID: "sd", Quality: "480P", Size: 20 << 20, Ext: "mp4", Parts: []*extractors.Part{{Size: 20 << 20, Ext: "mp4"}}},
		},
		Captions: map[string]*extractors.CaptionPart{"zh": {}},
	}}
}

// fake stands for the worker: downloads wait for release or a cancel.
type fake struct {
	mu      sync.Mutex
	jobs    []lux.Job
	release chan error
}

func (f *fake) run(ctx context.Context, job lux.Job, onEvent func(lux.Event), onLog func(string)) error {
	f.mu.Lock()
	f.jobs = append(f.jobs, job)
	f.mu.Unlock()
	if !job.Download {
		if strings.Contains(job.URL, "bad") {
			return errors.New("HTTP 404")
		}
		onEvent(lux.Event{Type: lux.EventExtracted, Items: []*lux.Item{video("first"), video("second")}})
		return nil
	}
	onLog("log line\n")
	onEvent(lux.Event{Type: lux.EventItem, Index: 1, Count: 1, Title: job.URL})
	onEvent(lux.Event{Type: lux.EventProgress, Value: 45 << 20, Total: 90 << 20})
	select {
	case err := <-f.release:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fake) downloads() []lux.Job {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.jobs), func(j lux.Job) bool { return !j.Download })
}

func setup(t *testing.T) (*app, *fake, *ui.Tester) {
	t.Helper()
	f := &fake{release: make(chan error)}
	a := newApp(filepath.Join(t.TempDir(), "settings.json"), "/downloads", f.run)
	tt := ui.NewTester(a.view, 980, 720)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes while making the view: %v", w)
		}
		tt.Close()
	})
	return a, f, tt
}

func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); {
		if time.Now().After(deadline) {
			t.Fatalf("no %s; texts %q", what, tt.Texts())
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
}

func click(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
}

// snapshot writes what the window shows when LUX_SNAPSHOTS names a directory.
func snapshot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("LUX_SNAPSHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestParseChooseAndDownload(t *testing.T) {
	a, f, tt := setup(t)
	click(t, tt, "视频链接")
	tt.Type("https://example.com/list\nhttps://example.com/bad")
	click(t, tt, "解析")
	waitFor(t, tt, "results", func() bool { return a.parsing.Peek() == "" && len(a.results.Peek()) == 3 })
	if !tt.HasText("共 3 项，已选 2 项") || !tt.HasText("解析失败：HTTP 404") {
		t.Errorf("texts %q", tt.Texts())
	}
	snapshot(t, tt, "download")

	click(t, tt, "详情")
	if !tt.HasText("ID sd") {
		t.Errorf("no streams in the details: %q", tt.Texts())
	}
	snapshot(t, tt, "detail")
	click(t, tt, "关闭")
	click(t, tt, "JSON")
	if v := a.text.Peek(); v == nil || !strings.Contains(v.text.Peek(), `"title": "second"`) {
		t.Errorf("JSON %+v", v)
	}
	click(t, tt, "关闭")

	a.results.Peek()[1].stream.Set("sd")
	click(t, tt, "选择 first")
	click(t, tt, "下载所选")
	waitFor(t, tt, "download", func() bool { return len(f.downloads()) == 1 })
	if j := f.downloads()[0]; j.Item.Data.Title != "second" || j.Options.StreamFormat != "sd" || j.Options.OutputPath != "/downloads" {
		t.Errorf("job %+v", j)
	}
	f.release <- nil
	waitFor(t, tt, "end", func() bool { return a.tasks.Peek()[0].status.Peek() == taskDone })
}

func TestQueue(t *testing.T) {
	a, f, tt := setup(t)
	a.urls.Set("https://example.com/1\nhttps://example.com/2\nhttps://example.com/3\n")
	tt.Frame()
	click(t, tt, "直接下载")
	click(t, tt, "任务")
	waitFor(t, tt, "progress", func() bool { return tt.HasText("50.0% · 45.0 MiB / 90.0 MiB") })
	if n := len(f.downloads()); n != 1 {
		t.Errorf("%d downloads at once", n)
	}
	snapshot(t, tt, "tasks")

	f.release <- errors.New("网络错误")
	waitFor(t, tt, "failure", func() bool { return tt.HasText("失败：网络错误") && len(f.downloads()) == 2 })
	click(t, tt, "全部取消")
	waitFor(t, tt, "cancel", func() bool { return a.tasks.Peek()[1].status.Peek() == taskCanceled })
	if st := a.tasks.Peek()[2].status.Peek(); st != taskCanceled || len(f.downloads()) != 2 {
		t.Errorf("queued task %v, %d downloads", st, len(f.downloads()))
	}

	click(t, tt, "重试")
	waitFor(t, tt, "retry", func() bool { return len(f.downloads()) == 3 })
	f.release <- nil
	waitFor(t, tt, "success", func() bool { return tt.HasText("已完成") })
	click(t, tt, "清除已结束")
	if n := len(a.tasks.Peek()); n != 0 {
		t.Errorf("%d tasks left", n)
	}
}

func TestSameNameNotAtOnce(t *testing.T) {
	a, f, tt := setup(t)
	a.settings.MaxTasks = 3
	a.settings.OutputName = "same"
	a.urls.Set("https://example.com/1\nhttps://example.com/2")
	a.downloadURLs()
	waitFor(t, tt, "download", func() bool { return len(f.downloads()) == 1 })
	if st := a.tasks.Peek()[1].status.Peek(); st != taskQueued {
		t.Errorf("second task %v", st)
	}
	f.release <- nil
	waitFor(t, tt, "second download", func() bool { return len(f.downloads()) == 2 })
	f.release <- nil
	waitFor(t, tt, "end", func() bool { return a.activeTasks() == 0 })
}

func TestSettingsSaved(t *testing.T) {
	a, _, tt := setup(t)
	click(t, tt, "播放列表")
	click(t, tt, "设置")
	snapshot(t, tt, "settings")
	field := func() ui.Rect {
		info, ok := tt.AccessByRole(ui.RoleTextField, "Cookie")
		if !ok {
			t.Fatal("no Cookie field")
		}
		return info.UnclippedBounds
	}
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, field().Y-300)
	tt.Advance(time.Second)
	r := field()
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Type("a=b")
	snapshot(t, tt, "settings-network")
	b := newApp(a.path, "/downloads", nil)
	if !b.settings.Playlist || b.settings.Cookie != "a=b" || b.settings.Threads != 10 {
		t.Errorf("settings %+v", b.settings)
	}
	if st, err := os.Stat(a.path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("settings file %v, %v", st, err)
	}
	a.revision.Update(func(n int) int { return n + 1 }) // back to the top
	tt.Frame()
	click(t, tt, "恢复默认")
	if a.settings != defaultSettings("/downloads") {
		t.Errorf("settings after the reset %+v", a.settings)
	}
	click(t, tt, "撤销")
	if a.settings.Cookie != "a=b" {
		t.Error("undo did not restore the settings")
	}
}

func TestImportFile(t *testing.T) {
	a, _, _ := setup(t)
	path := filepath.Join(t.TempDir(), "urls.txt")
	if err := os.WriteFile(path, []byte("https://a/1\nhttps://a/2\n\nhttps://a/4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.urls.Set("https://a/0")
	a.settings.Items = "2-4"
	if n, err := a.importFile(path); n != 2 || err != nil {
		t.Errorf("imported %d, %v", n, err)
	}
	if got := a.urls.Peek(); got != "https://a/0\nhttps://a/2\nhttps://a/4" {
		t.Errorf("urls %q", got)
	}
}
