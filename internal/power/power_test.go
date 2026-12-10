package power

import (
	"errors"
	"testing"
	"time"
)

func TestJobsReleaseWhenLastLeaseExpires(t *testing.T) {
	now := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)
	acquires, releases := 0, 0
	m := newManager(func() (func(), <-chan error, error) {
		acquires++
		return func() { releases++ }, nil, nil
	}, func() time.Time { return now })
	m.SetEnabled(true)
	first, err := m.Start("Model A")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(20 * time.Second)
	second, err := m.Start("Model B")
	if err != nil {
		t.Fatal(err)
	}
	now = first.ExpiresAt
	if status := m.Status(); len(status.Jobs) != 1 || status.Jobs[0].ID != second.ID || !status.Protecting {
		t.Fatalf("unexpected status after first expiry: %+v", status)
	}
	if acquires != 1 || releases != 0 {
		t.Fatalf("acquired %d, released %d", acquires, releases)
	}
	now = second.ExpiresAt
	if status := m.Status(); len(status.Jobs) != 0 || status.Protecting || releases != 1 {
		t.Fatalf("did not release after expiry: %+v, released %d", status, releases)
	}
	if _, err := m.Renew(first.ID); !errors.Is(err, ErrUnknownJob) {
		t.Fatalf("expired job could be renewed: %v", err)
	}
}

func TestDisableClearsManualAndJobProtection(t *testing.T) {
	releases := 0
	m := newManager(func() (func(), <-chan error, error) {
		return func() { releases++ }, nil, nil
	}, time.Now)
	if _, err := m.Start("AI"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("started disabled job: %v", err)
	}
	m.StartManual(30 * time.Minute)
	job, err := m.Start("AI")
	if err != nil {
		t.Fatal(err)
	}
	status := m.SetEnabled(false)
	if status.Enabled || status.Protecting || status.ManualUntil != nil || len(status.Jobs) != 0 || releases != 1 {
		t.Fatalf("disable did not clear protection: %+v, released %d", status, releases)
	}
	m.SetEnabled(true)
	if _, err := m.Renew(job.ID); !errors.Is(err, ErrUnknownJob) {
		t.Fatalf("disabled job could be renewed: %v", err)
	}
}

func TestBackendLossIsVisibleAndRetried(t *testing.T) {
	now := time.Now()
	lost := make(chan error, 1)
	calls := 0
	m := newManager(func() (func(), <-chan error, error) {
		calls++
		return func() {}, lost, nil
	}, func() time.Time { return now })
	m.StartManual(time.Hour)
	lost <- errors.New("test inhibitor lost")
	if status := m.Status(); status.Protecting || status.Error == "" {
		t.Fatalf("backend loss was hidden: %+v", status)
	}
	now = now.Add(6 * time.Second)
	if status := m.Status(); !status.Protecting || status.Error != "" || calls != 2 {
		t.Fatalf("did not recover: %+v, calls %d", status, calls)
	}
}

func TestFailedJobAcquisitionRemainsVisible(t *testing.T) {
	m := newManager(func() (func(), <-chan error, error) {
		return nil, nil, errors.New("inhibitor unavailable")
	}, time.Now)
	m.SetEnabled(true)
	if _, err := m.Start("AI"); !errors.Is(err, ErrBackend) {
		t.Fatalf("expected backend error, got %v", err)
	}
	if status := m.Status(); status.Protecting || status.Error == "" || len(status.Jobs) != 0 {
		t.Fatalf("failed job was shown as healthy: %+v", status)
	}
	if status := m.SetEnabled(false); status.Error != "" {
		t.Fatalf("disabling protection did not clear the error: %+v", status)
	}
}

func TestManualIndefiniteRunsUntilStopped(t *testing.T) {
	now := time.Now()
	releases := 0
	m := newManager(func() (func(), <-chan error, error) {
		return func() { releases++ }, nil, nil
	}, func() time.Time { return now })
	status := m.StartManual(0)
	if !status.Protecting || !status.ManualIndefinite || status.ManualUntil != nil {
		t.Fatalf("unexpected state for indefinite mode: %+v", status)
	}
	now = now.Add(3 * 24 * time.Hour)
	status = m.Status()
	if !status.Protecting || !status.ManualIndefinite || releases != 0 {
		t.Fatalf("indefinite mode expired: %+v, released %d", status, releases)
	}
	status = m.StartManual(30 * time.Minute)
	if !status.Protecting || status.ManualIndefinite || status.ManualUntil == nil {
		t.Fatalf("timed mode did not replace indefinite mode: %+v", status)
	}
	m.StartManual(0)
	status = m.SetEnabled(false)
	if status.Protecting || status.ManualIndefinite || releases != 1 {
		t.Fatalf("explicit stop did not release indefinite mode: %+v, released %d", status, releases)
	}
}
func TestBusyForUpdate(t *testing.T) {
	until := time.Now().Add(time.Minute)
	for _, s := range []Status{
		{Protecting: true}, {Jobs: []Job{{ID: "running"}}}, {ManualUntil: &until}, {ManualIndefinite: true},
		{LidStatus: LidStatus{LidProtection: true}}, {LidStatus: LidStatus{LidProtectionActive: true}},
		{LidStatus: LidStatus{LidProtectionPending: true}}, {LidStatus: LidStatus{LidProtectionRestoring: true}},
	} {
		if !s.BusyForUpdate() {
			t.Fatalf("restart would interrupt %+v", s)
		}
	}
	if (Status{Enabled: true, SignalsAllowed: true}).BusyForUpdate() {
		t.Fatal("idle service must allow a restart")
	}
}
