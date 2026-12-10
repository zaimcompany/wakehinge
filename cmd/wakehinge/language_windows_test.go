package main

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestWindowsLanguageDefault(t *testing.T) {
	for id, want := range map[uintptr]desktopLanguage{0x041f: desktopTurkish, 0x0409: desktopEnglish, 0x0411: desktopEnglish} {
		if got := winLanguageForID(id); got != want {
			t.Errorf("Windows language ID %x selected %q, want %q", id, got, want)
		}
	}
}

func TestDesktopLanguageSwitchWithoutService(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &winDesktop{language: desktopEnglish, children: make(map[int]uintptr), requests: make(chan func() winReply, 2)}
	class := winText("WakeHingeLanguageTestWindow")
	if err := d.create(class); err != nil {
		t.Fatal(err)
	}
	defer winUser32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), d.instance)
	defer winDestroyWindow.Call(d.window)
	if err := d.createControls(); err != nil {
		t.Fatal(err)
	}
	activeWindowsDesktop = d
	defer func() { activeWindowsDesktop = nil }()
	getText := winUser32.NewProc("GetWindowTextW")
	for _, test := range []struct {
		id       int
		language desktopLanguage
		prompt   string
	}{
		{winTurkish, desktopTurkish, "Yapay zekâ için istemi kopyala"},
		{winEnglish, desktopEnglish, "Copy AI prompt"},
	} {
		// Deliver the same WM_COMMAND used by both the radio control and tray.
		winSendMessage.Call(d.window, winCommand, uintptr(test.id), 0)
		if got := winLanguage(); got != test.language {
			t.Fatalf("reopened desktop would select %q, want %q", got, test.language)
		}
		var buf [128]uint16
		getText.Call(d.children[winCopyPrompt], uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if got := syscall.UTF16ToString(buf[:]); got != test.prompt {
			t.Errorf("copy prompt title after switch = %q, want %q", got, test.prompt)
		}
		const getCheck = 0x00f0 // BM_GETCHECK
		checked, _, _ := winSendMessage.Call(d.children[test.id], getCheck, 0, 0)
		if checked != 1 {
			t.Errorf("language button %d is unchecked", test.id)
		}
	}
}
