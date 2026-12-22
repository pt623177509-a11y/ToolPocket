package main

import (
	"log"
	"runtime"

	"toolpocket/internal/history"
)

func init() {
	// Viva needs the main goroutine on the process main thread for AppKit.
	runtime.LockOSThread()
}

func main() {
	if err := history.Run(); err != nil {
		log.Fatal(err)
	}
}
