package power

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLinuxAcquireReportsDeniedLock(t *testing.T) {
	installInhibitor(t, "echo 'lock denied' >&2\nexit 1\n")
	if _, _, err := acquire(); err == nil || !strings.Contains(err.Error(), "lock denied") {
		t.Fatalf("expected the lock failure, got %v", err)
	}
}

func TestLinuxReleaseClosesInhibitorPipe(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "released")
	t.Setenv("OPEN_BOOK_TEST_RELEASED", marker)
	installInhibitor(t, `
while [ "$#" -gt 0 ] && [ "$1" != -- ]; do shift; done
[ "$#" -gt 1 ] || exit 1
shift
"$@" || exit
printf 'released' > "$OPEN_BOOK_TEST_RELEASED"
`)
	release, lost, err := acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("helper exited before release, marker stat error: %v", err)
	}
	release()
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("release did not close the pipe and wait for the inhibitor", err)
	}
	select {
	case err, ok := <-lost:
		if ok {
			t.Fatalf("normal release reported loss: %v", err)
		}
	default:
	}
}

func TestLinuxAcquireReportsInhibitorExit(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("OPEN_BOOK_TEST_PID", pidFile)
	installInhibitor(t, `
printf '%s' "$$" > "$OPEN_BOOK_TEST_PID"
while [ "$#" -gt 0 ] && [ "$1" != -- ]; do shift; done
[ "$#" -gt 1 ] || exit 1
shift
exec "$@"
`)
	release, lost, err := acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Release()
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-lost:
		if err == nil {
			t.Fatal("expected a loss error after killing the inhibitor")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("unexpected inhibitor exit went unreported")
	}
}

func installInhibitor(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
