package hardware

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRequiredRAM(t *testing.T) {
	for model, want := range map[string]uint64{"llama3:7b": 8 * gib, "13b": 16 * gib, "20b": 16 * gib, "70b": 48 * gib, "small": 0} {
		if got := RequiredRAM(model); got != want {
			t.Errorf("RequiredRAM(%q)=%d want %d", model, got, want)
		}
	}
}
func TestWarning(t *testing.T) {
	var b bytes.Buffer
	Warn(&b, "llama3:70b", func() (uint64, error) { return 8 * gib, nil })
	s := b.String()
	if !strings.Contains(s, "\x1b[31mWARNING:") || !strings.HasSuffix(s, "\x1b[0m\n") {
		t.Fatalf("warning = %q", s)
	}
	b.Reset()
	Warn(&b, "llama3:7b", func() (uint64, error) { return 16 * gib, nil })
	if b.Len() != 0 {
		t.Fatalf("unexpected warning %q", b.String())
	}
	Warn(&b, "70b", func() (uint64, error) { return 0, errors.New("no ram") })
	if b.Len() != 0 {
		t.Fatal("detection error must be ignored")
	}
}
