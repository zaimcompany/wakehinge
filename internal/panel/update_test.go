package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zaimcompany/wakehinge/internal/power"
	"github.com/zaimcompany/wakehinge/internal/update"
)

type testUpdates struct{ status update.Status }

func (u *testUpdates) Snapshot() update.Status { return u.status }
func (u *testUpdates) Check() update.Status {
	u.status.State = "checking"
	return u.status
}
func (u *testUpdates) Download() update.Status {
	u.status.State = "downloading"
	return u.status
}

func TestUpdateRoutesAndGuardedRestart(t *testing.T) {
	const origin = "http://127.0.0.1:47653"
	u := &testUpdates{status: update.Status{State: "idle", Current: "1.2.3"}}
	restarts := 0
	h := New(power.NewManager(), u, "127.0.0.1:47653", "panel-token", "job-token", "", nil, func() { restarts++ })
	call := func(method, path, body string, authenticated bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if authenticated {
			req.Header.Set("X-WakeHinge-Panel", "panel-token")
		} else {
			req.Header.Set("Authorization", "Bearer job-token")
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, out.Code, want)
		}
		return out
	}
	for _, tc := range []struct{ method, path, state string }{
		{"GET", "/api/update", "idle"}, {"POST", "/api/update/check", "checking"}, {"POST", "/api/update/download", "downloading"},
	} {
		call(tc.method, tc.path, "", false, http.StatusUnauthorized)
		out := call(tc.method, tc.path, "", true, http.StatusOK)
		var got update.Status
		if err := json.Unmarshal(out.Body.Bytes(), &got); err != nil || got.Current != "1.2.3" || got.State != tc.state {
			t.Fatalf("%s snapshot = %+v, %v", tc.path, got, err)
		}
	}
	const restart = "/api/update/quit-if-idle"
	request := `{"latest":"1.2.4","sha256":"test-digest"}`
	call("POST", restart, request, false, http.StatusUnauthorized)
	call("POST", restart, request, true, http.StatusConflict)
	u.status = update.Status{State: "ready", Latest: "1.2.4", SHA256: "test-digest"}
	call("POST", restart, `{"latest":"1.3.0","sha256":"test-digest"}`, true, http.StatusConflict)
	call("POST", restart, `{"latest":"1.2.4","sha256":"old"}`, true, http.StatusConflict)
	call("POST", restart, request, true, http.StatusOK)
	call("POST", "/api/control", `{"minutes":0}`, true, http.StatusConflict)
	call("POST", "/api/jobs", `{"name":"job"}`, false, http.StatusConflict)
	call("POST", restart, request, true, http.StatusConflict)
	if restarts != 1 {
		t.Fatalf("expected one restart, got %d", restarts)
	}
}
