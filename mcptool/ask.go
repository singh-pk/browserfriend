package mcptool

import (
	"crypto/rand"
	"encoding/hex"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Question is a yes-or-no question for the person, which a function leaves for the tool to ask in the
// person's AI app once the program has finished. The agent never answers it.
type Question struct {
	ID      string // names the question in its Answer
	Message string // what the person reads, such as "Allow changes on bank.com for this session?"
}

// The answers Answer gets.
const (
	Yes     = "yes"
	No      = "no"      // declined, or closed without an answer
	Unasked = "unasked" // the client cannot ask the person
)

// waiting holds the results of programs whose questions the person is answering, by the state the
// client sends back with the answers.
type waiting struct {
	mutex   sync.Mutex
	results map[string]*mcp.CallToolResult
}

// maxWaiting is how many programs' results wait for answers at once; past that the oldest are dropped.
const maxWaiting = 16

// ask is the program's result, or, when the program left questions and the client can ask the person,
// a result that asks them: the client shows each question, then calls the tool again with the answers,
// and answered returns the program's result. A client that cannot ask gets each question Unasked.
// The protocol's multi round-trip requests carry the questions; for a client on an older protocol
// version the MCP SDK sends them as elicitation requests itself.
func (t *Tool) ask(request *mcp.CallToolRequest, result *mcp.CallToolResult) *mcp.CallToolResult {
	if t.config.Questions == nil {
		return t.withEvents(result)
	}

	questions := t.config.Questions()
	if len(questions) == 0 {
		return t.withEvents(result)
	}

	if capabilities := request.ClientCapabilities(); capabilities == nil || capabilities.Elicitation == nil {
		for _, question := range questions {
			t.config.Answer(question.ID, Unasked)
		}

		return t.withEvents(result)
	}

	state := newState()
	t.waiting.keep(state, result)

	requests := mcp.InputRequestMap{}
	for _, question := range questions {
		requests[question.ID] = &mcp.ElicitParams{
			Mode: "form", Message: question.Message,
			RequestedSchema: Object{"type": "object", "properties": Object{}},
		}
	}

	return &mcp.CallToolResult{InputRequests: requests, RequestState: state}
}

// Unasked answers every question the functions left with Unasked, for a caller that runs programs with
// no AI app to ask the person through, such as a command line. Call it after each program.
func (t *Tool) Unasked() {
	if t.config.Questions == nil {
		return
	}

	for _, question := range t.config.Questions() {
		t.config.Answer(question.ID, Unasked)
	}
}

// answered gives each answer in responses to Answer, then returns the result of the program that asked.
func (t *Tool) answered(state string, responses mcp.InputResponseMap) *mcp.CallToolResult {
	result := t.waiting.take(state)
	if result == nil {
		return fail("the answers came for a program this server no longer knows: run it again")
	}

	for id, response := range responses {
		answer := No
		if elicited, ok := response.(*mcp.ElicitResult); ok && elicited.Action == "accept" {
			answer = Yes
		}

		t.config.Answer(id, answer)
	}

	return t.withEvents(result)
}

func (w *waiting) keep(state string, result *mcp.CallToolResult) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	if w.results == nil {
		w.results = map[string]*mcp.CallToolResult{}
	}

	for old := range w.results { // the person left these unanswered; drop any, the oldest is not known
		if len(w.results) < maxWaiting {
			break
		}

		delete(w.results, old)
	}

	w.results[state] = result
}

func (w *waiting) take(state string) *mcp.CallToolResult {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	result := w.results[state]
	delete(w.results, state)

	return result
}

func newState() string {
	random := make([]byte, 16)
	rand.Read(random)

	return hex.EncodeToString(random)
}
