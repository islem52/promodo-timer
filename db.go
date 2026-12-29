package main

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

type Task struct {
	ID                 int64
	Title              string
	EstPomodoros       int
	CompletedPomodoros int
	IsDone             bool
	SortOrder          int
	CreatedAt          time.Time
}

type Settings struct {
	FocusMin             int
	ShortBreakMin        int
	LongBreakMin         int
	RoundsBeforeLong     int
	AutoStartBreaks      bool
	AutoStartFocus       bool
	SoundEnabled         bool
	NotificationsEnabled bool
	PrivacyMode          bool
}

type DayStat struct {
	Date      time.Time
	Label     string
	Minutes   int
	Sessions  int
}

type StatsSummary struct {
	TodaySessions int
	TodayMinutes  int
	CurrentStreak int
	Last7Days     []DayStat
}

type Store struct {
	db   *sql.DB
	path string
}

func defaultSettings() Settings {
	return Settings{
		FocusMin:             25,
		ShortBreakMin:        5,
		LongBreakMin:         15,
		RoundsBeforeLong:     4,
		AutoStartBreaks:      true,
		AutoStartFocus:       false,
		SoundEnabled:         true,
		NotificationsEnabled: true,
		PrivacyMode:          false,
	}
}

func resolveDBPath() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		tempDir := filepath.Clean(os.TempDir())
		if !strings.HasPrefix(strings.ToLower(filepath.Clean(dir)), strings.ToLower(tempDir)) {
			return filepath.Join(dir, "pomodoro.db"), nil
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "pomodoro.db", nil
	}
	return filepath.Join(cwd, "pomodoro.db"), nil
}

func OpenStore() (*Store, error) {
	dbPath, err := resolveDBPath()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	s := &Store{db: db, path: dbPath}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	_ = os.Chmod(dbPath, 0600)
	return s, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
PRAGMA foreign_keys = ON;
PRAGMA secure_delete = ON;
PRAGMA cache_size = -1024;
PRAGMA temp_store = MEMORY;

CREATE TABLE IF NOT EXISTS tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	est_pomodoros INTEGER NOT NULL DEFAULT 1,
	completed_pomodoros INTEGER NOT NULL DEFAULT 0,
	is_done INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id INTEGER NULL REFERENCES tasks(id) ON DELETE SET NULL,
	duration_min INTEGER NOT NULL,
	completed_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	defaults := map[string]string{
		"focus_min":             "25",
		"short_break_min":       "5",
		"long_break_min":        "15",
		"rounds_before_long":    "4",
		"auto_start_breaks":     "true",
		"auto_start_focus":      "false",
		"sound_enabled":         "true",
		"notifications_enabled": "true",
		"privacy_mode":          "false",
	}
	for k, v := range defaults {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) LoadSettings() (Settings, error) {
	cfg := defaultSettings()
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return cfg, err
	}
	defer rows.Close()

	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return cfg, err
		}
		switch k {
		case "focus_min":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.FocusMin = n
			}
		case "short_break_min":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.ShortBreakMin = n
			}
		case "long_break_min":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.LongBreakMin = n
			}
		case "rounds_before_long":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.RoundsBeforeLong = n
			}
		case "auto_start_breaks":
			cfg.AutoStartBreaks = v == "true"
		case "auto_start_focus":
			cfg.AutoStartFocus = v == "true"
		case "sound_enabled":
			cfg.SoundEnabled = v == "true"
		case "notifications_enabled":
			cfg.NotificationsEnabled = v == "true"
		case "privacy_mode":
			cfg.PrivacyMode = v == "true"
		}
	}
	return cfg, rows.Err()
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func (s *Store) SaveSettings(cfg Settings) error {
	cfg.FocusMin = clampInt(cfg.FocusMin, 1, 180)
	cfg.ShortBreakMin = clampInt(cfg.ShortBreakMin, 1, 180)
	cfg.LongBreakMin = clampInt(cfg.LongBreakMin, 1, 180)
	cfg.RoundsBeforeLong = clampInt(cfg.RoundsBeforeLong, 1, 12)

	pairs := map[string]string{
		"focus_min":             strconv.Itoa(cfg.FocusMin),
		"short_break_min":       strconv.Itoa(cfg.ShortBreakMin),
		"long_break_min":        strconv.Itoa(cfg.LongBreakMin),
		"rounds_before_long":    strconv.Itoa(cfg.RoundsBeforeLong),
		"auto_start_breaks":     strconv.FormatBool(cfg.AutoStartBreaks),
		"auto_start_focus":      strconv.FormatBool(cfg.AutoStartFocus),
		"sound_enabled":         strconv.FormatBool(cfg.SoundEnabled),
		"notifications_enabled": strconv.FormatBool(cfg.NotificationsEnabled),
		"privacy_mode":          strconv.FormatBool(cfg.PrivacyMode),
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for k, v := range pairs {
		if _, err := stmt.Exec(k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ListTasks() ([]Task, error) {
	rows, err := s.db.Query(`
		SELECT id, title, est_pomodoros, completed_pomodoros, is_done, sort_order, created_at
		FROM tasks
		ORDER BY is_done ASC, sort_order ASC, id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Task
	for rows.Next() {
		var t Task
		var doneInt int
		var createdStr string
		if err := rows.Scan(&t.ID, &t.Title, &t.EstPomodoros, &t.CompletedPomodoros, &doneInt, &t.SortOrder, &createdStr); err != nil {
			return nil, err
		}
		t.IsDone = doneInt != 0
		if parsed, err := time.Parse(time.RFC3339, createdStr); err == nil {
			t.CreatedAt = parsed
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func sanitizeTaskTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > 200 {
		s = string(runes[:200])
	}
	return s
}

func (s *Store) CreateTask(title string, est int) (Task, error) {
	title = sanitizeTaskTitle(title)
	if title == "" {
		return Task{}, fmt.Errorf("task title cannot be empty")
	}
	est = clampInt(est, 1, 20)
	now := time.Now().UTC()
	var nextOrder int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 1 FROM tasks`).Scan(&nextOrder)

	res, err := s.db.Exec(
		`INSERT INTO tasks (title, est_pomodoros, completed_pomodoros, is_done, sort_order, created_at) VALUES (?, ?, 0, 0, ?, ?)`,
		title, est, nextOrder, now.Format(time.RFC3339),
	)
	if err != nil {
		return Task{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, err
	}
	return Task{
		ID:           id,
		Title:        title,
		EstPomodoros: est,
		SortOrder:    nextOrder,
		CreatedAt:    now,
	}, nil
}

func (s *Store) UpdateTaskDone(id int64, done bool) error {
	val := 0
	if done {
		val = 1
	}
	_, err := s.db.Exec(`UPDATE tasks SET is_done = ? WHERE id = ?`, val, id)
	return err
}

func (s *Store) DeleteTask(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tasks WHERE id = ?`, id)
	return err
}

func (s *Store) IncrementTaskPomodoro(id int64) error {
	_, err := s.db.Exec(`UPDATE tasks SET completed_pomodoros = completed_pomodoros + 1 WHERE id = ?`, id)
	return err
}

func (s *Store) LogSession(taskID *int64, durationMin int) error {
	if durationMin < 1 {
		durationMin = 1
	}
	var nullable sql.NullInt64
	if taskID != nil && *taskID > 0 {
		nullable = sql.NullInt64{Int64: *taskID, Valid: true}
	}
	_, err := s.db.Exec(
		`INSERT INTO sessions (task_id, duration_min, completed_at) VALUES (?, ?, ?)`,
		nullable, durationMin, time.Now().Format(time.RFC3339),
	)
	return err
}

func (s *Store) GetStats() (StatsSummary, error) {
	now := time.Now()
	todayKey := now.Format("2006-01-02")

	rows, err := s.db.Query(`SELECT duration_min, completed_at FROM sessions ORDER BY completed_at DESC`)
	if err != nil {
		return StatsSummary{}, err
	}
	defer rows.Close()

	minutesByDay := make(map[string]int)
	sessionsByDay := make(map[string]int)

	for rows.Next() {
		var dur int
		var ts string
		if err := rows.Scan(&dur, &ts); err != nil {
			return StatsSummary{}, err
		}
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			continue
		}
		dayKey := t.In(now.Location()).Format("2006-01-02")
		minutesByDay[dayKey] += dur
		sessionsByDay[dayKey]++
	}
	if err := rows.Err(); err != nil {
		return StatsSummary{}, err
	}

	// Calculate current streak (consecutive days with >= 1 session ending today or yesterday).
	streak := 0
	cursor := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if sessionsByDay[cursor.Format("2006-01-02")] == 0 {
		cursor = cursor.AddDate(0, 0, -1)
	}
	for sessionsByDay[cursor.Format("2006-01-02")] > 0 {
		streak++
		cursor = cursor.AddDate(0, 0, -1)
	}

	last7 := make([]DayStat, 0, 7)
	for i := 6; i >= 0; i-- {
		d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -i)
		key := d.Format("2006-01-02")
		last7 = append(last7, DayStat{
			Date:     d,
			Label:    d.Format("Mon"),
			Minutes:  minutesByDay[key],
			Sessions: sessionsByDay[key],
		})
	}

	return StatsSummary{
		TodaySessions: sessionsByDay[todayKey],
		TodayMinutes:  minutesByDay[todayKey],
		CurrentStreak: streak,
		Last7Days:     last7,
	}, nil
}

func (s *Store) ExportSessionsCSV(w io.Writer) error {
	rows, err := s.db.Query(`
		SELECT s.id, COALESCE(t.title, ''), s.duration_min, s.completed_at
		FROM sessions s
		LEFT JOIN tasks t ON t.id = s.task_id
		ORDER BY s.completed_at DESC
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"id", "task", "duration_min", "completed_at"}); err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var taskTitle string
		var dur int
		var completedAt string
		if err := rows.Scan(&id, &taskTitle, &dur, &completedAt); err != nil {
			return err
		}
		if err := cw.Write([]string{
			fmt.Sprintf("%d", id),
			sanitizeCSVCell(taskTitle),
			strconv.Itoa(dur),
			sanitizeCSVCell(completedAt),
		}); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}
