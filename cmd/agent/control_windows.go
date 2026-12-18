//go:build windows

package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"lancast/sfu"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	ole32                   = syscall.NewLazyDLL("ole32.dll")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procSendInput           = user32.NewProc("SendInput")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procSetProcessDpiAware  = user32.NewProc("SetProcessDPIAware")
	procSetDpiAwareContext  = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetCurrentThreadID  = kernel32.NewProc("GetCurrentThreadId")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32.NewProc("CoUninitialize")
	procCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
	procSHGetKnownFolder    = shell32.NewProc("SHGetKnownFolderPath")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
)

func init() {
	// Enable Per-Monitor-V2 DPI awareness so GDI captures crisp native physical pixels
	// instead of blurry Windows-scaled 125%/150% virtualized bitmaps.
	const dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
	if procSetDpiAwareContext.Find() == nil {
		if ret, _, _ := procSetDpiAwareContext.Call(dpiAwarenessContextPerMonitorAwareV2); ret != 0 {
			return
		}
	}
	if procSetProcessDpiAware.Find() == nil {
		_, _, _ = procSetProcessDpiAware.Call()
	}
}

const (
	inputTypeMouse = 0
	inputTypeKeybd = 1

	mouseEventMove       = 0x0001
	mouseEventLeftDown   = 0x0002
	mouseEventLeftUp     = 0x0004
	mouseEventRightDown  = 0x0008
	mouseEventRightUp    = 0x0010
	mouseEventMiddleDown = 0x0020
	mouseEventMiddleUp   = 0x0040
	mouseEventWheel      = 0x0800
	mouseEventAbsolute   = 0x8000

	keyEventExtendedKey = 0x0001
	keyEventKeyUp       = 0x0002
	keyEventUnicode     = 0x0004

	mbOK            = 0x00000000
	mbIconInfo      = 0x00000040
	mbSystemModal   = 0x00001000
	mbSetForeground = 0x00010000
	mbTopMost       = 0x00040000

	whKeyboardLL  = 13
	whMouseLL     = 14
	wmQuit        = 0x0012
	llkhfInjected = 0x00000010
	llmhfInjected = 0x00000001

	coinitMultiThreaded = 0x0
	clsctxAll           = 23
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = guid{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioEndpointVolume = guid{0x5CDF2C82, 0x841E, 0x4546, [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}
	folderIDDesktop         = guid{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
)

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winMouseInput struct {
	inputType uint32
	mi        mouseInput
}

type winKeybdInput struct {
	inputType uint32
	ki        keybdInput
	_         [8]byte // matches sizeof(INPUT) == 40 on amd64
}

type kbdLLHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

type msLLHookStruct struct {
	ptX         int32
	ptY         int32
	mouseData   uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

// ==================== PURE-GO INPUT LOCK (NO ADMIN REQUIRED) ====================

var (
	inputLockMu     sync.Mutex
	inputLockActive bool
	inputHookTID    uintptr
	inputHookDone   chan struct{}

	kbHookCallback = syscall.NewCallback(func(code int, wParam uintptr, info *kbdLLHookStruct) uintptr {
		if code >= 0 && info != nil {
			// Allow teacher's remote-injected SendInput events while blocking physical student keys
			if info.flags&llkhfInjected == 0 {
				return 1
			}
		}
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(info)))
		return ret
	})

	mouseHookCallback = syscall.NewCallback(func(code int, wParam uintptr, info *msLLHookStruct) uintptr {
		if code >= 0 && info != nil {
			// Allow teacher's remote-injected SendInput events while blocking physical student mouse
			if info.flags&llmhfInjected == 0 {
				return 1
			}
		}
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(info)))
		return ret
	})
)

func setInputLocked(locked bool) error {
	inputLockMu.Lock()
	defer inputLockMu.Unlock()

	if locked {
		if inputLockActive {
			return nil
		}
		readyCh := make(chan error, 1)
		doneCh := make(chan struct{})
		inputHookDone = doneCh

		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer close(doneCh)

			tid, _, _ := procGetCurrentThreadID.Call()
			hMod, _, _ := procGetModuleHandleW.Call(0)

			kbHook, _, errKB := procSetWindowsHookExW.Call(whKeyboardLL, kbHookCallback, hMod, 0)
			if kbHook == 0 {
				readyCh <- fmt.Errorf("klavye kancası kurulamadı: %v", errKB)
				return
			}
			mouseHook, _, errM := procSetWindowsHookExW.Call(whMouseLL, mouseHookCallback, hMod, 0)
			if mouseHook == 0 {
				_, _, _ = procUnhookWindowsHookEx.Call(kbHook)
				readyCh <- fmt.Errorf("fare kancası kurulamadı: %v", errM)
				return
			}

			inputHookTID = tid
			readyCh <- nil

			var msg winMsg
			for {
				ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					break
				}
			}

			_, _, _ = procUnhookWindowsHookEx.Call(kbHook)
			_, _, _ = procUnhookWindowsHookEx.Call(mouseHook)
		}()

		if err := <-readyCh; err != nil {
			inputHookTID = 0
			inputHookDone = nil
			return err
		}
		inputLockActive = true
		return nil
	}

	if !inputLockActive {
		return nil
	}
	tid := inputHookTID
	doneCh := inputHookDone
	inputLockActive = false
	inputHookTID = 0
	inputHookDone = nil

	if tid != 0 {
		_, _, _ = procPostThreadMessageW.Call(tid, wmQuit, 0, 0)
	}
	if doneCh != nil {
		<-doneCh
	}
	return nil
}

// ==================== HARDWARE VOLUME KEY BLOCKER (NO ADMIN REQUIRED) ====================

const (
	vkVolumeMute = 0xAD
	vkVolumeDown = 0xAE
	vkVolumeUp   = 0xAF
)

var (
	volHookMu     sync.Mutex
	volHookActive bool
	volHookTID    uintptr
	volHookDone   chan struct{}

	volKeyHookCallback = syscall.NewCallback(func(code int, wParam uintptr, info *kbdLLHookStruct) uintptr {
		if code >= 0 && info != nil {
			switch info.vkCode {
			case vkVolumeMute, vkVolumeDown, vkVolumeUp:
				// Swallow hardware volume keys completely when audio policy is locked
				return 1
			}
		}
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(info)))
		return ret
	})
)

func setVolumeKeysBlocked(blocked bool) {
	volHookMu.Lock()
	defer volHookMu.Unlock()

	if blocked {
		if volHookActive {
			return
		}
		readyCh := make(chan bool, 1)
		doneCh := make(chan struct{})
		volHookDone = doneCh

		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer close(doneCh)

			tid, _, _ := procGetCurrentThreadID.Call()
			hMod, _, _ := procGetModuleHandleW.Call(0)
			hook, _, _ := procSetWindowsHookExW.Call(whKeyboardLL, volKeyHookCallback, hMod, 0)
			if hook == 0 {
				readyCh <- false
				return
			}
			volHookTID = tid
			readyCh <- true

			var msg winMsg
			for {
				ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					break
				}
			}
			_, _, _ = procUnhookWindowsHookEx.Call(hook)
		}()

		if <-readyCh {
			volHookActive = true
		} else {
			volHookTID = 0
			volHookDone = nil
		}
		return
	}

	if !volHookActive {
		return
	}
	tid := volHookTID
	doneCh := volHookDone
	volHookActive = false
	volHookTID = 0
	volHookDone = nil

	if tid != 0 {
		_, _, _ = procPostThreadMessageW.Call(tid, wmQuit, 0, 0)
	}
	if doneCh != nil {
		<-doneCh
	}
}

// ==================== PURE-GO CORE AUDIO COM (ZERO POWERSHELL) ====================

type comObj struct {
	vtable *[32]uintptr
}

func comRelease(obj *comObj) {
	if obj != nil {
		_, _, _ = syscall.SyscallN(obj.vtable[2], uintptr(unsafe.Pointer(obj)))
	}
}

func withAudioEndpointVolume(fn func(epv *comObj) error) error {
	var resultErr error
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		hr, _, _ := procCoInitializeEx.Call(0, coinitMultiThreaded)
		if hr == 0 || hr == 1 {
			defer procCoUninitialize.Call()
		}

		var enumerator *comObj
		hr, _, _ = procCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
			0,
			clsctxAll,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
			uintptr(unsafe.Pointer(&enumerator)),
		)
		if int32(hr) < 0 || enumerator == nil {
			resultErr = fmt.Errorf("IMMDeviceEnumerator oluşturulamadı (hr=0x%x)", uint32(hr))
			return
		}
		defer comRelease(enumerator)

		// IMMDeviceEnumerator::GetDefaultAudioEndpoint (slot 4): eRender=0, eMultimedia=1
		var device *comObj
		hr, _, _ = syscall.SyscallN(
			enumerator.vtable[4],
			uintptr(unsafe.Pointer(enumerator)),
			0,
			1,
			uintptr(unsafe.Pointer(&device)),
		)
		if int32(hr) < 0 || device == nil {
			resultErr = fmt.Errorf("varsayılan ses aygıtı bulunamadı (hr=0x%x)", uint32(hr))
			return
		}
		defer comRelease(device)

		// IMMDevice::Activate (slot 3)
		var epv *comObj
		hr, _, _ = syscall.SyscallN(
			device.vtable[3],
			uintptr(unsafe.Pointer(device)),
			uintptr(unsafe.Pointer(&iidIAudioEndpointVolume)),
			clsctxAll,
			0,
			uintptr(unsafe.Pointer(&epv)),
		)
		if int32(hr) < 0 || epv == nil {
			resultErr = fmt.Errorf("IAudioEndpointVolume açılamadı (hr=0x%x)", uint32(hr))
			return
		}
		defer comRelease(epv)

		resultErr = fn(epv)
	}()
	<-done
	return resultErr
}

var (
	audioStepMu       sync.Mutex
	savedVolumeStep   uint32
	hasSavedVolStep   bool
)

func getSystemAudioMute() (bool, error) {
	var muted int32
	err := withAudioEndpointVolume(func(epv *comObj) error {
		// IAudioEndpointVolume::GetMute (slot 15)
		hr, _, _ := syscall.SyscallN(epv.vtable[15], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&muted)))
		if int32(hr) < 0 {
			return fmt.Errorf("GetMute başarısız (hr=0x%x)", uint32(hr))
		}
		return nil
	})
	return muted != 0, err
}

func setSystemAudioMute(muted bool) error {
	var val uintptr
	if muted {
		val = 1
	}
	var emptyGUID guid
	return withAudioEndpointVolume(func(epv *comObj) error {
		// IAudioEndpointVolume::SetMute (slot 14)
		hr, _, _ := syscall.SyscallN(epv.vtable[14], uintptr(unsafe.Pointer(epv)), val, uintptr(unsafe.Pointer(&emptyGUID)))
		if int32(hr) < 0 {
			return fmt.Errorf("SetMute başarısız (hr=0x%x)", uint32(hr))
		}
		return nil
	})
}

// enforceLockedAudioMute forces BOTH Mute=TRUE AND master volume step=0 (0%) in a single
// fast COM call so dragging the taskbar slider or pressing volume keys yields zero sound.
func enforceLockedAudioMute() error {
	var emptyGUID guid
	return withAudioEndpointVolume(func(epv *comObj) error {
		var muted int32
		_, _, _ = syscall.SyscallN(epv.vtable[15], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&muted)))

		var step, count uint32
		hrStep, _, _ := syscall.SyscallN(epv.vtable[16], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&step)), uintptr(unsafe.Pointer(&count)))
		if int32(hrStep) >= 0 && step > 0 {
			audioStepMu.Lock()
			if !hasSavedVolStep {
				savedVolumeStep = step
				hasSavedVolStep = true
			}
			audioStepMu.Unlock()

			// Step master volume straight down to 0% (pure integer-register COM calls)
			limit := step
			if limit > 128 {
				limit = 128
			}
			for i := uint32(0); i < limit; i++ {
				_, _, _ = syscall.SyscallN(epv.vtable[18], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&emptyGUID)))
			}
		}

		if muted == 0 {
			hr, _, _ := syscall.SyscallN(epv.vtable[14], uintptr(unsafe.Pointer(epv)), 1, uintptr(unsafe.Pointer(&emptyGUID)))
			if int32(hr) < 0 {
				return fmt.Errorf("SetMute(true) başarısız (hr=0x%x)", uint32(hr))
			}
		}
		return nil
	})
}

// restoreAudioUnmuted unmutes system audio and restores the student's pre-lock volume step if at 0%.
func restoreAudioUnmuted() error {
	var emptyGUID guid
	return withAudioEndpointVolume(func(epv *comObj) error {
		hr, _, _ := syscall.SyscallN(epv.vtable[14], uintptr(unsafe.Pointer(epv)), 0, uintptr(unsafe.Pointer(&emptyGUID)))
		if int32(hr) < 0 {
			return fmt.Errorf("SetMute(false) başarısız (hr=0x%x)", uint32(hr))
		}

		var step, count uint32
		hrStep, _, _ := syscall.SyscallN(epv.vtable[16], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&step)), uintptr(unsafe.Pointer(&count)))
		if int32(hrStep) >= 0 && step == 0 {
			audioStepMu.Lock()
			target := savedVolumeStep
			hasSaved := hasSavedVolStep
			hasSavedVolStep = false
			audioStepMu.Unlock()

			if !hasSaved || target == 0 {
				if count > 2 {
					target = count / 3 // sensible ~33% fallback volume
				} else {
					target = 10
				}
			}
			if target > 128 {
				target = 128
			}
			for i := uint32(0); i < target; i++ {
				_, _, _ = syscall.SyscallN(epv.vtable[17], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&emptyGUID)))
			}
		}
		return nil
	})
}

// ==================== DESKTOP PATH RESOLUTION ====================

func getDesktopDir() (string, error) {
	var pathPtr *uint16
	hr, _, _ := procSHGetKnownFolder.Call(
		uintptr(unsafe.Pointer(&folderIDDesktop)),
		0,
		0,
		uintptr(unsafe.Pointer(&pathPtr)),
	)
	if int32(hr) >= 0 && pathPtr != nil {
		defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pathPtr)))
		p := syscall.UTF16ToString((*[1 << 15]uint16)(unsafe.Pointer(pathPtr))[:])
		if p != "" {
			return p, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Desktop"), nil
}

// ==================== REMOTE INPUT, POWER, CAMERA, MESSAGES ====================

func captureScreenFallback() (image.Image, error) {
	return nil, errors.New("windows ekran yakalama başarısız")
}

func sendMouseInput(mi mouseInput) {
	in := winMouseInput{inputType: inputTypeMouse, mi: mi}
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendKeybdInput(ki keybdInput) {
	in := winKeybdInput{inputType: inputTypeKeybd, ki: ki}
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func normToAbsMouse(x, y float64) (int32, int32) {
	return int32(clamp01(x) * 65535.0), int32(clamp01(y) * 65535.0)
}

func handleRemoteInput(ev sfu.RemoteInput) {
	switch ev.Kind {
	case "move":
		ax, ay := normToAbsMouse(ev.X, ev.Y)
		sendMouseInput(mouseInput{dx: ax, dy: ay, dwFlags: mouseEventMove | mouseEventAbsolute})
	case "mousedown":
		ax, ay := normToAbsMouse(ev.X, ev.Y)
		flag := uint32(mouseEventLeftDown)
		switch ev.Button {
		case "right":
			flag = mouseEventRightDown
		case "middle":
			flag = mouseEventMiddleDown
		}
		sendMouseInput(mouseInput{dx: ax, dy: ay, dwFlags: mouseEventMove | mouseEventAbsolute | flag})
	case "mouseup":
		ax, ay := normToAbsMouse(ev.X, ev.Y)
		flag := uint32(mouseEventLeftUp)
		switch ev.Button {
		case "right":
			flag = mouseEventRightUp
		case "middle":
			flag = mouseEventMiddleUp
		}
		sendMouseInput(mouseInput{dx: ax, dy: ay, dwFlags: mouseEventMove | mouseEventAbsolute | flag})
	case "wheel":
		delta := int32(-ev.DeltaY)
		if delta != 0 {
			sendMouseInput(mouseInput{mouseData: uint32(delta), dwFlags: mouseEventWheel})
		}
	case "keydown":
		handleWindowsKey(ev, false)
	case "keyup":
		handleWindowsKey(ev, true)
	}
}

func handleWindowsKey(ev sfu.RemoteInput, keyUp bool) {
	runes := []rune(ev.Key)
	if len(runes) == 1 && !ev.Ctrl && !ev.Alt && !ev.Meta && ev.Key != " " {
		flags := uint32(keyEventUnicode)
		if keyUp {
			flags |= keyEventKeyUp
		}
		sendKeybdInput(keybdInput{wScan: uint16(runes[0]), dwFlags: flags})
		return
	}
	vk, extended := mapDOMKeyToWindowsVK(ev.Key, ev.Code)
	if vk == 0 {
		return
	}
	var flags uint32
	if extended {
		flags |= keyEventExtendedKey
	}
	if keyUp {
		flags |= keyEventKeyUp
	}
	sendKeybdInput(keybdInput{wVk: vk, dwFlags: flags})
}

func mapDOMKeyToWindowsVK(key, code string) (uint16, bool) {
	switch key {
	case "Backspace":
		return 0x08, false
	case "Tab":
		return 0x09, false
	case "Enter":
		return 0x0D, false
	case "Shift":
		return 0x10, false
	case "Control":
		return 0x11, false
	case "Alt":
		return 0x12, false
	case "CapsLock":
		return 0x14, false
	case "Escape":
		return 0x1B, false
	case " ":
		return 0x20, false
	case "PageUp":
		return 0x21, true
	case "PageDown":
		return 0x22, true
	case "End":
		return 0x23, true
	case "Home":
		return 0x24, true
	case "ArrowLeft":
		return 0x25, true
	case "ArrowUp":
		return 0x26, true
	case "ArrowRight":
		return 0x27, true
	case "ArrowDown":
		return 0x28, true
	case "Insert":
		return 0x2D, true
	case "Delete":
		return 0x2E, true
	case "Meta":
		return 0x5B, true
	case "F1":
		return 0x70, false
	case "F2":
		return 0x71, false
	case "F3":
		return 0x72, false
	case "F4":
		return 0x73, false
	case "F5":
		return 0x74, false
	case "F6":
		return 0x75, false
	case "F7":
		return 0x76, false
	case "F8":
		return 0x77, false
	case "F9":
		return 0x78, false
	case "F10":
		return 0x79, false
	case "F11":
		return 0x7A, false
	case "F12":
		return 0x7B, false
	}
	if len(code) == 4 && strings.HasPrefix(code, "Key") {
		ch := code[3]
		if ch >= 'A' && ch <= 'Z' {
			return uint16(ch), false
		}
	}
	if len(code) == 6 && strings.HasPrefix(code, "Digit") {
		ch := code[5]
		if ch >= '0' && ch <= '9' {
			return uint16(ch), false
		}
	}
	return 0, false
}

func runHiddenPowerShell(script string) (string, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func executePowerAction(action string) error {
	var args []string
	switch action {
	case "shutdown":
		args = []string{"/s", "/t", "5", "/f", "/c", "Ogretmen tarafindan bilgisayar 5 saniye icinde kapatiliyor."}
	case "restart":
		args = []string{"/r", "/t", "5", "/f", "/c", "Ogretmen tarafindan bilgisayar 5 saniye icinde yeniden baslatiliyor."}
	default:
		return errors.New("geçersiz güç komutu")
	}
	cmd := exec.Command("shutdown.exe", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func setCameraBlocked(blocked bool) (string, error) {
	regVal := "Allow"
	pnpCmd := "Enable-PnpDevice"
	if blocked {
		regVal = "Deny"
		pnpCmd = "Disable-PnpDevice"
	}

	psScript := fmt.Sprintf(`
$ErrorActionPreference = "SilentlyContinue"
$paths = @(
  "HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam",
  "HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam\NonPackaged"
)
foreach ($p in $paths) {
  if (-not (Test-Path $p)) { New-Item -Path $p -Force | Out-Null }
  Set-ItemProperty -Path $p -Name "Value" -Value "%s" -Type String -Force
}

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if ($isAdmin) {
  $lmPaths = @(
    "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam",
    "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam\NonPackaged"
  )
  foreach ($p in $lmPaths) {
    if (-not (Test-Path $p)) { New-Item -Path $p -Force | Out-Null }
    Set-ItemProperty -Path $p -Name "Value" -Value "%s" -Type String -Force
  }
  Get-PnpDevice -Class Camera,Image -ErrorAction SilentlyContinue | ForEach-Object {
    %s -InstanceId $_.InstanceId -Confirm:$false -ErrorAction SilentlyContinue | Out-Null
  }
  Write-Output "ADMIN"
} else {
  Write-Output "USER"
}
`, regVal, regVal, pnpCmd)

	out, err := runHiddenPowerShell(psScript)
	if err != nil {
		return "", err
	}
	if blocked {
		if strings.Contains(out, "ADMIN") {
			return "Kamera donanım ve gizlilik düzeyinde engellendi", nil
		}
		return "Kamera kullanımı engellendi", nil
	}
	return "Kamera kullanımına izin verildi", nil
}

func openURLInBrowser(rawURL string) error {
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", rawURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func deepFreezeExePath(action string) (string, error) {
	switch action {
	case "passive":
		return `C:\Windows\pasifyap.exe`, nil
	case "active":
		return `C:\Windows\aktifyap.exe`, nil
	default:
		return "", fmt.Errorf("geçersiz Deep Freeze komutu: %s", action)
	}
}

func executeDeepFreezeAction(action string) (string, error) {
	exePath, err := deepFreezeExePath(action)
	if err != nil {
		return "", err
	}

	info, statErr := os.Stat(exePath)
	if statErr != nil || info.IsDir() {
		return "", fmt.Errorf("dosya bulunamadı: %s", exePath)
	}

	dir := filepath.Dir(exePath)
	cmd := exec.Command(exePath)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		// If the executable carries a UAC requireAdministrator manifest (ERROR_ELEVATION_REQUIRED = 740),
		// invoke ShellExecuteW with "runas" so Windows can launch it elevated.
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == 740 {
			verbPtr, _ := syscall.UTF16PtrFromString("runas")
			filePtr, _ := syscall.UTF16PtrFromString(exePath)
			dirPtr, _ := syscall.UTF16PtrFromString(dir)
			ret, _, callErr := procShellExecuteW.Call(
				0,
				uintptr(unsafe.Pointer(verbPtr)),
				uintptr(unsafe.Pointer(filePtr)),
				0,
				uintptr(unsafe.Pointer(dirPtr)),
				1, // SW_SHOWNORMAL
			)
			if ret <= 32 {
				return "", fmt.Errorf("%s yönetici olarak başlatılamadı (kod=%d): %v", exePath, ret, callErr)
			}
			return fmt.Sprintf("%s çalıştırıldı", exePath), nil
		}
		return "", fmt.Errorf("%s çalıştırılamadı: %w", exePath, err)
	}

	return fmt.Sprintf("%s çalıştırıldı", exePath), nil
}
