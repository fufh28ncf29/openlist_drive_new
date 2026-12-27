package syncer

import "testing"

func TestThreeWay(t *testing.T) {
	r := Rule{RuleInput: RuleInput{Direction: "both", Conflict: "ask", Ignore: []string{"*.tmp", "cache/**"}, Delete: "never"}}
	a, b, c := stamp{Hash: "a"}, stamp{Hash: "b"}, stamp{Hash: "c"}
	if !r.skip("cache") || !r.skip("x.tmp") || r.skip("actual") {
		t.Fatal("ignore")
	}
	for _, tc := range []struct {
		current pair
		want    string
	}{
		{pair{a, a}, "equal"}, {pair{a, b}, "remote"}, {pair{b, a}, "local"}, {pair{c, b}, "ask"}, {pair{a, stamp{}}, "local"},
	} {
		if got := decide(r, pair{a, a}, tc.current); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
	r.Delete = "trash"
	if decide(r, pair{a, a}, pair{a, stamp{}}) != "trashLocal" {
		t.Fatal("deletion not propagated")
	}
	if decide(r, pair{}, pair{a, stamp{}}) != "local" {
		t.Fatal("untracked item deleted")
	}
}
