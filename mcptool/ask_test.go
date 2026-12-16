package mcptool

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/codemode"
)

// asking is a tool whose function risky leaves a question for the person, and the answers it got.
type asking struct {
	mutex     sync.Mutex
	questions []Question
	answers   []string
	ran       int // programs run: an answer must not run the program again
}

func newAsking(t *testing.T, client *mcp.Client, version string) (*asking, *mcp.ClientSession) {
	t.Helper()

	state := &asking{}
	tool := New(Config{
		Global: "ex", Intro: "Run a program.\nFunctions:\n", Example: "return ex.risky()",
		Limits: codemode.Limits{Time: 30 * time.Second, Calls: 20, Result: 4 << 10, Parallel: 2},
		Worker: testWorker,
		Events: func() []any { return []any{"noted"} },
		Questions: func() []Question {
			state.mutex.Lock()
			defer state.mutex.Unlock()

			questions := state.questions
			state.questions = nil

			return questions
		},
		Answer: func(id, answer string) {
			state.mutex.Lock()
			state.answers = append(state.answers, id+"="+answer)
			state.mutex.Unlock()
		},
	})
	Add(tool, Func{Name: "risky", Summary: "asks", Description: "Leaves a question.", Schema: Object{"type": "object", "properties": Object{}}},
		func(context.Context, struct{}) (any, error) {
			state.mutex.Lock()
			state.ran++
			state.questions = append(state.questions, Question{ID: "site:bank.test", Message: "Allow changes on bank.test for this session?"})
			state.mutex.Unlock()

			return "stopped", nil
		})

	server := mcp.NewServer(&mcp.Implementation{Name: "ex", Version: testVersion}, nil)
	tool.Register(server)

	clientTransport, serverTransport := mcp.NewInMemoryTransports()

	session, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { session.Close() })

	clientSession, err := client.Connect(t.Context(), clientTransport, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { clientSession.Close() })

	return state, clientSession
}

// TestAsk: a question a function leaves is put to the person after the program, on the current
// protocol (a multi round-trip result) and an older one (an elicitation request), and the program's
// result comes back once, after the answer. A client that cannot ask gets the result straight away and
// the question Unasked.
func TestAsk(t *testing.T) {
	for _, test := range []struct {
		name, version, action string
		elicits               bool
		want                  string
	}{
		{name: "current yes", version: "2026-07-28", action: "accept", elicits: true, want: "site:bank.test=yes"},
		{name: "current no", version: "2026-07-28", action: "decline", elicits: true, want: "site:bank.test=no"},
		{name: "older yes", version: "2025-11-25", action: "accept", elicits: true, want: "site:bank.test=yes"},
		{name: "older closed", version: "2025-06-18", action: "cancel", elicits: true, want: "site:bank.test=no"},
		{name: "cannot ask", version: "2025-11-25", want: "site:bank.test=unasked"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var asked []string

			options := &mcp.ClientOptions{}
			if test.elicits {
				options.ElicitationHandler = func(_ context.Context, request *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
					asked = append(asked, request.Params.Message)
					return &mcp.ElicitResult{Action: test.action}, nil
				}
			}

			state, client := newAsking(t, mcp.NewClient(&mcp.Implementation{Name: "client"}, options), test.version)

			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "ex", Arguments: map[string]any{"code": "return ex.risky()"}})
			if err != nil {
				t.Fatal(err)
			}

			var texts []string
			for _, content := range result.Content {
				texts = append(texts, content.(*mcp.TextContent).Text)
			}

			if got := strings.Join(texts, "\n"); result.IsError || got != "stopped\n{\"events\":[\"noted\"]}" {
				t.Errorf("result %q (error %v), want the program's result with the events once", got, result.IsError)
			}

			if test.elicits && (len(asked) != 1 || asked[0] != "Allow changes on bank.test for this session?") {
				t.Errorf("asked %q, want the question once", asked)
			}

			if len(state.answers) != 1 || state.answers[0] != test.want || state.ran != 1 {
				t.Errorf("answers %q after %d runs, want [%s] after 1", state.answers, state.ran, test.want)
			}
		})
	}
}

// TestAnsweredUnknown: answers for a program the server does not hold are an error, not a run.
func TestAnsweredUnknown(t *testing.T) {
	tool := &Tool{}
	if result := tool.answered("nope", nil); !result.IsError {
		t.Error("answers for an unknown program were taken")
	}
}
