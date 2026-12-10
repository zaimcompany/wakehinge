package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zaimcompany/wakehinge/internal/panel"
)

func TestLegacyPreferencesImportOnceWithoutSession(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "Open Book", "preferences.json")
	current := filepath.Join(root, "WakeHinge", "preferences.json")
	want := panel.Preferences{Enabled: false, SignalsAllowed: true}
	if err := writeJSON(legacy, want); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(filepath.Dir(legacy), "session.json"), session{Token: "old"}); err != nil {
		t.Fatal(err)
	}
	if got, err := loadPreferences(current); err != nil || got != want {
		t.Fatalf("import = %+v, %v", got, err)
	}
	if err := writeJSON(legacy, panel.Preferences{}); err != nil {
		t.Fatal(err)
	}
	if got, err := loadPreferences(current); err != nil || got != want {
		t.Fatalf("existing preferences = %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(current), "session.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected session after import: %v", err)
	}
}
