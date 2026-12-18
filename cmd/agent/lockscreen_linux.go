//go:build linux

package main

import (
	"os/exec"
	"sync"
)

var (
	linuxLockScreenMu  sync.Mutex
	linuxLockScreenCmd *exec.Cmd
)

const linuxLockScreenPy = `
import tkinter as tk

root = tk.Tk()
root.configure(bg="#000000")
root.attributes("-fullscreen", True)
root.attributes("-topmost", True)
root.overrideredirect(True)
root.config(cursor="none")

w = root.winfo_screenwidth()
h = root.winfo_screenheight()
canvas = tk.Canvas(root, width=w, height=h, bg="#000000", highlightthickness=0)
canvas.pack(fill="both", expand=True)

box_w, box_h = 360, 220
x = max(0, (w - box_w) // 2)
y = max(0, (h - box_h) // 2)
vx, vy = 4, 3

def draw_badge():
    canvas.delete("all")
    cx = x + box_w // 2
    cy = y + 62
    canvas.create_oval(cx - 54, cy - 54, cx + 54, cy + 54, fill="#1c1406", outline="#f59e0b", width=3)
    canvas.create_arc(cx - 19, cy - 36, cx + 19, cy + 8, start=0, extent=180, style="arc", outline="#f59e0b", width=7)
    canvas.create_rectangle(cx - 29, cy - 6, cx + 29, cy + 36, fill="#f59e0b", outline="#fbbf24", width=2)
    canvas.create_oval(cx - 6, cy + 6, cx + 6, cy + 18, fill="#0b1120", outline="")
    canvas.create_rectangle(cx - 3, cy + 14, cx + 3, cy + 27, fill="#0b1120", outline="")
    canvas.create_text(cx, y + 148, text="EKRAN KİLİTLENDİ", fill="#ffffff", font=("Sans", 20, "bold"))
    canvas.create_text(cx, y + 184, text="Öğretmen tarafından kilitlendi", fill="#94a3b8", font=("Sans", 12))

def tick():
    global x, y, vx, vy
    x += vx
    y += vy
    if x <= 0:
        x = 0
        vx = abs(vx)
    elif x >= max(0, w - box_w):
        x = max(0, w - box_w)
        vx = -abs(vx)
    if y <= 0:
        y = 0
        vy = abs(vy)
    elif y >= max(0, h - box_h):
        y = max(0, h - box_h)
        vy = -abs(vy)
    draw_badge()
    root.attributes("-topmost", True)
    root.after(30, tick)

tick()
root.mainloop()
`

func setLockScreenVisible(visible bool) {
	linuxLockScreenMu.Lock()
	defer linuxLockScreenMu.Unlock()

	if !visible {
		if linuxLockScreenCmd != nil && linuxLockScreenCmd.Process != nil {
			_ = linuxLockScreenCmd.Process.Kill()
			_ = linuxLockScreenCmd.Wait()
		}
		linuxLockScreenCmd = nil
		return
	}

	if linuxLockScreenCmd != nil {
		return
	}

	py, err := exec.LookPath("python3")
	if err != nil {
		return
	}
	cmd := exec.Command(py, "-c", linuxLockScreenPy)
	if err := cmd.Start(); err == nil {
		linuxLockScreenCmd = cmd
	}
}
