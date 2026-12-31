package lux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iawia002/lux/extractors"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == WorkerArg {
		os.Exit(RunWorker())
	}
	os.Exit(m.Run())
}

func serve(t *testing.T, content []byte) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func options(t *testing.T) Options {
	o := DefaultOptions()
	o.OutputPath = filepath.Join(t.TempDir(), "new folder")
	o.Retry = 1
	return o
}

func run(t *testing.T, job Job) ([]Event, string, error) {
	t.Helper()
	var events []Event
	var log strings.Builder
	err := Run(t.Context(), job, func(e Event) { events = append(events, e) }, func(s string) { log.WriteString(s) })
	return events, log.String(), err
}

func TestExtractThenDownload(t *testing.T) {
	content := bytes.Repeat([]byte("lux"), 1<<20)
	srv := serve(t, content)
	for _, multi := range []bool{false, true} {
		o := options(t)
		o.MultiThread = multi
		events, log, err := run(t, Job{URL: srv.URL + "/clip.mp4", Options: o})
		if err != nil || len(events) != 1 || len(events[0].Items) != 1 {
			t.Fatalf("extract: %v, events %+v, log %s", err, events, log)
		}
		events, log, err = run(t, Job{Download: true, Item: events[0].Items[0], Options: o})
		if err != nil {
			t.Fatalf("download: %v, log %s", err, log)
		}
		var file string
		var last Event
		for _, e := range events {
			switch e.Type {
			case EventFile:
				file = e.File
			case EventProgress:
				last = e
			}
		}
		if last.Value != int64(len(content)) || last.Total != int64(len(content)) || !last.Finished {
			t.Errorf("multi %v: last progress %+v", multi, last)
		}
		got, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(got, content) {
			t.Errorf("multi %v: file %q has %d bytes, %v", multi, file, len(got), err)
		}
		if !strings.Contains(log, "Title:") {
			t.Errorf("log %q", log)
		}
	}
}

func TestDownloadURLSilent(t *testing.T) {
	srv := serve(t, []byte("video"))
	o := options(t)
	o.Silent = true
	o.OutputName = "renamed"
	_, log, err := run(t, Job{Download: true, URL: srv.URL + "/clip.mp4", Options: o})
	if err != nil || log != "" {
		t.Fatalf("err %v, log %q", err, log)
	}
	if _, err := os.Stat(filepath.Join(o.OutputPath, "renamed.mp4")); err != nil {
		t.Error(err)
	}
}

func TestErrors(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, _, err := run(t, Job{URL: srv.URL + "/clip.mp4", Options: options(t)}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("err %v", err)
	}
	if _, _, err := run(t, Job{URL: "not a url", Options: options(t)}); err == nil {
		t.Error("no error for an invalid URL")
	}
}

func TestCancel(t *testing.T) {
	started := make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	begin := time.Now()
	err := Run(ctx, Job{URL: srv.URL + "/clip.mp4", Options: options(t)}, func(Event) {}, func(string) {})
	if !errors.Is(err, context.Canceled) || time.Since(begin) > 5*time.Second {
		t.Errorf("err %v after %v", err, time.Since(begin))
	}
}

func TestCookieFileAndHeaders(t *testing.T) {
	var cookie, agent, refer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, agent, refer = r.Header.Get("Cookie"), r.UserAgent(), r.Referer()
		w.Header().Set("Content-Type", "video/mp4")
		w.Write([]byte("video")) // nolint
	}))
	defer srv.Close()
	o := options(t)
	o.Cookie = filepath.Join(t.TempDir(), "cookie.txt")
	o.UserAgent, o.Refer = "agent", "https://example.com/"
	if err := os.WriteFile(o.Cookie, []byte("a=b; c=d\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, Job{URL: srv.URL + "/clip.mp4", Options: o}); err != nil {
		t.Fatal(err)
	}
	if cookie != "a=b; c=d" || agent != "agent" || refer != "https://example.com/" {
		t.Errorf("cookie %q, agent %q, refer %q", cookie, agent, refer)
	}
}

// Merges two parts with ffmpeg, whose list lux writes to the working directory.
func TestMergeAndCaptions(t *testing.T) {
	ffmpeg := FindFFmpeg("")
	if ffmpeg == "" {
		t.Skip("no ffmpeg")
	}
	clip := makeClip(t, ffmpeg)
	srv := serve(t, clip)
	o := options(t)
	o.Caption = true
	size := int64(len(clip))
	part := func(name string) *extractors.Part {
		return &extractors.Part{URL: srv.URL + "/" + name, Size: size, Ext: "ts"}
	}
	item := &Item{
		Data: &extractors.Data{
			URL: srv.URL, Site: "test", Title: "two parts", Type: extractors.DataTypeVideo,
			Streams: map[string]*extractors.Stream{
				"hd": {ID: "hd", Quality: "hd", Parts: []*extractors.Part{part("0.ts"), part("1.ts")}, Size: 2 * size, Ext: "mp4"},
			},
			Captions: map[string]*extractors.CaptionPart{
				"zh": {Part: extractors.Part{URL: srv.URL + "/zh.json", Ext: "srt"}},
			},
		},
		Captions: map[string][]byte{"zh": []byte("converted")},
	}
	_, log, err := run(t, Job{Download: true, Item: item, Options: o})
	if err != nil {
		t.Fatalf("%v, log %s", err, log)
	}
	if st, err := os.Stat(filepath.Join(o.OutputPath, "two parts.mp4")); err != nil || st.Size() == 0 {
		t.Errorf("merged file: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(o.OutputPath, "two parts.srt")); string(b) != "converted" {
		t.Errorf("caption %q, %v", b, err)
	}
}

func TestAria2(t *testing.T) {
	var got struct {
		Method string
		Params []any
	}
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got) // nolint
	}))
	defer rpc.Close()
	srv := serve(t, []byte("video"))
	o := options(t)
	o.Aria2, o.Aria2Token, o.Aria2Addr = true, "secret", strings.TrimPrefix(rpc.URL, "http://")
	if _, _, err := run(t, Job{Download: true, URL: srv.URL + "/clip.mp4", Options: o}); err != nil {
		t.Fatal(err)
	}
	if got.Method != "aria2.addUri" || len(got.Params) != 3 || got.Params[0] != "token:secret" {
		t.Errorf("got %+v", got)
	}
}

func TestJSONKeepsErrors(t *testing.T) {
	out, err := JSON([]*Item{{Data: &extractors.Data{URL: "https://a.b/?x=1&y=2"}, Error: "boom"}})
	if err != nil || !strings.Contains(out, `"err": "boom"`) || !strings.Contains(out, "x=1&y=2") {
		t.Errorf("%s, %v", out, err)
	}
}
