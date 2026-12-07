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
	cmd := exec.Command("true")
	detach(cmd)
	if cmd.SysProcAttr == nil {
		t.Error("detach set no process attributes")
	}
}

// killGroup ends a detached browser and every helper it started with it.
func TestKillGroup(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a shell process stands in for the browser")
	}
	cmd := exec.Command("/bin/sh", "-c", "sleep 60 & echo $!; wait")
	detach(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	line, err := bufio.NewReader(out).ReadString('\n')
	helper, _ := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || helper <= 0 {
		cmd.Process.Kill()
		t.Fatalf("no helper: %q %v", line, err)
	}
	killGroup(cmd)
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the browser still runs")
	}
	if !waitFor(2*time.Second, func() bool { return !alive(t, helper) }) {
		t.Error("its helper still runs")
	}
}
