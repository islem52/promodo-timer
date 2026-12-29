# Security Policy

## Local-Only Data & Privacy
- **No network or telemetry**: Pomodoro Go makes zero outbound network requests.
- **Local storage**: All tasks, completed sessions, and settings are stored locally in `pomodoro.db` alongside the application binary.
- **Database hygiene**:
  - All SQL queries use parameterized placeholders.
  - `PRAGMA foreign_keys = ON` and `PRAGMA secure_delete = ON` are enabled.
  - Database file permissions are restricted to owner read/write (`0600` where supported).
- **CSV Export Protection**: Exported CSV cells are sanitized against spreadsheet formula injection (`=`, `+`, `-`, `@`, `\t`, `\r`).
- **Privacy Mode**: Enable **Privacy Mode** in Settings to hide task titles from the timer screen.

## Reporting a Vulnerability
If you discover a security issue, please open a private security advisory on GitHub or contact the repository maintainer directly before disclosing publicly.
