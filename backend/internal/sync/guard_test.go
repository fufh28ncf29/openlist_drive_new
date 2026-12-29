package syncer

import (
	"strconv"
	"testing"
)

func TestDeleteReview(t *testing.T) {
	r := Rule{RuleInput: RuleInput{Direction: "both", Delete: "trash", Conflict: "ask"}}
	file := stamp{Hash: "abc"}
	old, now := baseline{}, baseline{}
	for i := 0; i < 10; i++ {
		k := strconv.Itoa(i)
		old[k], now[k] = pair{file, file}, pair{R: file}
	}
	if !unsafeDeletes(r, old, now) {
		t.Fatal("empty source")
	}
	now["keep"] = pair{file, file}
	if !unsafeDeletes(r, old, now) {
		t.Fatal("batch")
	}
	now["0"] = old["0"]
	if unsafeDeletes(r, old, now) || !removal("local", now["1"]) {
		t.Fatal("ordinary delete or implicit delete")
	}
}
