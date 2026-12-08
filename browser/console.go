package browser

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Message is one thing a page printed to its console, or an uncaught error ("Uncaught ...").
type Message struct {
	Text   string `json:"text"`   // as Chrome prints it: objects as [object Object], %s formats unfilled
	Source string `json:"source"` // the script's address and line
}

// ErrNoConsole is Console's error for a browser started without Config.Console.
var ErrNoConsole = errors.New("this browser was started without console capture: it starts with it the next time it opens")

var (
	logEntry     = regexp.MustCompile(`(?m)^\[\d+:\d+:`)                                                  // where each entry of Chrome's log starts
	consoleEntry = regexp.MustCompile(`(?s)^\[[^\]]*:CONSOLE[^\]]*\] "(.*)", source: (.*) \((\d+)\)\s*$`) // a page's console line
)

// Console returns what pages printed in the session's browser after the first offset bytes of its log,
// and the offset to read from next. The log is Chrome's own, kept when the browser was launched with
// Config.Console (else ErrNoConsole); it starts again with every launch, so a log shorter than offset is
// read from its start. An offset below 0 starts at the log's end: nothing is returned, only the offset.
func Console(config Config, offset int64) ([]Message, int64, error) {
	if !readSession(config).console {
		return nil, offset, ErrNoConsole
	}

	file, err := os.Open(filepath.Join(config.ProfileDir, "chrome_debug.log"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, nil // nothing printed yet
		}

		return nil, offset, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, offset, err
	}

	switch {
	case offset < 0:
		return nil, info.Size(), nil
	case offset > info.Size():
		offset = 0
	}

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, offset, err
	}

	text := string(data[:strings.LastIndexByte(string(data), '\n')+1]) // whole lines: Chrome may be writing the last

	return consoleMessages(text), offset + int64(len(text)), nil
}

// consoleMessages are the console lines among the entries of Chrome's log text. An entry runs to the
// next one, so a message of several lines stays one.
func consoleMessages(text string) []Message {
	var messages []Message

	starts := logEntry.FindAllStringIndex(text, -1)
	for i, start := range starts {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}

		if match := consoleEntry.FindStringSubmatch(text[start[0]:end]); match != nil {
			messages = append(messages, Message{Text: match[1], Source: match[2] + ":" + match[3]})
		}
	}

	return messages
}
