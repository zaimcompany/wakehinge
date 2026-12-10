package connectors

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestClaudeConnectAndDisconnectPreserveUserHooks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := `{
		"model": "example",
		"hooks": {
			"Stop": [{"hooks": [{"type": "command", "command": "user-command"}]}],
			"SessionStart": [{"matcher": "compact", "hooks": [{"type": "command", "command": "other-command"}]}]
		}
	}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "WakeHinge")
	for range 2 {
		if _, err := configureFile(specs[0], executable, path, false); err != nil {
			t.Fatal(err)
		}
	}
	installed := readObjectForTest(t, path)
	hooks := installed["hooks"].(map[string]any)
	if len(hooks["Stop"].([]any)) != 2 || len(hooks["UserPromptSubmit"].([]any)) != 1 {
		t.Fatalf("user hook was lost or app hooks were duplicated: %#v", hooks)
	}
	if _, err := configureFile(specs[0], executable, path, true); err != nil {
		t.Fatal(err)
	}
	var expected any
	if err := json.Unmarshal([]byte(original), &expected); err != nil {
		t.Fatal(err)
	}
	if got := readObjectForTest(t, path); !reflect.DeepEqual(got, expected) {
		t.Fatalf("disconnect changed unrelated config: %#v", got)
	}
}

func TestConnectRejectsInvalidConfigWithoutReplacingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	original := []byte(`{"hooks":{"Stop":{"wrong":"shape"}}}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := configureFile(specs[1], "/app/wakehinge", path, false); err == nil {
		t.Fatal("expected a schema error")
	}
	actual, err := os.ReadFile(path)
	if err != nil || string(actual) != string(original) {
		t.Fatalf("existing config was replaced: %s, %v", actual, err)
	}
}

func TestPartialCodexHooksCanBeRepairedOrRemoved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("GEMINI_CLI_HOME", t.TempDir())
	executable := filepath.Join(dir, "wakehinge")
	path := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"user-command"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	original := readObjectForTest(t, path)
	if _, err := Configure(executable, "codex", false); err != nil {
		t.Fatal(err)
	}
	complete := readObjectForTest(t, path)
	damaged := readObjectForTest(t, path)
	delete(damaged["hooks"].(map[string]any), "UserPromptSubmit")
	partial, err := json.Marshal(damaged)
	if err != nil {
		t.Fatal(err)
	}
	assertCodexState := func(connected bool) {
		t.Helper()
		for _, tool := range List(executable) {
			if tool.ID == "codex" {
				if tool.Connected != connected || !tool.Available {
					t.Fatalf("expected available Codex with connected=%t, got %+v", connected, tool)
				}
				return
			}
		}
		t.Fatal("Codex is missing from the connector list")
	}
	for _, disconnect := range []bool{false, true} {
		if err := os.WriteFile(path, partial, 0o600); err != nil {
			t.Fatal(err)
		}
		assertCodexState(false)
		if _, err := Configure(executable, "codex", disconnect); err != nil {
			t.Fatal(err)
		}
		assertCodexState(!disconnect)
		want := complete
		if disconnect {
			want = original
		}
		if got := readObjectForTest(t, path); !reflect.DeepEqual(got, want) {
			t.Fatalf("disconnect=%t: unexpected hooks after handling partial config: %#v", disconnect, got)
		}
	}
}

func TestReconnectReplacesOnlyTheMovedAppHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	oldExecutable := filepath.Join(t.TempDir(), "WakeHinge's first location")
	newExecutable := filepath.Join(t.TempDir(), "WakeHinge's new location")
	if _, err := configureFile(specs[1], oldExecutable, path, false); err != nil {
		t.Fatal(err)
	}
	config := readObjectForTest(t, path)
	hooks := config["hooks"].(map[string]any)
	stop := hooks["Stop"].([]any)[0].(map[string]any)
	stop["hooks"] = append(stop["hooks"].([]any), map[string]any{"type": "command", "command": "user-command"})
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := configureFile(specs[1], newExecutable, path, false); err != nil {
		t.Fatal(err)
	}
	updated := readObjectForTest(t, path)
	updatedHooks := updated["hooks"].(map[string]any)
	if got := len(updatedHooks["UserPromptSubmit"].([]any)); got != 1 {
		t.Fatalf("expected one start hook after reconnect, got %d", got)
	}
	if _, err := configureFile(specs[1], newExecutable, path, true); err != nil {
		t.Fatal(err)
	}
	remaining := readObjectForTest(t, path)["hooks"].(map[string]any)
	if len(remaining) != 1 || !reflect.DeepEqual(remaining["Stop"], []any{
		map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "user-command"}}},
	}) {
		t.Fatalf("expected only the user hook after disconnect, got %#v", remaining)
	}
}

func readObjectForTest(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestReconnectUpgradesOldBrandAcrossClients(t *testing.T) {
	for _, spec := range specs {
		t.Run(spec.id, func(t *testing.T) {
			dir := t.TempDir()
			previous := filepath.Join(dir, "Open Book")
			current := filepath.Join(dir, "WakeHinge")
			for _, event := range spec.events {
				old := spec.command(previous, event, "Open Book")
				group, err := json.Marshal(map[string][]json.RawMessage{"hooks": {old}})
				if err != nil {
					t.Fatal(err)
				}
				groups, edited, _, err := editEvent([]json.RawMessage{group}, spec, event, current, false)
				if err != nil || !edited || len(groups) != 1 {
					t.Fatalf("%s migration = %s, %v", event.name, groups, err)
				}
				left, _, currentFound, err := editEvent(groups, spec, event, current, true)
				if err != nil || !currentFound || len(left) != 0 {
					t.Fatalf("%s disconnect = %s, %v", event.name, left, err)
				}
			}
		})
	}
}
