package main

import (
	"sync"
	"time"
)

type TimerMode int

const (
	ModeFocus TimerMode = iota
	ModeShortBreak
	ModeLongBreak
)

func (m TimerMode) String() string {
	switch m {
	case ModeFocus:
		return "Focus"
	case ModeShortBreak:
		return "Short Break"
	case ModeLongBreak:
		return "Long Break"
	default:
		return "Focus"
	}
}

func (m TimerMode) ShortLabel() string {
	switch m {
	case ModeFocus:
		return "Focus"
	case ModeShortBreak:
		return "Short"
	case ModeLongBreak:
		return "Long"
	default:
		return "Focus"
	}
}

type TimerConfig struct {
	FocusMin         int
	ShortBreakMin    int
	LongBreakMin     int
	RoundsBeforeLong int
	AutoStartBreaks  bool
	AutoStartFocus   bool
}

type TimerSnapshot struct {
	Remaining   time.Duration
	Total       time.Duration
	Progress    float64
	Mode        TimerMode
	Running     bool
	Round       int
	RoundsTotal int
}

type CompletionEvent struct {
	CompletedMode TimerMode
	NextMode      TimerMode
	DurationMin   int
	Round         int
}

type TimerEngine struct {
	mu         sync.Mutex
	cfg        TimerConfig
	mode       TimerMode
	round      int
	running    bool
	total      time.Duration
	remaining  time.Duration
	endTime    time.Time
	stopCh     chan struct{}
	onState    func(TimerSnapshot)
	onComplete func(CompletionEvent)
}

func NewTimerEngine(cfg TimerConfig, onState func(TimerSnapshot), onComplete func(CompletionEvent)) *TimerEngine {
	cfg = normalizeConfig(cfg)
	t := &TimerEngine{
		cfg:        cfg,
		mode:       ModeFocus,
		round:      1,
		onState:    onState,
		onComplete: onComplete,
	}
	t.total = t.durationForMode(ModeFocus)
	t.remaining = t.total
	return t
}

func normalizeConfig(cfg TimerConfig) TimerConfig {
	if cfg.FocusMin < 1 {
		cfg.FocusMin = 25
	}
	if cfg.ShortBreakMin < 1 {
		cfg.ShortBreakMin = 5
	}
	if cfg.LongBreakMin < 1 {
		cfg.LongBreakMin = 15
	}
	if cfg.RoundsBeforeLong < 1 {
		cfg.RoundsBeforeLong = 4
	}
	return cfg
}

func (t *TimerEngine) durationForMode(mode TimerMode) time.Duration {
	switch mode {
	case ModeFocus:
		return time.Duration(t.cfg.FocusMin) * time.Minute
	case ModeShortBreak:
		return time.Duration(t.cfg.ShortBreakMin) * time.Minute
	case ModeLongBreak:
		return time.Duration(t.cfg.LongBreakMin) * time.Minute
	default:
		return time.Duration(t.cfg.FocusMin) * time.Minute
	}
}

func (t *TimerEngine) Snapshot() TimerSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshotLocked(time.Now())
}

func (t *TimerEngine) snapshotLocked(now time.Time) TimerSnapshot {
	rem := t.remaining
	if t.running {
		rem = t.endTime.Sub(now)
		if rem < 0 {
			rem = 0
		}
	}
	progress := 0.0
	if t.total > 0 {
		progress = float64(t.total-rem) / float64(t.total)
		if progress < 0 {
			progress = 0
		} else if progress > 1 {
			progress = 1
		}
	}
	return TimerSnapshot{
		Remaining:   rem,
		Total:       t.total,
		Progress:    progress,
		Mode:        t.mode,
		Running:     t.running,
		Round:       t.round,
		RoundsTotal: t.cfg.RoundsBeforeLong,
	}
}

func (t *TimerEngine) UpdateConfig(cfg TimerConfig) {
	t.mu.Lock()
	t.cfg = normalizeConfig(cfg)
	if t.round > t.cfg.RoundsBeforeLong {
		t.round = t.cfg.RoundsBeforeLong
	}
	if !t.running && t.remaining == t.total {
		t.total = t.durationForMode(t.mode)
		t.remaining = t.total
	}
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) Start() {
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return
	}
	if t.remaining <= 0 {
		t.total = t.durationForMode(t.mode)
		t.remaining = t.total
	}
	t.endTime = time.Now().Add(t.remaining)
	t.running = true
	t.startTickerLocked()
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) Pause() {
	t.mu.Lock()
	if !t.running {
		t.mu.Unlock()
		return
	}
	rem := time.Until(t.endTime)
	if rem < 0 {
		rem = 0
	}
	t.remaining = rem
	t.running = false
	t.stopTickerLocked()
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) Resume() {
	t.Start()
}

func (t *TimerEngine) Toggle() {
	t.mu.Lock()
	running := t.running
	t.mu.Unlock()
	if running {
		t.Pause()
	} else {
		t.Start()
	}
}

func (t *TimerEngine) Reset() {
	t.mu.Lock()
	t.running = false
	t.stopTickerLocked()
	t.total = t.durationForMode(t.mode)
	t.remaining = t.total
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) SwitchMode(mode TimerMode) {
	t.mu.Lock()
	t.running = false
	t.stopTickerLocked()
	t.mode = mode
	t.total = t.durationForMode(mode)
	t.remaining = t.total
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) Skip() {
	t.mu.Lock()
	t.running = false
	t.stopTickerLocked()
	nextMode, nextRound := t.nextPhaseLocked()
	t.mode = nextMode
	t.round = nextRound
	t.total = t.durationForMode(nextMode)
	t.remaining = t.total
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) AddMinutes(delta int) {
	if delta == 0 {
		return
	}
	t.mu.Lock()
	add := time.Duration(delta) * time.Minute
	if t.running {
		t.endTime = t.endTime.Add(add)
		rem := time.Until(t.endTime)
		if rem < time.Second {
			t.endTime = time.Now().Add(time.Second)
			rem = time.Second
		}
		if rem > t.total {
			t.total = rem
		} else if delta > 0 {
			t.total += add
		}
	} else {
		t.remaining += add
		if t.remaining < time.Second {
			t.remaining = time.Second
		}
		if t.remaining > t.total {
			t.total = t.remaining
		} else if delta > 0 {
			t.total += add
		}
	}
	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()
	t.emitState(snap)
}

func (t *TimerEngine) Stop() {
	t.mu.Lock()
	t.running = false
	t.stopTickerLocked()
	t.mu.Unlock()
}

func (t *TimerEngine) nextPhaseLocked() (TimerMode, int) {
	switch t.mode {
	case ModeFocus:
		if t.round >= t.cfg.RoundsBeforeLong {
			return ModeLongBreak, t.round
		}
		return ModeShortBreak, t.round
	case ModeShortBreak:
		nextRound := t.round + 1
		if nextRound > t.cfg.RoundsBeforeLong {
			nextRound = 1
		}
		return ModeFocus, nextRound
	case ModeLongBreak:
		return ModeFocus, 1
	default:
		return ModeFocus, 1
	}
}

func (t *TimerEngine) startTickerLocked() {
	t.stopTickerLocked()
	stopCh := make(chan struct{})
	t.stopCh = stopCh

	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-stopCh:
				return
			case now := <-ticker.C:
				t.handleTick(now, stopCh)
			}
		}
	}()
}

func (t *TimerEngine) stopTickerLocked() {
	if t.stopCh != nil {
		close(t.stopCh)
		t.stopCh = nil
	}
}

func (t *TimerEngine) handleTick(now time.Time, myStop chan struct{}) {
	t.mu.Lock()
	if !t.running || t.stopCh != myStop {
		t.mu.Unlock()
		return
	}

	if now.Before(t.endTime) {
		snap := t.snapshotLocked(now)
		t.mu.Unlock()
		t.emitState(snap)
		return
	}

	// Phase completed.
	completedMode := t.mode
	completedRound := t.round
	durationMin := int((t.total + 30*time.Second) / time.Minute)
	if durationMin < 1 {
		durationMin = 1
	}

	nextMode, nextRound := t.nextPhaseLocked()
	t.mode = nextMode
	t.round = nextRound
	t.total = t.durationForMode(nextMode)
	t.remaining = t.total

	autoStart := (nextMode == ModeFocus && t.cfg.AutoStartFocus) ||
		(nextMode != ModeFocus && t.cfg.AutoStartBreaks)

	if autoStart {
		t.endTime = time.Now().Add(t.remaining)
		t.running = true
	} else {
		t.running = false
		t.stopTickerLocked()
	}

	snap := t.snapshotLocked(time.Now())
	t.mu.Unlock()

	if t.onComplete != nil {
		t.onComplete(CompletionEvent{
			CompletedMode: completedMode,
			NextMode:      nextMode,
			DurationMin:   durationMin,
			Round:         completedRound,
		})
	}
	t.emitState(snap)
}

func (t *TimerEngine) emitState(snap TimerSnapshot) {
	if t.onState != nil {
		t.onState(snap)
	}
}
