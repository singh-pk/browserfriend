// Package fileutil holds the file operations several packages share: an atomic write and making a
// folder only at an absolute path. It depends on nothing but the standard library, so any package can
// use it.
package fileutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

// MkdirAll makes dir and its parents with perm, refusing a relative path: one would be made in the
// working directory, which is never where files are kept (an unset home is "").
func MkdirAll(dir string, perm os.FileMode) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("refusing to create %q: not an absolute path (is the home set?)", dir)
	}
	return os.MkdirAll(dir, perm)
}

// WriteAtomic writes data to file through a temporary file of its own in the same folder, then
// renames it into place, so a crash mid-write never leaves half a file and two writers never mix their
// contents. The folder must exist. A new file gets perm less the person's umask, as os.WriteFile gives
// it; a file that exists keeps its mode, narrowed to perm (a private write never leaves it readable
// by others, and a public one never opens a file the person made private). A link is written through:
// the file it points to is replaced, and the link stays.
func WriteAtomic(file string, data []byte, perm os.FileMode) error {
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	f, err := createTemp(file, perm) // made with perm less the umask
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if fi, statErr := os.Stat(file); err == nil && statErr == nil {
		err = os.Chmod(tmp, fi.Mode().Perm()&perm)
	}
	if err == nil {
		err = rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// rename is os.Rename, tried again for up to half a second on Windows, where replacing a file fails
// while another writer is replacing it or a reader has it open (access denied, sharing violation).
func rename(from, to string) error {
	for wait := time.Millisecond; ; wait *= 2 {
		err := os.Rename(from, to)
		if err == nil || runtime.GOOS != "windows" || wait > 256*time.Millisecond ||
			!errors.Is(err, fs.ErrPermission) && !errors.Is(err, syscall.Errno(32)) { // ERROR_SHARING_VIOLATION
			return err
		}
		time.Sleep(wait)
	}
}

// createTemp makes a new file beside file with perm (less the umask, unlike os.CreateTemp's 0600).
func createTemp(file string, perm os.FileMode) (*os.File, error) {
	for {
		var b [8]byte
		rand.Read(b[:])
		f, err := os.OpenFile(file+"."+hex.EncodeToString(b[:])+".tmp", os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
		if !errors.Is(err, fs.ErrExist) {
			return f, err
		}
	}
}
