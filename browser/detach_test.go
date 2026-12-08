package browser

import (
	"bufio"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// detach starts the browser apart from this process, so it outlives it.
func TestDetach(t *testing.T) {
	t.Parallel()

	command := exec.Command("true")
	detach(command)

	if command.SysProcAttr == nil {
		t.Error("detach set no process attributes")
	}
}

// killGroup ends a detached browser and every helper it started with it.
func TestKillGroup(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("a shell process stands in for the browser")
	}

	command := exec.Command("/bin/sh", "-c", "sleep 60 & echo $!; wait")
	detach(command)

	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})

	go func() { command.Wait(); close(exited) }()

	line, err := bufio.NewReader(stdout).ReadString('\n')

	helper, _ := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || helper <= 0 {
		command.Process.Kill()
		t.Fatalf("no helper: %q %v", line, err)
	}

	killGroup(command)

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the browser still runs")
	}

	if !waitFor(2*time.Second, func() bool { return !alive(t, helper) }) {
		t.Error("its helper still runs")
	}
}
