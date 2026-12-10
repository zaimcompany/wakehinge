package main

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zaimcompany/wakehinge/internal/panel"
)

type desktopTransport func(*http.Request) (*http.Response, error)

func (transport desktopTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestDesktopRequestsSelectedLanguage(t *testing.T) {
	config := t.TempDir()
	t.Setenv("AppData", config)
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	dir, err := dataDir()
	if err != nil {
		t.Fatal(err)
	}
	current, err := newSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dir, "session.json"), current); err != nil {
		t.Fatal(err)
	}
	previous := client
	t.Cleanup(func() { client = previous })
	for _, lang := range []desktopLanguage{desktopEnglish, desktopTurkish} {
		applied := ""
		client = &http.Client{Transport: desktopTransport(func(req *http.Request) (*http.Response, error) {
			resp := &http.Response{Header: make(http.Header), Body: http.NoBody}
			if nonce, found := strings.CutPrefix(req.URL.Path, "/api/identity/"); found {
				resp.Header.Set("X-WakeHinge-Proof", panel.SignChallenge(current.Token, nonce))
				resp.StatusCode = http.StatusNoContent
				return resp, nil
			}
			applied = req.Header.Get("Accept-Language")
			resp.StatusCode = http.StatusOK
			resp.Body = io.NopCloser(strings.NewReader("{}"))
			return resp, nil
		})}
		if _, err := (desktopClient{language: lang}).Status(); err != nil {
			t.Fatal(err)
		}
		if applied != string(lang) {
			t.Errorf("desktop sent language %q, want %q", applied, lang)
		}
	}
}
