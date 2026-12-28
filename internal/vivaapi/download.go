package vivaapi

import (
	"mime"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/httpclient"
	"toolpocket/internal/store"
)

// sendAndDownload sends the request and, once its response arrives, asks the
// user where to save the response body.
func (m *model) sendAndDownload(item *store.Item) {
	if item == nil || item.Request == nil {
		return
	}
	tab := m.ws.CurrentTab()
	id := item.ID
	if tab != nil && tab.ItemID == item.ID {
		id = tab.ID
	}
	if m.pendingDownload == nil {
		m.pendingDownload = map[string]bool{}
	}
	m.pendingDownload[id] = true
	m.send(item)
}

// handlePendingDownload opens the save dialog for a response that was sent
// with 发送并下载….
func (m *model) handlePendingDownload(id string, run *requestRun) {
	if m.pendingDownload == nil || !m.pendingDownload[id] {
		return
	}
	delete(m.pendingDownload, id)
	if run == nil || run.resp == nil {
		return
	}
	if run.resp.Error != "" {
		m.toaster.Show("下载失败", run.resp.Error, ui.ToastError)
		return
	}
	name, ext := downloadSuggestedName(run.resp)
	m.saveDownloadFile(name, ext, run.resp.Body)
}

// downloadSuggestedName derives a file name and extension for the response
// from its URL path and Content-Type.
func downloadSuggestedName(resp *httpclient.Response) (string, string) {
	if resp == nil {
		return "response.bin", "bin"
	}
	ext := downloadExtension(resp.ContentType)
	raw := ""
	if resp.Actual != nil {
		raw = resp.Actual.URL
	}
	name := ""
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		base := path.Base(u.Path)
		if base != "." && base != "/" && base != "" {
			name = base
		}
	}
	if name == "" {
		name = "response"
	}
	if filepath.Ext(name) == "" {
		name += "." + ext
		ext = strings.TrimPrefix(filepath.Ext(name), ".")
	}
	return name, ext
}

func downloadExtension(contentType string) string {
	mediaType, _, err := mime.ParseMediaType(strings.ToLower(strings.TrimSpace(contentType)))
	if err != nil {
		mediaType = strings.ToLower(strings.TrimSpace(contentType))
	}
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = strings.TrimSpace(mediaType[:i])
	}
	switch mediaType {
	case "application/json":
		return "json"
	case "application/xml", "text/xml":
		return "xml"
	case "text/html":
		return "html"
	case "text/plain":
		return "txt"
	case "text/csv":
		return "csv"
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "application/pdf":
		return "pdf"
	case "application/zip":
		return "zip"
	case "application/javascript", "text/javascript":
		return "js"
	}
	if exts, err := mime.ExtensionsByType(mediaType); err == nil && len(exts) > 0 {
		ext := strings.TrimPrefix(exts[0], ".")
		if ext != "" {
			return ext
		}
	}
	return "bin"
}

// saveDownloadFile asks where to save a downloaded response body.
func (m *model) saveDownloadFile(name, ext string, data []byte) {
	app.SaveFileAsync(app.SaveFileOptions{
		Title:            "发送并下载",
		SuggestedName:    name,
		DefaultExtension: ext,
		Filters: []app.FileFilter{
			{Name: strings.ToUpper(ext), Pattern: "*." + ext},
			{Name: "所有文件", Pattern: "*.*"},
		},
	}, func(sink *app.FileSink, err error) {
		if err != nil || sink == nil {
			return
		}
		savedName := sink.Name()
		sink.Write(data, func(werr error) {
			if werr != nil {
				msg := werr.Error()
				m.post(func() { m.toaster.Show("下载失败", msg, ui.ToastError) })
				return
			}
			sink.Close(func(cerr error) {
				m.post(func() {
					if cerr != nil {
						m.toaster.Show("下载失败", cerr.Error(), ui.ToastError)
						return
					}
					m.toaster.Show("下载完成", savedName, ui.ToastSuccess)
				})
			})
		})
	})
}
