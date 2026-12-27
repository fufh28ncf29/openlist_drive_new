package cinema

import (
	"context"
	"os"
	"testing"
)

func TestAdapters(t *testing.T) {
	for name, v := range map[string]string{"douban": `[{"id":"3541415","title":"盗梦空间","sub_title":"Inception","year":"2010","type":"movie"}]`, "imdb": `{"d":[{"id":"tt1375666","l":"Inception","y":2010},{"id":"nm42","l":"Actor"}]}`} {
		ms, e := decode(name, []byte(v))
		if e != nil || len(ms) != 1 || ms[0].Year != 2010 {
			t.Fatal(ms, e)
		}
		if os.Getenv("DRIVE_TEST_CINEMA") == "1" {
			ms, e = Search(context.Background(), []string{name}, "Inception", 2010, "")
			if e != nil || len(ms) < 1 || ms[0].Score != 1 {
				t.Errorf("%s %v %v", name, e, ms)
			}
		}
	}
	if _, e := Image(context.Background(), "http://localhost/private"); e == nil {
		t.Fatal("untrusted URL")
	}
}
