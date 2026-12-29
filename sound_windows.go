//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
)

var (
	winmm          = syscall.NewLazyDLL("winmm.dll")
	procPlaySoundW = winmm.NewProc("PlaySoundW")

	chimeMu       sync.Mutex
	breakChimeWAV = buildGentleChime(523.25, 659.25) // C5 -> E5 (warm, uplifting)
	focusChimeWAV = buildGentleChime(392.00, 523.25) // G4 -> C5 (calm, grounding)
	activeSound   []byte                             // keep backing slice alive during async PlaySound
)

// playGentleChime plays a soft synthesized bell chime without blocking.
func playGentleChime(enteringBreak bool) {
	chimeMu.Lock()
	defer chimeMu.Unlock()

	if enteringBreak {
		activeSound = breakChimeWAV
	} else {
		activeSound = focusChimeWAV
	}
	if len(activeSound) == 0 {
		return
	}
	_, _, _ = procPlaySoundW.Call(
		uintptr(unsafe.Pointer(&activeSound[0])),
		0,
		uintptr(sndMemory|sndAsync|sndNoDefault),
	)
}

func buildGentleChime(freq1, freq2 float64) []byte {
	const sampleRate = 44100
	const note1Dur = 0.35
	const note2Dur = 0.70
	const gap = 0.12
	totalSamples := int(float64(sampleRate) * (gap + note2Dur + note1Dur))
	if totalSamples < sampleRate {
		totalSamples = sampleRate
	}

	pcm := make([]int16, totalSamples)
	addTone := func(startSec, durSec, freq, amp float64) {
		start := int(startSec * sampleRate)
		length := int(durSec * sampleRate)
		attack := 18 * sampleRate / 1000
		for i := 0; i < length && start+i < totalSamples; i++ {
			t := float64(i) / sampleRate
			env := math.Exp(-4.5 * t / durSec)
			if i < attack {
				env *= float64(i) / float64(attack)
			}
			// Fundamental + subtle 2nd harmonic for a warm bell timbre.
			wave := 0.82*math.Sin(2*math.Pi*freq*t) + 0.18*math.Sin(2*math.Pi*freq*2*t)
			sample := pcm[start+i]
			val := float64(sample) + wave*env*amp*32767.0
			if val > 32767 {
				val = 32767
			} else if val < -32768 {
				val = -32768
			}
			pcm[start+i] = int16(val)
		}
	}

	addTone(0.0, note1Dur, freq1, 0.22)
	addTone(gap, note2Dur, freq2, 0.24)

	return encodeWAV(pcm, sampleRate)
}

func encodeWAV(samples []int16, sampleRate int) []byte {
	dataSize := len(samples) * 2
	buf := bytes.NewBuffer(make([]byte, 0, 44+dataSize))

	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")

	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // Mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))

	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	_ = binary.Write(buf, binary.LittleEndian, samples)

	return buf.Bytes()
}
