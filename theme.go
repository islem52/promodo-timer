package main

import (
	"image/color"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

var (
	colorBg         = color.NRGBA{R: 0x12, G: 0x14, B: 0x17, A: 0xFF} // #121417
	colorSurface    = color.NRGBA{R: 0x1B, G: 0x1E, B: 0x24, A: 0xFF} // #1B1E24
	colorSurfaceAlt = color.NRGBA{R: 0x22, G: 0x26, B: 0x2E, A: 0xFF} // #22262E
	colorBorder     = color.NRGBA{R: 0x2A, G: 0x2F, B: 0x3A, A: 0xFF} // #2A2F3A
	colorText       = color.NRGBA{R: 0xE6, G: 0xE9, B: 0xEF, A: 0xFF} // #E6E9EF
	colorMuted      = color.NRGBA{R: 0x8B, G: 0x92, B: 0xA0, A: 0xFF} // #8B92A0
	colorDisabled   = color.NRGBA{R: 0x55, G: 0x5B, B: 0x66, A: 0xFF}

	colorFocus      = color.NRGBA{R: 0xE0, G: 0x5A, B: 0x4F, A: 0xFF} // #E05A4F Coral Red
	colorShortBreak = color.NRGBA{R: 0x3F, G: 0xA7, B: 0x96, A: 0xFF} // #3FA796 Sage Teal
	colorLongBreak  = color.NRGBA{R: 0x4C, G: 0x8D, B: 0xF6, A: 0xFF} // #4C8DF6 Slate Blue
)

type PomodoroTheme struct {
	mu   sync.RWMutex
	mode TimerMode
}

func NewPomodoroTheme() *PomodoroTheme {
	return &PomodoroTheme{mode: ModeFocus}
}

func (t *PomodoroTheme) SetMode(mode TimerMode) {
	t.mu.Lock()
	t.mode = mode
	t.mu.Unlock()
}

func (t *PomodoroTheme) Mode() TimerMode {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.mode
}

func ModeAccentColor(mode TimerMode) color.NRGBA {
	switch mode {
	case ModeFocus:
		return colorFocus
	case ModeShortBreak:
		return colorShortBreak
	case ModeLongBreak:
		return colorLongBreak
	default:
		return colorFocus
	}
}

func (t *PomodoroTheme) Accent() color.NRGBA {
	return ModeAccentColor(t.Mode())
}

func (t *PomodoroTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	accent := t.Accent()
	switch name {
	case theme.ColorNameBackground:
		return colorBg
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground:
		return colorSurface
	case theme.ColorNameButton, theme.ColorNameInputBackground:
		return colorSurface
	case theme.ColorNameHover:
		return colorSurfaceAlt
	case theme.ColorNamePressed:
		return colorBorder
	case theme.ColorNameInputBorder, theme.ColorNameSeparator, theme.ColorNameScrollBar:
		return colorBorder
	case theme.ColorNameForeground:
		return colorText
	case theme.ColorNamePlaceHolder:
		return colorMuted
	case theme.ColorNameDisabled:
		return colorDisabled
	case theme.ColorNameDisabledButton:
		return colorSurface
	case theme.ColorNamePrimary, theme.ColorNameHyperlink, theme.ColorNameFocus:
		return accent
	case theme.ColorNameSelection:
		return color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x44}
	case theme.ColorNameForegroundOnPrimary:
		return color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	case theme.ColorNameSuccess:
		return colorShortBreak
	case theme.ColorNameWarning:
		return color.NRGBA{R: 0xE5, G: 0xA9, B: 0x3C, A: 0xFF}
	case theme.ColorNameError:
		return colorFocus
	case theme.ColorNameShadow:
		return color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x55}
	default:
		return theme.DefaultTheme().Color(name, theme.VariantDark)
	}
}

func (t *PomodoroTheme) Font(style fyne.TextStyle) fyne.Resource {
	return theme.DefaultTheme().Font(style)
}

func (t *PomodoroTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return theme.DefaultTheme().Icon(name)
}

func (t *PomodoroTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 6
	case theme.SizeNameInnerPadding:
		return 10
	case theme.SizeNameText:
		return 14
	case theme.SizeNameHeadingText:
		return 20
	case theme.SizeNameSubHeadingText:
		return 16
	case theme.SizeNameCaptionText:
		return 12
	case theme.SizeNameInputRadius:
		return 8
	case theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameInputBorder:
		return 1
	case theme.SizeNameScrollBar:
		return 8
	default:
		return theme.DefaultTheme().Size(name)
	}
}
