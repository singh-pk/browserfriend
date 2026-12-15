package main

import (
	"regexp"
	"testing"
)

func TestComparePlain(t *testing.T) {
	results := []attempt{
		{Outcome: "accessible", Plain: "accessible"},
		{Outcome: "accessible", Plain: "accessible"},
		{Outcome: "bot_block", Plain: "accessible"},
		{Outcome: "accessible", Plain: "bot_block"},
		{Outcome: "bot_block", Plain: "bot_block"},
		{Outcome: "pass", Plain: "pass"},
	}

	got := *comparePlain(results)
	want := plainSummary{Passed: 4, Rate: 66.7, Both: 3, OnlyBF: 1, OnlyPlain: 1, OfReached: 75}

	if got != want {
		t.Errorf("comparePlain = %+v, want %+v", got, want)
	}
}

func TestMixed(t *testing.T) {
	for _, c := range []struct {
		outcome           string
		through, attempts int
		want              string
	}{
		{"accessible", 2, 2, "accessible"},
		{"bot_block", 0, 2, "bot_block"},
		{"bot_block", 1, 2, "mixed"},
	} {
		if got := mixed(c.outcome, c.through, c.attempts); got != c.want {
			t.Errorf("mixed(%q, %d, %d) = %q, want %q", c.outcome, c.through, c.attempts, got, c.want)
		}
	}
}

func TestName(t *testing.T) {
	if name("stealthbench", "watch") != "stealthbench" || name("stealthbench", "agent") != "stealthbench-agent" {
		t.Error("results files: watch keeps the set's name, agent adds -agent")
	}
}

// TestClickPattern checks clickJS's pattern, which is plain enough to mean the same in Go: only a
// checkbox read from inside a frame whose label asks whether the visitor is human.
func TestClickPattern(t *testing.T) {
	pattern := regexp.MustCompile(`(?i)\[checkbox: ([^\]]*(human|robot)[^\]]*)\]\((e\d+(?:\.e\d+)+)\)`)

	for snapshot, want := range map[string]string{
		"[checkbox: Verify you are human](e1.e1)":          "e1.e1",
		"text [checkbox: I'm not a robot](e2.e1) more":     "e2.e1",
		"[checkbox: Verify you are human](e3)":             "", // the page's own checkbox, not a captcha's
		"[checkbox: Subscribe to the newsletter](e4.e2)":   "",
		"[button: Verify you are human](e1.e1)":            "",
		"[checkbox: I am human = \"on\" (checked)](e5.e1)": "e5.e1",
	} {
		got := ""
		if m := pattern.FindStringSubmatch(snapshot); m != nil {
			got = m[3]
		}

		if got != want {
			t.Errorf("%s: clicked %q, want %q", snapshot, got, want)
		}
	}
}
