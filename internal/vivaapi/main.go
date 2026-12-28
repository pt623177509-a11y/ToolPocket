package vivaapi

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/appdir"
	"toolpocket/internal/httpclient"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

const appName = "VivaAPI"

// saver debounces workspace writes so typing does not touch the disk or the
// keychain on every keystroke.
type saver struct {
	mu       sync.Mutex
	pending  []byte
	timer    *time.Timer
	path     string
	sec      store.SecretStore
	onErr    func(error)
	lastHash [32]byte
	hasHash  bool
}

func (s *saver) schedule(raw []byte) {
	s.mu.Lock()
	s.pending = raw
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(300*time.Millisecond, s.flush)
	s.mu.Unlock()
}

// write saves raw and remembers the hash of the bytes that reached the disk.
// They are not raw (indented, secret values left out), and the reload check
// compares the file's hash with this one to tell this window's own writes from
// another window's.
func (s *saver) write(raw []byte) error {
	out, err := store.SnapshotBytes(raw, s.sec)
	if err != nil {
		return err
	}
	if err := store.WriteSnapshot(s.path, out); err != nil {
		return err
	}
	s.mu.Lock()
	s.lastHash, s.hasHash = sha256.Sum256(out), true
	s.mu.Unlock()
	return nil
}

func (s *saver) flush() {
	s.mu.Lock()
	raw := s.pending
	s.pending = nil
	s.mu.Unlock()
	if raw == nil {
		return
	}
	if err := s.write(raw); err != nil && s.onErr != nil {
		s.onErr(err)
	}
}

// flushNow writes any pending snapshot immediately (used by tests).
func (s *saver) flushNow() {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	raw := s.pending
	s.pending = nil
	s.mu.Unlock()
	if raw != nil {
		if err := s.write(raw); err != nil && s.onErr != nil {
			s.onErr(err)
		}
	}
}

func (s *saver) savedHash() ([32]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastHash, s.hasHash
}

func (s *saver) hasPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending != nil
}

func newSaver(path string, sec store.SecretStore) *saver {
	return &saver{path: path, sec: sec}
}

// newModel loads the workspace and builds the window model.
func newModel(path string, sec store.SecretStore) *model {
	if path == "" {
		path = appdir.Default().VivaAPIWorkspace
	}
	if sec == nil {
		sec = newAppSecrets()
	}
	ws, err := store.Load(path, sec)
	loadErr := err
	if err != nil {
		ws = store.New()
	}
	ws.Normalize()
	uiState := ws.UI
	if tab := normalizeReqTab(uiState.ReqTab); tab != "" {
		uiState.ReqTab = tab
	} else {
		uiState.ReqTab = "参数"
	}
	if uiState.ReqLayout != "horizontal" && uiState.ReqLayout != "vertical" {
		uiState.ReqLayout = "horizontal"
	}
	respMode := uiState.RespMode
	switch uiState.RespTab {
	case "美化":
		uiState.RespTab, respMode = "正文", "美化"
	case "原始":
		uiState.RespTab, respMode = "正文", "原始"
	}
	if !oneOf(uiState.RespTab, "正文", "响应头", "Cookies", "Timeline", "Trace", "实际请求", "测试") {
		uiState.RespTab = "正文"
	}
	if !oneOf(respMode, "美化", "原始", "预览") {
		respMode = "美化"
	}
	if !oneOf(uiState.JSONView, "源码", "结构") {
		uiState.JSONView = "源码"
	}
	if !oneOf(uiState.SideTab, "接口", "历史") {
		uiState.SideTab = "接口"
	}
	localDir := filepath.Dir(path)
	if _, ok := sec.(*vaultSecrets); ok {
		localDir = filepath.Dir(appSupportPath("secrets.vault"))
	}
	m := &model{
		ws:             ws,
		localDir:       localDir,
		path:           path,
		secrets:        sec,
		client:         httpclient.NewClient(),
		collapsed:      map[string]bool{},
		caseExpanded:   map[string]bool{},
		caseCollapsed:  map[string]string{},
		kvMenus:        map[string]*bool{},
		respFoldState:  map[string]map[int]bool{},
		respBaselines:  map[string]*responseBaseline{},
		runs:           map[string]*requestRun{},
		cancels:        map[string]contextCancel{},
		reqTab:         uiState.ReqTab,
		respTab:        uiState.RespTab,
		respBodyMode:   respMode,
		sideTab:        uiState.SideTab,
		envTab:         "环境",
		wsTab:          "消息",
		jsonView:       uiState.JSONView,
		theme:          gfx.LightTheme(),
		skinID:         skin.Classic,
		sideSplit:      ui.SplitterState{Pos: 280},
		respSplit:      ui.SplitterState{Pos: 360},
		respWidthSplit: ui.SplitterState{Pos: 400},
	}
	ws.UI.ReqLayout = uiState.ReqLayout
	if w := ws.UI.RespWidth; w >= 300 {
		m.respWidthSplit.Pos = w
	}
	if w := ws.UI.SidebarWidth; w >= 190 && w <= 540 {
		m.sideSplit.Pos = w
		m.sidePosSeen = w
		m.sideManual = true
	} else {
		m.sidePosSeen = m.sideSplit.Pos
	}
	if h := ws.UI.RespHeight; h >= minRequestPaneHeight {
		m.respSplit.Pos = h
	}
	m.saver = newSaver(path, sec)
	if raw, err := os.ReadFile(path); err == nil {
		m.wsFileHash = sha256.Sum256(raw)
		if info, err := os.Stat(path); err == nil {
			m.wsModTime = info.ModTime()
		}
	}
	m.saver.onErr = func(err error) {
		m.post(func() {
			m.toaster.Show("保存失败", err.Error(), ui.ToastError)
		})
	}
	m.loadLocalCredentials()
	m.initDrag()
	m.applyTheme()
	m.syncDialogFields()
	m.restoreReqTabForActiveTab()
	if m.syncModuleURLPrefixes() {
		m.persist()
	}
	m.undoBase = marshalWorkspace(m.ws)
	m.undoBaseContent = workspaceContent(m.ws)
	m.undoBaseHash = sha256.Sum256(m.undoBaseContent)
	m.undoEditPaths = nil
	if loadErr != nil {
		m.pendingToast = [3]string{"读取工作区失败", loadErr.Error() + "，已使用默认数据", "error"}
	}
	return m
}

// pageConfig is the page configuration shared by the real window and tests.
func pageConfig(m *model) ui.PageConfig {
	return ui.PageConfig{View: m.page, Theme: &m.theme}
}

// config is the window configuration shared by the real window and tests.
func config(m *model) app.Config {
	width, height := 1320, 840
	if m.ws.UI.WindowWidth >= 1120 && m.ws.UI.WindowHeight >= 640 {
		width, height = m.ws.UI.WindowWidth, m.ws.UI.WindowHeight
	}
	return app.Config{
		Title:     appName,
		Width:     width,
		Height:    height,
		MinWidth:  1120,
		MinHeight: 640,
		OnResize: func(size gfx.Size) {
			m.rememberWindowSize(int(size.Width+0.5), int(size.Height+0.5))
		},
		Invalidator: &m.invalidator,
		Delivery:    &m.delivery,
		OnClosed: func() {
			m.flushSave()
		},
		OnKey: func(event gfx.KeyEvent) gfx.EventResult {
			// Esc cancels an in-flight request even while a field has the focus.
			if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
				if id := m.ws.ActiveTabKey(); id != "" {
					if run := m.runs[id]; run != nil && run.sending {
						m.cancelRequest(id)
						return gfx.EventResult{Handled: true, Repaint: true}
					}
				}
			}
			return gfx.EventResult{}
		},
	}
}

func marshalWorkspace(ws *store.Workspace) []byte {
	raw, err := json.Marshal(ws)
	if err != nil {
		return nil
	}
	return raw
}

func init() {
	// Viva needs the main goroutine on the process main thread for AppKit;
	// without this it can migrate once loading takes a little longer and the
	// first system-appearance query deadlocks the window startup.
	runtime.LockOSThread()
}

func oneOf(value string, choices ...string) bool {
	for _, c := range choices {
		if value == c {
			return true
		}
	}
	return false
}
