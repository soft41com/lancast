//go:build windows

package main

import (
	"os"
	"runtime"
	"testing"
	"unsafe"
)

func TestWindowsInputStructSizes(t *testing.T) {
	if runtime.GOARCH == "amd64" {
		if got := unsafe.Sizeof(winMouseInput{}); got != 40 {
			t.Fatalf("winMouseInput size = %d, want 40", got)
		}
		if got := unsafe.Sizeof(winKeybdInput{}); got != 40 {
			t.Fatalf("winKeybdInput size = %d, want 40", got)
		}
	}
}

func TestGetDesktopDir(t *testing.T) {
	dir, err := getDesktopDir()
	if err != nil {
		t.Fatalf("getDesktopDir failed: %v", err)
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		t.Fatalf("resolved desktop dir %q does not exist: %v", dir, err)
	}
	t.Logf("Resolved Windows Desktop dir: %s", dir)
}

func TestGetSystemAudioMute(t *testing.T) {
	muted, err := getSystemAudioMute()
	if err != nil {
		t.Skipf("No audio endpoint on host (ok in headless env): %v", err)
	}
	t.Logf("Windows Core Audio COM GetMute succeeded: muted=%v", muted)
}

func TestInstallPathsAndConfigRoundTrip(t *testing.T) {
	dir, bin, cfgPath, err := getInstallPaths()
	if err != nil {
		t.Fatalf("getInstallPaths failed: %v", err)
	}
	if dir == "" || bin == "" || cfgPath == "" {
		t.Fatalf("unexpected empty install paths: dir=%q bin=%q cfg=%q", dir, bin, cfgPath)
	}
	tmpFile := t.TempDir() + `\config.json`
	want := agentConfig{Server: "http://192.168.1.200:8080", PIN: "5829", Name: "PC-05", DiscoveryPort: 8081, ThumbMs: 1500, RemoteFPS: 12}
	if err := saveConfigFile(tmpFile, want); err != nil {
		t.Fatalf("saveConfigFile failed: %v", err)
	}
	got, ok := loadConfigFile(tmpFile)
	if !ok || got != want {
		t.Fatalf("loadConfigFile mismatch: got=%+v want=%+v ok=%v", got, want, ok)
	}
}

func TestVolumeKeyBlockerHookLifecycle(t *testing.T) {
	setVolumeKeysBlocked(true)
	if !volHookActive {
		t.Fatalf("expected volHookActive=true after enabling")
	}
	setVolumeKeysBlocked(false)
	if volHookActive {
		t.Fatalf("expected volHookActive=false after disabling")
	}
}

func TestDeepFreezeExePath(t *testing.T) {
	p, err := deepFreezeExePath("passive")
	if err != nil || p != `C:\Windows\pasifyap.exe` {
		t.Fatalf("passive path = %q, err=%v", p, err)
	}
	a, err := deepFreezeExePath("active")
	if err != nil || a != `C:\Windows\aktifyap.exe` {
		t.Fatalf("active path = %q, err=%v", a, err)
	}
	if _, err := deepFreezeExePath("calc.exe"); err == nil {
		t.Fatalf("expected invalid deepfreeze action to fail")
	}
}

func TestTaskbarSpeakerDetectionAndTooltipMatch(t *testing.T) {
	if !isAudioIconTooltip("Hoparlör: %44") || !isAudioIconTooltip("Speakers: Muted") || !isAudioIconTooltip("Kulaklık (Realtek): Ses kapalı") {
		t.Fatalf("expected audio tooltips to match")
	}
	if isAudioIconTooltip("OneDrive - Kişisel") || isAudioIconTooltip("Sedat_s25_ultra 2\nInternet erişimi") {
		t.Fatalf("non-audio tooltips must not match")
	}
	dismiss, hard := isVolumeFlyoutWindow("Windows.UI.Core.CoreWindow", "Ses Düzeyi Denetimi")
	if !dismiss || hard {
		t.Fatalf("expected Win10 volume flyout dismiss=true, hard=false; got %v, %v", dismiss, hard)
	}
	dismissM, hardM := isVolumeFlyoutWindow("#32770", "Ses Düzeyi Karıştırıcısı - Hoparlör")
	if !dismissM || !hardM {
		t.Fatalf("expected SndVol mixer dismiss=true, hard=true; got %v, %v", dismissM, hardM)
	}

	rects := findTaskbarSpeakerRects()
	t.Logf("Detected %d live taskbar speaker icon rect(s): %+v", len(rects), rects)
}
