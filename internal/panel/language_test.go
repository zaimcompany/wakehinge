package panel

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zaimcompany/wakehinge/internal/power"
	"github.com/zaimcompany/wakehinge/internal/update"
)

func TestResponseLanguage(t *testing.T) {
	for header, want := range map[string]string{
		"": "tr", "tr-TR": "tr", "en-US": "en", "de, en-GB;q=0.9": "en",
		"en;q=0.2,tr-TR;q=0.8": "tr", "en;q=0": "tr",
	} {
		if got := responseLanguage(header); got != want {
			t.Errorf("%q: got %q, want %q", header, got, want)
		}
	}
}

func TestLocalizedResponsePreservesJobAndPath(t *testing.T) {
	w := httptest.NewRecorder()
	w.Header().Set("Content-Language", "en")
	name := "Güncellemeler henüz denetlenmedi."
	before := power.Status{Error: power.ErrDisabled.Error(), Jobs: []power.Job{{Name: name}}}
	status := localizedResponse(w, before).(power.Status)
	if status.Jobs[0].Name != name || status.Error != "Turn on protection in the panel first." || before.Error != power.ErrDisabled.Error() {
		t.Fatalf("unexpected localized status: %+v", status)
	}
	path := "files/" + name
	ready := localizedResponse(w, update.Status{State: "ready", Latest: "1.2.3", Path: path}).(update.Status)
	if ready.Path != path || ready.Message != "WakeHinge 1.2.3 is verified and ready to install." {
		t.Fatalf("unexpected localized update: %+v", ready)
	}
	err := englishMessage("Codex ayarları güncellenemedi: ayar yolu normal bir dosya olmalı: " + path)
	if err != "Could not update settings for Codex: the settings path must be a regular file: "+path {
		t.Fatalf("unexpected localized connector error: %s", err)
	}
}

func TestPanelNegotiatesLanguagePerRequest(t *testing.T) {
	h := New(nil, nil, "127.0.0.1:47653", "test-panel", "", "", nil, nil)
	for lang, want := range map[string]string{"en": "Reopen WakeHinge.", "tr": "WakeHinge uygulamasını yeniden açın."} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest("GET", "http://127.0.0.1:47653/api/status", nil)
			req.Header.Set("Accept-Language", lang)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			var body struct{ Error string }
			if err := json.NewDecoder(strings.NewReader(w.Body.String())).Decode(&body); err != nil ||
				w.Code != 401 || w.Header().Get("Content-Language") != lang || body.Error != want {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
