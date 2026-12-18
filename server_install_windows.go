//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	srvKernel32        = syscall.NewLazyDLL("kernel32.dll")
	srvUser32          = syscall.NewLazyDLL("user32.dll")
	srvShell32         = syscall.NewLazyDLL("shell32.dll")
	srvOle32           = syscall.NewLazyDLL("ole32.dll")
	procSrvCreateMutex = srvKernel32.NewProc("CreateMutexW")
	procSrvMessageBox  = srvUser32.NewProc("MessageBoxW")
	procSrvKnownFolder = srvShell32.NewProc("SHGetKnownFolderPath")
	procSrvCoTaskFree  = srvOle32.NewProc("CoTaskMemFree")
	srvMutexHandle     uintptr
)

type srvGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var srvFolderDesktop = srvGUID{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}

func isServerAdmin() bool {
	f, err := os.Open("\\\\.\\PHYSICALDRIVE0")
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func getServerInstallPaths() (installDir, installedBin, configPath string, err error) {
	var base string
	if isServerAdmin() {
		base = os.Getenv("ProgramData")
		if base == "" {
			base = `C:\ProgramData`
		}
	} else {
		base = os.Getenv("LOCALAPPDATA")
		if base == "" {
			home, hErr := os.UserHomeDir()
			if hErr != nil {
				return "", "", "", hErr
			}
			base = filepath.Join(home, "AppData", "Local")
		}
	}
	installDir = filepath.Join(base, "LANcastServer")
	installedBin = filepath.Join(installDir, "lancast.exe")
	configPath = filepath.Join(installDir, "config.json")
	return installDir, installedBin, configPath, nil
}

func registerServerAutoStart(exePath string) error {
	regKey := `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	if isServerAdmin() {
		regKey = `HKLM\Software\Microsoft\Windows\CurrentVersion\Run`
	}
	val := fmt.Sprintf(`"%s"`, exePath)
	cmd := exec.Command("reg.exe", "add", regKey, "/v", "LANcastServer", "/t", "REG_SZ", "/d", val, "/f")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func unregisterServerAutoStart() error {
	for _, regKey := range []string{
		`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`,
		`HKLM\Software\Microsoft\Windows\CurrentVersion\Run`,
	} {
		cmd := exec.Command("reg.exe", "delete", regKey, "/v", "LANcastServer", "/f")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
	}
	return nil
}

func getTeacherDesktopDir() string {
	var pathPtr *uint16
	hr, _, _ := procSrvKnownFolder.Call(
		uintptr(unsafe.Pointer(&srvFolderDesktop)),
		0,
		0,
		uintptr(unsafe.Pointer(&pathPtr)),
	)
	if int32(hr) >= 0 && pathPtr != nil {
		defer procSrvCoTaskFree.Call(uintptr(unsafe.Pointer(pathPtr)))
		p := syscall.UTF16ToString((*[1 << 15]uint16)(unsafe.Pointer(pathPtr))[:])
		if p != "" {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop")
}

func createTeacherDesktopShortcut(port int, iconExePath string) error {
	desktop := getTeacherDesktopDir()
	if desktop == "" {
		return nil
	}
	shortcutPath := filepath.Join(desktop, "LANcast Öğretmen Paneli.url")
	content := fmt.Sprintf("[InternetShortcut]\r\nURL=http://localhost:%d/teacher\r\nIconFile=%s\r\nIconIndex=0\r\n", port, iconExePath)
	return os.WriteFile(shortcutPath, []byte(content), 0o644)
}

func removeTeacherDesktopShortcut() error {
	desktop := getTeacherDesktopDir()
	if desktop == "" {
		return nil
	}
	return os.Remove(filepath.Join(desktop, "LANcast Öğretmen Paneli.url"))
}

func stopInstalledServer(installedBin string) {
	escaped := strings.ReplaceAll(installedBin, "'", "''")
	ps := fmt.Sprintf(
		`$me = %d; Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object { ($_.Name -ieq 'lancast.exe' -or $_.ExecutablePath -ieq '%s') -and $_.ProcessId -ne $me } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }`,
		os.Getpid(),
		escaped,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func launchServerDetached(exePath string) error {
	const detachedProcess = 0x00000008
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
	}
	return cmd.Start()
}

func acquireServerSingleInstance() bool {
	const errAlreadyExists = 183
	namePtr, err := syscall.UTF16PtrFromString("Local\\LANcastTeacherServerSingleton")
	if err != nil {
		return true
	}
	h, _, lastErr := procSrvCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return true
	}
	if errno, ok := lastErr.(syscall.Errno); ok && errno == errAlreadyExists {
		return false
	}
	srvMutexHandle = h
	return true
}

func openTeacherPanelInBrowser(rawURL string) error {
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", rawURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func showServerNotice(title, body string) {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	bPtr, _ := syscall.UTF16PtrFromString(body)
	_, _, _ = procSrvMessageBox.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), 0x00040040)
}
