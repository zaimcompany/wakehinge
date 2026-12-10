package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/zaimcompany/wakehinge/internal/panel"
	"github.com/zaimcompany/wakehinge/internal/power"
	"github.com/zaimcompany/wakehinge/internal/update"
)

const (
	address = "127.0.0.1:47653"
	origin  = "http://" + address
)

//go:embed VERSION
var releaseVersion string

var client = &http.Client{
	Transport:     &http.Transport{},
	Timeout:       4 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type session struct {
	PanelKey string `json:"panelKey"`
	Token    string `json:"token"`
}

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println(strings.TrimSpace(releaseVersion))
		return
	}
	if len(args) == 3 && args[0] == "hook" {
		handleHook(args[1], args[2])
		return
	}

	service := len(args) >= 1 && (args[0] == "--service" || args[0] == "--no-browser")
	watchParent := len(args) == 2 && args[1] == "--watch-parent"
	if len(args) > 0 && (!service || (len(args) > 1 && !watchParent)) {
		fmt.Fprintln(os.Stderr, "Kullanım: wakehinge [--service]")
		os.Exit(2)
	}
	if !service {
		if err := runDesktop(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			showError(err.Error())
			os.Exit(1)
		}
		return
	}
	if err := serve(watchParent); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve(watchParent bool) error {
	parent := os.Getppid()
	dir, err := dataDir()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		if _, findErr := existingSession(dir); findErr == nil {
			control := desktopClient{}
			status, statusErr := control.Status()
			if statusErr != nil {
				return statusErr
			}
			if status.ProtocolVersion >= power.ProtocolVersion {
				return nil
			}
			if status.BusyForUpdate() {
				return errors.New("Eski WakeHinge sürümünde etkin koruma var. O sürümden çıkın ve uygulamayı yeniden açın.")
			}
			if quitErr := control.Quit(); quitErr != nil {
				return quitErr
			}
			for range 20 {
				listener, err = net.Listen("tcp4", address)
				if err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		if err != nil {
			return fmt.Errorf("WakeHinge başlatılamadı. Open Book hâlâ açıksa menüden çıkıp yeniden deneyin. %s adresi kullanımda olabilir: %w", address, err)
		}
	}
	defer listener.Close()

	prefsPath := filepath.Join(dir, "preferences.json")
	prefs, err := loadPreferences(prefsPath)
	if err != nil {
		return fmt.Errorf("WakeHinge tercihleri okunamadı: %w", err)
	}

	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("WakeHinge konumu bulunamadı: %w", err)
	}
	current, err := newSession()
	if err != nil {
		return err
	}
	sessionPath := filepath.Join(dir, "session.json")
	if err := writeJSON(sessionPath, current); err != nil {
		return fmt.Errorf("Yerel oturum kaydedilemedi: %w", err)
	}
	removeSession := func() {
		if sessionPath != "" {
			_ = os.Remove(sessionPath)
			sessionPath = ""
		}
	}
	defer removeSession()

	manager := power.NewManager()
	manager.SetEnabled(prefs.Enabled)
	manager.SetSignalsAllowed(prefs.SignalsAllowed)
	defer manager.Close()

	ctx, cancelSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelSignals()
	ctx, quit := context.WithCancel(ctx)
	updater := update.New(strings.TrimSpace(releaseVersion), executable)
	updatesStopped := make(chan struct{})
	go func() {
		defer close(updatesStopped)
		updater.Run(ctx)
	}()
	defer func() {
		quit()
		<-updatesStopped
	}()
	handler := panel.New(manager, updater, address, current.PanelKey, current.Token, executable, func(prefs panel.Preferences) error {
		return writeJSON(prefsPath, prefs)
	}, quit)
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      8 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8192,
	}

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	defer func() {
		removeSession()
		_ = server.Close()
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if watchParent && (parent <= 1 || os.Getppid() != parent) {
				quit()
			}
			manager.Tick()
		case err := <-served:
			return err
		case <-ctx.Done():
			removeSession()
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return server.Shutdown(deadline)
		}
	}
}

func dataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("Kullanıcı ayar dizini bulunamadı: %w", err)
	}
	return filepath.Join(dir, "WakeHinge"), nil
}

func loadPreferences(path string) (panel.Preferences, error) {
	prefs := panel.Preferences{Enabled: true, SignalsAllowed: true}
	err := readJSON(path, &prefs)
	if !errors.Is(err, os.ErrNotExist) {
		return prefs, err
	}
	// Import only the two user preferences. Session credentials and privileged
	// lid consent are scoped to each launch and must start fresh.
	legacy := filepath.Join(filepath.Dir(filepath.Dir(path)), "Open Book", "preferences.json")
	err = readJSON(legacy, &prefs)
	if errors.Is(err, os.ErrNotExist) {
		return prefs, nil
	}
	if err == nil {
		err = writeJSON(path, prefs)
	}
	return prefs, err
}

func newSession() (session, error) {
	var keys [64]byte
	if _, err := rand.Read(keys[:]); err != nil {
		return session{}, err
	}
	return session{PanelKey: hex.EncodeToString(keys[:32]), Token: hex.EncodeToString(keys[32:])}, nil
}

func readJSON(path string, value any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}

func writeJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".wakehinge-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(value)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func existingSession(dir string) (session, error) {
	var current session
	for range 5 {
		if err := readJSON(filepath.Join(dir, "session.json"), &current); err == nil &&
			len(current.PanelKey) == 64 && isCurrentPeer(current.Token) {
			return current, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return session{}, errors.New("WakeHinge oturumu bulunamadı.")
}

func isCurrentPeer(key string) bool {
	var random [16]byte
	if len(key) != 64 {
		return false
	}
	if _, err := rand.Read(random[:]); err != nil {
		return false
	}
	nonce := hex.EncodeToString(random[:])
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/identity/"+nonce, nil)
	if err != nil {
		return false
	}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode == http.StatusNoContent &&
		hmac.Equal([]byte(response.Header.Get("X-WakeHinge-Proof")), []byte(panel.SignChallenge(key, nonce)))
}

func handleHook(tool, phase string) {
	// Each hook must always succeed without altering the model's response.
	defer fmt.Fprintln(os.Stdout, "{}")
	switch tool {
	case "claude", "codex", "gemini":
	default:
		return
	}
	switch phase {
	case "start", "stop", "refresh", "end-session":
	default:
		return
	}
	var input struct {
		SessionID string `json:"session_id"`
		TurnID    string `json:"turn_id"`
	}
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 16<<20)).Decode(&input); err != nil || input.SessionID == "" {
		return
	}
	turn := ""
	if tool == "codex" {
		turn = input.TurnID
	}
	if len(input.SessionID) > 256 || len(turn) > 256 {
		return
	}
	dir, err := dataDir()
	if err != nil {
		return
	}
	var current session
	if err := readJSON(filepath.Join(dir, "session.json"), &current); err != nil || !isCurrentPeer(current.Token) {
		return
	}
	body, err := json.Marshal(map[string]string{"tool": tool, "phase": phase, "session": input.SessionID, "turn": turn})
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, origin+"/api/events", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+current.Token)
	if response, err := client.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
	}
}
