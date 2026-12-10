package connectors

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
)

type Tool struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Connected bool   `json:"connected"`
	Available bool   `json:"available"`
}

type hookEvent struct {
	name   string
	action string
}

type specification struct {
	id, label, directory, filename, override, guidance string
	events                                             []hookEvent
}

var specs = []specification{
	{
		id: "claude", label: "Claude Code", directory: ".claude", filename: "settings.json", override: "CLAUDE_CONFIG_DIR",
		guidance: "Claude Code’u yeniden başlatın. Bağlantıyı /hooks menüsünden kontrol edebilirsiniz.",
		events:   []hookEvent{{"UserPromptSubmit", "start"}, {"PostToolUse", "refresh"}, {"Stop", "stop"}, {"SessionEnd", "stop"}},
	},
	{
		id: "codex", label: "Codex", directory: ".codex", filename: "hooks.json", override: "CODEX_HOME",
		guidance: "Codex’te /hooks menüsünden veya masaüstündeki Ayarlar → Hooks bölümünden WakeHinge bağlantısına güvenin.",
		events:   []hookEvent{{"UserPromptSubmit", "start"}, {"PostToolUse", "refresh"}, {"Stop", "stop"}, {"Interrupt", "stop"}, {"SessionEnd", "end-session"}},
	},
	{
		id: "gemini", label: "Gemini CLI", directory: ".gemini", filename: "settings.json", override: "GEMINI_CLI_HOME",
		guidance: "Gemini CLI’ı yeniden başlatın. Bağlantıyı /hooks list ile kontrol edebilirsiniz.",
		events:   []hookEvent{{"BeforeAgent", "start"}, {"AfterTool", "refresh"}, {"AfterAgent", "stop"}, {"SessionEnd", "stop"}},
	},
}

var configMu sync.Mutex

// List reports local configuration presence and whether all expected hooks are installed.
func List(executable string) []Tool {
	result := make([]Tool, 0, len(specs))
	for _, spec := range specs {
		tool := Tool{ID: spec.id, Label: spec.label}
		_, lookupErr := exec.LookPath(spec.id)
		tool.Available = lookupErr == nil
		if path, err := spec.path(); err == nil {
			if stat, err := os.Stat(filepath.Dir(path)); err == nil && stat.IsDir() {
				tool.Available = true
			}
			if config, _, _, err := readConfig(path); err == nil {
				_, _, tool.Connected, _ = rewriteHooks(config, spec, executable, true)
			}
		}
		result = append(result, tool)
	}
	return result
}

// Configure adds or removes this application's hooks in the selected local client's user settings.
func Configure(executable, id string, disconnect bool) (string, error) {
	for _, spec := range specs {
		if spec.id != id {
			continue
		}
		path, err := spec.path()
		if err != nil {
			return "", err
		}
		configMu.Lock()
		defer configMu.Unlock()
		if _, err := configureFile(spec, executable, path, disconnect); err != nil {
			return "", fmt.Errorf("%s ayarları güncellenemedi: %w", spec.label, err)
		}
		if disconnect {
			return fmt.Sprintf("Bağlantı kaldırıldı. Açık %s oturumlarını yeniden başlatın.", spec.label), nil
		}
		return spec.guidance, nil
	}
	return "", fmt.Errorf("Bilinmeyen araç: %s", id)
}

func (spec specification) path() (string, error) {
	directory := os.Getenv(spec.override)
	if directory == "" || spec.id == "gemini" {
		if directory == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			directory = home
		}
		directory = filepath.Join(directory, spec.directory)
	}
	if !filepath.IsAbs(directory) {
		return "", fmt.Errorf("%s mutlak bir dosya yolu olmalı", spec.override)
	}
	return filepath.Join(directory, spec.filename), nil
}

type hookCommand struct {
	Type           string   `json:"type"`
	Command        string   `json:"command"`
	CommandWindows string   `json:"commandWindows,omitempty"`
	Args           []string `json:"args,omitempty"`
	Timeout        int      `json:"timeout"`
	StatusMessage  string   `json:"statusMessage,omitempty"`
	Name           string   `json:"name,omitempty"`
	Description    string   `json:"description,omitempty"`
}

func (spec specification) command(executable string, event hookEvent, brand string) json.RawMessage {
	status := brand + " · AI iş sinyali"
	args := []string{"hook", spec.id, event.action}
	command := hookCommand{
		Type: "command", Command: quotePOSIX(executable) + " " + strings.Join(args, " "),
		Timeout: 5, StatusMessage: status,
	}
	switch spec.id {
	case "claude":
		// Exec form passes the full executable path and arguments directly on every OS.
		command.Command = executable
		command.Args = args
	case "codex":
		if runtime.GOOS == "windows" {
			command.CommandWindows = windowsCommand(executable, args)
		}
		if event.name == "Interrupt" || event.name == "SessionEnd" {
			command.Timeout = 3
		}
	case "gemini":
		command.Name = strings.ReplaceAll(strings.ToLower(brand), " ", "-") + "-" + event.name
		command.Description = status
		command.StatusMessage = ""
		command.Timeout = 5000
		if runtime.GOOS == "windows" {
			command.Command = windowsCommand(executable, args)
		}
	}
	data, _ := json.Marshal(command)
	return data
}

func quotePOSIX(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func (spec specification) previousExecutable(event hookEvent, raw json.RawMessage) string {
	var saved hookCommand
	if err := json.Unmarshal(raw, &saved); err != nil {
		return ""
	}
	switch {
	case spec.id == "claude":
		return saved.Command
	case spec.id == "gemini" && runtime.GOOS == "windows":
		return windowsExecutable(saved.Command)
	}
	suffix := " hook " + spec.id + " " + event.action
	path, ok := strings.CutSuffix(saved.Command, suffix)
	if !ok || len(path) < 2 || path[0] != '\'' || path[len(path)-1] != '\'' {
		return ""
	}
	return strings.ReplaceAll(path[1:len(path)-1], "'\"'\"'", "'")
}

const (
	windowsLauncher    = "powershell.exe -NoProfile -NonInteractive -EncodedCommand "
	windowsPathLiteral = "$path = '"
)

// Windows clients may execute hooks under PowerShell or cmd.exe. Passing a
// UTF-16LE PowerShell script as one word avoids both shells re-parsing paths
// containing spaces or metacharacters. The wrapper forwards the hook's stdin.
func windowsCommand(executable string, args []string) string {
	path := base64.StdEncoding.EncodeToString([]byte(executable))
	script := windowsPathLiteral + path + `'
$start = New-Object System.Diagnostics.ProcessStartInfo
$start.FileName = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($path))
$start.Arguments = '` + strings.Join(args, " ") + `'
$start.UseShellExecute = $false
$start.RedirectStandardInput = $true
$child = [System.Diagnostics.Process]::Start($start)
[Console]::OpenStandardInput().CopyTo($child.StandardInput.BaseStream)
$child.StandardInput.BaseStream.Close()
$child.WaitForExit()
exit $child.ExitCode`
	units := utf16.Encode([]rune(script))
	data := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return windowsLauncher + base64.StdEncoding.EncodeToString(data)
}

func windowsExecutable(command string) string {
	encoded, ok := strings.CutPrefix(command, windowsLauncher)
	if !ok {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data)%2 != 0 {
		return ""
	}
	units := make([]uint16, len(data)/2)
	for index := range units {
		units[index] = binary.LittleEndian.Uint16(data[index*2:])
	}
	script := string(utf16.Decode(units))
	literal, ok := strings.CutPrefix(script, windowsPathLiteral)
	if !ok {
		return ""
	}
	encodedPath, _, ok := strings.Cut(literal, "'\n")
	if !ok {
		return ""
	}
	path, err := base64.StdEncoding.DecodeString(encodedPath)
	if err != nil {
		return ""
	}
	return string(path)
}
