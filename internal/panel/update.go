package panel

import (
	"net/http"

	"github.com/zaimcompany/wakehinge/internal/update"
)

type updateSource interface {
	Snapshot() update.Status
	Check() update.Status
	Download() update.Status
}

func (p *panel) registerUpdateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/update", p.forPanel(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, p.updates.Snapshot())
	}))
	mux.HandleFunc("POST /api/update/check", p.forPanel(p.whileRunning(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, p.updates.Check())
	})))
	mux.HandleFunc("POST /api/update/download", p.forPanel(p.whileRunning(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, p.updates.Download())
	})))
	mux.HandleFunc("POST /api/update/quit-if-idle", p.forPanel(p.quitForUpdate))
}

func (p *panel) whileRunning(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.updateGate.RLock()
		defer p.updateGate.RUnlock()
		if p.restarting {
			writeError(w, http.StatusConflict, "WakeHinge güncelleme için yeniden başlatılıyor.")
			return
		}
		next(w, r)
	}
}

func (p *panel) quitForUpdate(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Latest string `json:"latest"`
		SHA256 string `json:"sha256"`
	}
	if !decode(w, r, &request) {
		return
	}
	// Serialize the idle check with every request that can start work.
	p.updateGate.Lock()
	defer p.updateGate.Unlock()
	ready := p.updates.Snapshot()
	if ready.State != "ready" || ready.Latest != request.Latest || request.SHA256 == "" || ready.SHA256 != request.SHA256 {
		writeError(w, http.StatusConflict, "Güncelleme paketi değişti. Güncellemeleri yeniden denetleyin.")
		return
	}
	if p.power.Status().BusyForUpdate() {
		writeError(w, http.StatusConflict, "Güncellemek için işleri tamamlayın ve etkin korumayı ve kapak iznini kapatın.")
		return
	}
	if p.restarting {
		writeError(w, http.StatusConflict, "WakeHinge yeniden başlatılıyor.")
		return
	}
	p.restarting = true
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	p.quit()
}
