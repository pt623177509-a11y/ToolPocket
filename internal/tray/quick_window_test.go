package tray

import (
	"testing"

	"toolpocket/internal/appconfig"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// 模拟原生宿主：关闭请求与关闭通知分开到达。
type quickTestHost struct {
	app.Host
	windows []*quickTestWindow
}

type quickTestWindow struct {
	app.WindowControl
	config  app.Config
	closed  func()
	closing bool
}

func (w *quickTestWindow) Close() { w.closing = true }

func (h *quickTestHost) OpenWindow(cfg app.Config, _ *gfx.Canvas, closed func()) (app.WindowControl, error) {
	w := &quickTestWindow{config: cfg, closed: closed}
	h.windows = append(h.windows, w)
	return w, nil
}

func TestQuickWindowWaitsForNativeClose(t *testing.T) {
	host := &quickTestHost{}
	app.UseApplicationRunner(func(start func(app.Host) error) error { return start(host) })
	t.Cleanup(func() { app.UseApplicationRunner(nil) })
	if err := app.RunApplication(func(a *app.Application) error {
		s := New(Options{Suite: true, RenderQuick: func(string) {}})
		s.application = a
		s.config.TrayAction = "quick"
		click := app.NewStatusClick(gfx.PointerButtonPrimary)
		s.handleStatusClick(click)
		if len(host.windows) != 1 {
			t.Fatal("首次点击应打开一个快速窗口")
		}
		w := host.windows[0]
		s.handleStatusClick(click)
		if !w.closing {
			t.Fatal("再次点击应请求关闭快速窗口")
		}
		s.handleStatusClick(click)
		if len(host.windows) != 1 {
			t.Fatalf("原面板尚未关闭时重复创建了窗口：%d", len(host.windows))
		}
		w.closed()
		w.config.OnClosed()
		dismissed := click
		dismissed.PanelDismissed = true
		s.handleStatusClick(dismissed)
		if len(host.windows) != 1 {
			t.Fatal("造成失焦的图标点击不应立即重新打开面板")
		}
		s.handleStatusClick(click)
		if len(host.windows) != 2 {
			t.Fatal("原生窗口关闭后应允许再次打开")
		}
		w = host.windows[1]
		w.config.OnDeactivate()
		if !w.closing {
			t.Fatal("失焦应请求关闭快速窗口")
		}
		w.closed()
		w.config.OnClosed()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestQuickWindowSwitchesToolsAndSize(t *testing.T) {
	s := New(Options{Suite: true, SettingsPath: "", RenderQuick: func(string) {}})
	s.quickTool = ToolToolbox
	s.switchQuickTool(ToolAPI)
	if s.quickTool != ToolAPI {
		t.Fatalf("quick tool = %q, want %q", s.quickTool, ToolAPI)
	}
	if s.quickW != 0 || s.quickH != 0 {
		t.Fatalf("switching tool changed quick size to %dx%d", s.quickW, s.quickH)
	}
	s.config.SetSharedSize(appconfig.QuickSize{Width: 812, Height: 604})
	got := s.sharedQuickSize()
	if got.Width != 812 || got.Height != 604 {
		t.Fatalf("shared quick size = %+v", got)
	}
	if q := s.sharedQuickSize(); q != s.sharedQuickSize() {
		t.Fatal("shared quick size differs between calls")
	}
	// Unknown tools are ignored.
	s.switchQuickTool("unknown")
	if s.quickTool != ToolAPI {
		t.Fatalf("unknown tool changed quick tool to %q", s.quickTool)
	}
	// A standalone shell stays on its fixed tool.
	standalone := New(Options{FixedTool: ToolPDMA, RenderQuick: func(string) {}})
	standalone.quickTool = ToolPDMA
	standalone.switchQuickTool(ToolAPI)
	if standalone.quickTool != ToolPDMA {
		t.Fatalf("standalone quick window switched to %q", standalone.quickTool)
	}
}
