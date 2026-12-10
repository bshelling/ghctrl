// Package progstatus emits program-status reports (OSC 7501). Zellij shows
// them in its Inbox & Attention view and as pane-frame and tab markers.
//
// Format: ESC ] 7501 ; key=value(:key=value)* BEL
// msg and title are base64-encoded UTF-8 without control characters.
package progstatus

import (
	"encoding/base64"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
)

// State is a program-status state.
type State string

const (
	Idle    State = "idle"
	Working State = "working"
	Done    State = "done"
	Blocked State = "blocked"
	Error   State = "error"
	Clear   State = "clear"
)

// Kind qualifies a Blocked state.
type Kind string

const (
	Permission Kind = "permission"
	Question   Kind = "question"
	Auth       Kind = "auth"
)

// App is the stable program identifier sent with every report.
const App = "ghctrl"

// Report is one status record. Each report fully replaces the previous one.
type Report struct {
	State    State
	Kind     Kind // only with Blocked
	Progress int  // 1-100; any other value means indeterminate (omitted)
	ID       string
	Title    string
	Msg      string
}

// Encode returns the escape sequence for r.
func (r Report) Encode() string {
	var b strings.Builder
	b.WriteString("\x1b]7501;state=")
	b.WriteString(string(r.State))
	if r.ID != "" {
		b.WriteString(":id=" + r.ID)
	}
	if r.State != Clear {
		b.WriteString(":app=" + App)
		if r.State == Blocked && r.Kind != "" {
			b.WriteString(":kind=" + string(r.Kind))
		}
		if (r.State == Working || r.State == Blocked) && r.Progress >= 0 && r.Progress <= 100 && r.Progress != 0 {
			b.WriteString(":progress=" + strconv.Itoa(r.Progress))
		}
		if r.Title != "" {
			b.WriteString(":title=" + b64(r.Title))
		}
		if r.Msg != "" {
			b.WriteString(":msg=" + b64(r.Msg))
		}
	}
	b.WriteString("\a")
	return b.String()
}

func b64(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	return base64.StdEncoding.EncodeToString([]byte(s))
}

// Emitter writes reports to the controlling terminal, skipping duplicates.
type Emitter struct {
	mu   sync.Mutex
	w    io.Writer
	last string
}

// NewEmitter writes to /dev/tty when available so reports bypass the TUI's
// stdout buffer. If no tty is available it returns an emitter that discards.
func NewEmitter() *Emitter {
	f, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return &Emitter{w: io.Discard}
	}
	return &Emitter{w: f}
}

// NewEmitterTo writes to w (used in tests).
func NewEmitterTo(w io.Writer) *Emitter { return &Emitter{w: w} }

// Emit writes r unless it is identical to the previous report.
func (e *Emitter) Emit(r Report) {
	seq := r.Encode()
	e.mu.Lock()
	defer e.mu.Unlock()
	if seq == e.last {
		return
	}
	e.last = seq
	_, _ = io.WriteString(e.w, seq)
}

// Clear removes this program's records.
func (e *Emitter) Clear() { e.Emit(Report{State: Clear}) }
