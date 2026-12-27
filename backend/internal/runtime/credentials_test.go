//go:build !openlist_embedded

package runtime_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"net/http"
	"testing"
	"time"

	rt "github.com/fufh28ncf29/openlist_drive_new/backend/internal/runtime"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/secrets"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type testVault struct{ a cipher.AEAD }

func (v testVault) Seal(s string, b []byte) ([]byte, error) {
	return v.a.Seal(nil, nil, b, []byte(s)), nil
}
func (v testVault) Open(s string, b []byte) ([]byte, error) { return v.a.Open(nil, nil, b, []byte(s)) }

func TestSealedRestartLogout(t *testing.T) {
	key, _ := aes.NewCipher(bytes.Repeat([]byte{42}, 32))
	a, _ := cipher.NewGCMWithRandomNonce(key)
	secrets.Install(testVault{a})
	defer secrets.Install(nil)
	f := fixtureAt(t, t.TempDir())
	if err := f.app.Stop(); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), f.home+"/drive.db")
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	if err = db.Load(context.Background(), "vault", f.site, &data); err != nil || bytes.Equal(data, []byte("mock")) {
		t.Fatal("unsealed or missing")
	}
	db.Close()
	f.app, err = rt.Start(f.home)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * time.Second); ; {
		res, err := http.DefaultClient.Do(req(f.app.Info, "GET", "/sites/"+f.site+"/me", ""))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 200 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("restore timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.call("POST", "/sites/"+f.site+"/logout", "", 200, nil)
	if err = f.app.Stop(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(context.Background(), f.home+"/drive.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.Load(context.Background(), "vault", f.site, &data) == nil {
		t.Fatal("logout left credentials")
	}
}
