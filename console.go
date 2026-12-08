package browserfriend

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/mcptool"
)

// keptMessages is how many of the latest console messages console() returns.
const keptMessages = 200

// consoleFunctions hold the function that reads what pages print to their consoles (features.console).
func (s *Session) consoleFunctions() []Function {
	return []Function{
		function(false, mcptool.Func{
			Name: "console", Summary: "what pages printed to the console",
			Description: "What pages in the browser printed to their consoles since the last call (the session's start, the first time), " +
				"latest 200: [{text, source}]. Uncaught errors start with \"Uncaught\". Objects print as [object Object].",
			Schema: none,
		}, s.console),
	}
}

func (s *Session) console(context.Context, struct{}) (any, error) {
	config := s.browserConfig()

	s.mutex.Lock()
	connected, offset := s.connection != nil, s.consoleRead
	s.mutex.Unlock()

	messages := []browser.Message{}
	if !connected {
		return messages, nil // no page has run yet
	}

	read, next, err := browser.Console(config, offset)
	if err != nil {
		return nil, err
	}

	s.mutex.Lock()
	s.consoleRead = next
	s.mutex.Unlock()

	if len(read) > keptMessages {
		s.note("console: %d earlier messages left out", len(read)-keptMessages)
		read = read[len(read)-keptMessages:]
	}

	raw, err := json.Marshal(append(messages, read...))
	if err != nil {
		return nil, err
	}

	return s.screen("console", json.RawMessage(raw))
}

// uncaughtErrors counts the uncaught errors among messages.
func uncaughtErrors(messages []browser.Message) int {
	count := 0

	for _, message := range messages {
		if strings.HasPrefix(message.Text, "Uncaught") {
			count++
		}
	}

	return count
}
