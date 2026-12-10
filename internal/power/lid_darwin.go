package power

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed lid_guard.sh
var lidGuard string

//go:embed lid_supervisor.sh
var lidSupervisor string

// Keep the original privileged lock and recovery journal shared with Open Book
// so an upgrade cannot race the previous version while it restores macOS sleep.
const lidLockStatus = "/private/var/run/org.openbook.lid/status"

type darwinLid struct {
	mu sync.Mutex
	LidStatus
	dir        string
	cancel     context.CancelFunc
	lastUpdate time.Time
	holding    bool
	guardSeen  bool
	restoreDir string
	restoreBy  time.Time
}

func createLidMode() lidMode {
	out, err := exec.Command("/usr/sbin/ioreg", "-rd1", "-c", "IOPMrootDomain").Output()
	if err != nil || !bytes.Contains(out, []byte(`"AppleClamshellState"`)) {
		return nil
	}
	return &darwinLid{LidStatus: LidStatus{LidProtectionAvailable: true}}
}

func (l *darwinLid) Enable(allowed bool, language string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !allowed {
		l.stopLocked()
		l.LidProtectionError = ""
		return
	}
	if l.dir != "" {
		return
	}
	l.LidProtectionError = ""
	dir, err := os.MkdirTemp("/private/tmp", "wakehinge-lid.")
	if err != nil {
		l.LidProtectionError = "Kapak koruması için çalışma dizini oluşturulamadı."
		return
	}
	l.dir = dir
	l.LidProtection = true
	l.LidProtectionPending = true
	l.lastUpdate = time.Time{}
	l.holding = false
	l.guardSeen = false
	if err := l.updateMarker("permit"); err != nil {
		l.failLocked("Kapak koruması için yerel izin başlatılamadı.")
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	go l.authorize(ctx, dir, language)
}

func lidGuardCommand(dir string, pid int) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	// Keep the privileged helper in the AppleScript invocation. macOS's nohup
	// tries to detach from the authorization session and can exit before exec.
	return fmt.Sprintf("umask 077; exec /usr/bin/lockf -k -t 3 /private/var/run/org.openbook.lid.lock /bin/sh -c %s -- %s %s %d </dev/null",
		quote(lidSupervisor), quote(lidGuard), quote(dir), pid)
}

func (l *darwinLid) authorize(ctx context.Context, dir, language string) {
	prompt := "WakeHinge kapak kapalıyken uyku korumasını etkinleştirmek istiyor."
	if language == "en" {
		prompt = "WakeHinge wants to keep your Mac awake while the lid is closed."
	}
	const script = `on run argv
do shell script (item 1 of argv) with prompt (item 2 of argv) with administrator privileges
end run`
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script, "--", lidGuardCommand(dir, os.Getpid()), prompt)
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.CombinedOutput()

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dir != dir || ctx.Err() != nil {
		return
	}
	switch {
	case strings.Contains(string(out), "(-128)"):
		l.failLocked("Kapak koruması için yönetici onayı iptal edildi.")
	case readGuardState(dir) == "restore-failed":
		l.failLocked("macOS önceki uyku ayarını doğrulayamadı. Kurtarma, bir sonraki sistem açılışında yeniden denenecek.")
	case strings.Contains(string(out), "lockf:"):
		l.failLocked("Kapak korumasının sistem kilidi alınamadı. Uygulamadan çıkıp tekrar açın.")
	case err == nil:
		l.failLocked("Kapak koruması yardımcı işlemi beklenmedik şekilde durdu.")
	default:
		l.failLocked("macOS kapak koruması yardımcı işlemini çalıştıramadı.")
	}
}

func (l *darwinLid) Update(protecting bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	if l.restoreDir != "" {
		switch readGuardState(l.restoreDir) {
		case "restore-failed":
			l.LidProtectionError = "macOS önceki uyku ayarını doğrulayamadı. Kurtarma, bir sonraki sistem açılışında yeniden denenecek."
			l.restoreDir = ""
		case "ready":
			l.restoreDir = ""
		default:
			if !now.Before(l.restoreBy) {
				l.restoreDir = ""
			}
		}
	}
	l.LidProtectionRestoring = l.restoreDir != ""
	if l.dir == "" {
		return
	}
	if !protecting && l.holding {
		_ = os.Remove(filepath.Join(l.dir, "hold"))
	}
	if now.Sub(l.lastUpdate) >= time.Second || l.holding != protecting {
		if err := l.updateMarker("permit"); err != nil {
			l.failLocked("Kapak koruması için yerel sinyal güncellenemedi.")
			return
		}
		if protecting {
			if err := l.updateMarker("hold"); err != nil {
				l.failLocked("Kapak koruması başlatılamadı.")
				return
			}
		}
		l.lastUpdate = now
		l.holding = protecting
	}

	state := readGuardState(l.dir)
	switch state {
	case "active", "ready":
		l.guardSeen = true
		l.LidProtectionPending = false
		l.LidProtectionActive = state == "active"
		l.LidProtectionRestoring = state == "active" && !protecting
	case "restore-failed":
		l.failLocked("macOS önceki uyku ayarını doğrulayamadı. Kurtarma, bir sonraki sistem açılışında yeniden denenecek.")
	case "failed":
		l.failLocked("macOS kapak korumasını uygulayamadı.")
	default:
		if l.guardSeen {
			l.LidProtectionActive = false
		}
	}
}

func readGuardState(dir string) string {
	info, err := os.Stat(lidLockStatus)
	if err != nil {
		return ""
	}
	raw, err := os.ReadFile(lidLockStatus)
	if err != nil {
		return ""
	}
	marker, state, ok := strings.Cut(strings.TrimSpace(string(raw)), " ")
	if ok && marker == filepath.Base(dir) && (state == "restore-failed" || time.Since(info.ModTime()) <= 4*time.Second) {
		return state
	}
	return ""
}

func (l *darwinLid) updateMarker(name string) error {
	p := filepath.Join(l.dir, name)
	now := time.Now()
	if err := os.Chtimes(p, now, now); err == nil {
		return nil
	}
	return os.WriteFile(p, nil, 0600)
}

func (l *darwinLid) failLocked(message string) {
	l.stopLocked()
	l.LidProtectionError = message
}

func (l *darwinLid) stopLocked() {
	if l.dir != "" {
		guardRunning := l.guardSeen || readGuardState(l.dir) != ""
		if l.LidProtectionActive {
			l.restoreDir = l.dir
			l.restoreBy = time.Now().Add(6 * time.Second)
			l.LidProtectionRestoring = true
		}
		for _, name := range []string{"hold", "permit"} {
			_ = os.Remove(filepath.Join(l.dir, name))
		}
		_ = os.Remove(l.dir)
		l.dir = ""
		if !guardRunning && l.cancel != nil {
			l.cancel()
		}
	}
	l.cancel = nil
	l.LidProtection = false
	l.LidProtectionActive = false
	l.LidProtectionPending = false
	l.holding = false
}

func (l *darwinLid) Snapshot() LidStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.LidStatus
}

func (l *darwinLid) Close() {
	l.Enable(false, "")
}
