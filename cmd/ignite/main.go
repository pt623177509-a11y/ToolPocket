package main

import (
	"log"
	"runtime"

	"toolpocket/internal/ignite"
)

func init() {
	// Viva needs the main goroutine on the process main thread for AppKit.
	runtime.LockOSThread()
}

func main() {
	if err := ignite.Run(); err != nil {
		log.Fatal(err)
	}
}
