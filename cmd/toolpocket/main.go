package main

import (
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"toolpocket/internal/modkey"
)

func init() {
	// Viva needs the main goroutine on the process main thread for AppKit.
	runtime.LockOSThread()
}

func openApp(p paths) *model {
	return newModelWith(p, nil)
}

func main() {
	m := openApp(defaultPaths())
	if !m.tray.ClaimSingleInstance("io.toolpocket.toolpocket") {
		return
	}
	defer m.tray.Close()
	stopMod := make(chan struct{})
	go func() {
		ticker := time.NewTicker(18 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopMod:
				return
			case <-ticker.C:
				m.setModHeld(modkey.Held())
			}
		}
	}()
	defer close(stopMod)
	stop := app.WatchSystemAppearance(func() {
		m.api.SystemAppearanceChanged()
		m.tray.Invalidate()
	})
	defer stop()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		m.ignite.OnSignalExit()
		os.Exit(0)
	}()
	if err := app.RunApplication(func(a *app.Application) error {
		w, err := desktop.OpenWindow(a, m.config(), ui.PageConfig{View: m.page, Theme: m.api.Theme()})
		if err != nil {
			return err
		}
		m.tray.Attach(a, w, m.api.Invalidator())
		return nil
	}); err != nil {
		log.Fatal(err)
	}
}

var _ = gfx.Rect{}
