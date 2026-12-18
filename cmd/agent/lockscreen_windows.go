//go:build windows

package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	gdi32                    = syscall.NewLazyDLL("gdi32.dll")
	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procSetWindowPos         = user32.NewProc("SetWindowPos")
	procShowWindow           = user32.NewProc("ShowWindow")
	procUpdateWindow         = user32.NewProc("UpdateWindow")
	procSetTimer             = user32.NewProc("SetTimer")
	procKillTimer            = user32.NewProc("KillTimer")
	procInvalidateRect       = user32.NewProc("InvalidateRect")
	procBeginPaint           = user32.NewProc("BeginPaint")
	procEndPaint             = user32.NewProc("EndPaint")
	procFillRect             = user32.NewProc("FillRect")
	procDrawTextW            = user32.NewProc("DrawTextW")
	procGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	procSetCursor            = user32.NewProc("SetCursor")
	procCreateCompatibleDC   = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC             = gdi32.NewProc("DeleteDC")
	procCreateCompatibleBmp  = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject         = gdi32.NewProc("SelectObject")
	procDeleteObject         = gdi32.NewProc("DeleteObject")
	procBitBlt               = gdi32.NewProc("BitBlt")
	procCreateSolidBrush     = gdi32.NewProc("CreateSolidBrush")
	procCreatePen            = gdi32.NewProc("CreatePen")
	procEllipse              = gdi32.NewProc("Ellipse")
	procRoundRect            = gdi32.NewProc("RoundRect")
	procRectangle            = gdi32.NewProc("Rectangle")
	procCreateFontW          = gdi32.NewProc("CreateFontW")
	procSetBkMode            = gdi32.NewProc("SetBkMode")
	procSetTextColor         = gdi32.NewProc("SetTextColor")
)

const (
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	wsPopup        = 0x80000000
	wsVisible      = 0x10000000

	swShow         = 5
	hwndTopmost    = ^uintptr(0) // (HWND)-1
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpShowWindow  = 0x0040

	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	wmDestroy    = 0x0002
	wmPaint      = 0x000F
	wmClose      = 0x0010
	wmEraseBkgnd = 0x0014
	wmSetCursor  = 0x0020
	wmTimer      = 0x0113

	srcCopy       = 0x00CC0020
	psSolid       = 0
	transparentBk = 1
	dtCenter      = 0x00000001
	dtSingleLine  = 0x00000020
	dtVCenter     = 0x00000004
	fwBold        = 700
	fwRegular     = 400

	lockBoxW = 360
	lockBoxH = 220
)

type rect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | (uintptr(g) << 8) | (uintptr(b) << 16)
}

var (
	lockScreenMu       sync.Mutex
	lockScreenVisible  bool
	lockScreenHWND     uintptr
	lockScreenDone     chan struct{}
	lockClassOnce      sync.Once
	lockClassNamePtr, _ = syscall.UTF16PtrFromString("LANcastLockScreenClass")
	lockTitleTextPtr, _ = syscall.UTF16PtrFromString("EKRAN KİLİTLENDİ")
	lockSubTextPtr, _   = syscall.UTF16PtrFromString("Öğretmen tarafından kilitlendi")
	lockFontFacePtr, _  = syscall.UTF16PtrFromString("Segoe UI")

	// Animation state (accessed exclusively from the lock screen window thread)
	lsWidth  int32 = 1920
	lsHeight int32 = 1080
	lsPosX   int32 = 120
	lsPosY   int32 = 120
	lsVelX   int32 = 3
	lsVelY   int32 = 2
	lsTicks  int32 = 0

	lockWndProcCallback = syscall.NewCallback(lockScreenWndProc)
)

func lockScreenWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmSetCursor:
		// Hide cursor over the black lock screen
		_, _, _ = procSetCursor.Call(0)
		return 1

	case wmTimer:
		lsPosX += lsVelX
		lsPosY += lsVelY

		maxX := lsWidth - lockBoxW
		maxY := lsHeight - lockBoxH
		if maxX < 0 {
			maxX = 0
		}
		if maxY < 0 {
			maxY = 0
		}

		if lsPosX <= 0 {
			lsPosX = 0
			if lsVelX < 0 {
				lsVelX = -lsVelX
			}
		} else if lsPosX >= maxX {
			lsPosX = maxX
			if lsVelX > 0 {
				lsVelX = -lsVelX
			}
		}

		if lsPosY <= 0 {
			lsPosY = 0
			if lsVelY < 0 {
				lsVelY = -lsVelY
			}
		} else if lsPosY >= maxY {
			lsPosY = maxY
			if lsVelY > 0 {
				lsVelY = -lsVelY
			}
		}

		lsTicks++
		// Periodically reinforce TOPMOST so nothing can cover the lock screen
		if lsTicks%80 == 0 {
			_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
		}

		_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
		return 0

	case wmPaint:
		paintLockScreen(hwnd)
		return 0

	case wmClose:
		_, _, _ = procKillTimer.Call(hwnd, 1)
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func paintLockScreen(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	w := lsWidth
	h := lsHeight
	if w <= 0 || h <= 0 {
		return
	}

	// Double-buffer in memory DC for zero flicker
	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return
	}
	defer procDeleteDC.Call(memDC)

	memBmp, _, _ := procCreateCompatibleBmp.Call(hdc, uintptr(w), uintptr(h))
	if memBmp == 0 {
		return
	}
	defer procDeleteObject.Call(memBmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	// 1. Pure black fullscreen background
	blackBrush, _, _ := procCreateSolidBrush.Call(rgb(0, 0, 0))
	defer procDeleteObject.Call(blackBrush)
	fullRect := rect{0, 0, w, h}
	_, _, _ = procFillRect.Call(memDC, uintptr(unsafe.Pointer(&fullRect)), blackBrush)

	// 2. Floating Padlock Badge centered inside (lsPosX, lsPosY, lockBoxW, lockBoxH)
	cx := lsPosX + lockBoxW/2
	cy := lsPosY + 62

	// Subtle glowing amber halo circle
	haloBrush, _, _ := procCreateSolidBrush.Call(rgb(28, 20, 6))
	defer procDeleteObject.Call(haloBrush)
	haloPen, _, _ := procCreatePen.Call(psSolid, 3, rgb(245, 158, 11))
	defer procDeleteObject.Call(haloPen)

	oldBrush, _, _ := procSelectObject.Call(memDC, haloBrush)
	oldPen, _, _ := procSelectObject.Call(memDC, haloPen)
	_, _, _ = procEllipse.Call(memDC, uintptr(cx-54), uintptr(cy-54), uintptr(cx+54), uintptr(cy+54))

	// Padlock shackle (top U-arch)
	shacklePen, _, _ := procCreatePen.Call(psSolid, 7, rgb(245, 158, 11))
	defer procDeleteObject.Call(shacklePen)
	_, _, _ = procSelectObject.Call(memDC, shacklePen)
	_, _, _ = procSelectObject.Call(memDC, haloBrush)
	_, _, _ = procRoundRect.Call(memDC, uintptr(cx-19), uintptr(cy-34), uintptr(cx+19), uintptr(cy+6), 34, 34)

	// Padlock solid amber body
	amberBrush, _, _ := procCreateSolidBrush.Call(rgb(245, 158, 11))
	defer procDeleteObject.Call(amberBrush)
	amberPen, _, _ := procCreatePen.Call(psSolid, 1, rgb(251, 191, 36))
	defer procDeleteObject.Call(amberPen)
	_, _, _ = procSelectObject.Call(memDC, amberBrush)
	_, _, _ = procSelectObject.Call(memDC, amberPen)
	_, _, _ = procRoundRect.Call(memDC, uintptr(cx-29), uintptr(cy-6), uintptr(cx+29), uintptr(cy+36), 12, 12)

	// Dark keyhole inside padlock body
	keyBrush, _, _ := procCreateSolidBrush.Call(rgb(11, 17, 32))
	defer procDeleteObject.Call(keyBrush)
	keyPen, _, _ := procCreatePen.Call(psSolid, 1, rgb(11, 17, 32))
	defer procDeleteObject.Call(keyPen)
	_, _, _ = procSelectObject.Call(memDC, keyBrush)
	_, _, _ = procSelectObject.Call(memDC, keyPen)
	_, _, _ = procEllipse.Call(memDC, uintptr(cx-6), uintptr(cy+6), uintptr(cx+6), uintptr(cy+18))
	_, _, _ = procRectangle.Call(memDC, uintptr(cx-3), uintptr(cy+14), uintptr(cx+3), uintptr(cy+27))

	_, _, _ = procSelectObject.Call(memDC, oldBrush)
	_, _, _ = procSelectObject.Call(memDC, oldPen)

	// 3. Title & Subtitle text
	_, _, _ = procSetBkMode.Call(memDC, transparentBk)

	titleFont, _, _ := procCreateFontW.Call(
		uintptr(^uint32(30-1)), // -30 px height
		0, 0, 0, fwBold, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(lockFontFacePtr)),
	)
	if titleFont != 0 {
		defer procDeleteObject.Call(titleFont)
		oldFont, _, _ := procSelectObject.Call(memDC, titleFont)
		_, _, _ = procSetTextColor.Call(memDC, rgb(255, 255, 255))
		titleRect := rect{lsPosX, lsPosY + 132, lsPosX + lockBoxW, lsPosY + 170}
		_, _, _ = procDrawTextW.Call(memDC, uintptr(unsafe.Pointer(lockTitleTextPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&titleRect)), dtCenter|dtSingleLine|dtVCenter)
		_, _, _ = procSelectObject.Call(memDC, oldFont)
	}

	subFont, _, _ := procCreateFontW.Call(
		uintptr(^uint32(18-1)), // -18 px height
		0, 0, 0, fwRegular, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(lockFontFacePtr)),
	)
	if subFont != 0 {
		defer procDeleteObject.Call(subFont)
		oldFont, _, _ := procSelectObject.Call(memDC, subFont)
		_, _, _ = procSetTextColor.Call(memDC, rgb(148, 163, 184))
		subRect := rect{lsPosX, lsPosY + 172, lsPosX + lockBoxW, lsPosY + 206}
		_, _, _ = procDrawTextW.Call(memDC, uintptr(unsafe.Pointer(lockSubTextPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&subRect)), dtCenter|dtSingleLine|dtVCenter)
		_, _, _ = procSelectObject.Call(memDC, oldFont)
	}

	// Copy complete buffer to screen in one atomic operation
	_, _, _ = procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srcCopy)
}

func setLockScreenVisible(visible bool) {
	lockScreenMu.Lock()
	defer lockScreenMu.Unlock()

	if visible {
		if lockScreenVisible {
			return
		}
		readyCh := make(chan uintptr, 1)
		doneCh := make(chan struct{})
		lockScreenDone = doneCh

		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer close(doneCh)

			hInst, _, _ := procGetModuleHandleW.Call(0)
			lockClassOnce.Do(func() {
				wc := wndClassExW{
					cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
					lpfnWndProc:   lockWndProcCallback,
					hInstance:     hInst,
					lpszClassName: lockClassNamePtr,
				}
				_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
			})

			vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
			vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
			vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
			vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
			if int32(vw) <= 0 || int32(vh) <= 0 {
				vw = 1920
				vh = 1080
			}

			lsWidth = int32(vw)
			lsHeight = int32(vh)
			lsPosX = (lsWidth - lockBoxW) / 2
			lsPosY = (lsHeight - lockBoxH) / 2
			if lsPosX < 0 {
				lsPosX = 0
			}
			if lsPosY < 0 {
				lsPosY = 0
			}
			lsVelX = 3
			lsVelY = 2
			lsTicks = 0

			hwnd, _, _ := procCreateWindowExW.Call(
				wsExTopmost|wsExToolWindow,
				uintptr(unsafe.Pointer(lockClassNamePtr)),
				uintptr(unsafe.Pointer(lockTitleTextPtr)),
				wsPopup|wsVisible,
				vx, vy, vw, vh,
				0, 0, hInst, 0,
			)
			if hwnd == 0 {
				readyCh <- 0
				return
			}

			_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, vx, vy, vw, vh, swpShowWindow)
			_, _, _ = procShowWindow.Call(hwnd, swShow)
			_, _, _ = procUpdateWindow.Call(hwnd)
			_, _, _ = procSetTimer.Call(hwnd, 1, 25, 0) // ~40 FPS smooth bounce

			readyCh <- hwnd

			var msg winMsg
			for {
				ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					break
				}
				_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
				_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}()

		hwnd := <-readyCh
		if hwnd == 0 {
			lockScreenDone = nil
			return
		}
		lockScreenHWND = hwnd
		lockScreenVisible = true
		return
	}

	if !lockScreenVisible {
		return
	}
	hwnd := lockScreenHWND
	doneCh := lockScreenDone
	lockScreenVisible = false
	lockScreenHWND = 0
	lockScreenDone = nil

	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	if doneCh != nil {
		<-doneCh
	}
}
