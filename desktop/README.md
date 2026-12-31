# Lux Desktop

English | [简体中文](README.zh-CN.md)

A desktop app for [lux](../README.md), the video downloader. It is built with the native UI of [MyGo](https://github.com/egoist/mygo), so it needs no webview, HTML or JavaScript.

The interface is currently in Simplified Chinese only.

## Features

- Paste several links at once, or import them from a text file
- Preview videos and pick a stream for each, or download directly
- Playlists, item ranges, audio only, captions and embedded subtitles
- Download queue with progress, speed, logs, cancel and retry; a retry resumes partial downloads
- View, copy and export the extracted data as JSON
- Cookies, User-Agent, Referer, proxy, multi-threading, Aria2 RPC and Youku options

## Requirements

- Go 1.27.5 or later
- [FFmpeg](https://ffmpeg.org), to merge multi-part videos and embed subtitles
- On Linux, GTK 4

FFmpeg is looked up in `PATH` and, on macOS and Linux, in the usual Homebrew, `/usr/local` and MacPorts directories. You can also choose its directory in the settings.

## Development

Run these from the `desktop` directory:

```sh
go tool mygo dev    # run, and rebuild on changes
go test ./...       # run the tests
```

## Build

```sh
go tool mygo build
```

The packages are written to `build/<os>-<arch>/`. To build for other platforms:

```sh
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64
```

The app has been run on macOS only. The Windows and Linux versions compile but are untested.

Before distributing the app, set up code signing as described in the [MyGo documentation](https://github.com/egoist/mygo/blob/main/docs/distribution.md).

## Settings

Settings are saved to `settings.json` in the app's data directory:

| Platform | Directory |
|---|---|
| macOS | `~/Library/Application Support/Lux` |
| Windows | `%AppData%\Lux` |
| Linux | `~/.config/Lux` |

Development builds use `Lux Dev` instead of `Lux`.

> [!WARNING]
> Cookies, the Aria2 token and the Youku password are stored in this file as plain text. Logs recorded in debug mode contain cookies too, so check them before sharing.

## How it works

Each extraction or download runs in a worker process: the app starts its own executable with `--lux-worker`, sends it a job on standard input and reads JSON events from its standard output. This makes downloads cancelable and keeps lux's global request options separate for each task.

| Path | Contents |
|---|---|
| `main.go` | Entry point and window |
| `app.go` | State, settings and the task queue |
| `view.go`, `tasks.go`, `settings.go` | The download, tasks and settings pages |
| `internal/lux` | The worker process and its client |
| `mygo.json` | App name, version and packaging |

The app is a separate Go module that uses the lux source in the parent directory.

## Troubleshooting

- **A retry keeps failing:** extracted links can expire. Extract the video again, then download it.
- **Multi-part videos are not merged:** check in the settings that FFmpeg was found.
- **The proxy is not used:** apps opened from the Finder do not get your shell's environment variables. Set the proxy in the settings.
