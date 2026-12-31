// Package lux runs lux's extractors and downloader in a worker process, since
// lux keeps request options in globals and offers no way to cancel a download.
package lux

import (
	"bytes"
	"encoding/json"
	"sort"

	"github.com/iawia002/lux/extractors"
)

// Options mirrors the flags of the lux command line.
type Options struct {
	Debug  bool `json:"debug"`
	Silent bool `json:"silent"`

	Cookie    string `json:"cookie"`
	UserAgent string `json:"userAgent"`
	Refer     string `json:"refer"`
	Proxy     string `json:"proxy"`

	Playlist         bool   `json:"playlist"`
	Items            string `json:"items"`
	ItemStart        int    `json:"itemStart"`
	ItemEnd          int    `json:"itemEnd"`
	EpisodeTitleOnly bool   `json:"episodeTitleOnly"`

	StreamFormat  string `json:"streamFormat"`
	AudioOnly     bool   `json:"audioOnly"`
	Caption       bool   `json:"caption"`
	EmbedSubtitle bool   `json:"embedSubtitle"`

	OutputPath     string `json:"outputPath"`
	OutputName     string `json:"outputName"`
	FileNameLength int    `json:"fileNameLength"`
	FFmpegDir      string `json:"ffmpegDir"`

	MultiThread bool `json:"multiThread"`
	Threads     int  `json:"threads"`
	Retry       int  `json:"retry"`
	ChunkSizeMB int  `json:"chunkSizeMB"`

	Aria2       bool   `json:"aria2"`
	Aria2Token  string `json:"aria2Token"`
	Aria2Addr   string `json:"aria2Addr"`
	Aria2Method string `json:"aria2Method"`

	YoukuCcode    string `json:"youkuCcode"`
	YoukuCkey     string `json:"youkuCkey"`
	YoukuPassword string `json:"youkuPassword"`
}

// DefaultOptions returns the defaults of the lux command line.
func DefaultOptions() Options {
	return Options{
		ItemStart:      1,
		FileNameLength: 255,
		Threads:        10,
		Retry:          10,
		ChunkSizeMB:    1,
		Aria2Addr:      "localhost:6800",
		Aria2Method:    "http",
		YoukuCcode:     "0502",
		YoukuCkey:      "7B19C0AB12633B22E7FE81271162026020570708D6CC189E4924503C49D243A0DE6CD84A766832C2C99898FC5ED31F3709BB3CDD82C96492E721BDD381735026",
	}
}

// Item is an extracted video in a form that survives JSON.
type Item struct {
	Data  *extractors.Data `json:"data"`
	Error string           `json:"error,omitempty"`
	// Captions holds the converted captions whose Transform JSON cannot carry.
	Captions map[string][]byte `json:"captions,omitempty"`
}

// Streams returns the item's streams, the largest first, as lux orders them.
func (it *Item) Streams() []*extractors.Stream {
	streams := make([]*extractors.Stream, 0, len(it.Data.Streams))
	for _, st := range it.Data.Streams {
		streams = append(streams, st)
	}
	sort.Slice(streams, func(i, j int) bool {
		if streams[i].Size != streams[j].Size {
			return streams[i].Size > streams[j].Size
		}
		return streams[i].ID < streams[j].ID
	})
	return streams
}

// CaptionNames returns the languages of the item's captions, sorted.
func (it *Item) CaptionNames() []string {
	var names []string
	for name, c := range it.Data.Captions {
		if c != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// JSON formats items as `lux --json` prints them, with errors as text.
func JSON(items []*Item) (string, error) {
	type data struct {
		*extractors.Data
		Err any `json:"err"`
	}
	out := make([]data, len(items))
	for i, it := range items {
		out[i].Data = it.Data
		if it.Error != "" {
			out[i].Err = it.Error
		}
	}
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetIndent("", "\t")
	e.SetEscapeHTML(false)
	err := e.Encode(out)
	return buf.String(), err
}

// Job is what a worker does: extract URL, or download Item or else URL.
type Job struct {
	Download bool    `json:"download"`
	URL      string  `json:"url"`
	Item     *Item   `json:"item,omitempty"`
	Options  Options `json:"options"`
}

// EventType tells what an Event reports.
type EventType string

const (
	EventExtracted EventType = "extracted" // Items
	EventItem      EventType = "item"      // Index, Count, Title
	EventProgress  EventType = "progress"  // Value, Total, Finished
	EventFile      EventType = "file"      // File
	EventError     EventType = "error"     // Message
	EventDone      EventType = "done"
)

// Event is a line the worker writes to its standard output.
type Event struct {
	Type     EventType `json:"type"`
	Items    []*Item   `json:"items,omitempty"`
	Index    int       `json:"index,omitempty"`
	Count    int       `json:"count,omitempty"`
	Title    string    `json:"title,omitempty"`
	Value    int64     `json:"value,omitempty"`
	Total    int64     `json:"total,omitempty"`
	Finished bool      `json:"finished,omitempty"`
	File     string    `json:"file,omitempty"`
	Message  string    `json:"message,omitempty"`
}
