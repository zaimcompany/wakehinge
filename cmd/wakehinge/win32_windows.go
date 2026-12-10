package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	winDestroy    = 0x0002
	winClose      = 0x0010
	winNull       = 0x0000
	winCommand    = 0x0111
	winTimer      = 0x0113
	winContext    = 0x007b
	winTray       = 0x8020
	winResult     = 0x8021
	winReopen     = 0x8022
	winSendFont   = 0x0030
	winCheckState = 0x00f1
	winChild      = 0x40000000
	winVisible    = 0x10000000
	winTabStop    = 0x00010000
	winIconID     = 1
)

var (
	winUser32  = syscall.NewLazyDLL("user32.dll")
	winShell32 = syscall.NewLazyDLL("shell32.dll")
	winKernel  = syscall.NewLazyDLL("kernel32.dll")
	winGDI32   = syscall.NewLazyDLL("gdi32.dll")

	winDefaultUILanguage  = winKernel.NewProc("GetUserDefaultUILanguage")
	winCreateMutex        = winKernel.NewProc("CreateMutexW")
	winGetModule          = winKernel.NewProc("GetModuleHandleW")
	winRegisterClass      = winUser32.NewProc("RegisterClassW")
	winCreateWindow       = winUser32.NewProc("CreateWindowExW")
	winFindWindow         = winUser32.NewProc("FindWindowW")
	winDefaultWindowProc  = winUser32.NewProc("DefWindowProcW")
	winDestroyWindow      = winUser32.NewProc("DestroyWindow")
	winMessageBox         = winUser32.NewProc("MessageBoxW")
	winShowWindow         = winUser32.NewProc("ShowWindow")
	winSetFocus           = winUser32.NewProc("SetForegroundWindow")
	winAllowFocus         = winUser32.NewProc("AllowSetForegroundWindow")
	winWindowProcess      = winUser32.NewProc("GetWindowThreadProcessId")
	winGetMessage         = winUser32.NewProc("GetMessageW")
	winTranslateMessage   = winUser32.NewProc("TranslateMessage")
	winDialogMessage      = winUser32.NewProc("IsDialogMessageW")
	winDispatchMessage    = winUser32.NewProc("DispatchMessageW")
	winSendMessage        = winUser32.NewProc("SendMessageW")
	winPostMessage        = winUser32.NewProc("PostMessageW")
	winPostQuit           = winUser32.NewProc("PostQuitMessage")
	winLoadIcon           = winUser32.NewProc("LoadIconW")
	winLoadImage          = winUser32.NewProc("LoadImageW")
	winSystemMetric       = winUser32.NewProc("GetSystemMetrics")
	winLoadCursor         = winUser32.NewProc("LoadCursorW")
	winRegisterMessage    = winUser32.NewProc("RegisterWindowMessageW")
	winSetTimer           = winUser32.NewProc("SetTimer")
	winKillTimer          = winUser32.NewProc("KillTimer")
	winStockObject        = winGDI32.NewProc("GetStockObject")
	winSetText            = winUser32.NewProc("SetWindowTextW")
	winEnableWindow       = winUser32.NewProc("EnableWindow")
	winPopupMenu          = winUser32.NewProc("CreatePopupMenu")
	winAppendMenu         = winUser32.NewProc("AppendMenuW")
	winTrackMenu          = winUser32.NewProc("TrackPopupMenu")
	winDestroyMenu        = winUser32.NewProc("DestroyMenu")
	winGetCursorPos       = winUser32.NewProc("GetCursorPos")
	winNotifyIcon         = winShell32.NewProc("Shell_NotifyIconW")
	winShellExecute       = winShell32.NewProc("ShellExecuteW")
	winOpenClipboard      = winUser32.NewProc("OpenClipboard")
	winEmptyClipboard     = winUser32.NewProc("EmptyClipboard")
	winCloseClipboard     = winUser32.NewProc("CloseClipboard")
	winSetClipboardData   = winUser32.NewProc("SetClipboardData")
	winGlobalAlloc        = winKernel.NewProc("GlobalAlloc")
	winGlobalLock         = winKernel.NewProc("GlobalLock")
	winGlobalUnlock       = winKernel.NewProc("GlobalUnlock")
	winGlobalFree         = winKernel.NewProc("GlobalFree")
	winMoveMemory         = winKernel.NewProc("RtlMoveMemory")
	winGetSystemDirectory = winKernel.NewProc("GetSystemDirectoryW")
	winOpenProcess        = winKernel.NewProc("OpenProcess")
	winCreateJob          = winKernel.NewProc("CreateJobObjectW")
	winSetJobInformation  = winKernel.NewProc("SetInformationJobObject")
	winAssignToJob        = winKernel.NewProc("AssignProcessToJobObject")
)

type winWindowClass struct {
	style       uint32
	proc        uintptr
	classExtra  int32
	windowExtra int32
	instance    uintptr
	icon        uintptr
	cursor      uintptr
	background  uintptr
	menu        *uint16
	name        *uint16
}

type winMessage struct {
	window  uintptr
	mess    uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	point   winPoint
	private uint32
}

type winPoint struct{ x, y int32 }

type winNotifyData struct {
	size        uint32
	window      uintptr
	id          uint32
	flags       uint32
	callback    uint32
	icon        uintptr
	tip         [128]uint16
	state       uint32
	stateMask   uint32
	info        [256]uint16
	version     uint32
	infoTitle   [64]uint16
	infoFlags   uint32
	guid        [16]byte
	balloonIcon uintptr
}

type winJobLimits struct {
	basic struct {
		processTime, jobTime int64
		flags                uint32
		minMemory, maxMemory uintptr
		processes            uint32
		affinity             uintptr
		priority, scheduling uint32
	}
	ioCounters   [6]uint64
	memoryLimits [4]uintptr
}

func winText(text string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(text)
	return value
}

func winSetWindowText(window uintptr, text string) {
	winSetText.Call(window, uintptr(unsafe.Pointer(winText(text))))
}

func showError(message string) {
	winAlert(0, message, 0x10)
}

func winAlert(window uintptr, message string, flags uintptr) {
	winMessageBox.Call(window, uintptr(unsafe.Pointer(winText(message))), uintptr(unsafe.Pointer(winText("WakeHinge"))), flags)
}

func winStartService(lang desktopLanguage) (*exec.Cmd, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	worker := exec.Command(executable, "--service")
	worker.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := worker.Start(); err != nil {
		return nil, fmt.Errorf(lang.text("Could not start the WakeHinge background service: %w", "WakeHinge arka plan işlemi başlatılamadı: %w"), err)
	}
	return worker, nil
}

// Closing this job handle backs up the service's graceful Quit request if
// the desktop process crashes or is terminated by Task Manager.
func winServiceJob(worker *exec.Cmd) syscall.Handle {
	const setQuotaAndTerminate = 0x0101
	process, _, _ := winOpenProcess.Call(setQuotaAndTerminate, 0, uintptr(worker.Process.Pid))
	if process == 0 {
		return 0
	}
	defer syscall.CloseHandle(syscall.Handle(process))
	job, _, _ := winCreateJob.Call(0, 0)
	if job == 0 {
		return 0
	}
	const extendedLimits = 9
	const killOnClose = 0x2000
	var limits winJobLimits
	limits.basic.flags = killOnClose
	release := syscall.Handle(job)
	if ok, _, _ := winSetJobInformation.Call(job, extendedLimits, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		_ = syscall.CloseHandle(release)
		return 0
	}
	if ok, _, _ := winAssignToJob.Call(job, process); ok == 0 {
		_ = syscall.CloseHandle(release)
		return 0
	}
	return release
}

func winFindExistingWindow(className *uint16, lang desktopLanguage) error {
	for range 40 {
		window, _, _ := winFindWindow.Call(uintptr(unsafe.Pointer(className)), 0)
		if window != 0 {
			var pid uint32
			winWindowProcess.Call(window, uintptr(unsafe.Pointer(&pid)))
			winAllowFocus.Call(uintptr(pid))
			if posted, _, err := winPostMessage.Call(window, winReopen, 0, 0); posted == 0 {
				return err
			}
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New(lang.text("Could not reach the running WakeHinge window.", "Açık WakeHinge penceresine ulaşılamadı."))
}

func winCopyText(window uintptr, text string) error {
	value, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	const movable = 2
	const unicodeText = 13
	const wcharSize = 2
	byteCount := uintptr(len(value) * wcharSize)
	buffer, _, err := winGlobalAlloc.Call(movable, byteCount)
	if buffer == 0 {
		return err
	}
	defer func() {
		if buffer != 0 {
			winGlobalFree.Call(buffer)
		}
	}()
	memory, _, err := winGlobalLock.Call(buffer)
	if memory == 0 {
		return err
	}
	winMoveMemory.Call(memory, uintptr(unsafe.Pointer(&value[0])), byteCount)
	winGlobalUnlock.Call(buffer)
	if ok, _, err := winOpenClipboard.Call(window); ok == 0 {
		return err
	}
	defer winCloseClipboard.Call()
	if ok, _, err := winEmptyClipboard.Call(); ok == 0 {
		return err
	}
	if ok, _, err := winSetClipboardData.Call(unicodeText, buffer); ok == 0 {
		return err
	}
	buffer = 0 // The clipboard now owns the allocation.
	return nil
}

func winPowerOptions(window uintptr, lang desktopLanguage) error {
	var directory [260]uint16
	length, _, err := winGetSystemDirectory.Call(uintptr(unsafe.Pointer(&directory[0])), uintptr(len(directory)))
	if length == 0 || length >= uintptr(len(directory)) {
		return fmt.Errorf(lang.text("Could not locate the Windows system folder: %w", "Windows sistem klasörü bulunamadı: %w"), err)
	}
	controlPanel := filepath.Join(syscall.UTF16ToString(directory[:length]), "control.exe")
	result, _, _ := winShellExecute.Call(window, 0,
		uintptr(unsafe.Pointer(winText(controlPanel))),
		uintptr(unsafe.Pointer(winText("/name Microsoft.PowerOptions /page pageGlobalSettings"))),
		0, 1)
	if result <= 32 {
		return errors.New(lang.text("Could not open Windows Power Options.", "Windows Güç Seçenekleri açılamadı."))
	}
	return nil
}

func winVerifyUpdate(path, digest string, lang desktopLanguage) error {
	home, err := os.UserHomeDir()
	if err != nil || !strings.EqualFold(filepath.Dir(path), filepath.Join(home, "Downloads", "WakeHinge")) ||
		!strings.EqualFold(filepath.Ext(path), ".zip") {
		return errors.New(lang.text("The update package path is invalid.", "Güncelleme paketinin yolu geçersiz."))
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New(lang.text("The downloaded ZIP was not found. Check for updates again.", "İndirilen ZIP bulunamadı. Güncellemeleri yeniden denetleyin."))
	}
	file, err := os.Open(path)
	if err != nil {
		return errors.New(lang.text("Could not read the downloaded ZIP.", "İndirilen ZIP okunamadı."))
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), digest) {
		return errors.New(lang.text("The downloaded ZIP could not be verified. Check for updates and download it again.", "İndirilen ZIP doğrulanamadı. Güncellemeleri denetleyip paketi yeniden indirin."))
	}
	return nil
}

func winOpenUpdate(window uintptr, path string, lang desktopLanguage) error {
	result, _, _ := winShellExecute.Call(window, uintptr(unsafe.Pointer(winText("open"))),
		uintptr(unsafe.Pointer(winText(path))), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf(lang.text("Could not open the ZIP. Open this package in File Explorer: %s", "ZIP açılamadı. Paketi Dosya Gezgini’nde açabilirsiniz: %s"), path)
	}
	return nil
}
