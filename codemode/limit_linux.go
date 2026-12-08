package codemode

import (
	"fmt"
	"os"
	"syscall"
)

// limitOS has the kernel refuse address space well past maxMemory, so one huge allocation (a giant
// array or string made at once) fails at once instead of waiting for the watcher. The cap is what the
// process already maps (the Go runtime reserves address space it never touches) plus four times
// maxMemory, so the runtime's own reservations as the heap grows to maxMemory still fit.
func limitOS() {
	statm, err := os.ReadFile("/proc/self/statm") // first field: the address space mapped now, in pages
	if err != nil {
		return
	}

	var pages uint64
	if _, err := fmt.Sscan(string(statm), &pages); err != nil {
		return
	}

	limit := syscall.Rlimit{Cur: pages*uint64(os.Getpagesize()) + 4*maxMemory}
	limit.Max = limit.Cur

	var current syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_AS, &current) == nil && current.Max < limit.Max {
		return // a tighter limit is already set
	}

	syscall.Setrlimit(syscall.RLIMIT_AS, &limit) // best effort: the watcher still holds the line
}
