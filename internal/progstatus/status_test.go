package progstatus

import (
	"bytes"
	"testing"
)

func TestEncode(t *testing.T) {
	tests := []struct {
		name string
		r    Report
		want string
	}{
		{
			name: "working with msg (doc example payload)",
			r:    Report{State: Working, Msg: "Installing updates"},
			want: "\x1b]7501;state=working:app=ghctrl:msg=SW5zdGFsbGluZyB1cGRhdGVz\a",
		},
		{
			name: "blocked with kind",
			r:    Report{State: Blocked, Kind: Permission, Progress: -1},
			want: "\x1b]7501;state=blocked:app=ghctrl:kind=permission\a",
		},
		{
			name: "kind dropped when not blocked",
			r:    Report{State: Idle, Kind: Question},
			want: "\x1b]7501;state=idle:app=ghctrl\a",
		},
		{
			name: "progress",
			r:    Report{State: Working, Progress: 40},
			want: "\x1b]7501;state=working:app=ghctrl:progress=40\a",
		},
		{
			name: "clear",
			r:    Report{State: Clear, Msg: "ignored"},
			want: "\x1b]7501;state=clear\a",
		},
		{
			name: "control chars stripped from msg",
			r:    Report{State: Done, Msg: "a\nb"},
			want: "\x1b]7501;state=done:app=ghctrl:msg=YSBi\a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.r.Encode(); got != tt.want {
				t.Errorf("Encode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEmitterDedupes(t *testing.T) {
	var buf bytes.Buffer
	e := NewEmitterTo(&buf)
	e.Emit(Report{State: Idle})
	e.Emit(Report{State: Idle})
	e.Emit(Report{State: Working})
	want := "\x1b]7501;state=idle:app=ghctrl\a\x1b]7501;state=working:app=ghctrl\a"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}
