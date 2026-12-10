package power

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	LeaseDuration = 35 * time.Second
	HookDuration  = 2 * time.Hour
	retryInterval = 5 * time.Second
	maxJobs       = 128
)

var (
	ErrDisabled    = errors.New("Önce panelden korumayı açın.")
	ErrSignalsOff  = errors.New("AI sinyallerine panelden izin verin.")
	ErrUnknownJob  = errors.New("İşin süresi dolmuş veya koruma kapatılmış.")
	ErrInvalidName = errors.New("İş adı 1–100 karakter olmalı ve kontrol karakteri içermemeli.")
	ErrTooManyJobs = errors.New("En fazla 128 iş aynı anda çalışabilir.")
	ErrBackend     = errors.New("Sistem koruması başlatılamadı")
)

type Capabilities struct {
	IdleSleep string `json:"idleSleep"`
	LidSleep  string `json:"lidSleep"`
	Shutdown  string `json:"shutdown"`
}

type Job struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expiresAt"`
}

const ProtocolVersion = 5

type Status struct {
	LidStatus
	ProtocolVersion  int          `json:"protocolVersion"`
	Enabled          bool         `json:"enabled"`
	Protecting       bool         `json:"protecting"`
	SignalsAllowed   bool         `json:"signalsAllowed"`
	ManualUntil      *time.Time   `json:"manualUntil,omitempty"`
	ManualIndefinite bool         `json:"manualIndefinite"`
	Jobs             []Job        `json:"jobs"`
	Error            string       `json:"error,omitempty"`
	Platform         string       `json:"platform"`
	Capabilities     Capabilities `json:"capabilities"`
}

// BusyForUpdate includes pending work and the administrator's session-scoped
// lid permission, both of which would be lost if the service restarted.
func (s Status) BusyForUpdate() bool {
	return s.Protecting || len(s.Jobs) != 0 || s.ManualUntil != nil || s.ManualIndefinite ||
		s.LidProtection || s.LidProtectionActive || s.LidProtectionPending || s.LidProtectionRestoring
}

type Manager struct {
	mu               sync.Mutex
	acquire          func() (func(), <-chan error, error)
	now              func() time.Time
	jobs             map[string]Job
	enabled          bool
	signalsAllowed   bool
	manualUntil      time.Time
	manualIndefinite bool
	release          func()
	lost             <-chan error
	retryAt          time.Time
	backendError     error
	lastJobError     error
	lid              lidMode
}

func NewManager() *Manager {
	manager := newManager(acquire, time.Now)
	manager.lid = createLidMode()
	return manager
}

func newManager(acquire func() (func(), <-chan error, error), now func() time.Time) *Manager {
	return &Manager{acquire: acquire, now: now, jobs: make(map[string]Job), signalsAllowed: true}
}

func (m *Manager) SetEnabled(enabled bool) Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.enabled = enabled
	if !enabled {
		clear(m.jobs)
		m.manualUntil = time.Time{}
		m.manualIndefinite = false
		m.lastJobError = nil
	}
	return m.status()
}

func (m *Manager) SetLidProtection(enabled bool, language string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.lid == nil {
		return m.status(), errors.New("Bu cihazda uygulamadan kapak koruması ayarlanamıyor.")
	}
	m.lid.Enable(enabled, language)
	return m.status(), nil
}

func (m *Manager) Close() {
	m.SetEnabled(false)
	if m.lid != nil {
		m.lid.Close()
	}
}

func (m *Manager) StartManual(duration time.Duration) Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.enabled = true
	m.manualIndefinite = duration == 0
	m.manualUntil = time.Time{}
	if !m.manualIndefinite {
		m.manualUntil = m.now().Add(duration)
	}
	m.retryAt = time.Time{}
	return m.status()
}

func (m *Manager) SetSignalsAllowed(allowed bool) Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.signalsAllowed = allowed
	if !allowed {
		clear(m.jobs)
		m.lastJobError = nil
	}
	return m.status()
}

func (m *Manager) Start(name string) (Job, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
		return Job{}, ErrInvalidName
	}

	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Job{}, err
	}
	return m.startJob(hex.EncodeToString(id[:]), name, LeaseDuration)
}

func (m *Manager) StartHook(id, name string) (Job, error) {
	return m.startJob(id, name, HookDuration)
}

func (m *Manager) startJob(id, name string, duration time.Duration) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	m.reconcile(now)
	if !m.enabled {
		return Job{}, ErrDisabled
	}
	if !m.signalsAllowed {
		return Job{}, ErrSignalsOff
	}
	previous, exists := m.jobs[id]
	if !exists && len(m.jobs) >= maxJobs {
		return Job{}, ErrTooManyJobs
	}
	job := Job{ID: id, Name: name, ExpiresAt: now.Add(duration)}
	m.jobs[id] = job
	m.reconcile(now)
	if m.release == nil {
		err := fmt.Errorf("%w: %v", ErrBackend, m.backendError)
		if exists {
			m.jobs[id] = previous
		} else {
			delete(m.jobs, id)
		}
		m.reconcile(now)
		m.lastJobError = err
		return Job{}, err
	}
	return job, nil
}

func (m *Manager) Renew(id string) (Job, error) {
	return m.renew(id, LeaseDuration)
}

func (m *Manager) RefreshHook(id string) (Job, error) {
	return m.renew(id, HookDuration)
}

func (m *Manager) renew(id string, duration time.Duration) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	m.reconcile(now)
	job, ok := m.jobs[id]
	if !ok {
		return Job{}, ErrUnknownJob
	}
	job.ExpiresAt = now.Add(duration)
	m.jobs[id] = job
	if m.release == nil {
		return Job{}, fmt.Errorf("%w: %v", ErrBackend, m.backendError)
	}
	return job, nil
}

func (m *Manager) Finish(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.jobs, id)
	m.reconcile(m.now())
}

func (m *Manager) FinishHooks(prefix string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for id := range m.jobs {
		if strings.HasPrefix(id, prefix) {
			delete(m.jobs, id)
		}
	}
	m.reconcile(m.now())
}

func (m *Manager) Tick() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.reconcile(m.now())
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.status()
}

func (m *Manager) Preferences() (enabled, signalsAllowed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.enabled, m.signalsAllowed
}

func (m *Manager) status() Status {
	m.reconcile(m.now())
	platform := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[runtime.GOOS]
	status := Status{
		ProtocolVersion: ProtocolVersion,
		Enabled:         m.enabled, Protecting: m.release != nil, SignalsAllowed: m.signalsAllowed,
		ManualIndefinite: m.manualIndefinite,
		Jobs:             make([]Job, 0, len(m.jobs)), Platform: platform, Capabilities: capabilities(),
	}
	if m.lid != nil {
		status.LidStatus = m.lid.Snapshot()
	}
	if !m.manualUntil.IsZero() {
		until := m.manualUntil
		status.ManualUntil = &until
	}
	if m.backendError != nil {
		status.Error = m.backendError.Error()
	} else if m.lastJobError != nil {
		status.Error = m.lastJobError.Error()
	}
	for _, job := range m.jobs {
		status.Jobs = append(status.Jobs, job)
	}
	sort.Slice(status.Jobs, func(i, j int) bool {
		if status.Jobs[i].Name == status.Jobs[j].Name {
			return status.Jobs[i].ID < status.Jobs[j].ID
		}
		return status.Jobs[i].Name < status.Jobs[j].Name
	})
	return status
}

func (m *Manager) reconcile(now time.Time) {
	if m.lid != nil {
		defer func() { m.lid.Update(m.enabled && m.release != nil) }()
	}
	for id, job := range m.jobs {
		if !now.Before(job.ExpiresAt) {
			delete(m.jobs, id)
		}
	}
	if !now.Before(m.manualUntil) {
		m.manualUntil = time.Time{}
	}

	if !m.enabled || (len(m.jobs) == 0 && m.manualUntil.IsZero() && !m.manualIndefinite) {
		m.stopHold()
		m.backendError = nil
		m.retryAt = time.Time{}
		return
	}

	select {
	case err := <-m.lost:
		m.stopHold()
		if err == nil {
			err = errors.New("Sistem koruması beklenmedik şekilde sona erdi.")
		}
		m.backendError = err
		m.retryAt = now.Add(retryInterval)
	default:
	}

	if m.release != nil || now.Before(m.retryAt) {
		return
	}
	release, lost, err := m.acquire()
	if err != nil {
		m.backendError = err
		m.retryAt = now.Add(retryInterval)
		return
	}
	m.release, m.lost, m.backendError = release, lost, nil
	m.lastJobError = nil
}

func (m *Manager) stopHold() {
	if m.release != nil {
		m.release()
		m.release = nil
		m.lost = nil
	}
}
