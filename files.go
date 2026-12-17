package browserfriend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/singh-pk/browserfriend/cdp"
)

// The uploads setting decides which files upload may put on a page; the downloads setting, what
// happens to a file a page sends to be saved.

// mayUpload fails unless the uploads setting lets every one of files go on a page: any file, none, or
// only files in upload_folders, followed through links, so a link in a folder cannot reach out of it.
func (s *Session) mayUpload(files []string) error {
	s.mutex.Lock()
	mode, folders := s.sessionSettings.Uploads, s.sessionSettings.UploadFolders
	s.mutex.Unlock()

	switch mode {
	case "any":
		return nil
	case "refuse":
		return errors.New("the settings refuse uploads: ask the person to pick the file in the browser")
	}

	for _, file := range files {
		if !inFolders(file, folders) {
			return errors.New(file + " is not in a folder the person lets files be uploaded from (" + strings.Join(folders, ", ") + "): ask them to move it there, or to pick it in the browser")
		}
	}

	return nil
}

// inFolders reports whether file, with links followed, is inside one of folders (~/ is the home folder).
func inFolders(file string, folders []string) bool {
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return false
	}

	if real, err = filepath.Abs(real); err != nil {
		return false
	}

	for _, folder := range folders {
		if rest, ok := strings.CutPrefix(folder, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				continue
			}

			folder = filepath.Join(home, rest)
		}

		folder, err := filepath.EvalSymlinks(folder)
		if err != nil {
			continue
		}

		if inside, err := filepath.Rel(folder, real); err == nil && inside != ".." && !strings.HasPrefix(inside, ".."+string(filepath.Separator)) && !filepath.IsAbs(inside) {
			return true
		}
	}

	return false
}

// downloadFolder is where downloads are saved when the settings allow them: downloads in the home.
func (s *Session) downloadFolder() string { return filepath.Join(s.options.Home, "downloads") }

// setDownloads applies the downloads setting to a new connection (s.mutex held).
func (s *Session) setDownloads(ctx context.Context, connection *cdp.Browser) error {
	folder := ""
	if s.sessionSettings.Downloads == "allow" {
		folder = s.downloadFolder()
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}

	return connection.Downloads(ctx, folder, s.downloaded)
}

// downloaded notes a download that ended, saved under the name the page gave it (made unique).
func (s *Session) downloaded(download cdp.Download) {
	name := filepath.Base(filepath.Clean("/" + download.Name)) // a name, never a path out of the folder
	if name == "/" || name == "." {
		name = "download"
	}

	switch {
	case download.State == "completed" && download.Path != "":
		path := uniquePath(filepath.Join(filepath.Dir(download.Path), name))
		if err := os.Rename(download.Path, path); err != nil {
			path = download.Path
		}

		s.note("downloaded %s from %s to %s", name, download.URL, path)
	case download.State == "completed":
		s.note("downloaded %s from %s", name, download.URL)
	default:
		s.mutex.Lock()
		refused := s.sessionSettings.Downloads == "refuse"
		s.mutex.Unlock()

		if refused {
			s.note("a page tried to download %s from %s: the settings refuse downloads, so ask the person to download it", name, download.URL)
		} else {
			s.note("the download of %s from %s did not finish", name, download.URL)
		}
	}
}

// uniquePath is path, or with " (2)", " (3)"... before its extension when a file has that name.
func uniquePath(path string) string {
	extension := filepath.Ext(path)
	stem := strings.TrimSuffix(path, extension)

	for count := 2; ; count++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}

		path = stem + " (" + strconv.Itoa(count) + ")" + extension
	}
}
