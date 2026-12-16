package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/singh-pk/browserfriend"
)

// The guide says how to run programs with the command that starts this copy, then has every function's
// help.
func TestSkillGuide(t *testing.T) {
	fakeHome(t)
	t.Setenv("BF_LAUNCHER", "node")

	home := t.TempDir()

	var stdout bytes.Buffer
	if err := run([]string{"skill", "--home", home}, strings.NewReader(""), &stdout, &stdout); err != nil {
		t.Fatal(err)
	}

	guide := stdout.String()
	for _, want := range []string{"# browserfriend from a shell (dev)", "`" + shellJoin([]string{"npx", "-y", "browserfriend@latest", "--home", home}) + " run`", "\nbf.open({url", "bf.click({ref", "Parameters:"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the guide leaves out %q:\n%s", want, guide)
		}
	}

	if strings.Contains(guide, "CLI") {
		t.Errorf("the guide has a placeholder left:\n%s", guide)
	}
}

// install writes the skill where the clients found read skills, with this copy's command; again, it
// has it already; an older copy of it is replaced, another skill of the name is not.
func TestSkillInstall(t *testing.T) {
	home := fakeHome(t)

	var stdout bytes.Buffer
	if err := installSkill("", "", nil, false, &stdout); err == nil || !strings.Contains(err.Error(), "no client here reads skills") {
		t.Errorf("no client found: %v", err)
	}

	stdout.Reset()

	if err := installSkill("", "", []string{"codex", "claude-code"}, true, &stdout); err != nil || strings.Count(stdout.String(), "would write") != 2 {
		t.Errorf("dry run: %v\n%s", err, stdout.String())
	}

	if _, err := os.Stat(filepath.Join(home, ".agents")); err == nil {
		t.Error("the dry run wrote")
	}

	if err := installSkill("", "", []string{"codex"}, false, &stdout); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(home, ".agents", "skills", "browserfriend", "SKILL.md")
	executable, _ := os.Executable()
	executable, _ = filepath.EvalSymlinks(executable)

	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), shellJoin([]string{executable})+" skill") || strings.Contains(string(data), skillCommand) {
		t.Errorf("the skill doesn't start this copy:\n%s", data)
	}

	stdout.Reset()

	if err := installSkill("", "", []string{"codex"}, false, &stdout); err != nil || !strings.Contains(stdout.String(), "has the browserfriend skill already") {
		t.Errorf("again: %v\n%s", err, stdout.String())
	}

	os.WriteFile(file, []byte("---\nname: browserfriend\ndescription: OLDER COPY\n---\n"), 0o644)

	if err := installSkill("", "", []string{"codex"}, false, &stdout); err != nil {
		t.Errorf("an older copy: %v", err)
	}

	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "skill") || strings.Contains(string(data), "OLDER COPY") {
		t.Errorf("the older copy was kept:\n%s", data)
	}

	mine := filepath.Join(home, ".claude", "skills", "browserfriend", "SKILL.md")
	os.MkdirAll(filepath.Dir(mine), 0o700)
	os.WriteFile(mine, []byte("---\nname: my-browser-notes\n---\n"), 0o644)

	if err := installSkill("", "", []string{"claude-code"}, false, &stdout); err == nil {
		t.Error("replaced another skill")
	}

	if err := installSkill("", "", []string{"vscode"}, false, &stdout); err == nil || !strings.Contains(err.Error(), "the clients are claude-code, codex, gemini, cursor") {
		t.Errorf("a client without skills: %v", err)
	}
}

// The skill in the repository is the one in the binary, and it starts browserfriend with skillCommand.
func TestSkillFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "browserfriend", "SKILL.md"))
	if err != nil || string(data) != browserfriend.Skill {
		t.Fatalf("skills/browserfriend/SKILL.md: %v", err)
	}

	if !strings.HasPrefix(browserfriend.Skill, "---\nname: browserfriend\ndescription: ") || !strings.Contains(browserfriend.Skill, skillCommand+" skill\n") {
		t.Errorf("the skill's front matter or command:\n%s", browserfriend.Skill)
	}
}

func TestShellJoin(t *testing.T) {
	if got := shellJoin([]string{"/opt/my apps/browserfriend", "--home", "/x/it's"}); got != `'/opt/my apps/browserfriend' --home '/x/it'\''s'` {
		t.Errorf("shellJoin = %s", got)
	}
}
