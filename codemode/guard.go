package codemode

import (
	"fmt"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// A worker may hold at most maxMemory bytes and a goroutine stack of maxStack. Results are bounded by
// Limits.Result and calls return what the server's tools return, so a real program needs a small part
// of this.
const (
	maxMemory = 512 << 20
	maxStack  = 64 << 20
)

// guard caps the worker's memory and stack, so a program that fills memory or recurses in a built-in
// ends this process soon: the Go runtime collects harder near maxMemory, the OS refuses address space
// far past it where it can (limitOS), and a watcher ends the process the moment it holds more, with a
// line on stderr the server passes on.
func guard() {
	debug.SetMemoryLimit(maxMemory * 3 / 4)
	debug.SetMaxStack(maxStack)
	limitOS()

	go watchMemory()
}

// watchMemory ends the process when the memory the Go runtime holds from the OS passes maxMemory.
func watchMemory() {
	samples := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for range ticker.C {
		metrics.Read(samples)

		if held := samples[0].Value.Uint64() - samples[1].Value.Uint64(); held > maxMemory {
			fmt.Fprintf(os.Stderr, "fatal error: the program used more than %d MB of memory\n", maxMemory>>20)
			os.Exit(3)
		}
	}
}
