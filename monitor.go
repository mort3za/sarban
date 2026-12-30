package main

import "time"

// Event is a change that the user wants to hear about.
type Event struct {
	Kind    string // done or waiting
	Session Session
	Worked  time.Duration
}

// Monitor compares each session list with the one before.
type Monitor struct {
	chats map[string]*chat // nil before the first list
}

type chat struct {
	status    string
	workSince time.Time // zero when no work is in progress
	idleSeen  int       // lists in a row that say "idle"
}

// A chat can be idle for a moment between two steps, so we wait for a second "idle".
const idleToConfirm = 2

func (m *Monitor) Update(sessions []Session, now time.Time) []Event {
	first := m.chats == nil
	next := map[string]*chat{}
	var events []Event
	for _, s := range sessions {
		c := m.chats[s.ID]
		if c == nil {
			c = &chat{status: "idle"}
			// A chat that waits at the start gets a signal: the app can restart
			// before it told the user.
			if first && s.Status != "waiting" {
				c.status = s.Status
			}
		}
		next[s.ID] = c

		switch s.Status {
		case "waiting", "busy":
			c.idleSeen = 0
			if c.workSince.IsZero() {
				c.workSince = now
			}
			if s.Status == "waiting" && c.status != "waiting" {
				events = append(events, Event{Kind: "waiting", Session: s})
			}
		case "idle":
			c.idleSeen++
			if !c.workSince.IsZero() && c.idleSeen >= idleToConfirm {
				if !s.Interrupted {
					events = append(events, Event{Kind: "done", Session: s, Worked: now.Sub(c.workSince)})
				}
				c.workSince = time.Time{}
			}
		default:
			c.workSince = time.Time{}
		}
		c.status = s.Status
	}
	m.chats = next
	return events
}
