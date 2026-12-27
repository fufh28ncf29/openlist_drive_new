package music

import (
	"strings"
	"testing"
)

func TestTimestampExpansion(t *testing.T) {
	v := Parse("[offset:-200]\n[00:01.2][00:00.123]A\n[00:01.20]B", "manual", "1")
	if len(v.Lines) != 2 || v.Offset != -200 || *v.Lines[0].Start != 123 || *v.Lines[1].Start != 1200 || v.Lines[1].Translation != "B" {
		t.Fatal(v)
	}
	v = Parse(strings.Repeat("[00:00]", 4096)+strings.Repeat("X", 1<<15), "manual", "1")
	if len(v.Lines) > 128 {
		t.Fatal("unbounded expanded lyrics")
	}
}
