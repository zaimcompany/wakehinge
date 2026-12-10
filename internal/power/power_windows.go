package power

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	powerRequestSimpleReason   = 1
	powerRequestSystemRequired = 1
	wmQueryEndSession          = 0x0011
	wmQuit                     = 0x0012
	wmPowerBroadcast           = 0x0218
	wmAppRefreshPower          = 0x8001
	endSessionCloseApp         = 0x00000001
	endSessionCritical         = 0x40000000
	endSessionLogoff           = 0x80000000
	resumeAutomatic            = 0x0012
	queueAllInput              = 0x1cff
	inputAvailable             = 0x0004
	removeMessage              = 1
	infiniteWait               = 0xffffffff
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	createPowerRequest = kernel32.NewProc("PowerCreateRequest")
	setPowerRequest    = kernel32.NewProc("PowerSetRequest")
	clearPowerRequest  = kernel32.NewProc("PowerClearRequest")
	getModuleHandle    = kernel32.NewProc("GetModuleHandleW")
	createEvent        = kernel32.NewProc("CreateEventW")
	setEvent           = kernel32.NewProc("SetEvent")

	user32                    = syscall.NewLazyDLL("user32.dll")
	registerClass             = user32.NewProc("RegisterClassW")
	createWindow              = user32.NewProc("CreateWindowExW")
	destroyWindow             = user32.NewProc("DestroyWindow")
	defaultWindowProc         = user32.NewProc("DefWindowProcW")
	isWindow                  = user32.NewProc("IsWindow")
	createShutdownReason      = user32.NewProc("ShutdownBlockReasonCreate")
	destroyShutdownReason     = user32.NewProc("ShutdownBlockReasonDestroy")
	waitForMessageOrEvent     = user32.NewProc("MsgWaitForMultipleObjectsEx")
	peekMessage               = user32.NewProc("PeekMessageW")
	dispatchMessage           = user32.NewProc("DispatchMessageW")
	postMessage               = user32.NewProc("PostMessageW")
	windowsWindowClassName, _ = syscall.UTF16PtrFromString("WakeHingePowerMonitor")
	windowsWindowTitle, _     = syscall.UTF16PtrFromString("WakeHinge")
	windowsPowerReason, _     = syscall.UTF16PtrFromString("Yapay zekâ görevi devam ediyor.")
)

// The trailing fields reserve the full Win32 REASON_CONTEXT union. The simple
// reason is the only member that PowerCreateRequest uses for this request.
type windowsReasonContext struct {
	version          uint32
	flags            uint32
	simpleReason     *uint16
	unusedReasonID   uint32
	unusedReasonSize uint32
	unusedReasons    uintptr
}

type windowsWindowClass struct {
	style       uint32
	windowProc  uintptr
	classExtra  int32
	windowExtra int32
	instance    uintptr
	icon        uintptr
	cursor      uintptr
	background  uintptr
	menuName    *uint16
	className   *uint16
}

type windowsMessage struct {
	window  uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x       int32
	y       int32
	private uint32
}

func capabilities() Capabilities {
	return Capabilities{
		IdleSleep: "Boşta uyku engellenir. Modern Standby kullanan cihazlarda Windows, pilde bu isteği süreyle sınırlayabilir.",
		LidSleep:  "Denetim Masası → Güç Seçenekleri → Kapak kapatıldığında yapılacakları seçin → Hiçbir şey yapma.",
		Shutdown:  "Normal kapatmada Windows görev uyarısı gösterir. Kullanıcı kapatmaya devam edebilir.",
	}
}

func acquire() (release func(), lost <-chan error, err error) {
	stop, _, callErr := createEvent.Call(0, 1, 0, 0)
	if stop == 0 {
		return nil, nil, fmt.Errorf("CreateEventW: %w", callErr)
	}

	ready := make(chan error)
	done := make(chan struct{})
	unexpected := make(chan error, 1)
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		request, err := holdWindowsPowerRequest()
		if err != nil {
			ready <- err
			return
		}
		defer func() { releaseWindowsPowerRequest(request) }()

		window, err := createShutdownWindow()
		if err != nil {
			ready <- err
			return
		}
		defer destroyWindow.Call(window)
		defer destroyShutdownReason.Call(window)

		ready <- nil
		if err := processWindowsMessages(stop, window, &request); err != nil {
			unexpected <- err
		}
	}()

	if err := <-ready; err != nil {
		<-done
		_ = syscall.CloseHandle(syscall.Handle(stop))
		return nil, nil, err
	}
	return sync.OnceFunc(func() {
		setEvent.Call(stop)
		<-done
		_ = syscall.CloseHandle(syscall.Handle(stop))
	}), unexpected, nil
}

func holdWindowsPowerRequest() (uintptr, error) {
	context := windowsReasonContext{flags: powerRequestSimpleReason, simpleReason: windowsPowerReason}
	request, _, err := createPowerRequest.Call(uintptr(unsafe.Pointer(&context)))
	if request == uintptr(syscall.InvalidHandle) {
		return 0, fmt.Errorf("PowerCreateRequest: %w", err)
	}
	if ok, _, err := setPowerRequest.Call(request, powerRequestSystemRequired); ok == 0 {
		_ = syscall.CloseHandle(syscall.Handle(request))
		return 0, fmt.Errorf("PowerSetRequest: %w", err)
	}
	return request, nil
}

func releaseWindowsPowerRequest(request uintptr) {
	clearPowerRequest.Call(request, powerRequestSystemRequired)
	_ = syscall.CloseHandle(syscall.Handle(request))
}

var windowsWindowInstance = sync.OnceValues(func() (uintptr, error) {
	instance, _, err := getModuleHandle.Call(0)
	if instance == 0 {
		return 0, fmt.Errorf("GetModuleHandleW: %w", err)
	}
	class := windowsWindowClass{
		windowProc: syscall.NewCallback(windowsWindowProc),
		instance:   instance,
		className:  windowsWindowClassName,
	}
	if atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return 0, fmt.Errorf("RegisterClassW: %w", err)
	}
	return instance, nil
})

func createShutdownWindow() (uintptr, error) {
	instance, err := windowsWindowInstance()
	if err != nil {
		return 0, err
	}
	// A hidden top-level window receives session-ending notifications. With
	// its reason registered, Windows can show the normal shutdown prompt.
	window, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(windowsWindowClassName)),
		uintptr(unsafe.Pointer(windowsWindowTitle)), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if window == 0 {
		return 0, fmt.Errorf("CreateWindowExW: %w", err)
	}
	if ok, _, err := createShutdownReason.Call(window, uintptr(unsafe.Pointer(windowsPowerReason))); ok == 0 {
		destroyWindow.Call(window)
		return 0, fmt.Errorf("ShutdownBlockReasonCreate: %w", err)
	}
	return window, nil
}

func windowsWindowProc(window, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmQueryEndSession:
		if lParam&(endSessionCloseApp|endSessionCritical|endSessionLogoff) == 0 {
			return 0
		}
		return 1
	case wmPowerBroadcast:
		if wParam == resumeAutomatic {
			postMessage.Call(window, wmAppRefreshPower, 0, 0)
			return 1
		}
	}
	result, _, _ := defaultWindowProc.Call(window, message, wParam, lParam)
	return result
}

func processWindowsMessages(stop, window uintptr, request *uintptr) error {
	for {
		result, _, err := waitForMessageOrEvent.Call(1, uintptr(unsafe.Pointer(&stop)), infiniteWait, queueAllInput, inputAvailable)
		switch result {
		case 0:
			return nil
		case 1:
			var message windowsMessage
			ok, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, removeMessage)
			// PeekMessage dispatches synchronous messages before returning a
			// queued message, so check for window loss even if it returns zero.
			if exists, _, _ := isWindow.Call(window); exists == 0 || message.message == wmQuit {
				return fmt.Errorf("Windows güç koruması penceresi kapandı")
			}
			if ok == 0 {
				continue
			}
			if message.window == window && message.message == wmAppRefreshPower {
				// Windows can cancel a request during explicit sleep. Register
				// a fresh request when the machine comes back.
				renewed, err := holdWindowsPowerRequest()
				if err != nil {
					return err
				}
				releaseWindowsPowerRequest(*request)
				*request = renewed
				continue
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
		default:
			return fmt.Errorf("MsgWaitForMultipleObjectsEx: %w", err)
		}
	}
}
