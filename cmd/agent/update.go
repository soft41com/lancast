package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

var selfUpdateInProgress atomic.Bool

// cleanupOldUpdateBinary removes the leftover .old backup created during a prior Windows self-update.
func cleanupOldUpdateBinary() {
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	oldPath := exePath + ".old"
	if _, statErr := os.Stat(oldPath); statErr == nil {
		for i := 0; i < 5; i++ {
			if os.Remove(oldPath) == nil {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
}

func verifyExecutableHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var hdr [4]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		if hdr[0] != 'M' || hdr[1] != 'Z' {
			return fmt.Errorf("geçersiz Windows .exe başlığı")
		}
	} else if runtime.GOOS == "linux" {
		if hdr[0] != 0x7f || hdr[1] != 'E' || hdr[2] != 'L' || hdr[3] != 'F' {
			return fmt.Errorf("geçersiz Linux ELF çalıştırılabilir başlığı")
		}
	}
	return nil
}

func performSelfUpdate(ac *agentConn, baseHTTP, pin, updateID, expectedSHA256 string) {
	if !selfUpdateInProgress.CompareAndSwap(false, true) {
		return
	}
	defer selfUpdateInProgress.Store(false)

	reportErr := func(err error) {
		log.Printf("[OTA] Güncelleme hatası: %v", err)
		_ = ac.sendJSON(map[string]any{
			"type":     "update_result",
			"updateId": updateID,
			"ok":       false,
			"error":    err.Error(),
		})
	}

	currentExe, err := os.Executable()
	if err != nil {
		reportErr(fmt.Errorf("çalışan dosya yolu alınamadı: %w", err))
		return
	}

	downloadURL := fmt.Sprintf("%s/api/agent-update/%s?pin=%s",
		strings.TrimRight(baseHTTP, "/"),
		url.PathEscape(updateID),
		url.QueryEscape(pin),
	)

	log.Printf("[OTA] Güncel ajan indiriliyor: %s", downloadURL)
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Get(downloadURL)
	if err != nil {
		reportErr(fmt.Errorf("indirme başarısız: %w", err))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		reportErr(fmt.Errorf("sunucu HTTP %d döndürdü", resp.StatusCode))
		return
	}

	tmpPath := currentExe + ".update.tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		reportErr(fmt.Errorf("geçici dosya oluşturulamadı: %w", err))
		return
	}

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hasher), resp.Body)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			reportErr(fmt.Errorf("indirme yazma hatası: %w", copyErr))
		} else {
			reportErr(fmt.Errorf("dosya kapatma hatası: %w", closeErr))
		}
		return
	}

	if written < 1024*1024 {
		_ = os.Remove(tmpPath)
		reportErr(fmt.Errorf("indirilen dosya geçersiz (çok küçük: %d bayt)", written))
		return
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && !strings.EqualFold(actualSHA, expectedSHA256) {
		_ = os.Remove(tmpPath)
		reportErr(fmt.Errorf("SHA-256 doğrulaması başarısız"))
		return
	}

	if err := verifyExecutableHeader(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		reportErr(err)
		return
	}

	// Atomically swap running binary with the verified new binary
	if err := applyBinarySwap(currentExe, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		reportErr(fmt.Errorf("dosya değiştirilemedi: %w", err))
		return
	}

	// Notify teacher panel before restarting cleanly
	_ = ac.sendJSON(map[string]any{
		"type":     "update_result",
		"updateId": updateID,
		"ok":       true,
	})
	log.Printf("[OTA] Güncelleme uygulandı (%d bayt, sha256=%s...), ajan yeniden başlatılıyor...", written, actualSHA[:12])
	time.Sleep(250 * time.Millisecond)

	// Cleanly release all active hooks & singleton lock before launching the updated binary
	setBroadcastViewer(false, "")
	setLockScreenVisible(false)
	setInputLocked(false)
	setVolumeKeysBlocked(false)
	releaseSingleInstance()

	if err := launchDetached(currentExe); err != nil {
		log.Printf("[OTA] Yeni sürüm başlatılamadı: %v", err)
		return
	}
	os.Exit(0)
}
