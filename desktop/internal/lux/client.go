package lux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Run runs job in a worker process until it ends or ctx is canceled, which
// kills it. onEvent and onLog are called from goroutines of Run.
func Run(ctx context.Context, job Job, onEvent func(Event), onLog func(string)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// lux writes ffmpeg's list of parts to the working directory.
	dir, err := os.MkdirTemp("", "lux-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) // nolint

	cmd := exec.CommandContext(ctx, exe, WorkerArg)
	cmd.Dir = dir
	cmd.Env = environ(job.Options)
	cmd.WaitDelay = 3 * time.Second
	prepare(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	logged := make(chan struct{})
	go func() {
		defer close(logged)
		buf := make([]byte, 32<<10)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				onLog(strings.ToValidUTF8(string(buf[:n]), ""))
			}
			if err != nil {
				return
			}
		}
	}()

	// Left open: the worker exits when it closes.
	sendErr := json.NewEncoder(stdin).Encode(job)

	var failure error
	done := false
	dec := json.NewDecoder(stdout)
	for {
		var e Event
		if err := dec.Decode(&e); err != nil {
			if !errors.Is(err, io.EOF) && ctx.Err() == nil {
				failure = errors.Join(failure, err)
			}
			break
		}
		switch e.Type {
		case EventError:
			failure = errors.New(e.Message)
		case EventDone:
			done = true
		default:
			onEvent(e)
		}
	}
	io.Copy(io.Discard, stdout) // nolint
	<-logged
	waitErr := cmd.Wait()
	switch {
	case done:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case failure != nil:
		return failure
	case sendErr != nil:
		return sendErr
	}
	return fmt.Errorf("下载进程意外退出：%v", waitErr)
}

// searchPath returns the directories ffmpeg is looked for in. An app opened
// from the Finder does not get the shell's PATH.
func searchPath(ffmpegDir string) string {
	var dirs []string
	if ffmpegDir != "" {
		dirs = append(dirs, ffmpegDir)
	}
	if p := os.Getenv("PATH"); p != "" {
		dirs = append(dirs, p)
	}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin")
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

func environ(o Options) []string {
	env := append(os.Environ(), "PATH="+searchPath(o.FFmpegDir))
	if o.Proxy != "" {
		for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
			env = append(env, name+"="+o.Proxy)
		}
	}
	return env
}

// FindFFmpeg returns the path of the ffmpeg that downloads use, or "".
func FindFFmpeg(ffmpegDir string) string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range filepath.SplitList(searchPath(ffmpegDir)) {
		path := filepath.Join(dir, name)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
	}
	return ""
}
