package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// The password command saves a sign-in from stdin (a line each, as a password manager's command
// gives them), lists it, and removes it.
func TestPasswordCommand(t *testing.T) {
	keyring.MockInit()

	var out bytes.Buffer
	if err := run([]string{"password", "add", "Bank.test"}, strings.NewReader("ana\ns3cret\n"), &out, &out); err != nil {
		t.Fatal(err)
	}

	if secret, _ := keyring.Get("browserfriend", "bank.test"); !strings.Contains(secret, `"s3cret"`) || strings.Contains(out.String(), "s3cret") {
		t.Errorf("saved %q, printed %q", secret, out.String())
	}

	out.Reset()

	if err := run([]string{"password", "list"}, nil, &out, &out); err != nil || out.String() != "bank.test\n" {
		t.Errorf("list: %q, %v", out.String(), err)
	}

	if err := run([]string{"password", "remove", "bank.test"}, nil, &out, &out); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"password", "remove", "bank.test"}, nil, &out, &out); err == nil || !strings.Contains(err.Error(), "no sign-in") {
		t.Errorf("removing twice: %v", err)
	}

	if err := run([]string{"password", "add", "https://bank.test"}, strings.NewReader("ana\nx\n"), &out, &out); err == nil {
		t.Error("saved a sign-in for an address, not a site")
	}
}
