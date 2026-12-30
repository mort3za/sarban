package main

import (
	"strings"
	"testing"
	"time"
)

func TestMonitor(t *testing.T) {
	for name, c := range map[string]struct {
		statuses string // one letter per list: w, b, i, c, or "x" for idle after the user stopped the work
		want     string
	}{
		"question before the start":     {"wwii", "waiting done"},
		"work before the start":         {"bbii", "done"},
		"idle from the start":           {"iiii", ""},
		"work ends":                     {"ibbiii", "done"},
		"short pause between steps":     {"ibibii", "done"},
		"question, then work, then end": {"ibwbii", "waiting done"},
		"two questions":                 {"ibwbwb", "waiting waiting"},
		"the user stops the work":       {"ibbxx", ""},
		"the chat is closed":            {"ibbcc", ""},
	} {
		var m Monitor
		var got []string
		now := time.Now()
		for _, l := range c.statuses {
			s := Session{ID: "a", Status: map[rune]string{'w': "waiting", 'b': "busy", 'i': "idle", 'c': "closed", 'x': "idle"}[l], Interrupted: l == 'x'}
			now = now.Add(2 * time.Second)
			for _, e := range m.Update([]Session{s}, now) {
				got = append(got, e.Kind)
			}
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s (%s): got %q, want %q", name, c.statuses, g, c.want)
		}
	}
}
