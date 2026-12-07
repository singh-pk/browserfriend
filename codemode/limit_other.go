//go:build !linux

package codemode

// limitOS does nothing here: macOS does not enforce an address-space limit, and Windows has none a
// process sets on itself. The memory watcher ends the worker, and the server kills it at the time limit.
func limitOS(uint64) {}
