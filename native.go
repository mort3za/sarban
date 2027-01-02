package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework UserNotifications -framework UniformTypeIdentifiers -framework IOKit
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"encoding/json"
	"slices"
	"unsafe"
)

// Set before nativeStart. They run on their own goroutine.
var (
	onOpenChat   func(id string)
	onMenuAction func(name string)
)

//export goOpenChat
func goOpenChat(id *C.char) { go onOpenChat(C.GoString(id)) }

//export goMenuAction
func goMenuAction(name *C.char) { go onMenuAction(C.GoString(name)) }

func nativeStart() { C.nativeStart() }

// menuState always has a list of chats: the settings can change before the first list is
// there, and a null stops the app.
func menuState(set Settings, sessions []Session) ([]byte, error) {
	if sessions == nil {
		sessions = []Session{}
	}
	return json.Marshal(map[string]any{"menuBar": set.MenuBar, "muted": set.Muted, "chats": sessions})
}

func updateMenuBar(set Settings, sessions []Session) {
	data, err := menuState(set, sessions)
	if err != nil {
		return
	}
	s := C.CString(string(data))
	defer C.free(unsafe.Pointer(s))
	C.nativeUpdate(s)
}

// lightMode tells how the Caps Lock light blinks: waiting, busy, normal (not now) or empty
// (the user does not want it, so the app does not touch the light).
func lightMode(set Settings, sessions []Session) string {
	if set.CapsLight == "off" {
		return ""
	}
	has := func(status string) bool {
		return slices.ContainsFunc(sessions, func(s Session) bool { return s.Status == status })
	}
	switch {
	case set.Muted:
		return "normal"
	case has("waiting"):
		return "waiting"
	case has("busy") && set.CapsLight == "all":
		return "busy"
	}
	return "normal"
}

func hasLight() bool { return C.nativeHasLight() != 0 }

func updateLight(mode string) {
	s := C.CString(mode)
	defer C.free(unsafe.Pointer(s))
	C.nativeLight(s)
}

func notifyMac(chat, title, subtitle, body string) {
	args := []*C.char{C.CString(chat), C.CString(title), C.CString(subtitle), C.CString(body)}
	C.nativeNotify(args[0], args[1], args[2], args[3])
	for _, a := range args {
		C.free(unsafe.Pointer(a))
	}
}
