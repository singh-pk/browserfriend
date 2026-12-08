// Package safefile writes files so that a crash never leaves one half-written, and makes folders only
// at absolute paths.
package safefile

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

// MkdirAll makes directory and its parents with permissions, refusing a relative path: one would be
// made in the working directory, which is never where files are kept (an unset home is "").
func MkdirAll(directory string, permissions os.FileMode) error {
	if !filepath.IsAbs(directory) {
		return fmt.Errorf("refusing to create %q: not an absolute path (is the home set?)", directory)
	}

	return os.MkdirAll(directory, permissions)
}

// Write writes data to file through a temporary file beside it, renamed into place, so a crash never
// leaves half a file and two writers never mix their contents. The folder must exist. A new file gets
// permissions less the umask, as with os.WriteFile; an existing one keeps its mode narrowed to
// permissions, so a private write never leaves it readable by others and a public one never opens a
// private file. A link is written through: its target is replaced and the link stays.
func Write(file string, data []byte, permissions os.FileMode) error {
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}

	temporaryFile, err := createTemp(file, permissions)
	if err != nil {
		return err
	}

	temporary := temporaryFile.Name()
	_, err = temporaryFile.Write(data)
	err = errors.Join(err, temporaryFile.Close())

	if info, statErr := os.Stat(file); err == nil && statErr == nil {
		err = os.Chmod(temporary, info.Mode().Perm()&permissions)
	}

	if err == nil {
		err = rename(temporary, file)
	}

	if err != nil {
		os.Remove(temporary)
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

// createTemp makes a new file beside file with permissions (less the umask, unlike os.CreateTemp's
// 0600).
func createTemp(file string, permissions os.FileMode) (*os.File, error) {
	for {
		var random [8]byte
		rand.Read(random[:])

		created, err := os.OpenFile(file+"."+hex.EncodeToString(random[:])+".tmp", os.O_RDWR|os.O_CREATE|os.O_EXCL, permissions)
		if !errors.Is(err, fs.ErrExist) {
			return created, err
		}
	}
}
