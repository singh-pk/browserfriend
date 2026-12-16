package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/singh-pk/browserfriend"
)

// skillCommand is how the skill starts browserfriend as it is written. Install puts the command that
// starts this copy in its place: this program, or npx for a copy from npm, with --home and --config.
const skillCommand = "npx -y browserfriend@latest"

// skillGuide is browserfriend skill's guide: how to use browserfriend from a shell, then the tool's
// description and every function's help, as this version and home's settings have them.
func skillGuide(ctx context.Context, home string, project projectConfig, cli string) (string, error) {
	session, tool, _, err := newTool(ctx, home, project)
	if err != nil {
		return "", err
	}
	defer session.Close()

	guide := []string{
		"# browserfriend from a shell (VERSION)",
		"Run a program with `CLI run`: `-e 'code'`, a file, or `-` for standard input. It prints what the program returns: a string as it is, a list of flat records as CSV, anything else as JSON. Messages along the way, such as a page that needs the person, go to standard error. A program that fails prints why to standard error and exits with status 1.",
		"Each run goes on where the last one stopped: in the same tabs, on the same current tab. A background process keeps them. It ends after `tabs.idle_minutes` without a run (10 by default), or with `CLI stop`, which closes the browser too. Add `--once` to run a program in a session of its own that ends with it.",
		"The browser has its own profile, and sign-ins stay in it. For the person to sign in first, `CLI start https://site.example/login` opens the browser for them.",
		"What follows is what an agent with the browserfriend tool reads, then every function's help. In a program, call the functions as `bf.<name>({...})`.",
	}

	return strings.NewReplacer("CLI", cli, "VERSION", version).Replace(strings.Join(guide, "\n\n")) + "\n\n" + tool.Reference() + "\n", nil
}

// skillTarget is a folder agents read skills from, and the clients that read it.
type skillTarget struct {
	label   string
	dir     string
	clients []string
}

func skillTargets() []skillTarget {
	userHome, _ := os.UserHomeDir()

	return []skillTarget{
		{"Claude Code", filepath.Join(userHome, ".claude", "skills", "browserfriend"), []string{"claude-code"}},
		{"Codex, Gemini CLI and Cursor", filepath.Join(userHome, ".agents", "skills", "browserfriend"), []string{"codex", "gemini", "cursor"}},
	}
}

// installSkill writes the skill where the clients named read skills, or where the clients found here
// do, with the command that starts this copy. A skill of the same name that isn't browserfriend's is
// left alone.
func installSkill(home, config string, names []string, dryRun bool, stdout io.Writer) error {
	command, err := serverCommand(home, config)
	if err != nil {
		return err
	}

	content := strings.ReplaceAll(browserfriend.Skill, skillCommand, shellJoin(command))

	targets, known := skillTargets(), []string{}
	for _, target := range targets {
		known = append(known, target.clients...)
	}

	for _, name := range names {
		if !slices.Contains(known, name) {
			return fmt.Errorf("%s doesn't read skills from a folder browserfriend knows: the clients are %s", name, strings.Join(known, ", "))
		}
	}

	found := map[string]bool{}
	for _, c := range clients() {
		found[c.name] = c.found()
	}

	var wrote, failed int

	for _, target := range targets {
		wanted := slices.ContainsFunc(target.clients, func(name string) bool {
			return slices.Contains(names, name) || len(names) == 0 && found[name]
		})
		if !wanted {
			continue
		}

		wrote++

		if err := writeSkill(target, content, dryRun, stdout); err != nil {
			fmt.Fprintf(stdout, "%s: %v\n", target.label, err)

			failed++
		}
	}

	switch {
	case failed > 0:
		return errors.New("the skill was not added everywhere")
	case wrote == 0:
		return fmt.Errorf("no client here reads skills: name one, as in browserfriend skill install codex (the clients are %s)", strings.Join(known, ", "))
	case !dryRun:
		fmt.Fprintln(stdout, "New sessions of these agents can use browserfriend from a shell.")
	}

	return nil
}

func writeSkill(target skillTarget, content string, dryRun bool, stdout io.Writer) error {
	file := filepath.Join(target.dir, "SKILL.md")

	existing, err := os.ReadFile(file)

	switch {
	case err == nil && string(existing) == content:
		fmt.Fprintf(stdout, "%s: has the browserfriend skill already\n", target.label)
		return nil
	case err == nil && !strings.HasPrefix(string(existing), "---\nname: browserfriend\n"):
		return fmt.Errorf("%s is another skill, so it was left as it is", file)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	case dryRun:
		fmt.Fprintf(stdout, "%s: would write %s\n", target.label, file)
		return nil
	}

	if err := os.MkdirAll(target.dir, 0o755); err != nil {
		return err
	}

	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		return err
	}

	fmt.Fprintf(stdout, "%s: wrote %s\n", target.label, file)

	return nil
}

// shellJoin is words as a shell command: a word with anything but letters, digits and -_./:@= quoted.
func shellJoin(words []string) string {
	quoted := make([]string, len(words))

	for i, word := range words {
		plain := word != "" && !strings.ContainsFunc(word, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@=", r))
		})

		if plain {
			quoted[i] = word
		} else {
			quoted[i] = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}
	}

	return strings.Join(quoted, " ")
}

// skill is browserfriend skill: the guide, or with install, the skill added to agents.
func skill(home string, project projectConfig, o options, args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "install" {
		return installSkill(o.home, o.config, args[1:], o.dryRun, stdout)
	}

	if len(args) > 0 {
		fmt.Fprintf(stderr, "browserfriend skill: no %q: browserfriend skill prints the guide, browserfriend skill install adds the skill\n", args[0])
		return exitCode(2)
	}

	command, err := serverCommand(o.home, o.config)
	if err != nil {
		return err
	}

	guide, err := skillGuide(context.Background(), home, project, shellJoin(command))
	if err != nil {
		return err
	}

	fmt.Fprint(stdout, guide)

	return nil
}
