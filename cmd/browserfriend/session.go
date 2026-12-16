package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The background session lets browserfriend run go on where the last program stopped: in the same tabs
// (t1, t2), on the current tab, with each site's pacing kept. The first run starts it as a process of
// its own; it ends after tabs.idle_minutes without a program, or with browserfriend stop. It listens on
// 127.0.0.1 only, and answers only a request with the token in home's run-session.json, a file only
// this user can read.

// sessionCommand is the background session's subcommand, started by run and not listed in the usage.
const sessionCommand = "run-session"

// idleUnit is what tabs.idle_minutes counts in: a minute, shorter in tests.
var idleUnit = time.Minute

// sessionInfo is run-session.json: where the background session listens, the token it asks for, and
// the version and --config it runs with, so a run with others starts a new one.
type sessionInfo struct {
	PID     int    `json:"pid"`
	Port    int    `json:"port"`
	Token   string `json:"token"`
	Version string `json:"version"`
	Config  string `json:"config,omitempty"`
}

// sessionRequest runs a program, stops the session, or with neither only checks that it answers.
type sessionRequest struct {
	Token string `json:"token"`
	Code  string `json:"code,omitempty"`
	Stop  bool   `json:"stop,omitempty"`
}

type sessionResponse struct {
	Text   string          `json:"text,omitempty"`
	Error  bool            `json:"error,omitempty"`
	Events json.RawMessage `json:"events,omitempty"`
}

func sessionPath(home string) string { return filepath.Join(home, "run-session.json") }

// readSessionInfo is home's run-session.json, if there is one.
func readSessionInfo(home string) (sessionInfo, bool) {
	var info sessionInfo

	data, err := os.ReadFile(sessionPath(home))
	if err != nil || json.Unmarshal(data, &info) != nil || info.Port == 0 {
		return sessionInfo{}, false
	}

	return info, true
}

// call sends request to the session and returns its answer. When ctx ends, the connection closes, and
// that ends the program the session runs for it.
func (info sessionInfo) call(ctx context.Context, request sessionRequest) (sessionResponse, error) {
	dialer := net.Dialer{Timeout: 2 * time.Second}

	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(info.Port)))
	if err != nil {
		return sessionResponse{}, err
	}
	defer conn.Close()

	defer context.AfterFunc(ctx, func() { conn.Close() })()

	request.Token = info.Token

	var response sessionResponse

	err = json.NewEncoder(conn).Encode(request)
	if err == nil {
		err = json.NewDecoder(conn).Decode(&response)
	}

	if ctx.Err() != nil {
		return sessionResponse{}, ctx.Err()
	}

	if err != nil {
		return sessionResponse{}, fmt.Errorf("the background session did not answer: %w", err)
	}

	return response, nil
}

// answers reports whether the session is there to take programs.
func (info sessionInfo) answers(ctx context.Context) bool {
	_, err := info.call(ctx, sessionRequest{})
	return err == nil
}

// ensureSession is home's background session for this version and config: the one running, or a new
// one. One for another version or config is stopped first.
func ensureSession(ctx context.Context, home, config string) (sessionInfo, error) {
	if info, ok := readSessionInfo(home); ok {
		if info.Version == version && info.Config == config && info.answers(ctx) {
			return info, nil
		}

		if info.Version != version || info.Config != config {
			stopSession(ctx, home, info)
		}
	}

	return startSession(ctx, home, config)
}

// startSession starts the background session and waits until it answers. Its output goes to
// run-session.log in home, which a session that fails to start is reported with.
func startSession(ctx context.Context, home, config string) (sessionInfo, error) {
	executable, err := os.Executable()
	if err != nil {
		return sessionInfo{}, err
	}

	if executable, err = filepath.EvalSymlinks(executable); err != nil {
		return sessionInfo{}, err
	}

	if err := os.MkdirAll(home, 0o700); err != nil {
		return sessionInfo{}, err
	}

	logFile := filepath.Join(home, "run-session.log")

	log, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return sessionInfo{}, err
	}

	args := []string{sessionCommand, "--home", home}
	if config != "" {
		args = append(args, "--config", config)
	}

	command := exec.Command(executable, args...)
	command.Stdout, command.Stderr = log, log
	detach(command)

	err = command.Start()

	log.Close()

	if err != nil {
		return sessionInfo{}, err
	}

	exited := make(chan struct{})

	go func() {
		command.Wait()
		close(exited)
	}()

	ready := func() (sessionInfo, bool) {
		info, ok := readSessionInfo(home)
		return info, ok && info.Version == version && info.Config == config && info.answers(ctx)
	}

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	timeout := time.After(time.Minute) // a project's servers start first, and some take a while

	for {
		select {
		case <-ctx.Done():
			return sessionInfo{}, ctx.Err()
		case <-timeout:
			return sessionInfo{}, fmt.Errorf("the background session did not start within a minute: see %s", logFile)
		case <-exited: // it failed, or another run's session took home first
			if info, ok := ready(); ok {
				return info, nil
			}

			output, _ := os.ReadFile(logFile)

			return sessionInfo{}, fmt.Errorf("the background session ended: %s", strings.TrimSpace(string(output)))
		case <-ticker.C:
			if info, ok := ready(); ok {
				return info, nil
			}
		}
	}
}

// stopSession asks the session to end, and waits until it has: its tabs closed, and the browser it
// started, unless something is open for the person.
func stopSession(ctx context.Context, home string, info sessionInfo) error {
	if _, err := info.call(ctx, sessionRequest{Stop: true}); err != nil {
		return nil // not answering: gone already
	}

	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if now, ok := readSessionInfo(home); !ok || now.Token != info.Token {
			return nil
		}
	}

	return errors.New("the background session did not end within 15 seconds")
}

// serveSession is the background session: one session on home, which runs each program it is sent,
// one at a time, until it is stopped or idle for tabs.idle_minutes. Another session already serving
// home is left to it.
func serveSession(home string, project projectConfig, config string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()

	session, tool, toolConfig, err := newTool(ctx, home, project)
	if err != nil {
		return err
	}

	secret := make([]byte, 16)
	rand.Read(secret)

	info := sessionInfo{PID: os.Getpid(), Port: listener.Addr().(*net.TCPAddr).Port, Token: hex.EncodeToString(secret), Version: version, Config: config}

	if claimed, err := claimSession(ctx, home, info); !claimed {
		session.Close()
		return err
	}

	// The file goes last, once the tabs and the browser are closed: stop waits for it.
	defer func() {
		session.Close()
		releaseSession(home, info.Token)
	}()

	// idle ends the session after tabs.idle_minutes with no request being served.
	var (
		idleMutex sync.Mutex
		busy      int
		timer     *time.Timer
	)

	begin := func() {
		idleMutex.Lock()
		defer idleMutex.Unlock()

		busy++

		if timer != nil {
			timer.Stop()
		}
	}
	end := func() {
		idleMutex.Lock()
		defer idleMutex.Unlock()

		if busy--; busy == 0 {
			if minutes := session.IdleMinutes(); minutes > 0 {
				timer = time.AfterFunc(time.Duration(minutes)*idleUnit, cancel)
			}
		}
	}

	busy = 1

	end() // starts the count from now

	context.AfterFunc(ctx, func() { listener.Close() })

	var (
		running sync.Mutex // one program at a time, as one agent's calls
		served  sync.WaitGroup
	)

	for {
		conn, err := listener.Accept()
		if err != nil {
			break
		}

		served.Go(func() {
			defer conn.Close()

			begin()

			defer end()

			conn.SetReadDeadline(time.Now().Add(10 * time.Second))

			var request sessionRequest
			if json.NewDecoder(conn).Decode(&request) != nil || subtle.ConstantTimeCompare([]byte(request.Token), []byte(info.Token)) != 1 {
				return
			}

			conn.SetReadDeadline(time.Time{})

			if request.Code == "" {
				json.NewEncoder(conn).Encode(sessionResponse{})

				if request.Stop {
					cancel()
				}

				return
			}

			running.Lock()
			defer running.Unlock()

			programCtx, stop := context.WithCancel(ctx)
			defer stop()

			go func() { // the run that sent it was interrupted: its program ends too
				io.Copy(io.Discard, conn)
				stop()
			}()

			result := tool.RunProgram(programCtx, request.Code)
			response := sessionResponse{Text: mcpText(result), Error: result.IsError}

			tool.Unasked() // no AI app here to ask the person through

			if events := toolConfig.Events(); len(events) > 0 {
				response.Events, _ = json.Marshal(events)
			}

			json.NewEncoder(conn).Encode(response)
		})
	}

	served.Wait()

	return nil
}

// claimSession writes info as home's run-session.json, unless another session that answers has it.
// The file is linked into place whole, so two sessions starting at once can't both have it.
func claimSession(ctx context.Context, home string, info sessionInfo) (bool, error) {
	data, err := json.Marshal(info)
	if err != nil {
		return false, err
	}

	path := sessionPath(home)

	for range 3 {
		temporary := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
		if err := os.WriteFile(temporary, data, 0o600); err != nil {
			return false, err
		}

		err := os.Link(temporary, path)

		os.Remove(temporary)

		if err == nil {
			return true, nil
		}

		if !errors.Is(err, fs.ErrExist) {
			return false, err
		}

		other, ok := readSessionInfo(home)
		if ok && other.answers(ctx) {
			return false, nil
		}

		if now, _ := readSessionInfo(home); now.Token == other.Token { // left by a session that is gone
			os.Remove(path)
		}
	}

	return false, errors.New("could not write " + path)
}

// releaseSession removes run-session.json if it is still this session's.
func releaseSession(home, token string) {
	if info, ok := readSessionInfo(home); ok && info.Token == token {
		os.Remove(sessionPath(home))
	}
}
