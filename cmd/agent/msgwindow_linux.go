//go:build linux

package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var firstURLPattern = regexp.MustCompile(`https?://[^\s<>"]+`)

const linuxMessagePy = `
import os, subprocess, tkinter as tk

title_text = os.environ.get("LANCAST_MSG_TITLE", "ÖĞRETMENDEN MESAJ VAR")
body_text = os.environ.get("LANCAST_MSG_BODY", "")
link_url = os.environ.get("LANCAST_MSG_URL", "")
sent_time = os.environ.get("LANCAST_MSG_TIME", "")

root = tk.Tk()
root.title(title_text)
root.configure(bg="#111827")
root.attributes("-topmost", True)
root.resizable(False, False)

header = tk.Frame(root, bg="#2563eb", padx=20, pady=14)
header.pack(fill="x")
tk.Label(header, text="✉  " + title_text, bg="#2563eb", fg="#ffffff", font=("Sans", 13, "bold")).pack(side="left")
if sent_time:
    tk.Label(header, text=sent_time, bg="#1d4ed8", fg="#dbeafe", font=("Sans", 10, "bold"), padx=8, pady=2).pack(side="right")

content = tk.Frame(root, bg="#111827", padx=20, pady=18)
content.pack(fill="both", expand=True)

if body_text.strip():
    box = tk.Frame(content, bg="#0b1120", highlightbackground="#2d3b4e", highlightthickness=1, padx=14, pady=14)
    box.pack(fill="x")
    tk.Label(box, text=body_text, bg="#0b1120", fg="#f8fafc", font=("Sans", 12), justify="left", wraplength=480, anchor="w").pack(fill="x")

if link_url.strip():
    link_box = tk.Frame(content, bg="#172554", highlightbackground="#3b82f6", highlightthickness=1, padx=12, pady=10)
    link_box.pack(fill="x", pady=(12, 0))
    tk.Label(link_box, text=link_url, bg="#172554", fg="#93c5fd", font=("Monospace", 10), wraplength=340, justify="left").pack(side="left", fill="x", expand=True)
    tk.Button(link_box, text="Bağlantıyı Aç", bg="#3b82f6", fg="#ffffff", activebackground="#2563eb", relief="flat", padx=12, pady=6, font=("Sans", 10, "bold"),
              command=lambda: subprocess.Popen(["xdg-open", link_url])).pack(side="right", padx=(10, 0))

footer = tk.Frame(root, bg="#111827", padx=20, pady=14)
footer.pack(fill="x")
tk.Button(footer, text="Okudum / Kapat", bg="#1e293b", fg="#f8fafc", activebackground="#334155", relief="flat", padx=18, pady=8, font=("Sans", 11, "bold"),
          command=root.destroy).pack(side="right")

root.update_idletasks()
w = max(540, root.winfo_reqwidth())
h = root.winfo_reqheight()
sw = root.winfo_screenwidth()
sh = root.winfo_screenheight()
root.geometry(f"{w}x{h}+{(sw - w)//2}+{(sh - h)//2}")
root.bind("<Escape>", lambda e: root.destroy())
root.bind("<Return>", lambda e: root.destroy())
root.mainloop()
`

func showDesktopMessage(title, message, link string) {
	displayTitle := strings.TrimSpace(title)
	if displayTitle == "" || displayTitle == "Öğretmen Mesajı" {
		displayTitle = "ÖĞRETMENDEN MESAJ VAR"
	}

	resolvedLink := strings.TrimSpace(link)
	if resolvedLink == "" && message != "" {
		if found := firstURLPattern.FindString(message); found != "" {
			resolvedLink = found
		}
	}

	if py, err := exec.LookPath("python3"); err == nil {
		cmd := exec.Command(py, "-c", linuxMessagePy)
		cmd.Env = append(os.Environ(),
			"LANCAST_MSG_TITLE="+displayTitle,
			"LANCAST_MSG_BODY="+message,
			"LANCAST_MSG_URL="+resolvedLink,
			"LANCAST_MSG_TIME="+time.Now().Format("15:04"),
		)
		if cmd.Run() == nil {
			return
		}
	}

	// Fallback if Tkinter/python3 is unavailable
	body := message
	if resolvedLink != "" {
		if body != "" {
			body += "\n\nBağlantı: " + resolvedLink
		} else {
			body = "Bağlantı: " + resolvedLink
		}
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command("zenity", "--info", "--width=460", "--title="+displayTitle, "--text="+body, "--no-markup").Start()
		return
	}
	if _, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command("notify-send", "-u", "critical", displayTitle, body).Start()
	}
}
