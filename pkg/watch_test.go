package pkg

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testSocket names a throwaway tmux socket unique to this process and this
// test, so tests sharing a process never collide on a socket one of them is
// still tearing down.
func testSocket(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("clt_test_%d_%s", os.Getpid(), t.Name())
}

// startTmuxTestServer boots a throwaway tmux server on its own socket (so
// tests never touch the user's real one) with the session status line off
// and the pane border driven by borderFormat, mirroring the pane-only setup
// tmux.conf uses. -f /dev/null keeps the user's own tmux.conf out of it:
// that config starts a watcher of its own on every new server, which would
// otherwise claim WatcherPIDOption before the test under test can.
func startTmuxTestServer(t *testing.T, socket, borderFormat string) {
	t.Helper()
	requireBinary(t, "tmux")

	run := func(args ...string) {
		args = append([]string{"-L", socket, "-f", "/dev/null"}, args...)
		out, err := exec.Command("tmux", args...).CombinedOutput()
		require.NoErrorf(t, err, "tmux %s: %s", strings.Join(args, " "), out)
	}
	run("new-session", "-d", "-x", "100", "-y", "20", "sleep", "60")

	// tmux does not unlink the socket when the server is killed by another
	// client, so ask the live server where it lives and sweep the file up
	// afterwards rather than littering TMUX_TMPDIR with one stub per run.
	socketPath, err := exec.Command("tmux", "-L", socket, "display-message", "-p", "#{socket_path}").Output()
	require.NoError(t, err, "locating the test server's socket")
	t.Cleanup(func() {
		exec.Command("tmux", "-L", socket, "kill-server").Run()
		os.Remove(strings.TrimSpace(string(socketPath)))
	})
	run("set-option", "-g", "status", "off")
	run("set-option", "-g", "pane-border-status", "bottom")
	run("set-option", "-g", "pane-border-format", borderFormat)
}

// attachTmuxClient attaches a throwaway client through script's pty. Without
// an attached client nothing renders and pane-border-format's #(...) jobs
// never run.
func attachTmuxClient(t *testing.T, socket string) {
	t.Helper()
	requireBinary(t, "script")

	cmd := exec.Command("script", scriptArgs("tmux -L "+socket+" attach -d")...)
	cmd.Env = append(envWithoutTMUX(), "TERM=xterm-256color")
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})

	deadline := time.Now().Add(5 * time.Second)
	for {
		out, err := exec.Command("tmux", "-L", socket, "list-clients", "-F", "#{client_name}").CombinedOutput()
		if err == nil && strings.TrimSpace(string(out)) != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("client never attached: %s", out)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// scriptArgs wraps a shell command line in a pty via script(1). util-linux
// and BSD/macOS disagree on the argument order: util-linux takes the command
// with -c and the typescript file last, while BSD takes the file first and
// the command as trailing argv.
func scriptArgs(command string) []string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "freebsd" {
		return append([]string{"-q", "/dev/null"}, strings.Fields(command)...)
	}
	return []string{"-qec", command, "/dev/null"}
}

func envWithoutTMUX() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TMUX=") {
			env = append(env, kv)
		}
	}
	return env
}

func countLines(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return len(strings.Split(strings.TrimSpace(string(data)), "\n"))
}

// waitForHits polls until the border command has run more than want times,
// since #() jobs run asynchronously after the redraw.
func waitForHits(t *testing.T, hits string, want int) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := countLines(t, hits)
		if got > want {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("border command ran %d times, want more than %d", got, want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestRefreshTmuxClientsReRunsPaneBorderCommands(t *testing.T) {
	requireBinary(t, "tmux")
	requireBinary(t, "script")
	dir := t.TempDir()
	hits := filepath.Join(dir, "hits")

	counter := filepath.Join(dir, "counter.sh")
	require.NoError(t, os.WriteFile(counter, []byte("#!/bin/sh\necho 1 >> "+hits+"\n"), 0755))

	socket := testSocket(t)
	startTmuxTestServer(t, socket, "#("+counter+")")
	attachTmuxClient(t, socket)

	before := waitForHits(t, hits, 0)
	require.NoError(t, RefreshTmuxClients(socket))
	waitForHits(t, hits, before)
}

func TestWatchExitsWhenWatcherAlreadyRunning(t *testing.T) {
	requireBinary(t, "tmux")
	socket := testSocket(t)
	startTmuxTestServer(t, socket, "#{pane_id}")

	logger := log.New(io.Discard, "", 0)

	// A fresh server has no recorded watcher: we may claim it.
	ok, err := EnsureSingleWatcher(socket)
	require.NoError(t, err)
	require.True(t, ok)

	// Our own pid is now recorded and alive: claiming again must fail.
	ok, err = EnsureSingleWatcher(socket)
	require.NoError(t, err)
	require.False(t, ok)

	// And Watch must exit immediately rather than loop forever.
	require.NoError(t, Watch(time.Hour, socket, logger))
}

func TestWatchRefreshesPeriodically(t *testing.T) {
	requireBinary(t, "tmux")
	requireBinary(t, "script")
	dir := t.TempDir()
	hits := filepath.Join(dir, "hits")

	counter := filepath.Join(dir, "counter.sh")
	require.NoError(t, os.WriteFile(counter, []byte("#!/bin/sh\necho 1 >> "+hits+"\n"), 0755))

	socket := testSocket(t)
	startTmuxTestServer(t, socket, "#("+counter+")")
	attachTmuxClient(t, socket)

	done := make(chan error, 1)
	go func() { done <- Watch(100*time.Millisecond, socket, log.New(io.Discard, "", 0)) }()
	waitForHits(t, hits, 2)

	// Watch keeps looping until the server stops answering, so end it
	// explicitly (the registered cleanup is idempotent) and make sure the
	// goroutine unwinds rather than leaking past the test.
	exec.Command("tmux", "-L", socket, "kill-server").Run()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Watch did not exit after the server died")
	}
}
