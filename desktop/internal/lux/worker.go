package lux

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/cheggaaa/pb/v3"
	"github.com/fatih/color"

	_ "github.com/iawia002/lux/app" // registers every extractor
	"github.com/iawia002/lux/downloader"
	"github.com/iawia002/lux/extractors"
	"github.com/iawia002/lux/request"
	"github.com/iawia002/lux/utils"
)

// WorkerArg is the argument that makes the executable run as a worker.
const WorkerArg = "--lux-worker"

type worker struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (w *worker) emit(e Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.enc.Encode(e) // nolint
}

// RunWorker runs the job read from standard input, writing events to standard
// output and lux's own output to standard error. It returns the exit code.
func RunWorker() (code int) {
	w := &worker{enc: json.NewEncoder(os.Stdout)}
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stdout, "panic: %v\n%s", r, debug.Stack())
			w.emit(Event{Type: EventError, Message: fmt.Sprintf("解析器内部错误：%v", r)})
			code = 1
		}
	}()

	dec := json.NewDecoder(os.Stdin)
	var job Job
	if err := dec.Decode(&job); err != nil {
		w.emit(Event{Type: EventError, Message: err.Error()})
		return 1
	}
	// Standard input closes when the app goes away.
	go func() {
		io.Copy(io.Discard, os.Stdin) // nolint
		exitTree()
	}()

	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		w.emit(Event{Type: EventError, Message: err.Error()})
		return 1
	}
	// pb draws its bar on os.Stderr, which the events replace.
	os.Stdout, os.Stderr = os.Stderr, null
	if job.Options.Silent {
		os.Stdout = null
	}
	color.Output, color.NoColor = os.Stdout, true
	w.reportProgress()

	if err := w.run(job); err != nil {
		fmt.Printf("%+v\n", err)
		w.emit(Event{Type: EventError, Message: err.Error()})
		return 1
	}
	w.emit(Event{Type: EventDone})
	return 0
}

// reportProgress replaces the elements lux's progress bar is drawn with.
func (w *worker) reportProgress() {
	none := pb.ElementFunc(func(*pb.State, ...string) string { return "" })
	for _, name := range []string{"bar", "speed", "percent", "rtime"} {
		pb.RegisterElement(name, none, false)
	}
	pb.RegisterElement("counters", pb.ElementFunc(func(s *pb.State, _ ...string) string {
		w.emit(Event{Type: EventProgress, Value: s.Value(), Total: s.Total(), Finished: s.IsFinished()})
		return ""
	}), false)
}

func (w *worker) run(job Job) error {
	o := job.Options
	cookie, err := readCookie(o.Cookie)
	if err != nil {
		return err
	}
	o.Cookie = cookie
	request.SetOptions(request.Options{
		RetryTimes: o.Retry,
		Cookie:     o.Cookie,
		UserAgent:  o.UserAgent,
		Refer:      o.Refer,
		Debug:      o.Debug,
		Silent:     o.Silent,
	})

	if job.Item != nil {
		return w.download([]*extractors.Data{job.Item.restore()}, o)
	}
	data, err := extractors.Extract(job.URL, extractors.Options{
		Playlist:         o.Playlist,
		Items:            o.Items,
		ItemStart:        o.ItemStart,
		ItemEnd:          o.ItemEnd,
		ThreadNumber:     o.Threads,
		EpisodeTitleOnly: o.EpisodeTitleOnly,
		Cookie:           o.Cookie,
		YoukuCcode:       o.YoukuCcode,
		YoukuCkey:        o.YoukuCkey,
		YoukuPassword:    o.YoukuPassword,
	})
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("没有解析到任何内容")
	}
	if job.Download {
		return w.download(data, o)
	}
	items := make([]*Item, len(data))
	for i, d := range data {
		items[i] = newItem(d, o)
	}
	w.emit(Event{Type: EventExtracted, Items: items})
	return nil
}

// readCookie returns the cookie, reading it when it is a file's path.
func readCookie(cookie string) (string, error) {
	if cookie == "" {
		return "", nil
	}
	if _, err := os.Stat(cookie); err != nil {
		return cookie, nil
	}
	b, err := os.ReadFile(cookie)
	return strings.TrimSpace(string(b)), err
}

func newItem(d *extractors.Data, o Options) *Item {
	it := &Item{Data: d}
	if d.Err != nil {
		it.Error = d.Err.Error()
		d.Err = nil
	}
	for name, c := range d.Captions {
		if c == nil || c.Transform == nil {
			continue
		}
		refer := o.Refer
		if refer == "" {
			refer = c.URL
		}
		body, err := request.GetByte(c.URL, refer, nil)
		if err == nil {
			body, err = c.Transform(body)
		}
		if err != nil {
			fmt.Printf("caption %s: %v\n", name, err)
			delete(d.Captions, name)
			continue
		}
		if it.Captions == nil {
			it.Captions = map[string][]byte{}
		}
		it.Captions[name] = body
	}
	return it
}

func (it *Item) restore() *extractors.Data {
	for name, body := range it.Captions {
		if c := it.Data.Captions[name]; c != nil {
			c.Transform = func([]byte) ([]byte, error) { return body, nil }
		}
	}
	return it.Data
}

func (w *worker) download(data []*extractors.Data, o Options) error {
	if err := os.MkdirAll(o.OutputPath, 0o755); err != nil {
		return err
	}
	var errs []error
	for i, d := range data {
		w.emit(Event{Type: EventItem, Index: i + 1, Count: len(data), Title: d.Title})
		if d.Err != nil {
			errs = append(errs, d.Err)
			continue
		}
		dl := downloader.New(downloader.Options{
			Stream:         o.StreamFormat,
			AudioOnly:      o.AudioOnly,
			Refer:          o.Refer,
			OutputPath:     o.OutputPath,
			OutputName:     o.OutputName,
			FileNameLength: o.FileNameLength,
			Caption:        o.Caption,
			EmbedSubtitle:  o.EmbedSubtitle,
			MultiThread:    o.MultiThread,
			ThreadNumber:   o.Threads,
			RetryTimes:     o.Retry,
			ChunkSizeMB:    o.ChunkSizeMB,
			UseAria2RPC:    o.Aria2,
			Aria2Token:     o.Aria2Token,
			Aria2Method:    o.Aria2Method,
			Aria2Addr:      o.Aria2Addr,
		})
		err := dl.Download(d)
		if err != nil {
			fmt.Printf("%+v\n", err)
			errs = append(errs, fmt.Errorf("%s: %w", d.Title, err))
			// A failed download leaves its bar running.
			if dl.Bar != nil {
				dl.Bar.Finish()
			}
			continue
		}
		if file := savedFile(d, o); file != "" {
			w.emit(Event{Type: EventFile, File: file})
		}
	}
	if len(errs) > 1 {
		return fmt.Errorf("%d/%d 项失败，首个错误：%w", len(errs), len(data), errs[0])
	}
	return errors.Join(errs...)
}

// savedFile returns the file d was saved to, or "" when it is not a single one.
func savedFile(d *extractors.Data, o Options) string {
	if o.Aria2 || o.AudioOnly {
		return ""
	}
	streams := (&Item{Data: d}).Streams()
	st := streams[0]
	if s := d.Streams[o.StreamFormat]; s != nil {
		st = s
	}
	title := o.OutputName
	if title == "" {
		title = d.Title
	}
	title = utils.FileName(title, "", o.FileNameLength)
	exts := []string{st.Ext}
	if len(st.Parts) == 1 {
		exts = append(exts, st.Parts[0].Ext)
	}
	for _, ext := range exts {
		path, err := utils.FilePath(title, ext, o.FileNameLength, o.OutputPath, false)
		if err != nil {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}
