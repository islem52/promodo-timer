package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/gen2brain/beeep"
)

const (
	normalWidth  float32 = 420
	normalHeight float32 = 620
	miniWidth    float32 = 280
	miniHeight   float32 = 96
)

type ringLayout struct {
	size float32
}

func (r *ringLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(r.size, r.size)
}

func (r *ringLayout) Layout(objects []fyne.CanvasObject, containerSize fyne.Size) {
	center := fyne.NewPos(containerSize.Width/2, containerSize.Height/2)
	ringSize := fyne.NewSize(r.size, r.size)
	for i, obj := range objects {
		if i < 2 {
			// canvas.Arc Move() sets the center of the arc.
			obj.Resize(ringSize)
			obj.Move(center)
		} else {
			min := obj.MinSize()
			obj.Resize(min)
			obj.Move(fyne.NewPos(center.X-min.Width/2, center.Y-min.Height/2))
		}
	}
}

type pomodoroApp struct {
	fyneApp fyne.App
	win     fyne.Window
	theme   *PomodoroTheme
	store   *Store
	engine  *TimerEngine

	mu           sync.RWMutex
	settings     Settings
	tasks        []Task
	activeTaskID *int64
	miniMode     bool
	lastSnap     TimerSnapshot

	// Top bar & tabs
	tabs       *container.AppTabs
	focusTab   *container.TabItem
	tasksTab   *container.TabItem
	statsTab   *container.TabItem
	settingsTab *container.TabItem
	rootStack  *fyne.Container
	normalView fyne.CanvasObject
	miniView   fyne.CanvasObject

	// Focus tab widgets
	modeButtons     map[TimerMode]*widget.Button
	modeBgRects     map[TimerMode]*canvas.Rectangle
	roundDotsBox    *fyne.Container
	roundDotCircles []*canvas.Circle
	ringTrack       *canvas.Arc
	ringProgress    *canvas.Arc
	timerText       *canvas.Text
	taskSubLabel    *canvas.Text
	playPauseBtn    *widget.Button
	addMinBtn       *widget.Button
	resetBtn        *widget.Button
	skipBtn         *widget.Button
	activeCardBox   *fyne.Container
	activeTitle     *widget.Label
	activeBadge     *widget.Label

	// Render diff state (avoids redundant allocations/repaints per tick)
	uiInitialized  bool
	lastFormatted  string
	lastAngleDeg   int
	lastMiniFillW  int
	lastRound      int
	lastRoundsTot  int
	lastRunning    bool
	lastMode       TimerMode

	// Mini-mode widgets
	miniTimerText *canvas.Text
	miniModeBadge *canvas.Text
	miniProgBg    *canvas.Rectangle
	miniProgFill  *canvas.Rectangle
	miniProgWrap  *fyne.Container
	miniPlayBtn   *widget.Button

	// Tasks tab widgets
	taskListBox *fyne.Container
	newTaskEntry *widget.Entry
	newTaskEst   *widget.Select

	// Stats tab widgets
	statTodayVal  *canvas.Text
	statTimeVal   *canvas.Text
	statStreakVal *canvas.Text
	chartBox      *fyne.Container

	// Settings tab widgets
	setFocusEntry  *widget.Entry
	setShortEntry  *widget.Entry
	setLongEntry   *widget.Entry
	setRoundsEntry *widget.Entry
	setAutoBreaks  *widget.Check
	setAutoFocus   *widget.Check
	setSound       *widget.Check
	setNotify      *widget.Check
	setPrivacy     *widget.Check
	setSavedLabel  *canvas.Text

	// Tray menu items
	trayPlayItem *fyne.MenuItem
	trayMiniItem *fyne.MenuItem
	trayMenu     *fyne.Menu
}

func main() {
	debug.SetGCPercent(40)

	store, err := OpenStore()
	if err != nil {
		panic(fmt.Errorf("failed to open sqlite store: %w", err))
	}
	defer store.Close()

	cfg, err := store.LoadSettings()
	if err != nil {
		cfg = defaultSettings()
	}

	a := app.NewWithID("com.pomodoro.go")
	pomTheme := NewPomodoroTheme()
	a.Settings().SetTheme(pomTheme)

	iconRes := buildAppIcon(colorFocus)
	a.SetIcon(iconRes)

	w := a.NewWindow("Pomodoro")
	w.Resize(fyne.NewSize(normalWidth, normalHeight))
	w.CenterOnScreen()

	p := &pomodoroApp{
		fyneApp:     a,
		win:         w,
		theme:       pomTheme,
		store:       store,
		settings:    cfg,
		modeButtons: make(map[TimerMode]*widget.Button),
		modeBgRects: make(map[TimerMode]*canvas.Rectangle),
	}

	p.engine = NewTimerEngine(TimerConfig{
		FocusMin:         cfg.FocusMin,
		ShortBreakMin:    cfg.ShortBreakMin,
		LongBreakMin:     cfg.LongBreakMin,
		RoundsBeforeLong: cfg.RoundsBeforeLong,
		AutoStartBreaks:  cfg.AutoStartBreaks,
		AutoStartFocus:   cfg.AutoStartFocus,
	}, p.onTimerState, p.onTimerComplete)

	p.buildUI()
	p.setupTray(iconRes)
	p.setupShortcuts()
	p.reloadTasks()
	p.refreshStats()

	snap := p.engine.Snapshot()
	p.applySnapshot(snap)

	w.SetCloseIntercept(func() {
		w.Hide()
	})

	w.ShowAndRun()
	p.engine.Stop()
}

func (p *pomodoroApp) buildUI() {
	p.normalView = p.buildNormalView()
	p.miniView = p.buildMiniView()
	p.miniView.Hide()

	p.rootStack = container.NewStack(p.normalView, p.miniView)
	p.win.SetContent(p.rootStack)
}

func (p *pomodoroApp) buildNormalView() fyne.CanvasObject {
	title := canvas.NewText("POMODORO", colorMuted)
	title.TextSize = 11
	title.TextStyle = fyne.TextStyle{Bold: true}

	miniBtn := widget.NewButtonWithIcon("", theme.ViewRestoreIcon(), func() {
		p.toggleMiniMode()
	})
	miniBtn.Importance = widget.LowImportance

	topBar := container.NewHBox(
		container.NewPadded(title),
		layout.NewSpacer(),
		miniBtn,
	)

	p.focusTab = container.NewTabItemWithIcon("Focus", theme.MediaPlayIcon(), p.buildFocusTab())
	p.tasksTab = container.NewTabItemWithIcon("Tasks", theme.CheckButtonCheckedIcon(), p.buildTasksTab())
	p.statsTab = container.NewTabItemWithIcon("Stats", theme.InfoIcon(), p.buildStatsTab())
	p.settingsTab = container.NewTabItemWithIcon("Settings", theme.SettingsIcon(), p.buildSettingsTab())

	p.tabs = container.NewAppTabs(p.focusTab, p.tasksTab, p.statsTab, p.settingsTab)
	p.tabs.OnSelected = func(item *container.TabItem) {
		if item == p.statsTab {
			p.refreshStats()
		} else if item == p.tasksTab {
			p.reloadTasks()
		}
	}

	return container.NewBorder(topBar, nil, nil, nil, p.tabs)
}

func (p *pomodoroApp) buildFocusTab() fyne.CanvasObject {
	// Segmented mode pills
	pillItems := make([]fyne.CanvasObject, 0, 3)
	for _, m := range []TimerMode{ModeFocus, ModeShortBreak, ModeLongBreak} {
		mode := m
		bg := canvas.NewRectangle(colorSurface)
		bg.CornerRadius = 8
		btn := widget.NewButton(mode.ShortLabel(), func() {
			p.engine.SwitchMode(mode)
		})
		btn.Importance = widget.LowImportance
		p.modeBgRects[mode] = bg
		p.modeButtons[mode] = btn
		pillItems = append(pillItems, container.NewStack(bg, btn))
	}
	pillBar := container.NewGridWithColumns(3, pillItems...)
	pillCard := makeCard(pillBar, 4)

	// Round indicator dots
	p.roundDotsBox = container.NewHBox(layout.NewSpacer(), layout.NewSpacer())

	// Circular progress ring
	p.ringTrack = canvas.NewArc(0, 360, 0.87, colorSurfaceAlt)
	p.ringProgress = canvas.NewArc(0, 0, 0.87, colorFocus)
	p.ringProgress.CornerRadius = 8

	p.timerText = canvas.NewText("25:00", colorText)
	p.timerText.TextSize = 52
	p.timerText.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
	p.timerText.Alignment = fyne.TextAlignCenter

	p.taskSubLabel = canvas.NewText("No active task", colorMuted)
	p.taskSubLabel.TextSize = 12
	p.taskSubLabel.Alignment = fyne.TextAlignCenter

	centerText := container.NewVBox(
		p.timerText,
		p.taskSubLabel,
	)

	ring := container.New(&ringLayout{size: 236}, p.ringTrack, p.ringProgress, centerText)

	// Controls
	p.addMinBtn = widget.NewButton("+1m", func() {
		p.engine.AddMinutes(1)
	})
	p.addMinBtn.Importance = widget.LowImportance

	p.resetBtn = widget.NewButtonWithIcon("", theme.MediaReplayIcon(), func() {
		p.engine.Reset()
	})
	p.resetBtn.Importance = widget.LowImportance

	p.playPauseBtn = widget.NewButtonWithIcon("Start", theme.MediaPlayIcon(), func() {
		p.engine.Toggle()
	})
	p.playPauseBtn.Importance = widget.HighImportance

	p.skipBtn = widget.NewButtonWithIcon("", theme.MediaSkipNextIcon(), func() {
		p.engine.Skip()
	})
	p.skipBtn.Importance = widget.LowImportance

	controls := container.NewHBox(
		layout.NewSpacer(),
		p.addMinBtn,
		p.resetBtn,
		container.NewGridWrap(fyne.NewSize(132, 42), p.playPauseBtn),
		p.skipBtn,
		layout.NewSpacer(),
	)

	// Active task card pinned at bottom
	p.activeTitle = widget.NewLabel("Select a task from Tasks")
	p.activeTitle.Truncation = fyne.TextTruncateEllipsis
	p.activeBadge = widget.NewLabel("0/0")
	p.activeBadge.TextStyle = fyne.TextStyle{Monospace: true}

	chooseBtn := widget.NewButton("Tasks", func() {
		p.tabs.Select(p.tasksTab)
	})
	chooseBtn.Importance = widget.LowImportance

	p.activeCardBox = container.NewHBox(
		p.activeTitle,
		layout.NewSpacer(),
		p.activeBadge,
		chooseBtn,
	)
	activeCard := makeCard(p.activeCardBox, 10)

	content := container.NewVBox(
		pillCard,
		p.roundDotsBox,
		layout.NewSpacer(),
		container.NewCenter(ring),
		layout.NewSpacer(),
		controls,
		layout.NewSpacer(),
		activeCard,
	)
	return container.NewPadded(content)
}

func (p *pomodoroApp) buildMiniView() fyne.CanvasObject {
	p.miniModeBadge = canvas.NewText("FOCUS", colorFocus)
	p.miniModeBadge.TextSize = 10
	p.miniModeBadge.TextStyle = fyne.TextStyle{Bold: true}

	p.miniTimerText = canvas.NewText("25:00", colorText)
	p.miniTimerText.TextSize = 28
	p.miniTimerText.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}

	p.miniPlayBtn = widget.NewButtonWithIcon("", theme.MediaPlayIcon(), func() {
		p.engine.Toggle()
	})
	p.miniPlayBtn.Importance = widget.HighImportance

	miniSkip := widget.NewButtonWithIcon("", theme.MediaSkipNextIcon(), func() {
		p.engine.Skip()
	})
	miniSkip.Importance = widget.LowImportance

	expandBtn := widget.NewButtonWithIcon("", theme.ViewFullScreenIcon(), func() {
		p.toggleMiniMode()
	})
	expandBtn.Importance = widget.LowImportance

	p.miniProgBg = canvas.NewRectangle(colorSurfaceAlt)
	p.miniProgBg.SetMinSize(fyne.NewSize(240, 5))
	p.miniProgBg.CornerRadius = 3

	p.miniProgFill = canvas.NewRectangle(colorFocus)
	p.miniProgFill.CornerRadius = 3
	p.miniProgWrap = container.NewWithoutLayout(p.miniProgBg, p.miniProgFill)

	topRow := container.NewHBox(
		container.NewVBox(p.miniModeBadge, p.miniTimerText),
		layout.NewSpacer(),
		p.miniPlayBtn,
		miniSkip,
		expandBtn,
	)

	box := container.NewVBox(
		topRow,
		p.miniProgWrap,
	)
	return container.NewPadded(makeCard(box, 10))
}

func (p *pomodoroApp) buildTasksTab() fyne.CanvasObject {
	p.newTaskEntry = widget.NewEntry()
	p.newTaskEntry.SetPlaceHolder("Add a focus task...")

	p.newTaskEst = widget.NewSelect([]string{"1", "2", "3", "4", "5", "6", "8"}, nil)
	p.newTaskEst.SetSelected("2")

	addAction := func() {
		title := strings.TrimSpace(p.newTaskEntry.Text)
		if title == "" {
			return
		}
		est, err := strconv.Atoi(p.newTaskEst.Selected)
		if err != nil || est < 1 {
			est = 1
		}
		t, err := p.store.CreateTask(title, est)
		if err != nil {
			return
		}
		p.newTaskEntry.SetText("")
		p.mu.Lock()
		if p.activeTaskID == nil {
			id := t.ID
			p.activeTaskID = &id
		}
		p.mu.Unlock()
		p.reloadTasks()
	}

	p.newTaskEntry.OnSubmitted = func(_ string) { addAction() }
	addBtn := widget.NewButtonWithIcon("", theme.ContentAddIcon(), addAction)
	addBtn.Importance = widget.HighImportance

	addBar := container.NewBorder(nil, nil, nil, container.NewHBox(p.newTaskEst, addBtn), p.newTaskEntry)

	p.taskListBox = container.NewVBox()
	scroll := container.NewVScroll(p.taskListBox)

	return container.NewPadded(container.NewBorder(makeCard(addBar, 8), nil, nil, nil, scroll))
}

func (p *pomodoroApp) buildStatsTab() fyne.CanvasObject {
	p.statTodayVal = canvas.NewText("0", colorText)
	p.statTodayVal.TextSize = 22
	p.statTodayVal.TextStyle = fyne.TextStyle{Bold: true}
	p.statTodayVal.Alignment = fyne.TextAlignCenter

	p.statTimeVal = canvas.NewText("0m", colorText)
	p.statTimeVal.TextSize = 22
	p.statTimeVal.TextStyle = fyne.TextStyle{Bold: true}
	p.statTimeVal.Alignment = fyne.TextAlignCenter

	p.statStreakVal = canvas.NewText("0d", colorText)
	p.statStreakVal.TextSize = 22
	p.statStreakVal.TextStyle = fyne.TextStyle{Bold: true}
	p.statStreakVal.Alignment = fyne.TextAlignCenter

	cards := container.NewGridWithColumns(3,
		makeMetricCard("Today", p.statTodayVal),
		makeMetricCard("Focus Time", p.statTimeVal),
		makeMetricCard("Streak", p.statStreakVal),
	)

	chartHeader := canvas.NewText("LAST 7 DAYS (MINUTES)", colorMuted)
	chartHeader.TextSize = 11
	chartHeader.TextStyle = fyne.TextStyle{Bold: true}

	p.chartBox = container.NewGridWithColumns(7)
	chartCard := makeCard(container.NewVBox(
		chartHeader,
		container.NewGridWrap(fyne.NewSize(360, 170), p.chartBox),
	), 12)

	exportBtn := widget.NewButtonWithIcon("Export CSV", theme.DocumentSaveIcon(), func() {
		d := dialog.NewFileSave(func(uc fyne.URIWriteCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			defer uc.Close()
			if err := p.store.ExportSessionsCSV(uc); err != nil {
				dialog.ShowError(err, p.win)
			}
		}, p.win)
		d.SetFileName("pomodoro_sessions.csv")
		d.Show()
	})
	exportBtn.Importance = widget.MediumImportance

	return container.NewPadded(container.NewVBox(
		cards,
		chartCard,
		layout.NewSpacer(),
		exportBtn,
	))
}

func (p *pomodoroApp) buildSettingsTab() fyne.CanvasObject {
	p.mu.RLock()
	cfg := p.settings
	p.mu.RUnlock()

	p.setFocusEntry = widget.NewEntry()
	p.setFocusEntry.SetText(strconv.Itoa(cfg.FocusMin))

	p.setShortEntry = widget.NewEntry()
	p.setShortEntry.SetText(strconv.Itoa(cfg.ShortBreakMin))

	p.setLongEntry = widget.NewEntry()
	p.setLongEntry.SetText(strconv.Itoa(cfg.LongBreakMin))

	p.setRoundsEntry = widget.NewEntry()
	p.setRoundsEntry.SetText(strconv.Itoa(cfg.RoundsBeforeLong))

	p.setAutoBreaks = widget.NewCheck("Auto-start Breaks", nil)
	p.setAutoBreaks.SetChecked(cfg.AutoStartBreaks)

	p.setAutoFocus = widget.NewCheck("Auto-start Focus", nil)
	p.setAutoFocus.SetChecked(cfg.AutoStartFocus)

	p.setSound = widget.NewCheck("Completion Sound", nil)
	p.setSound.SetChecked(cfg.SoundEnabled)

	p.setNotify = widget.NewCheck("Desktop Notifications", nil)
	p.setNotify.SetChecked(cfg.NotificationsEnabled)

	p.setPrivacy = widget.NewCheck("Privacy Mode (hide task names on timer)", nil)
	p.setPrivacy.SetChecked(cfg.PrivacyMode)

	p.setSavedLabel = canvas.NewText("", colorShortBreak)
	p.setSavedLabel.TextSize = 12
	p.setSavedLabel.Alignment = fyne.TextAlignCenter

	durationsCard := makeCard(container.NewVBox(
		settingRow("Focus (min)", p.setFocusEntry),
		settingRow("Short Break (min)", p.setShortEntry),
		settingRow("Long Break (min)", p.setLongEntry),
		settingRow("Rounds before Long Break", p.setRoundsEntry),
	), 12)

	togglesCard := makeCard(container.NewVBox(
		p.setAutoBreaks,
		p.setAutoFocus,
		p.setSound,
		p.setNotify,
		p.setPrivacy,
	), 12)

	saveBtn := widget.NewButton("Save Settings", func() {
		next := Settings{
			FocusMin:             clampInt(parsePositiveInt(p.setFocusEntry.Text, 25), 1, 180),
			ShortBreakMin:        clampInt(parsePositiveInt(p.setShortEntry.Text, 5), 1, 180),
			LongBreakMin:         clampInt(parsePositiveInt(p.setLongEntry.Text, 15), 1, 180),
			RoundsBeforeLong:     clampInt(parsePositiveInt(p.setRoundsEntry.Text, 4), 1, 12),
			AutoStartBreaks:      p.setAutoBreaks.Checked,
			AutoStartFocus:       p.setAutoFocus.Checked,
			SoundEnabled:         p.setSound.Checked,
			NotificationsEnabled: p.setNotify.Checked,
			PrivacyMode:          p.setPrivacy.Checked,
		}
		if err := p.store.SaveSettings(next); err != nil {
			dialog.ShowError(err, p.win)
			return
		}
		p.mu.Lock()
		p.settings = next
		p.mu.Unlock()

		p.engine.UpdateConfig(TimerConfig{
			FocusMin:         next.FocusMin,
			ShortBreakMin:    next.ShortBreakMin,
			LongBreakMin:     next.LongBreakMin,
			RoundsBeforeLong: next.RoundsBeforeLong,
			AutoStartBreaks:  next.AutoStartBreaks,
			AutoStartFocus:   next.AutoStartFocus,
		})

		p.setFocusEntry.SetText(strconv.Itoa(next.FocusMin))
		p.setShortEntry.SetText(strconv.Itoa(next.ShortBreakMin))
		p.setLongEntry.SetText(strconv.Itoa(next.LongBreakMin))
		p.setRoundsEntry.SetText(strconv.Itoa(next.RoundsBeforeLong))

		p.reloadTasks()

		p.setSavedLabel.Text = "Settings saved"
		p.setSavedLabel.Refresh()
		go func() {
			time.Sleep(2 * time.Second)
			fyne.Do(func() {
				p.setSavedLabel.Text = ""
				p.setSavedLabel.Refresh()
			})
		}()
	})
	saveBtn.Importance = widget.HighImportance

	dbNote := canvas.NewText("DB: "+p.store.Path(), colorMuted)
	dbNote.TextSize = 11
	dbNote.Alignment = fyne.TextAlignCenter

	return container.NewPadded(container.NewVScroll(container.NewVBox(
		durationsCard,
		togglesCard,
		saveBtn,
		p.setSavedLabel,
		dbNote,
	)))
}

func (p *pomodoroApp) setupTray(iconRes fyne.Resource) {
	desk, ok := p.fyneApp.(desktop.App)
	if !ok {
		return
	}
	desk.SetSystemTrayIcon(iconRes)

	p.trayPlayItem = fyne.NewMenuItem("Start", func() {
		p.engine.Toggle()
	})
	skipItem := fyne.NewMenuItem("Skip", func() {
		p.engine.Skip()
	})
	p.trayMiniItem = fyne.NewMenuItem("Mini Mode", func() {
		fyne.Do(func() {
			p.toggleMiniMode()
		})
	})
	showItem := fyne.NewMenuItem("Show Window", func() {
		fyne.Do(func() {
			p.win.Show()
			p.win.RequestFocus()
		})
	})
	quitItem := fyne.NewMenuItem("Quit", func() {
		p.engine.Stop()
		p.fyneApp.Quit()
	})

	p.trayMenu = fyne.NewMenu("Pomodoro",
		p.trayPlayItem,
		skipItem,
		fyne.NewMenuItemSeparator(),
		p.trayMiniItem,
		showItem,
		fyne.NewMenuItemSeparator(),
		quitItem,
	)
	desk.SetSystemTrayMenu(p.trayMenu)
}

func (p *pomodoroApp) setupShortcuts() {
	p.win.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		if _, isEntry := p.win.Canvas().Focused().(*widget.Entry); isEntry {
			return
		}
		switch ev.Name {
		case fyne.KeySpace:
			if _, isBtn := p.win.Canvas().Focused().(*widget.Button); isBtn {
				return
			}
			p.engine.Toggle()
		case fyne.KeyR:
			p.engine.Reset()
		case fyne.KeyS:
			p.engine.Skip()
		case fyne.KeyM:
			p.toggleMiniMode()
		case fyne.Key1:
			p.engine.SwitchMode(ModeFocus)
		case fyne.Key2:
			p.engine.SwitchMode(ModeShortBreak)
		case fyne.Key3:
			p.engine.SwitchMode(ModeLongBreak)
		}
	})
}

func (p *pomodoroApp) toggleMiniMode() {
	p.mu.Lock()
	p.miniMode = !p.miniMode
	isMini := p.miniMode
	p.mu.Unlock()

	if isMini {
		p.normalView.Hide()
		p.miniView.Show()
		p.win.Resize(fyne.NewSize(miniWidth, miniHeight))
	} else {
		p.miniView.Hide()
		p.normalView.Show()
		p.win.Resize(fyne.NewSize(normalWidth, normalHeight))
	}

	p.uiInitialized = false
	p.applySnapshot(p.engine.Snapshot())

	if p.trayMiniItem != nil {
		if isMini {
			p.trayMiniItem.Label = "Normal Mode"
		} else {
			p.trayMiniItem.Label = "Mini Mode"
		}
		if p.trayMenu != nil {
			p.trayMenu.Refresh()
		}
	}
}

func (p *pomodoroApp) onTimerState(snap TimerSnapshot) {
	fyne.Do(func() {
		p.applySnapshot(snap)
	})
}

func (p *pomodoroApp) onTimerComplete(ev CompletionEvent) {
	p.mu.RLock()
	cfg := p.settings
	taskID := p.activeTaskID
	p.mu.RUnlock()

	if ev.CompletedMode == ModeFocus {
		_ = p.store.LogSession(taskID, ev.DurationMin)
		if taskID != nil {
			_ = p.store.IncrementTaskPomodoro(*taskID)
		}
		fyne.Do(func() {
			p.reloadTasks()
			p.refreshStats()
		})
	}

	if cfg.NotificationsEnabled || cfg.SoundEnabled {
		go func() {
			if cfg.SoundEnabled {
				playGentleChime(ev.NextMode != ModeFocus)
			}
			if cfg.NotificationsEnabled {
				title := fmt.Sprintf("%s Complete", ev.CompletedMode.String())
				body := fmt.Sprintf("Up next: %s", ev.NextMode.String())
				_ = beeep.Notify(title, body, "")
			}
		}()
	}
}

func (p *pomodoroApp) applySnapshot(snap TimerSnapshot) {
	p.mu.Lock()
	p.lastSnap = snap
	isMini := p.miniMode
	p.mu.Unlock()

	firstDraw := !p.uiInitialized
	modeChanged := firstDraw || p.lastMode != snap.Mode
	runningChanged := firstDraw || p.lastRunning != snap.Running
	roundChanged := firstDraw || p.lastRound != snap.Round || p.lastRoundsTot != snap.RoundsTotal

	if modeChanged && p.theme.Mode() != snap.Mode {
		p.theme.SetMode(snap.Mode)
		p.fyneApp.Settings().SetTheme(p.theme)
	}

	accent := ModeAccentColor(snap.Mode)
	formatted := formatClock(snap.Remaining)
	textChanged := firstDraw || formatted != p.lastFormatted

	angleDeg := int(snap.Progress * 360.0)
	if angleDeg < 0 {
		angleDeg = 0
	} else if angleDeg > 360 {
		angleDeg = 360
	}

	if !isMini {
		if textChanged {
			p.timerText.Text = formatted
			p.timerText.Refresh()
		}
		if modeChanged || angleDeg != p.lastAngleDeg {
			p.ringProgress.FillColor = accent
			p.ringProgress.StartAngle = 0
			p.ringProgress.EndAngle = float32(angleDeg)
			p.ringProgress.Refresh()
			p.lastAngleDeg = angleDeg
		}
		if modeChanged {
			for m, bg := range p.modeBgRects {
				if m == snap.Mode {
					bg.FillColor = accent
				} else {
					bg.FillColor = colorSurface
				}
				bg.Refresh()
			}
		}
		if roundChanged || modeChanged {
			p.updateRoundDots(snap.Round, snap.RoundsTotal, accent)
		}
	} else {
		if textChanged {
			p.miniTimerText.Text = formatted
			p.miniTimerText.Refresh()
		}
		if modeChanged {
			p.miniModeBadge.Text = strings.ToUpper(snap.Mode.String())
			p.miniModeBadge.Color = accent
			p.miniModeBadge.Refresh()
		}
		barWidth := p.miniProgBg.Size().Width
		if barWidth < 1 {
			barWidth = 240
		}
		fillW := int(barWidth * float32(snap.Progress))
		if modeChanged || fillW != p.lastMiniFillW {
			p.miniProgFill.FillColor = accent
			p.miniProgFill.Resize(fyne.NewSize(float32(fillW), 5))
			p.miniProgFill.Move(fyne.NewPos(0, 0))
			p.miniProgFill.Refresh()
			p.lastMiniFillW = fillW
		}
	}

	if runningChanged {
		if snap.Running {
			p.playPauseBtn.SetText("Pause")
			p.playPauseBtn.SetIcon(theme.MediaPauseIcon())
			p.miniPlayBtn.SetIcon(theme.MediaPauseIcon())
		} else {
			p.playPauseBtn.SetText("Start")
			p.playPauseBtn.SetIcon(theme.MediaPlayIcon())
			p.miniPlayBtn.SetIcon(theme.MediaPlayIcon())
		}

		if p.trayPlayItem != nil {
			label := "Start"
			if snap.Running {
				label = "Pause"
			}
			if p.trayPlayItem.Label != label {
				p.trayPlayItem.Label = label
				if p.trayMenu != nil {
					p.trayMenu.Refresh()
				}
			}
		}
	}

	p.uiInitialized = true
	p.lastFormatted = formatted
	p.lastRound = snap.Round
	p.lastRoundsTot = snap.RoundsTotal
	p.lastRunning = snap.Running
	p.lastMode = snap.Mode
}

func (p *pomodoroApp) updateRoundDots(round, total int, accent color.NRGBA) {
	if total < 1 {
		total = 4
	}
	if len(p.roundDotCircles) != total {
		p.roundDotCircles = make([]*canvas.Circle, total)
		items := make([]fyne.CanvasObject, 0, total+2)
		items = append(items, layout.NewSpacer())
		for i := 0; i < total; i++ {
			dot := canvas.NewCircle(colorSurfaceAlt)
			p.roundDotCircles[i] = dot
			items = append(items, container.NewGridWrap(fyne.NewSize(10, 10), dot))
		}
		items = append(items, layout.NewSpacer())
		p.roundDotsBox.Objects = items
		p.roundDotsBox.Refresh()
	}
	for i, dot := range p.roundDotCircles {
		if i+1 <= round {
			dot.FillColor = accent
		} else {
			dot.FillColor = colorSurfaceAlt
		}
		dot.Refresh()
	}
}

func (p *pomodoroApp) reloadTasks() {
	tasks, err := p.store.ListTasks()
	if err != nil {
		return
	}
	p.mu.Lock()
	p.tasks = tasks
	activeID := p.activeTaskID
	var activeTask *Task
	for i := range tasks {
		if activeID != nil && tasks[i].ID == *activeID {
			activeTask = &tasks[i]
			break
		}
	}
	if activeTask == nil {
		p.activeTaskID = nil
	}
	p.mu.Unlock()

	p.mu.RLock()
	privacy := p.settings.PrivacyMode
	p.mu.RUnlock()

	// Update active task card & subtitle
	if activeTask != nil {
		if privacy {
			p.activeTitle.SetText("Task hidden (Privacy Mode)")
			p.taskSubLabel.Text = "Focus session"
		} else {
			p.activeTitle.SetText(activeTask.Title)
			p.taskSubLabel.Text = activeTask.Title
		}
		p.activeBadge.SetText(fmt.Sprintf("%d/%d", activeTask.CompletedPomodoros, activeTask.EstPomodoros))
	} else {
		p.activeTitle.SetText("Select a task from Tasks")
		p.activeBadge.SetText("0/0")
		p.taskSubLabel.Text = "No active task"
	}
	p.taskSubLabel.Refresh()

	// Rebuild task list
	rows := make([]fyne.CanvasObject, 0, len(tasks))
	for _, t := range tasks {
		task := t
		chk := widget.NewCheck("", func(checked bool) {
			_ = p.store.UpdateTaskDone(task.ID, checked)
			p.reloadTasks()
		})
		chk.SetChecked(task.IsDone)

		titleLbl := widget.NewLabel(task.Title)
		titleLbl.Truncation = fyne.TextTruncateEllipsis
		if task.IsDone {
			titleLbl.TextStyle = fyne.TextStyle{Italic: true}
		}

		badge := widget.NewLabel(fmt.Sprintf("%d/%d", task.CompletedPomodoros, task.EstPomodoros))
		badge.TextStyle = fyne.TextStyle{Monospace: true}

		focusBtn := widget.NewButton("Focus", func() {
			id := task.ID
			p.mu.Lock()
			p.activeTaskID = &id
			p.mu.Unlock()
			p.reloadTasks()
			p.tabs.Select(p.focusTab)
		})
		focusBtn.Importance = widget.LowImportance
		if activeTask != nil && activeTask.ID == task.ID {
			focusBtn.Importance = widget.HighImportance
		}

		delBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			_ = p.store.DeleteTask(task.ID)
			p.reloadTasks()
		})
		delBtn.Importance = widget.LowImportance

		row := container.NewBorder(
			nil, nil,
			chk,
			container.NewHBox(badge, focusBtn, delBtn),
			titleLbl,
		)
		rows = append(rows, makeCard(row, 8))
	}

	if len(rows) == 0 {
		empty := canvas.NewText("No tasks yet — add one above.", colorMuted)
		empty.TextSize = 13
		empty.Alignment = fyne.TextAlignCenter
		rows = append(rows, container.NewPadded(empty))
	}

	p.taskListBox.Objects = rows
	p.taskListBox.Refresh()
}

func (p *pomodoroApp) refreshStats() {
	stats, err := p.store.GetStats()
	if err != nil {
		return
	}

	p.statTodayVal.Text = strconv.Itoa(stats.TodaySessions)
	p.statTodayVal.Refresh()

	if stats.TodayMinutes >= 60 {
		p.statTimeVal.Text = fmt.Sprintf("%dh %dm", stats.TodayMinutes/60, stats.TodayMinutes%60)
	} else {
		p.statTimeVal.Text = fmt.Sprintf("%dm", stats.TodayMinutes)
	}
	p.statTimeVal.Refresh()

	p.statStreakVal.Text = fmt.Sprintf("%dd", stats.CurrentStreak)
	p.statStreakVal.Refresh()

	maxMin := 1
	for _, d := range stats.Last7Days {
		if d.Minutes > maxMin {
			maxMin = d.Minutes
		}
	}

	const maxBarH float32 = 110
	cols := make([]fyne.CanvasObject, 0, len(stats.Last7Days))
	accent := p.theme.Accent()

	for _, d := range stats.Last7Days {
		barH := float32(d.Minutes) / float32(maxMin) * maxBarH
		if d.Minutes > 0 && barH < 6 {
			barH = 6
		}
		if d.Minutes == 0 {
			barH = 3
		}

		barColor := accent
		if d.Minutes == 0 {
			barColor = colorSurfaceAlt
		}

		bar := canvas.NewRectangle(barColor)
		bar.CornerRadius = 4
		bar.SetMinSize(fyne.NewSize(22, barH))

		spacerH := maxBarH - barH
		if spacerH < 0 {
			spacerH = 0
		}
		topSpacer := canvas.NewRectangle(color.Transparent)
		topSpacer.SetMinSize(fyne.NewSize(22, spacerH))

		minLbl := canvas.NewText(strconv.Itoa(d.Minutes), colorMuted)
		minLbl.TextSize = 10
		minLbl.Alignment = fyne.TextAlignCenter

		dayLbl := canvas.NewText(d.Label, colorMuted)
		dayLbl.TextSize = 11
		dayLbl.Alignment = fyne.TextAlignCenter

		col := container.NewVBox(
			topSpacer,
			container.NewCenter(bar),
			minLbl,
			dayLbl,
		)
		cols = append(cols, col)
	}

	p.chartBox.Objects = cols
	p.chartBox.Refresh()
}

func makeCard(content fyne.CanvasObject, pad float32) fyne.CanvasObject {
	bg := canvas.NewRectangle(colorSurface)
	bg.CornerRadius = 10
	bg.StrokeColor = colorBorder
	bg.StrokeWidth = 1

	inner := container.New(layout.NewCustomPaddedLayout(pad, pad, pad, pad), content)
	return container.NewStack(bg, inner)
}

func makeMetricCard(title string, valueText *canvas.Text) fyne.CanvasObject {
	lbl := canvas.NewText(strings.ToUpper(title), colorMuted)
	lbl.TextSize = 10
	lbl.TextStyle = fyne.TextStyle{Bold: true}
	lbl.Alignment = fyne.TextAlignCenter

	return makeCard(container.NewVBox(valueText, lbl), 10)
}

func settingRow(label string, entry *widget.Entry) fyne.CanvasObject {
	lbl := widget.NewLabel(label)
	return container.NewBorder(nil, nil, lbl, nil, container.NewGridWrap(fyne.NewSize(80, 36), entry))
}

func parsePositiveInt(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

func formatClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int((d + 999*time.Millisecond) / time.Second)
	mins := totalSec / 60
	secs := totalSec % 60
	return fmt.Sprintf("%02d:%02d", mins, secs)
}

func buildAppIcon(c color.NRGBA) fyne.Resource {
	const size = 64
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx, cy := float64(size-1)/2.0, float64(size-1)/2.0
	outerR := 28.0
	innerR := 18.0

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			if dist <= outerR && dist >= innerR {
				img.SetNRGBA(x, y, c)
			} else if dist < innerR-1 {
				img.SetNRGBA(x, y, colorSurface)
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return fyne.NewStaticResource("pomodoro_icon.png", buf.Bytes())
}
