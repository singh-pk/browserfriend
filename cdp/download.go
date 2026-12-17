package cdp

import (
	"cmp"
	"context"
	"path/filepath"

	"github.com/chromedp/cdproto/cdp/jsonv2"
)

// Download is a file a page sent to be saved.
type Download struct {
	URL   string
	Name  string // the name the page suggested
	Path  string // where it was saved, under a name of the browser's own; "" when it was not
	State string // completed, or canceled (refused, or it failed)
}

// Downloads sets what happens to a file a page in the browser sends to be saved, while the connection
// lasts: saved into folder, or refused when folder is "". done hears of each once it ends, on the
// connection's reader, so it must not block.
func (b *Browser) Downloads(ctx context.Context, folder string, done func(Download)) error {
	b.mutex.Lock()
	b.downloads, b.downloading, b.downloadFolder = done, map[string]Download{}, folder
	b.mutex.Unlock()

	params := map[string]any{"behavior": "deny", "eventsEnabled": true}
	if folder != "" {
		params = map[string]any{"behavior": "allowAndName", "downloadPath": folder, "eventsEnabled": true}
	}

	return b.Call(ctx, "Browser.setDownloadBehavior", params, nil)
}

// downloadEvent follows a download from the browser's events: Browser.downloadWillBegin, then
// Browser.downloadProgress until it ends.
func (b *Browser) downloadEvent(method string, params jsonv2.Value) {
	var event struct {
		GUID              string `json:"guid"`
		URL               string `json:"url"`
		SuggestedFilename string `json:"suggestedFilename"`
		State             string `json:"state"`
		FilePath          string `json:"filePath"`
	}
	if jsonv2.Unmarshal(params, &event) != nil {
		return
	}

	b.mutex.Lock()
	defer b.mutex.Unlock()

	if b.downloads == nil {
		return
	}

	switch {
	case method == "Browser.downloadWillBegin":
		b.downloading[event.GUID] = Download{URL: event.URL, Name: event.SuggestedFilename}
	case method == "Browser.downloadProgress" && (event.State == "completed" || event.State == "canceled"):
		download, ok := b.downloading[event.GUID]
		if !ok {
			return
		}

		delete(b.downloading, event.GUID)

		download.State = event.State
		if event.State == "completed" && b.downloadFolder != "" {
			download.Path = cmp.Or(event.FilePath, filepath.Join(b.downloadFolder, event.GUID)) // allowAndName saves under the download's id
		}

		go b.downloads(download)
	}
}
