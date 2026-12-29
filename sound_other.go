//go:build !windows

package main

import "github.com/gen2brain/beeep"

func playGentleChime(enteringBreak bool) {
	if enteringBreak {
		_ = beeep.Beep(659, 220)
	} else {
		_ = beeep.Beep(523, 220)
	}
}
