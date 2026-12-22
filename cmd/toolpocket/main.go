package main

import (
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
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
	stop := app.WatchSystemAppearance(func() {
		m.api.SystemAppearanceChanged()
		m.api.Invalidator().Invalidate()
	})
	defer stop()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		m.ignite.StopAllSync()
		os.Exit(0)
	}()
	if err := desktop.Run(m.config(), ui.PageConfig{View: m.page, Theme: m.api.Theme()}); err != nil {
		log.Fatal(err)
	}
}

var _ = gfx.Rect{}
