package panel

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/zaimcompany/wakehinge/internal/connectors"
	"github.com/zaimcompany/wakehinge/internal/power"
)

type Preferences struct {
	Enabled        bool `json:"enabled"`
	SignalsAllowed bool `json:"signalsAllowed"`
}

type panel struct {
	power      *power.Manager
	updates    updateSource
	updateGate sync.RWMutex
	restarting bool
	origin     string
	panelKey   string
	token      string
	executable string
	save       func(Preferences) error
	quit       func()
	mu         sync.Mutex
}

func New(m *power.Manager, updates updateSource, address, panelKey, token, executable string, save func(Preferences) error, quit func()) http.Handler {
	p := &panel{power: m, updates: updates, origin: "http://" + address, panelKey: panelKey, token: token, executable: executable, save: save, quit: quit}
	mux := http.NewServeMux()
	p.registerUpdateRoutes(mux)

	mux.HandleFunc("GET /api/status", p.forPanel(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, p.power.Status())
	}))
	mux.HandleFunc("POST /api/control", p.forPanel(p.whileRunning(p.control)))
	mux.HandleFunc("GET /api/integration", p.forPanel(p.integration))
	mux.HandleFunc("POST /api/connect", p.forPanel(p.whileRunning(p.connect)))
	mux.HandleFunc("GET /api/identity/{nonce}", p.identity)
	mux.HandleFunc("POST /api/quit", p.forPanel(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		p.quit()
	}))
	mux.HandleFunc("POST /api/jobs", p.forConnector(p.whileRunning(p.startJob)))
	mux.HandleFunc("PUT /api/jobs/{id}", p.forConnector(p.renewJob))
	mux.HandleFunc("DELETE /api/jobs/{id}", p.forConnector(p.finishJob))
	mux.HandleFunc("POST /api/events", p.forConnector(p.whileRunning(p.hookEvent)))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Language", responseLanguage(r.Header.Get("Accept-Language")))
		w.Header().Set("Vary", "Accept-Language")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.Host != address {
			writeError(w, http.StatusMisdirectedRequest, "Geçersiz yerel adres.")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != p.origin {
			writeError(w, http.StatusForbidden, "İstek başka bir kaynaktan geldi.")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (p *panel) forPanel(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !matches(r.Header.Get("X-WakeHinge-Panel"), p.panelKey) {
			writeError(w, http.StatusUnauthorized, "WakeHinge uygulamasını yeniden açın.")
			return
		}
		handler(w, r)
	}
}

func (p *panel) forConnector(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !matches(r.Header.Get("Authorization"), "Bearer "+p.token) {
			writeError(w, http.StatusUnauthorized, "Geçersiz bağlantı anahtarı.")
			return
		}
		handler(w, r)
	}
}

func matches(provided, secret string) bool {
	return provided != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) == 1
}

func SignChallenge(key, nonce string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = io.WriteString(mac, "WakeHinge local identity v1:"+nonce)
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *panel) identity(w http.ResponseWriter, r *http.Request) {
	nonce := r.PathValue("nonce")
	if len(nonce) != 32 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if _, err := hex.DecodeString(nonce); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("X-WakeHinge-Proof", SignChallenge(p.token, nonce))
	w.WriteHeader(http.StatusNoContent)
}

func (p *panel) control(w http.ResponseWriter, r *http.Request) {
	var action struct {
		Enabled        *bool `json:"enabled"`
		Minutes        *int  `json:"minutes"`
		SignalsAllowed *bool `json:"signalsAllowed"`
		LidProtection  *bool `json:"lidProtection"`
	}
	if !decode(w, r, &action) {
		return
	}
	fields := 0
	for _, set := range []bool{action.Enabled != nil, action.Minutes != nil, action.SignalsAllowed != nil, action.LidProtection != nil} {
		if set {
			fields++
		}
	}
	if fields != 1 {
		writeError(w, http.StatusBadRequest, "Tek bir ayar gönderin.")
		return
	}
	if action.LidProtection != nil {
		status, err := p.power.SetLidProtection(*action.LidProtection, w.Header().Get("Content-Language"))
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, status)
		return
	}
	if action.Minutes != nil && *action.Minutes != 0 && *action.Minutes != 30 && *action.Minutes != 60 && *action.Minutes != 240 {
		writeError(w, http.StatusBadRequest, "30 dakika, 1 saat, 4 saat veya süresiz koruma seçin.")
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	enabled, signalsAllowed := p.power.Preferences()
	prefs := Preferences{Enabled: enabled, SignalsAllowed: signalsAllowed}
	switch {
	case action.Enabled != nil:
		prefs.Enabled = *action.Enabled
	case action.Minutes != nil:
		prefs.Enabled = true
	case action.SignalsAllowed != nil:
		prefs.SignalsAllowed = *action.SignalsAllowed
	}
	if err := p.save(prefs); err != nil {
		// Always honor a request to stop the current system protection.
		if action.Enabled != nil && !*action.Enabled {
			p.power.SetEnabled(false)
		}
		if action.SignalsAllowed != nil && !*action.SignalsAllowed {
			p.power.SetSignalsAllowed(false)
		}
		writeError(w, http.StatusInternalServerError, "Ayar diske kaydedilemedi.")
		return
	}

	var status power.Status
	switch {
	case action.Enabled != nil:
		status = p.power.SetEnabled(prefs.Enabled)
	case action.Minutes != nil:
		status = p.power.StartManual(time.Duration(*action.Minutes) * time.Minute)
	case action.SignalsAllowed != nil:
		status = p.power.SetSignalsAllowed(prefs.SignalsAllowed)
	}
	writeJSON(w, http.StatusOK, status)
}

func (p *panel) integration(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()

	response := struct {
		URL   string            `json:"url"`
		Token string            `json:"token,omitempty"`
		Tools []connectors.Tool `json:"tools"`
	}{URL: p.origin, Tools: connectors.List(p.executable)}
	if r.URL.Query().Get("token") == "1" {
		response.Token = p.token
	}
	writeJSON(w, http.StatusOK, response)
}

func (p *panel) connect(w http.ResponseWriter, r *http.Request) {
	var action struct {
		Tool       string `json:"tool"`
		Disconnect bool   `json:"disconnect"`
	}
	if !decode(w, r, &action) {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	message, err := connectors.Configure(p.executable, action.Tool, action.Disconnect)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if action.Disconnect {
		p.power.FinishHooks(hookPrefix(action.Tool))
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": message})
}

func (p *panel) startJob(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &input) {
		return
	}
	job, err := p.power.Start(input.Name)
	if err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, job)
}

func (p *panel) renewJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if len(id) != 32 {
		writeJobError(w, power.ErrUnknownJob)
		return
	}
	job, err := p.power.Renew(id)
	if err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (p *panel) finishJob(w http.ResponseWriter, r *http.Request) {
	if id := r.PathValue("id"); len(id) == 32 {
		p.power.Finish(id)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *panel) hookEvent(w http.ResponseWriter, r *http.Request) {
	var event struct {
		Tool    string `json:"tool"`
		Phase   string `json:"phase"`
		Session string `json:"session"`
		Turn    string `json:"turn,omitempty"`
	}
	if !decode(w, r, &event) {
		return
	}
	if strings.TrimSpace(event.Session) == "" || len(event.Session) > 256 || len(event.Turn) > 256 {
		writeError(w, http.StatusBadRequest, "Geçersiz AI oturumu.")
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	name := ""
	// A remaining stop hook must still release an existing job if another
	// hook was removed while that job was running.
	finishing := event.Phase == "stop" || event.Phase == "end-session"
	for _, tool := range connectors.List(p.executable) {
		if tool.ID == event.Tool && (tool.Connected || finishing) {
			name = tool.Label
			break
		}
	}
	if name == "" {
		writeError(w, http.StatusConflict, "Bu AI aracı panelden bağlı değil.")
		return
	}

	sessionPrefix := fmt.Sprintf("%s%x-", hookPrefix(event.Tool), sha256.Sum256([]byte(event.Session)))
	id := fmt.Sprintf("%s%x", sessionPrefix, sha256.Sum256([]byte(event.Turn)))
	var err error
	switch event.Phase {
	case "start":
		_, err = p.power.StartHook(id, name)
	case "refresh":
		_, err = p.power.RefreshHook(id)
	case "stop":
		p.power.Finish(id)
	case "end-session":
		p.power.FinishHooks(sessionPrefix)
	default:
		writeError(w, http.StatusBadRequest, "Geçersiz AI sinyali.")
		return
	}
	if err != nil {
		writeJobError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func hookPrefix(tool string) string {
	return "hook-" + tool + "-"
}

func writeJobError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, power.ErrDisabled), errors.Is(err, power.ErrSignalsOff):
		code = http.StatusConflict
	case errors.Is(err, power.ErrInvalidName):
		code = http.StatusBadRequest
	case errors.Is(err, power.ErrUnknownJob):
		code = http.StatusNotFound
	case errors.Is(err, power.ErrBackend):
		code = http.StatusServiceUnavailable
	case errors.Is(err, power.ErrTooManyJobs):
		code = http.StatusTooManyRequests
	}
	writeError(w, code, err.Error())
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "Geçersiz JSON isteği.")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(localizedResponse(w, value))
}
