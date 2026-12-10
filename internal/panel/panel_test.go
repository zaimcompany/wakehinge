package panel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zaimcompany/wakehinge/internal/power"
)

func TestIncompleteConnectionCanReleaseButCannotAcquireProtection(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	h := New(power.NewManager(), &testUpdates{}, "127.0.0.1:47653", "panel-token", "integration-token", "wakehinge", nil, nil)
	for _, tc := range []struct {
		phase string
		want  int
	}{
		{"start", http.StatusConflict},
		{"refresh", http.StatusConflict},
		{"stop", http.StatusNoContent},
		{"end-session", http.StatusNoContent},
	} {
		body := fmt.Sprintf(`{"tool":"codex","phase":%q,"session":"example"}`, tc.phase)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:47653/api/events", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer integration-token")
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		if response.Code != tc.want {
			t.Errorf("%s returned %d, want %d", tc.phase, response.Code, tc.want)
		}
	}
}

func TestDesktopServiceDoesNotServeWebInterface(t *testing.T) {
	h := New(power.NewManager(), &testUpdates{}, "127.0.0.1:47653", "panel-token", "integration-token", "", func(Preferences) error { return nil }, func() {})
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47653"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s returned %d instead of 404", path, w.Code)
		}
	}
}

func TestPanelAndConnectorCredentialsAreSeparate(t *testing.T) {
	h := New(power.NewManager(), &testUpdates{}, "127.0.0.1:47653", "panel-token", "integration-token", "", func(Preferences) error { return nil }, func() {})
	for _, tc := range []struct {
		method, path, host, origin, key, bearer string
		want                                    int
	}{
		{"GET", "/api/integration?token=1", "", "", "", "", 401},
		{"GET", "/api/integration?token=1", "", "", "", "integration-token", 401},
		{"GET", "/api/integration?token=1", "", "", "panel-token", "", 200},
		{"GET", "/api/status", "rebound.example", "", "panel-token", "", 421},
		{"GET", "/api/status", "", "https://external.example", "panel-token", "", 403},
		{"POST", "/api/jobs", "", "", "panel-token", "", 401},
		{"POST", "/api/jobs", "", "", "", "integration-token", 409},
	} {
		t.Run(tc.method+tc.path+"/"+tc.host+tc.origin+tc.key+tc.bearer, func(t *testing.T) {
			url := "http://127.0.0.1:47653" + tc.path
			req := httptest.NewRequest(tc.method, url, strings.NewReader("{\"name\":\"AI\"}"))
			if tc.host != "" {
				req.Host = tc.host
			}
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("X-WakeHinge-Panel", tc.key)
			if tc.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, req)
			if response.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, tc.want, response.Body.String())
			}
		})
	}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47653/api/integration", nil)
	req.Header.Set("X-WakeHinge-Panel", "panel-token")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, req)
	if strings.Contains(response.Body.String(), "integration-token") {
		t.Fatal("connector token was disclosed before explicit request")
	}
}
