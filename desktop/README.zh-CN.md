# Lux Desktop

[English](README.md) | 简体中文

视频下载工具 [lux](../README.md) 的桌面应用，使用 [MyGo](https://github.com/egoist/mygo) 的 native UI 开发，不依赖 WebView、HTML 或 JavaScript。

界面目前只有简体中文。

## 功能

- 批量粘贴链接，或从文本文件导入
- 预览视频并逐个选择清晰度，也可以直接下载
- 支持播放列表、条目范围、仅音频、下载字幕和嵌入字幕
- 下载队列显示进度、速度和日志，可取消和重试，重试时会续传已下载的部分
- 查看、复制和导出解析出的 JSON 数据
- 支持 Cookie、User-Agent、Referer、代理、多线程、Aria2 RPC 和优酷相关选项

## 环境要求

- Go 1.27.5 或更高版本
- [FFmpeg](https://ffmpeg.org)，用于合并分段视频和嵌入字幕
- Linux 需要 GTK 4

应用会在 `PATH` 中查找 FFmpeg；在 macOS 和 Linux 上，还会查找 Homebrew、`/usr/local` 和 MacPorts 的常用目录。也可以在设置中指定 FFmpeg 所在目录。

## 开发

在 `desktop` 目录下运行：

```sh
go tool mygo dev    # 运行，修改代码后自动重新构建
go test ./...       # 运行测试
```

## 构建

```sh
go tool mygo build
```

安装包输出到 `build/<os>-<arch>/`。构建其他平台的版本：

```sh
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64
```

目前只在 macOS 上实际运行过。Windows 和 Linux 版本可以编译，但未经测试。

对外分发前，请按照 [MyGo 文档](https://github.com/egoist/mygo/blob/main/docs/distribution.md)配置代码签名。

## 设置

设置保存在应用数据目录下的 `settings.json` 中：

| 平台 | 目录 |
|---|---|
| macOS | `~/Library/Application Support/Lux` |
| Windows | `%AppData%\Lux` |
| Linux | `~/.config/Lux` |

开发版使用的目录名是 `Lux Dev`，而不是 `Lux`。

> [!WARNING]
> Cookie、Aria2 Token 和优酷密码以明文保存在该文件中。调试模式的日志也包含 Cookie，分享前请先检查。

## 工作原理

每次解析或下载都在单独的工作进程中运行：应用以 `--lux-worker` 参数启动自身的可执行文件，通过标准输入发送任务，再从标准输出读取 JSON 事件。这样可以随时取消下载，lux 的全局请求选项也不会在任务之间互相影响。

| 路径 | 内容 |
|---|---|
| `main.go` | 程序入口和窗口 |
| `app.go` | 状态、设置和任务队列 |
| `view.go`、`tasks.go`、`settings.go` | 下载、任务和设置页面 |
| `internal/lux` | 工作进程及其调用端 |
| `mygo.json` | 应用名称、版本和打包配置 |

桌面应用是独立的 Go 模块，直接使用上级目录中的 lux 源码。

## 常见问题

- **重试一直失败：** 解析出的链接可能已过期，请重新解析后再下载。
- **分段视频没有合并：** 在设置中确认已找到 FFmpeg。
- **代理没有生效：** 从 Finder 打开的应用读不到 shell 的环境变量，请在设置中填写代理。
