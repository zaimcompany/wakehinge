package power

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLidGuardRestoresSleepWhenHoldEndsOrHeartbeatExpires(t *testing.T) {
	state := t.TempDir()
	sleepFlag := filepath.Join(state, "sleep-disabled")
	recovery := filepath.Join(state, "recovery.plist")
	fakePmset := filepath.Join(state, "pmset")
	fake := fmt.Sprintf(`#!/bin/sh
set -eu
case "$*" in
    -g) printf ' SleepDisabled %%s\n' "$(cat '%s')" ;;
    "-a disablesleep 0"|"-a disablesleep 1") printf '%%s' "$3" > '%s' ;;
    *) exit 1 ;;
esac
`, sleepFlag, sleepFlag)
	if err := os.WriteFile(fakePmset, []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sleepFlag, []byte("0"), 0600); err != nil {
		t.Fatal(err)
	}

	dir, err := os.MkdirTemp("/private/tmp", "wakehinge-lid.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	permit := filepath.Join(dir, "permit")
	hold := filepath.Join(dir, "hold")
	touch := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	touch(permit)
	touch(hold)

	script := strings.NewReplacer(
		"/usr/bin/pmset", fakePmset,
		"/private/var/run/org.openbook.lid", filepath.Join(state, "lock"),
		"/Library/LaunchDaemons/org.openbook.lid-recovery.plist", recovery,
	).Replace(lidGuardCommand(dir, os.Getpid()))
	const invoke = `on run argv
do shell script (item 1 of argv)
end run`
	cmd := exec.Command("/usr/bin/osascript", "-e", invoke, "--", script)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	defer cmd.Process.Signal(os.Interrupt)

	waitFlag := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
			got, err := os.ReadFile(sleepFlag)
			if err == nil && string(got) == want {
				return
			}
		}
		t.Fatalf("expected SleepDisabled %s", want)
	}
	waitFlag("1")
	select {
	case err := <-exited:
		t.Fatalf("AppleScript exited before the guard finished: %v", err)
	default:
	}
	if _, err := os.Stat(recovery); err != nil {
		t.Fatalf("no reboot recovery was installed: %v", err)
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	waitFlag("0")

	touch(hold)
	waitFlag("1")
	stale := time.Now().Add(-10 * time.Second)
	if err := os.Chtimes(permit, stale, stale); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("unexpected guard exit: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("guard kept running without a heartbeat")
	}
	waitFlag("0")
	if _, err := os.Stat(recovery); !os.IsNotExist(err) {
		t.Fatalf("reboot recovery should have been removed: %v", err)
	}
}

func TestLidSupervisorRestoresSleepAfterGuardIsKilled(t *testing.T) {
	dir := t.TempDir()
	flag := filepath.Join(dir, "sleep-disabled")
	recovery := filepath.Join(dir, "recovery.plist")
	fakePmset := filepath.Join(dir, "pmset")
	fake := fmt.Sprintf(`#!/bin/sh
case "$*" in
    -g) printf ' SleepDisabled %%s\n' "$(cat '%s')" ;;
    "-a disablesleep 0") printf '0' > '%s' ;;
    *) exit 1 ;;
esac
`, flag, flag)
	if err := os.WriteFile(fakePmset, []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	guard := fmt.Sprintf(`printf 1 > '%s'; touch '%s'; kill -KILL $$`, flag, recovery)
	script := strings.NewReplacer(
		"/usr/bin/pmset", fakePmset,
		"/private/var/run/org.openbook.lid", filepath.Join(dir, "lock"),
		"/Library/LaunchDaemons/org.openbook.lid-recovery.plist", recovery,
	).Replace(lidSupervisor)
	cmd := exec.Command("/bin/sh", "-c", script, "--", guard, dir, fmt.Sprint(os.Getpid()))
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected supervisor to report child unexpectedly killed: %s", output)
	}
	raw, err := os.ReadFile(flag)
	if err != nil || string(raw) != "0" {
		t.Fatalf("supervisor did not restore sleep: %q, %v", raw, err)
	}
	if _, err := os.Stat(recovery); !os.IsNotExist(err) {
		t.Fatalf("reboot recovery should have been removed: %v", err)
	}
}
