package wailsapp

import (
	"math"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// DetachedPointerEvent streams the cursor position (relative to the detached
// window) while it is visible, plus whether Cmd is held. WKWebView stops
// delivering mousemove/key events when another app is frontmost, and the
// pinned rack must still reveal percentages on hover and reorder on Cmd+drag
// while the user works elsewhere.
const DetachedPointerEvent = "quotavault:pin-pointer"

type detachedPointerEvent struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Inside bool    `json:"inside"`
	Cmd    bool    `json:"cmd"`
}

func watchDetachedPointer(window *application.WebviewWindow) {
	if window == nil {
		return
	}
	ticker := time.NewTicker(33 * time.Millisecond)
	defer ticker.Stop()

	lastInside := false
	lastCmd := false
	lastX, lastY := -1000.0, -1000.0
	var lastSent time.Time
	for range ticker.C {
		cmd := commandHeld()
		if !window.IsVisible() {
			if lastInside {
				lastInside = false
				lastCmd = cmd
				window.EmitEvent(DetachedPointerEvent, detachedPointerEvent{Inside: false, Cmd: cmd})
			}
			continue
		}
		cursorX, cursorY, ok := cursorPosition()
		if !ok {
			continue
		}
		positionX, positionY := window.Position()
		width, height := window.Size()
		relativeX := cursorX - float64(positionX)
		relativeY := cursorY - float64(positionY)
		inside := relativeX >= 0 && relativeY >= 0 && relativeX < float64(width) && relativeY < float64(height)
		if !inside {
			relativeX, relativeY = 0, 0
		}
		moved := math.Abs(relativeX-lastX) >= 1 || math.Abs(relativeY-lastY) >= 1
		if inside != lastInside || cmd != lastCmd || (inside && (moved || time.Since(lastSent) >= 150*time.Millisecond)) {
			window.EmitEvent(DetachedPointerEvent, detachedPointerEvent{X: relativeX, Y: relativeY, Inside: inside, Cmd: cmd})
			lastX, lastY = relativeX, relativeY
			lastInside = inside
			lastCmd = cmd
			lastSent = time.Now()
		}
	}
}
