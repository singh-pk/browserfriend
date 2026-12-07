package codemode

import (
	"fmt"
	"os"
	"syscall"
)

// limitOS has the kernel refuse address space well past max, so one huge allocation (a giant array or
// string made at once) fails at once instead of waiting for the watcher. The cap is what the process
// already maps (the Go runtime reserves address space it never touches) plus four times max, so the
// runtime's own reservations as the heap grows to max still fit.
func limitOS(max uint64) {
	b, err := os.ReadFile("/proc/self/statm") // first field: the address space mapped now, in pages
	if err != nil {
		return
	}
	var pages uint64
	if _, err := fmt.Sscan(string(b), &pages); err != nil {
		return
	}
	lim := syscall.Rlimit{Cur: pages*uint64(os.Getpagesize()) + 4*max}
	lim.Max = lim.Cur
	var cur syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_AS, &cur) == nil && cur.Max < lim.Max {
		return // a tighter limit is already set
	}
	syscall.Setrlimit(syscall.RLIMIT_AS, &lim) // best effort: the watcher still holds the line
}
