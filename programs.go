package browserfriend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/singh-pk/browserfriend/internal/safefile"
	"github.com/singh-pk/browserfriend/mcptool"
)

// Saved programs live in the home folder's programs folder, one <name>.js file each: a first line
// "// <description>", then the function body. The person can read, change or delete them there; they
// stay on this computer.

const (
	maxProgramCode        = 20 << 10
	maxProgramDescription = 200
)

// programName is the shape of a saved program's name: a function name in the catalog's style.
var programName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// programsDir is the folder the saved programs are in.
func (s *Session) programsDir() string { return filepath.Join(s.options.Home, "programs") }

// savedPrograms are the programs in the programs folder, by name. A file that is not a program's is
// left out.
func (s *Session) savedPrograms() []mcptool.Program {
	files, _ := filepath.Glob(filepath.Join(s.programsDir(), "*.js"))
	programs := []mcptool.Program{}

	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".js")
		if !programName.MatchString(name) {
			continue
		}

		data, err := os.ReadFile(file)
		if err != nil || len(data) > maxProgramCode+maxProgramDescription+8 {
			continue
		}

		first, code, _ := strings.Cut(string(data), "\n")

		description, ok := strings.CutPrefix(first, "// ")
		if !ok {
			description, code = "", string(data)
		}

		programs = append(programs, mcptool.Program{Name: name, Description: strings.TrimSpace(description), Code: code})
	}

	return programs
}

// programFunctions are the function that saves programs.
func (s *Session) programFunctions() []Function {
	return []Function{
		function(false, mcptool.Func{
			Name: "save", Summary: "save a program to call again later", Minor: true,
			Description: "Saves code, a function body like a program's that gets its arguments as args, as a program any later program can call as bf.<name>(args), " +
				"in this session or the next: save a loop that worked so the next time is one call. It is kept on this computer, in the programs folder of " +
				"browserfriend's home. Saving a name again replaces it; empty code deletes it. Returns {saved, file}.",
			Schema: mcptool.Object{"type": "object", "required": []string{"name", "code"}, "properties": mcptool.Object{
				"name":        stringSchema("Lowercase letters, digits and _, e.g. cart_total."),
				"description": stringSchema("One line: what it does and the args it takes, e.g. the cart's total; args: {site}."),
				"code":        stringSchema("The function body; empty deletes the program."),
			}},
		}, s.save),
	}
}

func (s *Session) save(_ context.Context, arguments args) (any, error) {
	name, code := arguments.Name, strings.TrimSpace(arguments.Code)
	description := strings.Join(strings.Fields(arguments.Description), " ")

	switch {
	case !programName.MatchString(name):
		return nil, errors.New("a program's name is lowercase letters, digits and _, starting with a letter, up to 40")
	case name == "batch" || name == "help" || slices.ContainsFunc(s.Functions(), func(function Function) bool { return function.Name == name }):
		return nil, fmt.Errorf("%s is a function's name: choose another", name)
	case len(code) > maxProgramCode:
		return nil, fmt.Errorf("the code is %d bytes; a saved program holds up to %d", len(code), maxProgramCode)
	case code != "" && description == "":
		return nil, errors.New("say what the program does in description, so a later session knows when to call it")
	case len(description) > maxProgramDescription:
		return nil, fmt.Errorf("the description is %d characters; keep it to one line of up to %d", len(description), maxProgramDescription)
	}

	file := filepath.Join(s.programsDir(), name+".js")

	if code == "" {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}

		return map[string]string{"deleted": name}, nil
	}

	if err := safefile.MkdirAll(s.programsDir(), 0o700); err != nil {
		return nil, err
	}

	if err := safefile.Write(file, []byte("// "+description+"\n"+code+"\n"), 0o600); err != nil {
		return nil, err
	}

	return map[string]string{"saved": name, "file": file}, nil
}
