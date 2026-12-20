package vialite

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestSubprocessRunnerStartsAndStops(t *testing.T) {
	bin := buildSubprocessHelper(t)

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		Backends:   []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	addr, err := srv.BackendDialAddress("lobby")
	if err != nil {
		cancel()
		t.Fatalf("BackendDialAddress: %v", err)
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		cancel()
		t.Fatalf("dial backend address %s: %v", addr, err)
	}
	_ = conn.Close()
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	err = <-done
	if err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerPublishesDistinctAddressesForMultipleBackends(t *testing.T) {
	bin := buildSubprocessHelper(t)

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		Backends: []Backend{
			{Name: "old", Address: "127.0.0.1:25566"},
			{Name: "new", Address: "127.0.0.1:25567"},
		},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	oldAddr, err := srv.BackendDialAddress("old")
	if err != nil {
		cancel()
		t.Fatalf("BackendDialAddress old: %v", err)
	}
	newAddr, err := srv.BackendDialAddress("new")
	if err != nil {
		cancel()
		t.Fatalf("BackendDialAddress new: %v", err)
	}
	if oldAddr == newAddr {
		cancel()
		t.Fatalf("multiple backends share one subprocess listener: old=%s new=%s", oldAddr, newAddr)
	}
	if err := srv.Stop(context.Background()); err != nil {
		cancel()
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessBackendAddressIsDialableWhenBindUsesPortZero(t *testing.T) {
	addrs, err := loopbackBackendAddresses("127.0.0.1:0", []Backend{
		{Name: "old", Address: "127.0.0.1:25566"},
		{Name: "new", Address: "127.0.0.1:25567"},
	})
	if err != nil {
		t.Fatalf("loopbackBackendAddresses: %v", err)
	}
	if addrs["old"] == "" || addrs["new"] == "" {
		t.Fatalf("missing backend addresses: %#v", addrs)
	}
	if addrs["old"] == addrs["new"] {
		t.Fatalf("backend addresses reused one listener: %#v", addrs)
	}
	for name, addr := range addrs {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			t.Fatalf("%s SplitHostPort: %v", name, err)
		}
		if host != "127.0.0.1" {
			t.Fatalf("%s host = %q, want 127.0.0.1", name, host)
		}
		if port == "0" {
			t.Fatalf("%s port = %q, want allocated dialable port", name, port)
		}
	}
}

func TestSubprocessRunnerRestartsFailedProcess(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "attempt")
	restarted := filepath.Join(dir, "restarted")
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_FAIL_ONCE", marker)
	t.Setenv("VIALITE_HELPER_RESTARTED", restarted)

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		RestartPolicy: &RestartPolicy{
			MinBackoff: time.Millisecond,
			MaxBackoff: time.Millisecond,
			MaxRetries: 1,
		},
		ShutdownTimeout: time.Second,
		Backends:        []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	deadline := time.After(time.Second)
	for {
		if _, err := os.Stat(restarted); err == nil {
			break
		}
		select {
		case <-deadline:
			cancel()
			t.Fatal("subprocess did not restart after first failure")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err := srv.Stop(context.Background()); err != nil {
		cancel()
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerAddsAndRemovesDynamicBackend(t *testing.T) {
	bin := buildSubprocessHelper(t)

	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	addr, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25566"})
	if err != nil {
		cancel()
		t.Fatalf("AddBackend: %v", err)
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		cancel()
		t.Fatalf("dial dynamic backend address %s: %v", addr, err)
	}
	_ = conn.Close()
	if err := srv.RemoveBackend(context.Background(), "SESSION-1"); err != nil {
		cancel()
		t.Fatalf("RemoveBackend: %v", err)
	}
	eventuallyNotDialable(t, addr)
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerDynamicBackendsUseDistinctPortsWithFixedBind(t *testing.T) {
	bin := buildSubprocessHelper(t)

	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		Bind:                 "127.0.0.1:0",
		AllowDynamicBackends: true,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	fixedBind, err := concreteLoopbackBind("127.0.0.1:0")
	if err != nil {
		t.Fatalf("fixed bind: %v", err)
	}
	opts.Bind = fixedBind

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	first, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25566"})
	if err != nil {
		cancel()
		t.Fatalf("AddBackend first: %v", err)
	}
	second, err := srv.AddBackend(context.Background(), Backend{Name: "session-2", Address: "127.0.0.1:25567"})
	if err != nil {
		cancel()
		t.Fatalf("AddBackend second: %v", err)
	}
	if first == fixedBind || second == fixedBind || first == second {
		cancel()
		t.Fatalf("dynamic backends reused fixed/shared bind: fixed=%s first=%s second=%s", fixedBind, first, second)
	}
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerDynamicBackendDoesNotReuseStaticFixedBind(t *testing.T) {
	bin := buildSubprocessHelper(t)
	fixedBind, err := concreteLoopbackBind("127.0.0.1:0")
	if err != nil {
		t.Fatalf("fixed bind: %v", err)
	}
	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		Bind:                 fixedBind,
		AllowDynamicBackends: true,
		Backends:             []Backend{{Name: "static", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	staticAddr, err := srv.BackendDialAddress("static")
	if err != nil {
		cancel()
		t.Fatalf("BackendDialAddress static: %v", err)
	}
	dynamicAddr, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25567"})
	if err != nil {
		cancel()
		t.Fatalf("AddBackend: %v", err)
	}
	if dynamicAddr == staticAddr {
		cancel()
		t.Fatalf("dynamic backend reused static listener %s", dynamicAddr)
	}
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerRemovesDynamicBackendWhenChildExits(t *testing.T) {
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_EXIT_AFTER_READY", "1")

	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	if _, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25566"}); err != nil {
		cancel()
		t.Fatalf("AddBackend: %v", err)
	}
	deadline := time.After(time.Second)
	for {
		if _, err := srv.BackendDialAddress("session-1"); errors.Is(err, ErrBackendNotFound) {
			break
		}
		select {
		case <-deadline:
			cancel()
			t.Fatal("dynamic backend remained registered after child exit")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerFailedDynamicAddCanBeRetried(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "failed-once")
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_FAIL_ONCE", marker)

	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	if _, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25566"}); err == nil {
		cancel()
		t.Fatal("first AddBackend succeeded, want helper failure")
	}
	addr, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25566"})
	if err != nil {
		cancel()
		t.Fatalf("retry AddBackend: %v", err)
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		cancel()
		t.Fatalf("retry backend not dialable: %v", err)
	}
	_ = conn.Close()
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

func TestSubprocessRunnerStopDuringDynamicAddDoesNotPanic(t *testing.T) {
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_READY_DELAY_MS", "150")

	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	addDone := make(chan error, 1)
	go func() {
		_, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25566"})
		addDone <- err
	}()
	time.Sleep(25 * time.Millisecond)
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	if err := <-addDone; !errors.Is(err, ErrNotStarted) {
		t.Fatalf("AddBackend after stop = %v, want ErrNotStarted", err)
	}
	cancel()
}

func TestSubprocessRunnerDynamicAddHonorsCallerDeadline(t *testing.T) {
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_READY_DELAY_MS", "11000")

	opts, err := Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		cancel()
		t.Fatalf("WaitReady: %v", err)
	}
	addCtx, cancelAdd := context.WithTimeout(context.Background(), 15*time.Second)
	addr, err := srv.AddBackend(addCtx, Backend{Name: "session-1", Address: "127.0.0.1:25566"})
	cancelAdd()
	if err != nil {
		cancel()
		t.Fatalf("AddBackend: %v", err)
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		cancel()
		t.Fatalf("dynamic backend not dialable: %v", err)
	}
	_ = conn.Close()
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	cancel()
}

// TestSubprocessRunnerStaticRestartKeepsDynamicBackend pins that a static
// runtime crash-restart does not drop a dynamic backend that was registered in
// between.
//
// The test owns the ordering instead of racing a deadline: the static runtime
// holds its one-time exit until the test creates
// VIALITE_HELPER_EXIT_RELEASE_FILE, and "which process owns the static backend"
// is read from VIALITE_HELPER_BACKEND_PIDS. Nothing here depends on how fast
// the pod schedules a fork/exec.
//
// The previous shape of this test let the runtime exit 50ms after it published
// its listener (a fixed time.Sleep inside the helper) and then raced AddBackend
// against that deadline. On a CPU-starved pod (2 CPUs) the helper's sleep
// stretched to 88ms while AddBackend plus the dynamic child's fork/exec plus a
// 10ms-granularity readiness poll took 79-89ms: AddBackend lost the race and
// failed with "vialite: server not started" (measured 2/10 and 7/20 focused
// runs, and 5/5 once the ordering was pinned by hand). A fixed sleep the test
// does not own is a flake, not a regression.
func TestSubprocessRunnerStaticRestartKeepsDynamicBackend(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "static-crashed")
	release := filepath.Join(dir, "release-static-runtime")
	pids := filepath.Join(dir, "backend-pids")
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_BACKEND_PIDS", pids)
	t.Setenv("VIALITE_HELPER_EXIT_BACKEND_ONCE", "static")
	t.Setenv("VIALITE_HELPER_EXIT_BACKEND_MARKER", marker)
	t.Setenv("VIALITE_HELPER_EXIT_RELEASE_FILE", release)
	// A non-zero exit is a crash, so the restart policy owns it. A clean exit is
	// a deliberate stop; TestSubprocessRunnerStaticCleanExitStopsDynamicBackends
	// pins that half of the bookkeeping.
	t.Setenv("VIALITE_HELPER_EXIT_CODE", "7")

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		RestartPolicy: &RestartPolicy{
			MinBackoff: time.Millisecond,
			MaxBackoff: time.Millisecond,
			MaxRetries: 1,
		},
		AllowDynamicBackends: true,
		Backends:             []Backend{{Name: "static", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	addr, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25567"})
	if err != nil {
		t.Fatalf("AddBackend: %v", err)
	}
	staticPid := waitForRecordedPid(t, pids, "static", 0)

	// Let the static runtime crash. The runner must restart it and keep the
	// dynamic backend registered above.
	if err := os.WriteFile(release, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if restarted := waitForRecordedPid(t, pids, "static", staticPid); restarted == staticPid {
		t.Fatalf("static backend still owned by pid %d: the runner did not restart the runtime", staticPid)
	}

	dialAddr, err := srv.BackendDialAddress("session-1")
	if err != nil {
		t.Fatalf("dynamic backend dropped by the static restart: %v", err)
	}
	if dialAddr != addr {
		t.Fatalf("dynamic backend address changed across the static restart: got %s, want %s", dialAddr, addr)
	}
	conn, err := net.DialTimeout("tcp", dialAddr, time.Second)
	if err != nil {
		t.Fatalf("dynamic backend not dialable after static restart: %v", err)
	}
	_ = conn.Close()
	waitForHealthy(t, srv)
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
}

// TestSubprocessRunnerStaticCleanExitStopsDynamicBackends pins the other half of
// the same bookkeeping: a static runtime that exits 0 is a deliberate stop, not
// a crash. The runner must not restart it, must return nil, and must tear the
// whole group down - including the dynamic backends it started - so callers see
// a dead hop instead of a half-alive one.
//
// This is the behaviour the old shape of
// TestSubprocessRunnerStaticRestartKeepsDynamicBackend was accidentally racing
// against: its helper exited cleanly 50ms after readiness, so a slow AddBackend
// observed the teardown instead of the address.
func TestSubprocessRunnerStaticCleanExitStopsDynamicBackends(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "static-exited")
	release := filepath.Join(dir, "release-static-runtime")
	pids := filepath.Join(dir, "backend-pids")
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_BACKEND_PIDS", pids)
	t.Setenv("VIALITE_HELPER_EXIT_BACKEND_ONCE", "static")
	t.Setenv("VIALITE_HELPER_EXIT_BACKEND_MARKER", marker)
	t.Setenv("VIALITE_HELPER_EXIT_RELEASE_FILE", release)
	// VIALITE_HELPER_EXIT_CODE stays unset: exit 0 is a deliberate stop.

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		RestartPolicy: &RestartPolicy{
			MinBackoff: time.Millisecond,
			MaxBackoff: time.Millisecond,
			MaxRetries: 1,
		},
		AllowDynamicBackends: true,
		Backends:             []Backend{{Name: "static", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	if err := srv.WaitReady(context.Background()); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	addr, err := srv.AddBackend(context.Background(), Backend{Name: "session-1", Address: "127.0.0.1:25567"})
	if err != nil {
		t.Fatalf("AddBackend: %v", err)
	}
	staticPid := waitForRecordedPid(t, pids, "static", 0)

	// Let the static runtime stop deliberately (exit 0).
	if err := os.WriteFile(release, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start returned %v, want nil after a clean runtime exit", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not stop after the static runtime exited cleanly")
	}
	if srv.Healthy() {
		t.Error("server reports healthy after the runtime exited cleanly")
	}
	if got := recordedPids(t, pids, "static"); len(got) != 1 || got[0] != staticPid {
		t.Errorf("static runtime was restarted after a clean exit: pids=%v, want [%d]", got, staticPid)
	}
	eventuallyNotDialable(t, addr)
	if err := srv.Stop(context.Background()); err != nil && !errors.Is(err, ErrNotStarted) {
		t.Fatalf("Stop after the runner already returned: %v", err)
	}
}

// recordedPids returns the pids the helper recorded under label in path,
// oldest first. The helper appends "<label> <pid>" lines: the backend name for
// VIALITE_HELPER_BACKEND_PIDS (after it published that backend's listener) and
// "forked" for VIALITE_HELPER_FORKED_PIDS (before it published anything).
func recordedPids(t *testing.T, path, label string) []int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var pids []int
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		owner, rawPid, ok := strings.Cut(line, " ")
		if !ok || owner != label {
			continue
		}
		// A concurrently appended line can be read half-written; skip it and let
		// the caller's next poll see the complete line.
		if pid, err := strconv.Atoi(strings.TrimSpace(rawPid)); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// waitForRecordedPid waits (bounded) for the helper to record a pid under label
// that differs from exclude (0 = any) and returns it.
func waitForRecordedPid(t *testing.T, path, label string, exclude int) int {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		for _, pid := range recordedPids(t, path, label) {
			if pid != exclude {
				return pid
			}
		}
		select {
		case <-deadline:
			data, _ := os.ReadFile(path)
			t.Fatalf("no pid other than %d recorded as %s in %s (content: %q)",
				exclude, label, path, string(data))
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// TestSubprocessRunnerStopDuringRestartStopsTheRuntime is the regression guard
// for a runtime that outlived the runner.
//
// A crash sends the runner into a restart, and the restarted runtime sleeps
// before it publishes its listener (VIALITE_HELPER_READY_DELAY_MS), so the Stop
// below lands while the runner is still waiting for that listener. Before the
// fix, that path returned nil from the readiness wait without terminating the
// child it had just started: Start reported a clean stop while the runtime kept
// running and holding its loopback bind - exactly the "listener nobody owns"
// shape fail-closed startup guards against, and it left the test binary's
// stdout pipe open (go test: "Test I/O incomplete").
//
// The window is entered deterministically: the helper records every fork
// (VIALITE_HELPER_FORKED_PIDS) before it publishes anything, so the test waits
// for the restarted runtime's pid instead of sleeping.
func TestSubprocessRunnerStopDuringRestartStopsTheRuntime(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "crashed-once")
	forked := filepath.Join(dir, "forked-pids")
	bin := buildSubprocessHelper(t)
	t.Setenv("VIALITE_HELPER_FORKED_PIDS", forked)
	t.Setenv("VIALITE_HELPER_FAIL_ONCE", marker)
	t.Setenv("VIALITE_HELPER_READY_DELAY_MS", "800")

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		RestartPolicy: &RestartPolicy{
			MinBackoff: time.Millisecond,
			MaxBackoff: time.Millisecond,
			MaxRetries: 1,
		},
		ShutdownTimeout: time.Second,
		Backends:        []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	crashed := waitForRecordedPid(t, forked, "forked", 0)
	restarted := waitForRecordedPid(t, forked, "forked", crashed)

	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start returned %v, want nil", err)
	}
	waitForProcessExit(t, restarted)
}

// waitForHealthy polls until the server reports healthy again.
//
// Poll - do not sample - when the trigger was an observation the *runtime* made:
// the helper publishes its listener and records its pid as soon as it is exec'd,
// which can happen while the runner is still inside the fork/exec of that
// attempt and has not run its own bookkeeping yet (`r.healthy.Store(true)` comes
// after `cmd.Start()` returns). Measured on the 2-CPU pod: sampling right after
// the pid marker failed 4/150 runs under load with
// `started=true ready=true healthy=false`.
func waitForHealthy(t *testing.T, srv *Server) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !srv.Healthy() {
		select {
		case <-deadline:
			t.Fatal("server does not report healthy after the static runtime was restarted")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// waitForProcessExit asserts that pid is gone, bounded. A stopped server has
// already joined the children it started, so this returns immediately for
// correct code; a leaked runtime stays alive and trips it.
//
// The probe is unix-only (the Windows CI job cross-compiles this package but
// never runs it).
func waitForProcessExit(t *testing.T, pid int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("process liveness probe is unix-only")
	}
	deadline := time.After(2 * time.Second)
	for processAlive(pid) {
		select {
		case <-deadline:
			t.Fatalf("runtime pid %d is still alive after the server was stopped", pid)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// processAlive reports whether pid still exists (signal 0 probes without
// delivering anything).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

func eventuallyNotDialable(t *testing.T, addr string) {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err != nil {
			return
		}
		_ = conn.Close()
		select {
		case <-deadline:
			t.Fatalf("backend address %s is still dialable", addr)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func buildSubprocessHelper(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	bin := filepath.Join(dir, "vialite-helper")
	if err := os.WriteFile(src, []byte(subprocessHelperSource), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", bin, src)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build subprocess helper: %v\n%s", err, out)
	}
	return bin
}

const subprocessHelperSource = `package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type nativeConfig struct {
	Bind string ` + "`json:\"bind\"`" + `
	Backends []nativeBackend ` + "`json:\"backends\"`" + `
}

type nativeBackend struct {
	Name string ` + "`json:\"name\"`" + `
	Bind string ` + "`json:\"bind\"`" + `
}

// recordPid appends "<label> <pid>" to path so tests can observe WHICH process
// did what instead of assuming an ordering with a sleep.
func recordPid(path, label string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %d\n", label, os.Getpid())
	_ = f.Close()
}

func main() {
	// VIALITE_HELPER_FORKED_PIDS records "<label> <pid>" ("forked <pid>") as the
	// first thing this instance does, so a test can tell that a runtime was
	// forked before it published anything - the only way to observe the window
	// where a runtime exists but is not ready yet.
	if path := os.Getenv("VIALITE_HELPER_FORKED_PIDS"); path != "" {
		recordPid(path, "forked")
	}
	// VIALITE_HELPER_ARGV records "<pid>	<args joined by spaces>" so a test can
	// assert which runtime flags a process was started with (and that a static
	// runtime is not given dynamic-backend flags).
	if path := os.Getenv("VIALITE_HELPER_ARGV"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d	%s\n", os.Getpid(), strings.Join(os.Args[1:], " "))
			_ = f.Close()
		}
	}
	if marker := os.Getenv("VIALITE_HELPER_FAIL_ONCE"); marker != "" {
		if _, err := os.Stat(marker); os.IsNotExist(err) {
			_ = os.WriteFile(marker, []byte("1"), 0o644)
			os.Exit(7)
		}
	}
	cfgPath := ""
	for i, arg := range os.Args {
		if arg == "--config" && i+1 < len(os.Args) {
			cfgPath = os.Args[i+1]
			break
		}
	}
	if cfgPath == "" {
		os.Exit(2)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		os.Exit(3)
	}
var cfg nativeConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		os.Exit(4)
	}
	binds := []string{cfg.Bind}
	if len(cfg.Backends) > 0 {
		binds = binds[:0]
		for _, backend := range cfg.Backends {
			if backend.Bind != "" {
				binds = append(binds, backend.Bind)
			}
		}
	}
	if len(binds) == 0 {
		os.Exit(5)
	}
	if delay := os.Getenv("VIALITE_HELPER_READY_DELAY_MS"); delay != "" {
		d, err := time.ParseDuration(delay + "ms")
		if err == nil {
			time.Sleep(d)
		}
	}
	// VIALITE_HELPER_SKIP_BIND models a runtime that stays alive but never
	// publishes its backend listener (the readiness wait must bound and name it).
	if os.Getenv("VIALITE_HELPER_SKIP_BIND") != "" {
		select {}
	}
	for _, bind := range binds {
		ln, err := net.Listen("tcp", bind)
		if err != nil {
			os.Exit(5)
		}
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				_ = conn.Close()
			}
		}()
	}
	if path := os.Getenv("VIALITE_HELPER_RESTARTED"); path != "" {
		_ = os.WriteFile(path, []byte("1"), 0o644)
	}
	// VIALITE_HELPER_BACKEND_PIDS records "<backend-name> <pid>" for every backend
	// this instance published a listener for, so a test can prove WHICH process
	// owns a backend (e.g. that a restart produced a new owner) instead of
	// assuming an ordering with a sleep.
	if path := os.Getenv("VIALITE_HELPER_BACKEND_PIDS"); path != "" {
		for _, backend := range cfg.Backends {
			recordPid(path, backend.Name)
		}
	}
	// VIALITE_HELPER_EXIT_BACKEND_ONCE=<name> makes the instance owning that
	// backend exit once. The exit is held until
	// VIALITE_HELPER_EXIT_RELEASE_FILE exists (bounded), so the test owns the
	// ordering; VIALITE_HELPER_EXIT_CODE selects 0 (deliberate stop) or a
	// non-zero crash the runner's restart policy owns. Default 0.
	if target := os.Getenv("VIALITE_HELPER_EXIT_BACKEND_ONCE"); target != "" {
		marker := os.Getenv("VIALITE_HELPER_EXIT_BACKEND_MARKER")
		if marker != "" {
			ownsTarget := false
			for _, backend := range cfg.Backends {
				if backend.Name == target {
					ownsTarget = true
				}
			}
			if ownsTarget {
				if _, err := os.Stat(marker); os.IsNotExist(err) {
					_ = os.WriteFile(marker, []byte("1"), 0o644)
					if release := os.Getenv("VIALITE_HELPER_EXIT_RELEASE_FILE"); release != "" {
						deadline := time.Now().Add(10 * time.Second)
						for {
							if _, err := os.Stat(release); err == nil {
								break
							}
							if time.Now().After(deadline) {
								break
							}
							time.Sleep(2 * time.Millisecond)
						}
					}
					code := 0
					if raw := os.Getenv("VIALITE_HELPER_EXIT_CODE"); raw != "" {
						if parsed, err := strconv.Atoi(raw); err == nil {
							code = parsed
						}
					}
					os.Exit(code)
				}
			}
		}
	}
	if os.Getenv("VIALITE_HELPER_EXIT_AFTER_READY") != "" {
		time.Sleep(50 * time.Millisecond)
		return
	}
	select {}
}
`

// TestSubprocessRejectsBindOwnedByAnotherProcess is the regression guard for the
// shape measured on 2026-09-27 (kanban t_c79737e4, row f3).
//
// `via.bind` names a fixed loopback port, a foreign process already holds it, and
// the runtime therefore can never own its backend listener. Readiness used to be
// decided by dialing the configured address alone, which the foreign listener
// satisfies, so the Server reported ready and Gate started "healthy" with a
// runtime that was already gone: every join then failed with the misleading
// `vialite: not started` and the real backend was never contacted. A pinned bind
// the runtime cannot own must fail closed and name the address.
func TestSubprocessRejectsBindOwnedByAnotherProcess(t *testing.T) {
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold bind port: %v", err)
	}
	defer holder.Close()
	heldAddr := holder.Addr().String()
	go func() {
		for {
			conn, err := holder.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	bin := buildSubprocessHelper(t)
	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		Bind:       heldAddr, // operator pinned the port another process owns
		Backends:   []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	readyCtx, cancelReady := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelReady()
	err = srv.WaitReady(readyCtx)
	if err == nil {
		cancel()
		<-done
		t.Fatalf("WaitReady = nil with bind %s owned by another process: a runtime that cannot "+
			"own its listener must not report ready", heldAddr)
	}
	if !strings.Contains(err.Error(), heldAddr) {
		t.Errorf("startup error %q does not name the bind address %s", err, heldAddr)
	}
	if !strings.Contains(err.Error(), "lobby") {
		t.Errorf("startup error %q does not name the backend whose listener could not be published", err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Start did not return")
	}
}

// TestSubprocessReadinessNeverOutlivesTheSubprocess pins the ordering invariant of
// the readiness wait: a dialable address is not proof that *this* runtime owns the
// listener, so an already-exited subprocess must win over the dialable check.
func TestSubprocessReadinessNeverOutlivesTheSubprocess(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan error, 1)
	exitErr := errors.New("exit status 5")
	done <- exitErr
	backends := map[string]string{"lobby": ln.Addr().String()}

	processDone, err := waitBackendListeners(context.Background(), done, backends)
	if err == nil {
		t.Fatalf("waitBackendListeners reported ready (processDone=%t) although the subprocess had "+
			"already exited", processDone)
	}
	if !processDone {
		t.Errorf("processDone = false, want true: the exit was observed, not just dialability")
	}
	if !errors.Is(err, exitErr) {
		t.Errorf("error = %v, want the subprocess exit %v", err, exitErr)
	}
	if !errors.Is(err, errSubprocessExitedBeforeReady) && !errors.Is(err, exitErr) {
		t.Errorf("error = %v, want the subprocess-exit reason", err)
	}
}

// TestSubprocessNotReadyErrorNamesTheBind limits the "did not become ready" wait:
// when the runtime stays alive but never publishes its listener, the error must
// name the address it was supposed to publish and the stage that failed, not just
// say "not ready".
func TestSubprocessNotReadyErrorNamesTheBind(t *testing.T) {
	t.Setenv("VIALITE_HELPER_SKIP_BIND", "1")
	bin := buildSubprocessHelper(t)

	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		Bind:       "127.0.0.1:0",
		Backends:   []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	// The runner applies its own 10s readiness fallback when the Start context has
	// no deadline, so observe from outside that bound.
	readyCtx, cancelReady := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelReady()
	err = srv.WaitReady(readyCtx)
	if err == nil {
		cancel()
		t.Fatal("WaitReady = nil although the runtime never published its listener")
	}
	if !strings.Contains(err.Error(), "did not become ready") {
		t.Errorf("error = %v, want the bounded readiness failure", err)
	}
	if !strings.Contains(err.Error(), "127.0.0.1:") {
		t.Errorf("error %q does not name the address that never became ready", err)
	}
	if !strings.Contains(err.Error(), "lobby") {
		t.Errorf("error %q does not name the backend", err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Start did not return")
	}
}

// TestSubprocessRunnerRefusesSecondDynamicBackendOnReservedAddress is the
// regression guard for the shape measured on 2026-10-20 (kanban t_40da126d,
// moxy-bedrock-e2e silent-stall arm).
//
// A dynamic backend only knows its loopback port after
// dynamicLoopbackBackendAddress has reserved it, and that reservation is a
// listen(:0) that is closed again before the runtime binds it. Two joins in one
// burst can therefore be handed the SAME port: the first runtime binds it, the
// second dies with "bind(..) failed with error(-98): Address already in use",
// and readiness - decided by dialing the address - is satisfied by the first
// runtime. Gate then dials the second backend's published address, the first
// runtime serves it (its route belongs to another session), and the join stalls
// silently in config state while both player connections wait for packets that
// the served session cannot produce.
//
// An address already handed to a live dynamic backend must never be published a
// second time: fail closed and name the address and the backend.
func TestSubprocessRunnerRefusesSecondDynamicBackendOnReservedAddress(t *testing.T) {
	// A runtime that delays its bind keeps the address unbound long enough for a
	// second dynamic add in the same burst to be handed the same port.
	t.Setenv("VIALITE_HELPER_READY_DELAY_MS", "400")

	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve shared address: %v", err)
	}
	sharedAddr := reserved.Addr().String()
	_ = reserved.Close()

	original := allocateDynamicBackendAddress
	allocateDynamicBackendAddress = func(string) (string, error) { return sharedAddr, nil }
	t.Cleanup(func() { allocateDynamicBackendAddress = original })

	bin := buildSubprocessHelper(t)
	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		Backends:   []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	readyCtx, cancelReady := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelReady()
	if err := srv.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	first, err := srv.AddBackend(ctx, Backend{Name: "dyn-1", Address: "127.0.0.1:25566"})
	if err != nil {
		t.Fatalf("AddBackend(dyn-1): %v", err)
	}
	if first != sharedAddr {
		t.Fatalf("AddBackend(dyn-1) = %q, want the reserved address %q", first, sharedAddr)
	}

	second, err := srv.AddBackend(ctx, Backend{Name: "dyn-2", Address: "127.0.0.1:25567"})
	if err == nil {
		t.Fatalf("AddBackend(dyn-2) published %q although %s already belongs to dyn-1: a runtime that "+
			"cannot own its listener must not be published - joins routed there stall silently in "+
			"config state", second, sharedAddr)
	}
	if !strings.Contains(err.Error(), sharedAddr) {
		t.Errorf("error %q does not name the address %s", err, sharedAddr)
	}
	if !strings.Contains(err.Error(), "dyn-2") {
		t.Errorf("error %q does not name the backend dyn-2", err)
	}
}

// TestDynamicBackendAddressAvoidsEphemeralPortRange pins the collision fix for
// the 2026-10-20 stall arm (kanban t_40da126d): a dynamic backend's port is
// reserved with listen(:0) and closed again before the runtime binds it, so a
// port inside the kernel's ephemeral range can be taken by any socket the same
// process allocates in that window - Gate's per-join bridge listener is one -
// and the runtime then dies with "Address already in use" while the supervisor
// publishes the address anyway. Allocating outside the ephemeral range removes
// the window.
func TestDynamicBackendAddressAvoidsEphemeralPortRange(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 32; i++ {
		addr, err := dynamicLoopbackBackendAddress("127.0.0.1:0")
		if err != nil {
			t.Fatalf("dynamicLoopbackBackendAddress: %v", err)
		}
		_, portStr, err := net.SplitHostPort(addr)
		if err != nil {
			t.Fatalf("split %q: %v", addr, err)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil {
			t.Fatalf("port %q: %v", portStr, err)
		}
		if port < dynamicBackendPortRangeStart || port > dynamicBackendPortRangeEnd {
			t.Fatalf("dynamic backend address %s is outside the reserved range %d-%d: "+
				"a port in the ephemeral range can be taken by another socket before the runtime binds it",
				addr, dynamicBackendPortRangeStart, dynamicBackendPortRangeEnd)
		}
		// Repeats are legitimate: each probe closes its listener before it
		// returns, so the address is free again. What must not happen is a
		// port from the ephemeral range (the assertion above), and a second
		// concurrent reservation of a live port is covered by
		// TestSubprocessRunnerRefusesSecondDynamicBackendOnReservedAddress.
		seen[addr] = true
	}
	if len(seen) == 0 {
		t.Fatal("no dynamic backend address was allocated")
	}
}

// TestSubprocessDynamicBackendRejectsForeignListener is the regression guard for
// the silent-stall shape: readiness is decided by dialling the address, which a
// foreign listener satisfies. Here the runtime never binds anything and the
// test holds the address, so a published backend would route Gate's joins into
// the test's socket - measured as a config-state stall with no error anywhere.
// The add must fail closed and name the address and the backend.
func TestSubprocessDynamicBackendRejectsForeignListener(t *testing.T) {
	// The runtime is alive but has not bound its listener yet (the 800 ms delay
	// covers the whole readiness decision), so only the dial-based verdict can
	// see a listener there - and that listener is the test's.
	t.Setenv("VIALITE_HELPER_READY_DELAY_MS", "800")

	foreign, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold foreign listener: %v", err)
	}
	defer foreign.Close()
	go func() {
		for {
			conn, err := foreign.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	foreignAddr := foreign.Addr().String()

	original := allocateDynamicBackendAddress
	allocateDynamicBackendAddress = func(string) (string, error) { return foreignAddr, nil }
	t.Cleanup(func() { allocateDynamicBackendAddress = original })

	bin := buildSubprocessHelper(t)
	opts, err := Options{
		Mode:       ModeSubprocess,
		BinaryPath: bin,
		Backends:   []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	readyCtx, cancelReady := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelReady()
	if err := srv.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	addr, err := srv.AddBackend(ctx, Backend{Name: "dyn-foreign", Address: "127.0.0.1:25567"})
	if err == nil {
		t.Fatalf("AddBackend published %q for dyn-foreign although the listener there belongs to another "+
			"process: joins routed there reach a foreign session and stall silently", addr)
	}
	if !errors.Is(err, ErrAddressNotOwned) {
		t.Errorf("error = %v, want ErrAddressNotOwned", err)
	}
	if !strings.Contains(err.Error(), foreignAddr) {
		t.Errorf("error %q does not name the address %s", err, foreignAddr)
	}
	if !strings.Contains(err.Error(), "dyn-foreign") {
		t.Errorf("error %q does not name the backend dyn-foreign", err)
	}
}

// TestDynamicBackendAddressFailsClosedWhenTheRangeIsFull pins the rule that an
// exhausted reserved range is an error, never a fallback to a kernel-chosen
// ephemeral port: the fallback re-opens the collision window the reserved range
// exists to close (kanban t_40da126d).
func TestDynamicBackendAddressFailsClosedWhenTheRangeIsFull(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer held.Close()
	_, portStr, err := net.SplitHostPort(held.Addr().String())
	if err != nil {
		t.Fatalf("split %q: %v", held.Addr(), err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("port %q: %v", portStr, err)
	}

	start, end := dynamicBackendPortRangeStart, dynamicBackendPortRangeEnd
	dynamicBackendPortRangeStart, dynamicBackendPortRangeEnd = port, port
	t.Cleanup(func() { dynamicBackendPortRangeStart, dynamicBackendPortRangeEnd = start, end })

	addr, err := reserveLoopbackAddress("127.0.0.1")
	if err == nil {
		t.Fatalf("reserveLoopbackAddress returned %q while the reserved range %d-%d was full: a "+
			"kernel-chosen fallback port can be taken by another listener before the runtime binds "+
			"it, which is the collision this range exists to remove", addr, port, port)
	}
	if !errors.Is(err, ErrDynamicAddressExhausted) {
		t.Fatalf("reserveLoopbackAddress error = %v, want ErrDynamicAddressExhausted", err)
	}
}

// TestSubprocessDynamicBackendUsesEmbedderAllocator is the adoption guard for the
// one-allocator rule: an embedder that owns the process's loopback allocator (Gate
// passes pkg/util/loopback's Reserve) must have its address used for the child, and
// must get the address back when the backend goes away.
func TestSubprocessDynamicBackendUsesEmbedderAllocator(t *testing.T) {
	bin := buildSubprocessHelper(t)

	var (
		mu       sync.Mutex
		hosts    []string
		reserved []string
		released []string
	)
	reserve := func(host string) (string, func(), error) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", nil, err
		}
		addr := ln.Addr().String()
		_ = ln.Close()
		mu.Lock()
		hosts = append(hosts, host)
		reserved = append(reserved, addr)
		mu.Unlock()
		return addr, func() {
			mu.Lock()
			released = append(released, addr)
			mu.Unlock()
		}, nil
	}

	opts, err := Options{
		Mode:                   ModeSubprocess,
		BinaryPath:             bin,
		AllowDynamicBackends:   true,
		Backends:               []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
		ReserveLoopbackAddress: reserve,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()

	readyCtx, cancelReady := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelReady()
	if err := srv.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	addr, err := srv.AddBackend(ctx, Backend{Name: "dyn-1", Address: "127.0.0.1:25566"})
	if err != nil {
		t.Fatalf("AddBackend(dyn-1): %v", err)
	}
	mu.Lock()
	if len(reserved) != 1 {
		mu.Unlock()
		t.Fatalf("embedder allocator was called %d times, want exactly 1", len(reserved))
	}
	want := reserved[0]
	if hosts[0] != "127.0.0.1" {
		mu.Unlock()
		t.Fatalf("embedder allocator host = %q, want 127.0.0.1", hosts[0])
	}
	mu.Unlock()
	if addr != want {
		t.Fatalf("AddBackend published %q, but the embedder allocator reserved %q: the child was not "+
			"told to bind the address the allocator owns", addr, want)
	}

	if err := srv.RemoveBackend(ctx, "dyn-1"); err != nil {
		t.Fatalf("RemoveBackend(dyn-1): %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(released) != 1 || released[0] != want {
		t.Fatalf("embedder allocator releases = %v, want exactly [%s] once the backend is gone", released, want)
	}
}

// TestSubprocessDynamicBackendReleasesEmbedderReservationOnFailure pins the other
// half of the hook contract: a backend that never becomes ready must give its
// reserved address back exactly once, so a failing join cannot leak ports out of
// the embedder's range.
func TestSubprocessDynamicBackendReleasesEmbedderReservationOnFailure(t *testing.T) {
	bin := buildSubprocessHelper(t)

	// Held by this test, so the child cannot bind it and never becomes ready.
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer held.Close()

	var (
		mu       sync.Mutex
		releases int
	)
	reserve := func(string) (string, func(), error) {
		return held.Addr().String(), func() {
			mu.Lock()
			releases++
			mu.Unlock()
		}, nil
	}

	opts, err := Options{
		Mode:                   ModeSubprocess,
		BinaryPath:             bin,
		AllowDynamicBackends:   true,
		Backends:               []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
		ShutdownTimeout:        2 * time.Second,
		ReserveLoopbackAddress: reserve,
	}.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}

	srv := &Server{opts: opts, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Start(ctx) }()
	readyCtx, cancelReady := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelReady()
	if err := srv.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	addCtx, cancelAdd := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelAdd()
	if addr, err := srv.AddBackend(addCtx, Backend{Name: "dyn-1", Address: "127.0.0.1:25566"}); err == nil {
		t.Fatalf("AddBackend(dyn-1) published %q although the address was held by another listener", addr)
	}
	mu.Lock()
	defer mu.Unlock()
	if releases != 1 {
		t.Fatalf("embedder allocator releases = %d, want exactly 1 after a failed add", releases)
	}
}

// startDynamicTestServer starts a subprocess Server whose options carry the
// dynamic-backend bounds under test and returns it with a cleanup.
func startDynamicTestServer(t *testing.T, opts Options) *Server {
	t.Helper()
	validated, err := opts.validate()
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	srv := &Server{opts: validated, runner: &subprocessRunner{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()
	t.Cleanup(func() {
		_ = srv.Stop(context.Background())
		cancel()
		<-done
	})
	readyCtx, cancelReady := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelReady()
	if err := srv.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	return srv
}

// TestSubprocessRunnerBoundsDynamicBackends guards the memory bound: every
// dynamic backend is its own native runtime process, so with
// MaxDynamicBackends set an addition beyond the limit must be refused instead
// of forking another ~148-204 MB runtime, and a slot must be reusable once a
// dynamic backend is removed.
func TestSubprocessRunnerBoundsDynamicBackends(t *testing.T) {
	bin := buildSubprocessHelper(t)
	srv := startDynamicTestServer(t, Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
		MaxDynamicBackends:   2,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, name := range []string{"session-1", "session-2"} {
		if _, err := srv.AddBackend(ctx, Backend{Name: name, Address: "127.0.0.1:25566"}); err != nil {
			t.Fatalf("AddBackend(%s): %v", name, err)
		}
	}
	_, err := srv.AddBackend(ctx, Backend{Name: "session-3", Address: "127.0.0.1:25567"})
	if !errors.Is(err, ErrDynamicBackendsExhausted) {
		t.Fatalf("AddBackend(session-3) error = %v, want ErrDynamicBackendsExhausted", err)
	}
	if err != nil && !strings.Contains(err.Error(), "2 of 2") {
		t.Fatalf("AddBackend(session-3) error %q does not name the limit", err)
	}
	if err := srv.RemoveBackend(ctx, "session-1"); err != nil {
		t.Fatalf("RemoveBackend(session-1): %v", err)
	}
	if _, err := srv.AddBackend(ctx, Backend{Name: "session-3", Address: "127.0.0.1:25567"}); err != nil {
		t.Fatalf("AddBackend(session-3) after a slot was freed: %v", err)
	}
}

// TestSubprocessRunnerDynamicBackendSlotIsHeldWhileChildStarts guards that the
// bound counts a runtime that is still starting: its memory is already
// allocated before its listener is published, so a burst of registrations must
// not slip past the limit through the pending window.
func TestSubprocessRunnerDynamicBackendSlotIsHeldWhileChildStarts(t *testing.T) {
	bin := buildSubprocessHelper(t)
	forked := filepath.Join(t.TempDir(), "forked")
	t.Setenv("VIALITE_HELPER_FORKED_PIDS", forked)
	t.Setenv("VIALITE_HELPER_READY_DELAY_MS", "600")

	srv := startDynamicTestServer(t, Options{
		Mode:                 ModeSubprocess,
		BinaryPath:           bin,
		AllowDynamicBackends: true,
		MaxDynamicBackends:   1,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	firstDone := make(chan error, 1)
	go func() {
		_, err := srv.AddBackend(ctx, Backend{Name: "session-1", Address: "127.0.0.1:25566"})
		firstDone <- err
	}()
	// The helper records its fork before it publishes anything, so the first
	// child definitely exists (and holds the only slot) once this returns.
	waitForRecordedPid(t, forked, "forked", 0)

	_, err := srv.AddBackend(ctx, Backend{Name: "session-2", Address: "127.0.0.1:25567"})
	if !errors.Is(err, ErrDynamicBackendsExhausted) {
		t.Fatalf("AddBackend(session-2) while session-1 was starting = %v, want ErrDynamicBackendsExhausted", err)
	}
	if err := <-firstDone; err != nil {
		t.Fatalf("AddBackend(session-1): %v", err)
	}
	if err := srv.RemoveBackend(ctx, "session-1"); err != nil {
		t.Fatalf("RemoveBackend(session-1): %v", err)
	}
	if _, err := srv.AddBackend(ctx, Backend{Name: "session-2", Address: "127.0.0.1:25567"}); err != nil {
		t.Fatalf("AddBackend(session-2) after the slot was freed: %v", err)
	}
}

// TestSubprocessRunnerDynamicBackendMemoryCapArgs guards the flags a
// dynamic-backend child is started with: the heap, heap-free and processor cap
// that shrink one runtime from ~204 MB Pss to ~148 MB, and the direct-memory
// cap that bounds translation buffers under load. A static runtime serves many
// players, so it must NOT receive these single-session flags.
func TestSubprocessRunnerDynamicBackendMemoryCapArgs(t *testing.T) {
	bin := buildSubprocessHelper(t)
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("VIALITE_HELPER_ARGV", argv)

	srv := startDynamicTestServer(t, Options{
		Mode:                   ModeSubprocess,
		BinaryPath:             bin,
		AllowDynamicBackends:   true,
		DynamicBackendMemoryMB: 128,
		Backends:               []Backend{{Name: "lobby", Address: "127.0.0.1:25566"}},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := srv.AddBackend(ctx, Backend{Name: "session-1", Address: "127.0.0.1:25567"}); err != nil {
		t.Fatalf("AddBackend(session-1): %v", err)
	}
	data, err := os.ReadFile(argv)
	if err != nil {
		t.Fatalf("read recorded argv: %v", err)
	}
	var staticLine, dynamicLine string
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("recorded %d runtime argv lines, want 2 (static + dynamic): %q", len(lines), string(data))
	}
	staticLine = lines[0]
	dynamicLine = lines[1]
	if strings.Contains(staticLine, "-Xmx") {
		t.Fatalf("static runtime got dynamic-backend memory flags: %q", staticLine)
	}
	for _, want := range []string{
		"-Xmx128m",
		"-XX:MaxHeapFree=4m",
		"-XX:ActiveProcessorCount=1",
		"-XX:MaxDirectMemorySize=32m",
		"-Dio.netty.maxDirectMemory=33554432",
		"--config",
	} {
		if !strings.Contains(dynamicLine, want) {
			t.Fatalf("dynamic runtime argv %q is missing %q", dynamicLine, want)
		}
	}
}

// TestOptionsValidateRejectsInvalidDynamicBounds guards that a nonsensical
// bound fails at validate instead of at the first registration, and that a
// heap too small to load Via's mappings is refused up front.
func TestOptionsValidateRejectsInvalidDynamicBounds(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		want error
	}{
		{
			name: "negative limit",
			opts: Options{Mode: ModeSubprocess, AllowDynamicBackends: true, MaxDynamicBackends: -1},
			want: ErrInvalidDynamicBackendLimit,
		},
		{
			name: "negative memory",
			opts: Options{Mode: ModeSubprocess, AllowDynamicBackends: true, DynamicBackendMemoryMB: -1},
			want: ErrInvalidDynamicBackendMemory,
		},
		{
			name: "memory below minimum",
			opts: Options{Mode: ModeSubprocess, AllowDynamicBackends: true, DynamicBackendMemoryMB: 8},
			want: ErrInvalidDynamicBackendMemory,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.opts.validate(); !errors.Is(err, tc.want) {
				t.Fatalf("validate() error = %v, want %v", err, tc.want)
			}
		})
	}
}
