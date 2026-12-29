package main

import (
	"log"
	"runtime"

	"toolpocket/internal/elk"
)

func init() {
	// Viva needs the main goroutine on the process main thread for AppKit.
	runtime.LockOSThread()
}

func main() {
	if err := elk.Run(); err != nil {
		log.Fatal(err)
	}
}
