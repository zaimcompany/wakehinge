// Package update checks the official GitHub release and downloads a verified
// package only after a user requests one.
package update

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Status struct {
	State   string `json:"state"`
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

type Manager struct {
	mu          sync.Mutex
	status      Status
	asset       releaseAsset
	client      *http.Client
	osName      string
	arch        string
	executable  string
	downloadDir string
	ctx         context.Context
	cancel      context.CancelFunc
	work        sync.WaitGroup
}

func New(currentVersion, executable string) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		status: Status{Current: currentVersion, State: "idle", Message: "Güncellemeler henüz denetlenmedi."},
		client: &http.Client{Timeout: 3 * time.Minute, CheckRedirect: allowRedirect},
		osName: runtime.GOOS, arch: runtime.GOARCH, executable: executable,
		ctx: ctx, cancel: cancel,
	}
	if home, err := os.UserHomeDir(); err == nil {
		m.downloadDir = filepath.Join(home, "Downloads", "WakeHinge")
	}
	return m
}

// Run performs an initial check and repeats daily until the service shuts down.
func (m *Manager) Run(ctx context.Context) {
	defer func() {
		m.mu.Lock()
		m.cancel()
		m.mu.Unlock()
		m.work.Wait()
	}()
	if ctx.Err() != nil {
		return
	}
	m.Check()
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.Check()
		}
	}
}

func (m *Manager) Snapshot() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Manager) busy() bool {
	return m.ctx.Err() != nil || m.status.State == "checking" || m.status.State == "downloading"
}

func (m *Manager) Check() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy() {
		return m.status
	}
	checking := Status{Current: m.status.Current, State: "checking", Message: "GitHub sürümleri denetleniyor…"}
	m.status = checking
	m.work.Add(1)
	go func() {
		defer m.work.Done()
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		defer cancel()
		next, asset, err := m.checkRelease(ctx, checking.Current)
		if err != nil {
			next = Status{Current: checking.Current, State: "error", Message: err.Error()}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.status, m.asset = next, asset
	}()
	return checking
}

func (m *Manager) Download() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy() || m.asset.Name == "" {
		return m.status
	}
	asset := m.asset
	status := Status{Current: m.status.Current, Latest: m.status.Latest, State: "downloading", Message: "WakeHinge " + m.status.Latest + " indiriliyor ve doğrulanıyor…"}
	m.status = status
	m.work.Add(1)
	go func(next Status) {
		defer m.work.Done()
		path, err := m.download(m.ctx, asset)
		if err != nil {
			next.State, next.Message = "error", err.Error()
		} else {
			next.State, next.Message = "ready", "WakeHinge "+next.Latest+" doğrulandı ve kuruluma hazır."
			next.Path, next.SHA256 = path, asset.hash()
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.status = next
	}(status)
	return status
}

func versionNumbers(s string) ([3]uint64, error) {
	var v [3]uint64
	parts := strings.Split(s, ".")
	if len(parts) == len(v) {
		for i, p := range parts {
			n, err := strconv.ParseUint(p, 10, 64)
			if err != nil || strconv.FormatUint(n, 10) != p {
				return v, errors.New("Sürüm numarası okunamadı.")
			}
			v[i] = n
		}
		return v, nil
	}
	return v, errors.New("Sürüm numarası okunamadı.")
}

func newer(latest, current [3]uint64) bool {
	for i := range latest {
		if order := cmp.Compare(latest[i], current[i]); order != 0 {
			return order > 0
		}
	}
	return false
}

func packageName(version, osName, arch, executable string) string {
	if arch != "amd64" && arch != "arm64" {
		return ""
	}
	prefix := "wakehinge-" + version + "-"
	switch osName {
	case "darwin":
		return prefix + "macos-" + arch + ".zip"
	case "windows":
		return prefix + "windows-" + arch + ".zip"
	case "linux":
		if path.Clean(executable) == "/usr/bin/wakehinge" {
			return "wakehinge_" + version + "_" + arch + ".deb"
		}
		return prefix + "linux-" + arch + ".tar.gz"
	}
	return ""
}
