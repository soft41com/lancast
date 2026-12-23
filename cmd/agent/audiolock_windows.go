//go:build windows

package main

import (
	"encoding/binary"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"lancast/sfu"
)

// Windows constants for taskbar tray reading, flyout dismissal, and mouse/keyboard hooks.
const (
	vkVolumeMute = 0xAD
	vkVolumeDown = 0xAE
	vkVolumeUp   = 0xAF

	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205
	wmRButtonDblClk = 0x0206
	wmMButtonDown   = 0x0207
	wmMButtonUp     = 0x0208
	wmMouseWheel    = 0x020A
	wmMouseHWheel   = 0x020E

	wmActivate = 0x0006
	wmCloseMsg = 0x0010
	swHide     = 0

	tbButtonCount = 0x0418
	tbGetButton   = 0x0417
	tbGetItemRect = 0x041D
	tbStateHidden = 0x08

	processVMOperation = 0x0008
	processVMRead      = 0x0010
	memCommit          = 0x1000
	memReserve         = 0x2000
	memRelease         = 0x8000
	pageReadWrite      = 0x04

	eNoInterface = uintptr(0x80004002)
)

var (
	procFindWindowW             = user32.NewProc("FindWindowW")
	procFindWindowExW           = user32.NewProc("FindWindowExW")
	procGetWindowThreadProcID   = user32.NewProc("GetWindowThreadProcessId")
	procSendMessageW            = user32.NewProc("SendMessageW")
	procMapWindowPoints         = user32.NewProc("MapWindowPoints")
	procEnumWindowsAudio        = user32.NewProc("EnumWindows")
	procIsWindowVisibleAudio    = user32.NewProc("IsWindowVisible")
	procGetWindowTextWAudio     = user32.NewProc("GetWindowTextW")
	procGetClassNameWAudio      = user32.NewProc("GetClassNameW")
	procGetWindowRectAudio      = user32.NewProc("GetWindowRect")
	procShowWindowAudio         = user32.NewProc("ShowWindow")
	procOpenProcess             = kernel32.NewProc("OpenProcess")
	procVirtualAllocEx          = kernel32.NewProc("VirtualAllocEx")
	procVirtualFreeEx           = kernel32.NewProc("VirtualFreeEx")
	procReadProcessMemory       = kernel32.NewProc("ReadProcessMemory")
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

func (r winRect) contains(x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// ==================== COM IAudioEndpointVolumeCallback (0ms INSTANT REVERT) ====================

var (
	iidIUnknown = guid{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// {657804FA-D6AD-4496-8A60-352752AF4F89}
	iidIAudioEndpointVolumeCallback = guid{0x657804FA, 0xD6AD, 0x4496, [8]byte{0x8A, 0x60, 0x35, 0x27, 0x52, 0xAF, 0x4F, 0x89}}
	// Custom LANcast event context GUID so we ignore our own SetMute/VolumeStepDown notifications.
	lancastAudioEventContext = guid{0x4C414E43, 0x4153, 0x5431, [8]byte{0x91, 0xA2, 0xB3, 0xC4, 0xD5, 0xE6, 0xF7, 0x01}}
)

type audioVolumeNotificationData struct {
	guidEventContext  guid
	bMuted            int32
	fMasterVolumeBits uint32 // IEEE-754 float32 bits (0x00000000 == 0.0f)
	nChannels         uint32
}

type audioCallbackVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	OnNotify       uintptr
}

type audioCallbackCOM struct {
	vtbl *audioCallbackVtbl
}

var (
	audioPolicyAtomic atomic.Value // stores string: locked_mute | locked_unmute | free
	audioRevertCh     = make(chan struct{}, 1)
	audioCbRefCount   int32

	globalAudioCbVtbl = audioCallbackVtbl{
		QueryInterface: syscall.NewCallback(audioCbQueryInterface),
		AddRef:         syscall.NewCallback(audioCbAddRef),
		Release:        syscall.NewCallback(audioCbRelease),
		OnNotify:       syscall.NewCallback(audioCbOnNotify),
	}
	globalAudioCb = audioCallbackCOM{vtbl: &globalAudioCbVtbl}
)

func init() {
	audioPolicyAtomic.Store(sfu.AudioModeFree)
}

func audioCbQueryInterface(this uintptr, riid *guid, ppv *uintptr) uintptr {
	if ppv == nil {
		return 0x80004003 // E_POINTER
	}
	if riid != nil && (*riid == iidIUnknown || *riid == iidIAudioEndpointVolumeCallback) {
		*ppv = this
		atomic.AddInt32(&audioCbRefCount, 1)
		return 0 // S_OK
	}
	*ppv = 0
	return eNoInterface
}

func audioCbAddRef(this uintptr) uintptr {
	return uintptr(atomic.AddInt32(&audioCbRefCount, 1))
}

func audioCbRelease(this uintptr) uintptr {
	v := atomic.AddInt32(&audioCbRefCount, -1)
	if v < 0 {
		atomic.StoreInt32(&audioCbRefCount, 0)
		return 0
	}
	return uintptr(v)
}

// audioCbOnNotify is called synchronously by Windows Audio Service on any volume/mute change.
// Never call IAudioEndpointVolume methods synchronously here — wake the dedicated worker instead.
func audioCbOnNotify(this uintptr, pNotify *audioVolumeNotificationData) uintptr {
	if pNotify == nil {
		return 0
	}
	if pNotify.guidEventContext == lancastAudioEventContext {
		return 0
	}
	mode, _ := audioPolicyAtomic.Load().(string)
	switch mode {
	case sfu.AudioModeLockedMute:
		if pNotify.bMuted == 0 || pNotify.fMasterVolumeBits != 0 {
			select {
			case audioRevertCh <- struct{}{}:
			default:
			}
		}
	case sfu.AudioModeLockedUnmute:
		if pNotify.bMuted != 0 {
			select {
			case audioRevertCh <- struct{}{}:
			default:
			}
		}
	}
	return 0
}

// ==================== LOCK-FREE CACHED TASKBAR SPEAKER & FLYOUT RECTS ====================

var blockedAudioRects atomic.Value // stores []winRect

func init() {
	blockedAudioRects.Store([]winRect(nil))
}

func isAudioIconTooltip(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, kw := range []string{
		"hoparlör", "hoparlor", "speaker",
		"kulaklık", "kulaklik", "headphone", "headset",
		"ses kapalı", "ses kapali", "ses düzeyi", "ses duzeyi",
		"ses:", "ses %", "volume", "audio", "sound", "sessiz", "muted",
		"dijital ses", "digital audio", "realtek", "high definition audio",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func isVolumeFlyoutWindow(className, title string) (dismiss bool, hardClose bool) {
	t := strings.ToLower(strings.TrimSpace(title))
	if t == "" {
		return false, false
	}
	// Windows 10 UWP taskbar volume flyout (ShellExperienceHost CoreWindow)
	if className == "Windows.UI.Core.CoreWindow" {
		if t == "ses düzeyi denetimi" || t == "volume control" || t == "ses düzeyi" || t == "volume" {
			return true, false
		}
		return false, false
	}
	// Legacy SndVol.exe Volume Mixer
	if t == "ses düzeyi karıştırıcısı" || strings.HasPrefix(t, "ses düzeyi karıştırıcısı -") ||
		t == "volume mixer" || strings.HasPrefix(t, "volume mixer -") {
		return true, true
	}
	return false, false
}

func readToolbarSpeakerRects(tb uintptr) []winRect {
	if tb == 0 {
		return nil
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcID.Call(tb, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return nil
	}
	hProc, _, _ := procOpenProcess.Call(processVMOperation|processVMRead, 0, uintptr(pid))
	if hProc == 0 {
		return nil
	}
	defer procCloseHandle.Call(hProc)

	count, _, _ := procSendMessageW.Call(tb, tbButtonCount, 0, 0)
	if count == 0 || count > 64 {
		return nil
	}

	remoteMem, _, _ := procVirtualAllocEx.Call(hProc, 0, 1024, memCommit|memReserve, pageReadWrite)
	if remoteMem == 0 {
		return nil
	}
	defer procVirtualFreeEx.Call(hProc, remoteMem, 0, memRelease)

	var rects []winRect
	var btnBuf [32]byte
	var strBuf [256]uint16
	var rectBuf winRect
	var bytesRead uintptr

	for i := uintptr(0); i < count; i++ {
		okBtn, _, _ := procSendMessageW.Call(tb, tbGetButton, i, remoteMem)
		if okBtn == 0 {
			continue
		}
		okRead, _, _ := procReadProcessMemory.Call(hProc, remoteMem, uintptr(unsafe.Pointer(&btnBuf[0])), 32, uintptr(unsafe.Pointer(&bytesRead)))
		if okRead == 0 {
			continue
		}
		fsState := btnBuf[8]
		if fsState&tbStateHidden != 0 {
			continue
		}
		// TBBUTTON64::iString is at byte offset 24 (uintptr on amd64)
		iString := uintptr(binary.LittleEndian.Uint64(btnBuf[24:32]))
		if iString <= 0xFFFF {
			continue
		}
		strBuf[0] = 0
		okStr, _, _ := procReadProcessMemory.Call(hProc, iString, uintptr(unsafe.Pointer(&strBuf[0])), uintptr(len(strBuf)*2), uintptr(unsafe.Pointer(&bytesRead)))
		if okStr == 0 {
			continue
		}
		strBuf[len(strBuf)-1] = 0
		text := syscall.UTF16ToString(strBuf[:])
		if !isAudioIconTooltip(text) {
			continue
		}

		okRect, _, _ := procSendMessageW.Call(tb, tbGetItemRect, i, remoteMem)
		if okRect == 0 {
			continue
		}
		okReadRect, _, _ := procReadProcessMemory.Call(hProc, remoteMem, uintptr(unsafe.Pointer(&rectBuf)), unsafe.Sizeof(rectBuf), uintptr(unsafe.Pointer(&bytesRead)))
		if okReadRect == 0 {
			continue
		}
		_, _, _ = procMapWindowPoints.Call(tb, 0, uintptr(unsafe.Pointer(&rectBuf)), 2)

		w := rectBuf.Right - rectBuf.Left
		h := rectBuf.Bottom - rectBuf.Top
		if w > 4 && w <= 220 && h > 4 && h <= 140 {
			rects = append(rects, rectBuf)
		}
	}
	return rects
}

func findTaskbarSpeakerRects() []winRect {
	var all []winRect

	trayCls, _ := syscall.UTF16PtrFromString("Shell_TrayWnd")
	notifyCls, _ := syscall.UTF16PtrFromString("TrayNotifyWnd")
	pagerCls, _ := syscall.UTF16PtrFromString("SysPager")
	tbCls, _ := syscall.UTF16PtrFromString("ToolbarWindow32")
	overflowCls, _ := syscall.UTF16PtrFromString("NotifyIconOverflowWindow")

	tray, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(trayCls)), 0)
	if tray != 0 {
		notify, _, _ := procFindWindowExW.Call(tray, 0, uintptr(unsafe.Pointer(notifyCls)), 0)
		if notify != 0 {
			// User Promoted Notification Area (inside SysPager)
			pager, _, _ := procFindWindowExW.Call(notify, 0, uintptr(unsafe.Pointer(pagerCls)), 0)
			if pager != 0 {
				tb, _, _ := procFindWindowExW.Call(pager, 0, uintptr(unsafe.Pointer(tbCls)), 0)
				all = append(all, readToolbarSpeakerRects(tb)...)
			}
			// System Promoted Notification Area (direct child of TrayNotifyWnd)
			tbSys, _, _ := procFindWindowExW.Call(notify, 0, uintptr(unsafe.Pointer(tbCls)), 0)
			all = append(all, readToolbarSpeakerRects(tbSys)...)
		}
	}

	// Overflow tray popup (if speaker icon was moved into the ^ chevron)
	overflow, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(overflowCls)), 0)
	if overflow != 0 {
		vis, _, _ := procIsWindowVisibleAudio.Call(overflow)
		if vis != 0 {
			tbOver, _, _ := procFindWindowExW.Call(overflow, 0, uintptr(unsafe.Pointer(tbCls)), 0)
			all = append(all, readToolbarSpeakerRects(tbOver)...)
		}
	}

	return all
}

var (
	flyoutScanMu    sync.Mutex
	flyoutScanRects []winRect
	flyoutEnumCb    = syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
		vis, _, _ := procIsWindowVisibleAudio.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var titleBuf [128]uint16
		nTitle, _, _ := procGetWindowTextWAudio.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
		if nTitle == 0 {
			return 1
		}
		var clsBuf [128]uint16
		_, _, _ = procGetClassNameWAudio.Call(hwnd, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf)))

		title := syscall.UTF16ToString(titleBuf[:nTitle])
		cls := syscall.UTF16ToString(clsBuf[:])
		dismiss, hardClose := isVolumeFlyoutWindow(cls, title)
		if !dismiss {
			return 1
		}

		var r winRect
		if ret, _, _ := procGetWindowRectAudio.Call(hwnd, uintptr(unsafe.Pointer(&r))); ret != 0 {
			if r.Right > r.Left && r.Bottom > r.Top {
				flyoutScanRects = append(flyoutScanRects, r)
			}
		}

		if hardClose {
			_, _, _ = procPostMessageW.Call(hwnd, wmCloseMsg, 0, 0)
		} else {
			_, _, _ = procPostMessageW.Call(hwnd, wmActivate, 0, 0)
			_, _, _ = procShowWindowAudio.Call(hwnd, swHide)
		}
		return 1
	})
)

func refreshBlockedAudioUI() {
	rects := findTaskbarSpeakerRects()

	flyoutScanMu.Lock()
	flyoutScanRects = flyoutScanRects[:0]
	_, _, _ = procEnumWindowsAudio.Call(flyoutEnumCb, 0)
	if len(flyoutScanRects) > 0 {
		rects = append(rects, flyoutScanRects...)
	}
	flyoutScanMu.Unlock()

	blockedAudioRects.Store(rects)
}

// ==================== HARDWARE VOLUME KEY + TASKBAR SPEAKER MOUSE HOOKS ====================

var (
	volHookMu       sync.Mutex
	volHookActive   bool
	volHookTID      uintptr
	volHookDone     chan struct{}
	audioGuardStop  chan struct{}
	audioGuardDone  chan struct{}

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

	volMouseHookCallback = syscall.NewCallback(func(code int, wParam uintptr, info *msLLHookStruct) uintptr {
		if code >= 0 && info != nil && wParam != wmMouseMove {
			// Allow teacher's remote-injected SendInput events; block student's physical clicks on speaker icon / flyout
			if info.flags&llmhfInjected == 0 {
				if rects, _ := blockedAudioRects.Load().([]winRect); len(rects) > 0 {
					for _, r := range rects {
						if r.contains(info.ptX, info.ptY) {
							return 1
						}
					}
				}
			}
		}
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(info)))
		return ret
	})
)

// enforceOnEndpoint applies the active locked policy directly on an already-open IAudioEndpointVolume*.
func enforceOnEndpoint(epv *comObj, mode string) error {
	if epv == nil {
		return nil
	}
	ctxPtr := uintptr(unsafe.Pointer(&lancastAudioEventContext))
	switch mode {
	case sfu.AudioModeLockedMute:
		var muted int32
		hrGet, _, _ := syscall.SyscallN(epv.vtable[15], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&muted)))
		if int32(hrGet) < 0 {
			return syscall.Errno(hrGet)
		}
		var step, count uint32
		hrStep, _, _ := syscall.SyscallN(epv.vtable[16], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&step)), uintptr(unsafe.Pointer(&count)))
		if int32(hrStep) >= 0 && step > 0 {
			audioStepMu.Lock()
			if !hasSavedVolStep {
				savedVolumeStep = step
				hasSavedVolStep = true
			}
			audioStepMu.Unlock()

			limit := step
			if limit > 128 {
				limit = 128
			}
			for i := uint32(0); i < limit; i++ {
				_, _, _ = syscall.SyscallN(epv.vtable[18], uintptr(unsafe.Pointer(epv)), ctxPtr)
			}
		}
		if muted == 0 {
			hrMute, _, _ := syscall.SyscallN(epv.vtable[14], uintptr(unsafe.Pointer(epv)), 1, ctxPtr)
			if int32(hrMute) < 0 {
				return syscall.Errno(hrMute)
			}
		}
	case sfu.AudioModeLockedUnmute:
		var muted int32
		hrGet, _, _ := syscall.SyscallN(epv.vtable[15], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&muted)))
		if int32(hrGet) < 0 {
			return syscall.Errno(hrGet)
		}
		if muted != 0 {
			_, _, _ = syscall.SyscallN(epv.vtable[14], uintptr(unsafe.Pointer(epv)), 0, ctxPtr)
		}
	}
	return nil
}

// runPersistentAudioGuard keeps a live IAudioEndpointVolume* + IAudioEndpointVolumeCallback registered
// for instant (<1ms) revert of ANY audio change, AND refreshes the taskbar speaker icon blocker.
func runPersistentAudioGuard(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)

	// Sub-goroutine: taskbar speaker icon & volume flyout scanner (250ms)
	uiDone := make(chan struct{})
	go func() {
		defer close(uiDone)
		refreshBlockedAudioUI()
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				blockedAudioRects.Store([]winRect(nil))
				return
			case <-ticker.C:
				refreshBlockedAudioUI()
			}
		}
	}()

	// Dedicated MTA COM thread for instant IAudioEndpointVolumeCallback + fast enforcement
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hrInit, _, _ := procCoInitializeEx.Call(0, coinitMultiThreaded)
	if hrInit == 0 || hrInit == 1 {
		defer procCoUninitialize.Call()
	}

	var enumerator, device, epv *comObj
	registered := false

	releaseAll := func() {
		if epv != nil && registered {
			// IAudioEndpointVolume::UnregisterControlChangeNotify (slot 4)
			_, _, _ = syscall.SyscallN(epv.vtable[4], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&globalAudioCb)))
			registered = false
		}
		if epv != nil {
			comRelease(epv)
			epv = nil
		}
		if device != nil {
			comRelease(device)
			device = nil
		}
		if enumerator != nil {
			comRelease(enumerator)
			enumerator = nil
		}
	}
	defer func() {
		releaseAll()
		<-uiDone
	}()

	acquire := func() bool {
		releaseAll()
		hr, _, _ := procCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
			0,
			clsctxAll,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
			uintptr(unsafe.Pointer(&enumerator)),
		)
		if int32(hr) < 0 || enumerator == nil {
			return false
		}
		hr, _, _ = syscall.SyscallN(enumerator.vtable[4], uintptr(unsafe.Pointer(enumerator)), 0, 1, uintptr(unsafe.Pointer(&device)))
		if int32(hr) < 0 || device == nil {
			releaseAll()
			return false
		}
		hr, _, _ = syscall.SyscallN(device.vtable[3], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&iidIAudioEndpointVolume)), clsctxAll, 0, uintptr(unsafe.Pointer(&epv)))
		if int32(hr) < 0 || epv == nil {
			releaseAll()
			return false
		}
		// IAudioEndpointVolume::RegisterControlChangeNotify (slot 3)
		hrReg, _, _ := syscall.SyscallN(epv.vtable[3], uintptr(unsafe.Pointer(epv)), uintptr(unsafe.Pointer(&globalAudioCb)))
		registered = int32(hrReg) >= 0
		return true
	}

	if acquire() {
		mode, _ := audioPolicyAtomic.Load().(string)
		_ = enforceOnEndpoint(epv, mode)
	}

	// Backup safety sweep every 1s (also recovers automatically if USB headset / audio output changes)
	safetyTicker := time.NewTicker(1 * time.Second)
	defer safetyTicker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-audioRevertCh:
			mode, _ := audioPolicyAtomic.Load().(string)
			if epv == nil {
				acquire()
			}
			if epv != nil {
				if err := enforceOnEndpoint(epv, mode); err != nil {
					if acquire() {
						_ = enforceOnEndpoint(epv, mode)
					}
				}
			}
		case <-safetyTicker.C:
			mode, _ := audioPolicyAtomic.Load().(string)
			if epv == nil {
				acquire()
			}
			if epv != nil {
				if err := enforceOnEndpoint(epv, mode); err != nil {
					if acquire() {
						_ = enforceOnEndpoint(epv, mode)
					}
				}
			}
		}
	}
}

func setAudioLockMode(mode string) {
	audioPolicyAtomic.Store(mode)
	locked := mode == sfu.AudioModeLockedMute || mode == sfu.AudioModeLockedUnmute
	setVolumeKeysBlocked(locked)
	if locked {
		select {
		case audioRevertCh <- struct{}{}:
		default:
		}
	}
}

// setVolumeKeysBlocked enables/disables the full Windows audio lock suite:
// hardware volume key hook, taskbar speaker icon mouse hook, volume flyout dismisser,
// and 0ms COM IAudioEndpointVolumeCallback enforcer.
func setVolumeKeysBlocked(blocked bool) {
	volHookMu.Lock()
	defer volHookMu.Unlock()

	if blocked {
		if volHookActive {
			return
		}
		// Refresh taskbar speaker coordinates immediately before arming the mouse hook
		refreshBlockedAudioUI()

		readyCh := make(chan bool, 1)
		doneCh := make(chan struct{})
		volHookDone = doneCh

		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer close(doneCh)

			tid, _, _ := procGetCurrentThreadID.Call()
			hMod, _, _ := procGetModuleHandleW.Call(0)
			kbHook, _, _ := procSetWindowsHookExW.Call(whKeyboardLL, volKeyHookCallback, hMod, 0)
			msHook, _, _ := procSetWindowsHookExW.Call(whMouseLL, volMouseHookCallback, hMod, 0)
			if kbHook == 0 && msHook == 0 {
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
			if kbHook != 0 {
				_, _, _ = procUnhookWindowsHookEx.Call(kbHook)
			}
			if msHook != 0 {
				_, _, _ = procUnhookWindowsHookEx.Call(msHook)
			}
		}()

		if <-readyCh {
			volHookActive = true
			audioGuardStop = make(chan struct{})
			audioGuardDone = make(chan struct{})
			go runPersistentAudioGuard(audioGuardStop, audioGuardDone)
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
	guardStop := audioGuardStop
	guardDone := audioGuardDone
	volHookActive = false
	volHookTID = 0
	volHookDone = nil
	audioGuardStop = nil
	audioGuardDone = nil

	blockedAudioRects.Store([]winRect(nil))
	if guardStop != nil {
		close(guardStop)
	}
	if tid != 0 {
		_, _, _ = procPostThreadMessageW.Call(tid, wmQuit, 0, 0)
	}
	if doneCh != nil {
		<-doneCh
	}
	if guardDone != nil {
		<-guardDone
	}
}
