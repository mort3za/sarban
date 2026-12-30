package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
)

// The app makes 24 short tunes: 4 instruments × 6 melodies. With the macOS
// sounds, that is enough for a different sound in each project.

type melody struct {
	name  string
	notes []float64 // half steps above C5
	beat  float64   // seconds between the notes
}

var melodies = []melody{
	{"rise", []float64{0, 4, 7}, 0.13},
	{"fall", []float64{12, 7, 0}, 0.15},
	{"knock", []float64{2, 2, 9}, 0.11},
	{"bounce", []float64{0, 12, 0, 12}, 0.09},
	{"question", []float64{5, 4, 11}, 0.2},
	{"wave", []float64{0, 7, 2, 9, 4}, 0.08},
}

type instrument struct {
	name   string
	octave float64
	decay  float64 // higher is shorter
	tones  [][2]float64
}

// Each tone is {frequency ratio, loudness}.
var instruments = []instrument{
	{"Bell", 1, 4.5, [][2]float64{{1, 1}, {2.76, 0.45}, {5.4, 0.2}}},
	{"Marimba", 0.5, 11, [][2]float64{{1, 1}, {3.93, 0.35}}},
	{"Organ", 0.5, 5, [][2]float64{{1, 1}, {2, 0.5}, {3, 0.35}, {4, 0.2}}},
	{"Chip", 1, 8, [][2]float64{{1, 1}, {3, 0.33}, {5, 0.2}, {7, 0.14}}},
}

const macSounds = "/System/Library/Sounds"

const defaultSound = "Ping"

// soundNames lists all sounds, the default first. Neighbours are very different, because new
// projects get them in this order.
func soundNames() []string {
	names := []string{defaultSound}
	for i := range len(melodies) * len(instruments) {
		// Both parts change with each step, and each pair comes once.
		instrument := instruments[(i+i/12)%len(instruments)]
		names = append(names, instrument.name+" "+melodies[i%len(melodies)].name)
	}
	paths, _ := filepath.Glob(filepath.Join(macSounds, "*.aiff"))
	for _, p := range paths {
		if name := strings.TrimSuffix(filepath.Base(p), ".aiff"); name != defaultSound {
			names = append(names, name)
		}
	}
	return names
}

// soundFile returns the path of a sound. It makes the file of a tune each time, because
// a file from an older version can have a different loudness.
func soundFile(dir, name string) (string, error) {
	if !slices.Contains(soundNames(), name) {
		return "", fmt.Errorf("unknown sound: %s", name)
	}
	first, second, isTune := strings.Cut(name, " ")
	if !isTune {
		return filepath.Join(macSounds, name+".aiff"), nil
	}
	path := filepath.Join(dir, name+".wav")
	i := slices.IndexFunc(instruments, func(i instrument) bool { return i.name == first })
	m := slices.IndexFunc(melodies, func(m melody) bool { return m.name == second })
	return path, writeFile(path, wav(tune(instruments[i], melodies[m])), 0o600)
}

const sampleRate = 44100

func tune(in instrument, m melody) []float64 {
	tail := 5 / in.decay // the last note is almost silent after this time
	out := make([]float64, int((float64(len(m.notes)-1)*m.beat+tail)*sampleRate))
	peak := 0.0
	for n, note := range m.notes {
		frequency := 523.25 * in.octave * math.Pow(2, note/12)
		start := int(float64(n) * m.beat * sampleRate)
		for i := start; i < len(out); i++ {
			t := float64(i-start) / sampleRate
			volume := math.Min(t/0.004, 1) * math.Exp(-in.decay*t) // a soft start, so there is no click
			for _, tone := range in.tones {
				// High tones fade faster, as in a real instrument.
				out[i] += volume * tone[1] * math.Exp(-(tone[0]-1)*t*2) * math.Sin(2*math.Pi*frequency*tone[0]*t)
			}
			peak = max(peak, math.Abs(out[i]))
		}
	}
	for i := range out {
		out[i] *= 0.24 / peak // as loud as the macOS sounds, so the volume is the same for all
	}
	return out
}

// wav packs the samples as a 16-bit mono WAV file.
func wav(samples []float64) []byte {
	size := uint32(len(samples) * 2)
	b := []byte("RIFF")
	b = binary.LittleEndian.AppendUint32(b, 36+size)
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, 1) // mono
	b = binary.LittleEndian.AppendUint32(b, sampleRate)
	b = binary.LittleEndian.AppendUint32(b, sampleRate*2)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, size)
	for _, s := range samples {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(s*32767)))
	}
	return b
}
