# Pomodoro Go

A minimalist, native desktop Pomodoro timer built with **Go**, **Fyne v2**, pure-Go **SQLite** (`modernc.org/sqlite`), and **desktop notifications**.

## Features
- **Drift-free timer engine**: Uses `time.Now()` target end-timestamps so system sleep or throttling never causes timer drift.
- **Custom dark theme**: Deep charcoal surfaces (`#121417` / `#1B1E24`) with mode-aware accents (Coral Red for Focus, Sage Teal for Short Break, Slate Blue for Long Break).
- **Circular progress ring & Mini-Mode**: Switch between the full `420×620` view and a compact `280×96` floating bar.
- **Gentle synthesized chimes**: Soft in-memory bell chimes on period transitions (via `winmm.dll` on Windows).
- **Tasks & Stats**: Task list with Pomodoro estimates, 7-day focus chart, streak tracking, and CSV export.
- **System Tray & Shortcuts**:
  - `Space`: Start / Pause
  - `R`: Reset
  - `S`: Skip
  - `M`: Toggle Mini-Mode
  - `1` / `2` / `3`: Focus / Short Break / Long Break
  - Closing the window hides it to the system tray.
- **Privacy & Security**:
  - 100% local storage (`pomodoro.db` in the same folder as the app, no cloud or telemetry).
  - SQLite `PRAGMA secure_delete = ON` and `0600` file permissions.
  - CSV formula-injection sanitization on export.
  - Optional **Privacy Mode** to hide task names on the timer view.

## Download
1. Go to the **Releases** page of this repository and download the latest `pomodoro-windows-amd64.exe` (or build from source below).
2. Place the executable in any folder you like and run it — `pomodoro.db` will be created in that same folder.

## Build from Source
Requirements:
- Go 1.24+
- A C compiler (e.g., MSYS2/MinGW-w64 `gcc` on Windows for Fyne's OpenGL/GLFW bindings)

```bash
git clone https://github.com/<your-username>/<your-repo>.git
cd <your-repo>
go build -ldflags="-H windowsgui -s -w" -o pomodoro.exe .
```
*(Omit `-H windowsgui` on Linux/macOS.)*
