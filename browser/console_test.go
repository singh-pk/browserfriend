package browser

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// chromeLog is what Chrome wrote to its log for a page's console.log("hello", {a: 1}, 42), a message of
// two lines, an uncaught error, and an entry of Chrome's own.
const chromeLog = `[93651:463237:1208/141944.036870:INFO:CONSOLE:1] "hello [object Object] 42", source: file:///p.html (1)
[93651:463237:1208/141944.037005:WARNING:gpu_init.cc(12)] not a page's
[29095:619147:1208/145147.318729:INFO:CONSOLE:3] "line one
line two "quoted"", source: https://example.com/app.js (3)
[93651:463237:1208/141944.044716:INFO:CONSOLE:7] "Uncaught ReferenceError: undefinedFn is not defined", source: https://example.com/ (7)
`

// Console reads the pages' messages from Chrome's log, from an offset on, whole lines only; a log shorter
// than the offset is a newer browser's, read from its start; an offset below 0 skips to the end.
func TestConsole(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	logFile := filepath.Join(config.ProfileDir, "chrome_debug.log")
	os.MkdirAll(config.ProfileDir, 0o700)

	if _, _, err := Console(config, 0); !errors.Is(err, ErrNoConsole) {
		t.Errorf("a browser without a console log: %v", err)
	}

	recordSession(config, record{webSocket: "ws://127.0.0.1:1/devtools/browser/x", console: true})

	if messages, next, err := Console(config, 0); messages != nil || next != 0 || err != nil {
		t.Errorf("no log yet: %v %d %v", messages, next, err)
	}

	os.WriteFile(logFile, []byte(chromeLog+`[1:2:1208/1.2:INFO:CONSOLE:1] "half writ`), 0o600)

	messages, next, err := Console(config, 0)

	want := []Message{
		{"hello [object Object] 42", "file:///p.html:1"},
		{"line one\nline two \"quoted\"", "https://example.com/app.js:3"},
		{"Uncaught ReferenceError: undefinedFn is not defined", "https://example.com/:7"},
	}
	if err != nil || !slices.Equal(messages, want) || next != int64(len(chromeLog)) {
		t.Errorf("read %q to %d (%v), want %q to %d", messages, next, err, want, len(chromeLog))
	}

	if again, _, _ := Console(config, next); again != nil {
		t.Errorf("read again: %q", again)
	}

	if _, end, _ := Console(config, -1); end <= next {
		t.Errorf("the end is %d, before %d", end, next)
	}

	os.WriteFile(logFile, []byte(chromeLog[:strings.Index(chromeLog, "\n")+1]), 0o600) // relaunched

	if messages, _, _ := Console(config, next); len(messages) != 1 || messages[0] != want[0] {
		t.Errorf("a newer log: %q", messages)
	}
}
