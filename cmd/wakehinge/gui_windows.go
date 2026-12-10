package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/zaimcompany/wakehinge/internal/power"
	"github.com/zaimcompany/wakehinge/internal/update"
)

const (
	winDetails = 100 + iota
	winThirty
	winSixty
	winFourHours
	winIndefinite
	winEnable
	winSignals
	winCodex
	winClaude
	winGemini
	winCopyToken
	winPower
	winUpdateCheck
	winUpdatePackage
	winExit
)

type winDesktop struct {
	window, instance, trayIcon, restartMessage uintptr
	trayPresent, modernTray                    bool
	children                                   map[int]uintptr
	statusLabel, jobsLabel, feedbackLabel      uintptr
	updateLabel                                uintptr
	requests                                   chan func(desktopClient) winReply
	results                                    chan winReply
	done                                       chan struct{}
	worker                                     *exec.Cmd
	workerDone                                 chan struct{}
	status                                     power.Status
	integration                                desktopIntegration
	update                                     update.Status
	updatePending                              bool
	ready, refreshing, closing                 bool
	jobsText                                   string
	statusError                                string
}

type winReply struct {
	status       *power.Status
	integration  *desktopIntegration
	update       *update.Status
	updateAction bool
	packagePath  string
	feedback     string
	token        string
	err          error
	refresh      bool
	quit         bool
}

var activeWindowsDesktop *winDesktop

func runDesktop() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className := winText("WakeHingeDesktopWindow")
	mutex, _, err := winCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(winText(`Local\WakeHingeDesktop`))))
	if mutex == 0 {
		return fmt.Errorf("WakeHinge oturumu başlatılamadı: %w", err)
	}
	defer syscall.CloseHandle(syscall.Handle(mutex))
	if errors.Is(err, syscall.ERROR_ALREADY_EXISTS) {
		return winFindExistingWindow(className)
	}

	d := &winDesktop{
		children: make(map[int]uintptr), requests: make(chan func(desktopClient) winReply, 16),
		results: make(chan winReply, 16), done: make(chan struct{}),
	}
	activeWindowsDesktop = d
	defer func() { activeWindowsDesktop = nil }()
	defer close(d.done)
	if err := d.create(className); err != nil {
		return err
	}
	defer winDestroyWindow.Call(d.window)
	if err := d.createControls(); err != nil {
		return err
	}
	d.trayAdd()
	defer d.trayRemove()

	d.worker, err = winStartService()
	if err != nil {
		return err
	}
	if job := winServiceJob(d.worker); job != 0 {
		defer syscall.CloseHandle(job)
	}
	d.workerDone = make(chan struct{})
	go func() {
		_ = d.worker.Wait()
		close(d.workerDone)
	}()
	go d.doRequests()
	d.refresh()
	d.open()
	winSetTimer.Call(d.window, 1, 1500, 0)
	defer winKillTimer.Call(d.window, 1)
	var message winMessage
	for {
		result, _, err := winGetMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("Windows pencere olayları okunamadı: %w", err)
		case 0:
			return nil
		}
		if handled, _, _ := winDialogMessage.Call(d.window, uintptr(unsafe.Pointer(&message))); handled == 0 {
			winTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
			winDispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
}

func (d *winDesktop) create(className *uint16) error {
	instance, _, err := winGetModule.Call(0)
	if instance == 0 {
		return err
	}
	d.instance = instance
	icon, _, _ := winLoadIcon.Call(instance, 1) // RT_GROUP_ICON in release executables
	if icon == 0 {
		icon, _, _ = winLoadIcon.Call(0, 32512) // plain go build without desktop resources
	}
	width, _, _ := winSystemMetric.Call(49)                                     // SM_CXSMICON
	height, _, _ := winSystemMetric.Call(50)                                    // SM_CYSMICON
	d.trayIcon, _, _ = winLoadImage.Call(instance, 1, 1, width, height, 0x8000) // IMAGE_ICON | LR_SHARED
	if d.trayIcon == 0 {
		d.trayIcon = icon
	}
	cursor, _, _ := winLoadCursor.Call(0, 32512) // IDC_ARROW
	d.restartMessage, _, _ = winRegisterMessage.Call(uintptr(unsafe.Pointer(winText("TaskbarCreated"))))
	class := winWindowClass{
		proc: syscall.NewCallback(windowsDesktopProc), instance: instance,
		icon: icon, cursor: cursor, background: 6, name: className,
	}
	if atom, _, err := winRegisterClass.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return err
	}
	const defaultPosition = 0x80000000
	const titleAndClose = 0x00c80000 // WS_CAPTION | WS_SYSMENU
	d.window, _, err = winCreateWindow.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(winText("WakeHinge"))),
		titleAndClose, defaultPosition, defaultPosition, 550, 623, 0, 0, instance, 0)
	if d.window == 0 {
		return err
	}
	winSendMessage.Call(d.window, 0x0080, 0, d.trayIcon) // WM_SETICON, ICON_SMALL
	return nil
}

func (d *winDesktop) child(class, text string, id, x, y, width, height int, style uintptr) uintptr {
	handle, _, _ := winCreateWindow.Call(0, uintptr(unsafe.Pointer(winText(class))), uintptr(unsafe.Pointer(winText(text))),
		winChild|winVisible|style, uintptr(x), uintptr(y), uintptr(width), uintptr(height), d.window, uintptr(id), d.instance, 0)
	if id != 0 {
		d.children[id] = handle
	}
	font, _, _ := winStockObject.Call(17) // DEFAULT_GUI_FONT
	winSendMessage.Call(handle, winSendFont, font, 1)
	return handle
}

func (d *winDesktop) createControls() error {
	d.statusLabel = d.child("STATIC", "WakeHinge başlatılıyor…", 0, 18, 18, 498, 38, 0)
	d.child("BUTTON", "30 dakika", winThirty, 18, 61, 80, 31, winTabStop)
	d.child("BUTTON", "1 saat", winSixty, 106, 61, 80, 31, winTabStop)
	d.child("BUTTON", "4 saat", winFourHours, 194, 61, 80, 31, winTabStop)
	d.child("BUTTON", "Süresiz", winIndefinite, 282, 61, 80, 31, winTabStop)
	d.child("BUTTON", "Korumayı kapat", winEnable, 370, 61, 148, 31, winTabStop)
	d.child("BUTTON", "AI sinyallerine izin ver", winSignals, 18, 107, 270, 22, winTabStop|3)
	d.child("STATIC", "Çalışan işler", 0, 18, 144, 240, 19, 0)
	const readOnlyMultiline = 0x00a00804 // WS_BORDER | WS_VSCROLL | ES_READONLY | ES_MULTILINE
	d.jobsLabel = d.child("EDIT", "", 0, 18, 166, 500, 88, winTabStop|readOnlyMultiline)
	d.child("STATIC", "AI araçları", 0, 18, 272, 240, 19, 0)
	d.child("BUTTON", "Codex", winCodex, 18, 296, 158, 29, winTabStop)
	d.child("BUTTON", "Claude Code", winClaude, 189, 296, 158, 29, winTabStop)
	d.child("BUTTON", "Gemini CLI", winGemini, 360, 296, 158, 29, winTabStop)
	d.child("BUTTON", "Yerel API anahtarını kopyala", winCopyToken, 18, 340, 237, 31, winTabStop)
	d.child("BUTTON", "Windows kapak ayarı", winPower, 267, 340, 251, 31, winTabStop)
	d.child("STATIC", "Kapak kapandığında çalışmak için Windows’ta “Hiçbir şey yapma” seçeneğini seçin.", 0, 18, 385, 500, 31, 0)
	d.updateLabel = d.child("STATIC", "", 0, 18, 419, 500, 35, 0)
	d.child("BUTTON", "Güncellemeleri denetle", winUpdateCheck, 18, 458, 187, 30, winTabStop)
	d.child("BUTTON", "", winUpdatePackage, 214, 458, 202, 30, winTabStop)
	d.feedbackLabel = d.child("STATIC", "", 0, 18, 497, 500, 36, 0)
	d.child("BUTTON", "Uygulamadan çık", winExit, 354, 536, 164, 31, winTabStop)
	if d.statusLabel == 0 || d.jobsLabel == 0 || d.feedbackLabel == 0 || d.updateLabel == 0 {
		return errors.New("WakeHinge pencere alanları oluşturulamadı.")
	}
	for _, control := range d.children {
		if control == 0 {
			return errors.New("WakeHinge pencere düğmeleri oluşturulamadı.")
		}
	}
	d.updateControls()
	return nil
}

func windowsDesktopProc(window, message, wParam, lParam uintptr) uintptr {
	d := activeWindowsDesktop
	if d != nil && d.window == window {
		switch message {
		case winClose:
			if d.trayPresent {
				winShowWindow.Call(window, 0)
			} else {
				d.command(winExit)
			}
			return 0
		case winDestroy:
			d.trayRemove()
			winPostQuit.Call(0)
			return 0
		case winCommand:
			d.command(int(uint16(wParam)))
			return 0
		case winTimer:
			d.refresh()
			return 0
		case winTray:
			d.handleTray(wParam, uint16(lParam))
			return 0
		case winResult:
			for len(d.results) != 0 {
				d.apply(<-d.results)
			}
			return 0
		case winReopen:
			d.open()
			return 0
		case d.restartMessage:
			d.trayAdd()
			return 0
		}
	}
	result, _, _ := winDefaultWindowProc.Call(window, message, wParam, lParam)
	return result
}

func (d *winDesktop) open() {
	winShowWindow.Call(d.window, 9) // SW_RESTORE
	winSetFocus.Call(d.window)
	d.refresh()
}

func (d *winDesktop) command(id int) {
	if d.closing {
		return
	}
	switch id {
	case winDetails:
		d.open()
	case winThirty, winSixty, winFourHours, winIndefinite:
		minutes := map[int]int{winThirty: 30, winSixty: 60, winFourHours: 240, winIndefinite: 0}[id]
		d.control("minutes", minutes)
	case winEnable:
		d.control("enabled", !d.status.Enabled)
	case winSignals:
		// Both window and tray toggles refer to the latest saved setting.
		d.control("signalsAllowed", !d.status.SignalsAllowed)
	case winCodex, winClaude, winGemini:
		id := map[int]string{winCodex: "codex", winClaude: "claude", winGemini: "gemini"}[id]
		for _, tool := range d.integration.Tools {
			if tool.ID == id {
				disconnect := tool.Connected
				d.enqueue(func(client desktopClient) winReply {
					message, err := client.Connect(id, disconnect)
					reply := winReply{feedback: message, err: err}
					if err == nil {
						integration, err := client.Integration(false)
						if err == nil {
							reply.integration = &integration
						}
					}
					return reply
				})
				break
			}
		}
	case winCopyToken:
		d.enqueue(func(client desktopClient) winReply {
			integration, err := client.Integration(true)
			return winReply{token: integration.Token, err: err}
		})
	case winPower:
		if err := winPowerOptions(d.window); err != nil {
			winAlert(d.window, err.Error(), 0x10)
		}
	case winUpdateCheck, winUpdatePackage:
		if !d.ready || d.updateBusy() {
			return
		}
		if id == winUpdatePackage && d.update.State == "ready" {
			download := d.update
			d.updatePending = true
			d.updateControls()
			go func() {
				err := winVerifyUpdate(download.Path, download.SHA256)
				d.deliver(winReply{updateAction: true, packagePath: download.Path, err: err})
			}()
			return
		}
		if id == winUpdatePackage && d.packageAction() == "" {
			return
		}
		path := "/api/update/check"
		if id == winUpdatePackage {
			path = "/api/update/download"
		}
		d.updatePending = d.enqueue(func(client desktopClient) winReply {
			status, err := client.Update("POST", path)
			return winReply{update: status, updateAction: true, err: err}
		})
		d.updateControls()
	case winExit:
		d.closing = true
		d.updateControls()
		winSetWindowText(d.feedbackLabel, "Uygulama kapatılıyor…")
		if !d.enqueue(d.quit) {
			d.closing = false
			d.updateControls()
		}
	}
}

func (d *winDesktop) quit(client desktopClient) winReply {
	status, err := client.Status()
	if err == nil && status.ProtocolVersion >= power.ProtocolVersion {
		err = client.Quit()
	} else {
		err = errors.New("Uyumlu WakeHinge hizmeti bulunamadı.")
	}
	if err != nil {
		select {
		case <-d.workerDone:
			return winReply{quit: true}
		default:
		}
		if killErr := d.worker.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return winReply{quit: true, err: errors.Join(err, killErr)}
		}
	}
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-d.workerDone:
	case <-timer.C:
	}
	return winReply{quit: true}
}

func (d *winDesktop) control(key string, value any) {
	d.enqueue(func(client desktopClient) winReply {
		status, err := client.Control(map[string]any{key: value})
		if err != nil {
			return winReply{err: err}
		}
		return winReply{status: &status}
	})
}

func (d *winDesktop) refresh() {
	if d.refreshing || d.closing {
		return
	}
	needIntegration := len(d.integration.Tools) == 0
	d.refreshing = d.enqueue(func(client desktopClient) winReply {
		status, err := client.Status()
		result := winReply{refresh: true, err: err}
		if err == nil && status.ProtocolVersion < power.ProtocolVersion {
			result.err = errors.New("Eski WakeHinge sürümü açık. İşler bitince o sürümden çıkıp yeniden deneyin.")
			return result
		}
		if err == nil {
			result.status = &status
			result.update, _ = client.Update("GET", "/api/update")
			if needIntegration {
				if info, err := client.Integration(false); err == nil {
					result.integration = &info
				}
			}
		}
		return result
	})
}

func (d *winDesktop) enqueue(request func(desktopClient) winReply) bool {
	select {
	case d.requests <- request:
		return true
	default:
		winSetWindowText(d.feedbackLabel, "Önceki Windows isteği tamamlanıyor.")
		return false
	}
}

func (d *winDesktop) doRequests() {
	client := desktopClient{}
	for {
		select {
		case <-d.done:
			return
		case request := <-d.requests:
			d.deliver(request(client))
		}
	}
}

func (d *winDesktop) deliver(reply winReply) {
	select {
	case <-d.done:
	case d.results <- reply:
		winPostMessage.Call(d.window, winResult, 0, 0)
	}
}

func (d *winDesktop) apply(reply winReply) {
	if reply.refresh {
		d.refreshing = false
	}
	if reply.status != nil {
		d.status = *reply.status
		d.ready = true
		d.statusError = ""
	}
	if reply.integration != nil {
		d.integration = *reply.integration
	}
	if reply.updateAction {
		d.updatePending = false
	}
	if reply.packagePath != "" && reply.err == nil && !d.closing {
		reply.err = winOpenUpdate(d.window, reply.packagePath)
		reply.feedback = "İşiniz bitince WakeHinge’den çıkın. ZIP’i uygulama klasörüne çıkarıp WakeHinge.exe’yi yeniden açın."
	}
	if reply.update != nil {
		d.update = *reply.update
	} else if reply.refresh {
		d.update = update.Status{State: "error", Message: "Güncelleme bilgisi alınamadı."}
	}
	if reply.quit {
		if reply.err == nil {
			winDestroyWindow.Call(d.window)
			return
		}
		d.closing = false
		winAlert(d.window, "Arka plan işlemi kapatılamadı.\n"+reply.err.Error(), 0x10)
	}
	if reply.token != "" {
		if err := winCopyText(d.window, reply.token); err != nil {
			reply.err = fmt.Errorf("Yerel API anahtarı kopyalanamadı: %w", err)
		} else {
			reply.feedback = "Yerel API anahtarı panoya kopyalandı. Adres " + d.integration.URL
		}
	}
	if reply.err != nil && !reply.refresh {
		winSetWindowText(d.feedbackLabel, reply.err.Error())
	} else if reply.feedback != "" {
		winSetWindowText(d.feedbackLabel, reply.feedback)
	}
	if reply.refresh && reply.err != nil {
		d.ready = false
		select {
		case <-d.workerDone:
			d.statusError = reply.err.Error() + " Open Book açıksa ondan çıkıp WakeHinge’i yeniden açın."
		default:
		}
	}
	d.updateControls()
}

func (d *winDesktop) summary() string {
	switch {
	case d.statusError != "":
		return d.statusError
	case !d.ready:
		return "Arka plan işlemine bağlanılıyor…"
	case d.status.Protecting:
		if d.status.ManualIndefinite {
			return "Süresiz koruma etkin."
		}
		if d.status.ManualUntil != nil {
			return "Koruma etkin. Süreli koruma " + d.status.ManualUntil.Local().Format("15:04") + " saatinde biter."
		}
		return "Koruma etkin. AI işleri çalışıyor."
	case !d.status.Enabled:
		return "Koruma kapalı."
	case d.status.Error != "":
		return "Koruma başlatılamadı. " + d.status.Error
	default:
		return "Hazır. AI işi veya süreli koruma bekleniyor."
	}
}

func (d *winDesktop) updateControls() {
	summary := d.summary()
	winSetWindowText(d.statusLabel, summary)
	var jobs []string
	for _, job := range d.status.Jobs {
		jobs = append(jobs, job.Name)
	}
	if len(jobs) == 0 {
		jobs = append(jobs, "Henüz etkin bir AI işi yok.")
	}
	jobsText := strings.Join(jobs, "\r\n")
	if jobsText != d.jobsText {
		winSetWindowText(d.jobsLabel, jobsText)
		d.jobsText = jobsText
	}
	if d.status.Enabled {
		winSetWindowText(d.children[winEnable], "Korumayı kapat")
	} else {
		winSetWindowText(d.children[winEnable], "Korumayı aç")
	}
	checked := winBool(d.status.SignalsAllowed)
	winSendMessage.Call(d.children[winSignals], winCheckState, checked, 0)
	for _, id := range []int{winThirty, winSixty, winFourHours, winIndefinite, winEnable, winSignals, winCopyToken} {
		winEnableWindow.Call(d.children[id], winBool(d.ready && !d.closing))
	}
	for _, id := range []int{winCodex, winClaude, winGemini} {
		winEnableWindow.Call(d.children[id], 0)
	}
	tools := map[string]int{"codex": winCodex, "claude": winClaude, "gemini": winGemini}
	for _, tool := range d.integration.Tools {
		id, known := tools[tool.ID]
		if !known {
			continue
		}
		label := tool.Label + " bağla"
		if tool.Connected {
			label = tool.Label + " bağlantısını kes"
		}
		winSetWindowText(d.children[id], label)
		winEnableWindow.Call(d.children[id], winBool(d.ready && !d.closing && (tool.Available || tool.Connected)))
	}
	winEnableWindow.Call(d.children[winExit], winBool(!d.closing))
	updateSummary := d.update.Message
	if d.update.Current != "" {
		updateSummary = "Yüklü sürüm " + d.update.Current + " · " + updateSummary
	}
	winSetWindowText(d.updateLabel, updateSummary)
	updateEnabled := d.ready && !d.closing && !d.updateBusy()
	winEnableWindow.Call(d.children[winUpdateCheck], winBool(updateEnabled))
	label := d.packageAction()
	winSetWindowText(d.children[winUpdatePackage], label)
	if label == "" {
		winShowWindow.Call(d.children[winUpdatePackage], 0)
	} else {
		winShowWindow.Call(d.children[winUpdatePackage], 8) // SW_SHOWNA
	}
	winEnableWindow.Call(d.children[winUpdatePackage], winBool(updateEnabled && label != ""))
	if d.trayPresent {
		data := d.trayData(4 | 0x80)
		tip := "WakeHinge · Bekliyor"
		if d.status.Protecting {
			tip = "WakeHinge · Koruma etkin"
		} else if d.ready && !d.status.Enabled {
			tip = "WakeHinge · Koruma kapalı"
		}
		text, _ := syscall.UTF16FromString(tip)
		copy(data.tip[:], text)
		winNotifyIcon.Call(1, uintptr(unsafe.Pointer(&data))) // NIM_MODIFY
	}
}

func (d *winDesktop) updateBusy() bool {
	return d.updatePending || d.update.State == "checking" || d.update.State == "downloading"
}

func (d *winDesktop) packageAction() string {
	switch d.update.State {
	case "available", "error":
		if d.update.Latest != "" {
			return "Güncellemeyi indir"
		}
	case "ready":
		return "İndirilen paketi aç"
	}
	return ""
}

func winBool(value bool) uintptr {
	if value {
		return 1
	}
	return 0
}

func (d *winDesktop) trayData(flags uint32) winNotifyData {
	data := winNotifyData{window: d.window, id: winIconID, flags: flags, callback: winTray, icon: d.trayIcon, version: 4}
	data.size = uint32(unsafe.Sizeof(data))
	return data
}

func (d *winDesktop) trayAdd() {
	data := d.trayData(1 | 2 | 4 | 0x80) // message, icon, tooltip, always show tip
	tip, _ := syscall.UTF16FromString("WakeHinge")
	copy(data.tip[:], tip)
	added, _, _ := winNotifyIcon.Call(0, uintptr(unsafe.Pointer(&data)))
	d.trayPresent = added != 0
	if d.trayPresent {
		version, _, _ := winNotifyIcon.Call(4, uintptr(unsafe.Pointer(&data)))
		d.modernTray = version != 0
		d.updateControls()
	}
}

func (d *winDesktop) trayRemove() {
	if d.trayPresent {
		data := d.trayData(0)
		winNotifyIcon.Call(2, uintptr(unsafe.Pointer(&data))) // NIM_DELETE
		d.trayPresent = false
	}
}

func (d *winDesktop) handleTray(anchor uintptr, event uint16) {
	switch event {
	case 0x0202, 0x0203, 0x0400, 0x0401:
		d.open()
	case winContext:
		d.trayMenu(winPoint{int32(int16(anchor)), int32(int16(anchor >> 16))})
	case 0x0205:
		if !d.modernTray {
			var pos winPoint
			winGetCursorPos.Call(uintptr(unsafe.Pointer(&pos)))
			d.trayMenu(pos)
		}
	}
}

func (d *winDesktop) trayMenu(position winPoint) {
	menu, _, _ := winPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer winDestroyMenu.Call(menu)
	item := func(id int, text string, enabled bool) {
		flags := uintptr(0)
		if !enabled {
			flags = 1 // MF_GRAYED
		}
		if id == winSignals && d.status.SignalsAllowed {
			flags |= 8 // MF_CHECKED
		}
		winAppendMenu.Call(menu, flags, uintptr(id), uintptr(unsafe.Pointer(winText(text))))
	}
	item(winDetails, "WakeHinge’i aç", true)
	winAppendMenu.Call(menu, 0x0800, 0, 0) // MF_SEPARATOR
	ready := d.ready && !d.closing
	item(winThirty, "30 dakika koru", ready)
	item(winSixty, "1 saat koru", ready)
	item(winFourHours, "4 saat koru", ready)
	item(winIndefinite, "Süresiz koru", ready)
	if d.status.Enabled {
		item(winEnable, "Korumayı kapat", ready)
	} else {
		item(winEnable, "Korumayı aç", ready)
	}
	item(winSignals, "AI sinyallerine izin ver", ready)
	winAppendMenu.Call(menu, 0x0800, 0, 0)
	item(winUpdateCheck, "Güncellemeleri denetle", ready && !d.updateBusy())
	if label := d.packageAction(); label != "" {
		item(winUpdatePackage, label, ready && !d.updateBusy())
	}
	winAppendMenu.Call(menu, 0x0800, 0, 0)
	item(winExit, "Uygulamadan çık", !d.closing)
	winSetFocus.Call(d.window)
	chosen, _, _ := winTrackMenu.Call(menu, 0x0102, uintptr(position.x), uintptr(position.y), 0, d.window, 0)
	winPostMessage.Call(d.window, winNull, 0, 0)
	if chosen == winUpdateCheck || chosen == winUpdatePackage {
		d.open()
	}
	d.command(int(chosen))
}
