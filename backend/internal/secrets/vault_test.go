package secrets

import (
	"bytes"
	"testing"
)

func TestProfileSealing(t *testing.T) {
	v, err := fromKey(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("example credential")
	enc, err := v.Seal("site-a", raw)
	if err != nil || bytes.Contains(enc, raw) {
		t.Fatal("not sealed")
	}
	if _, err = v.Open("site-b", enc); err == nil {
		t.Fatal("cross-site reuse")
	}
	got, err := v.Open("site-a", enc)
	if err != nil || !bytes.Equal(raw, got) {
		t.Fatal("cannot restore")
	}
}
