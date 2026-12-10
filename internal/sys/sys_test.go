package sys

import (
	"os"
	"reflect"
	"testing"
)

func TestReviewArgsAndCmd(t *testing.T) {
	want := []string{"review", "o/r", "42"}
	if got := ReviewArgs("o/r", 42); !reflect.DeepEqual(got, want) {
		t.Errorf("ReviewArgs = %v", got)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := Self(); got != exe {
		t.Errorf("Self = %q, want %q", got, exe)
	}
	cmd := ReviewCmd("o/r", 42)
	if cmd.Path != exe {
		t.Errorf("ReviewCmd path = %q, want own executable %q", cmd.Path, exe)
	}
	if !reflect.DeepEqual(cmd.Args[1:], want) {
		t.Errorf("ReviewCmd args = %v", cmd.Args)
	}
}
