// Package secrets stores only ciphertext. The host owns key availability.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
)

type Provider interface {
	Seal(scope string, clear []byte) ([]byte, error)
	Open(scope string, sealed []byte) ([]byte, error)
}
type local struct{ cipher.AEAD }

func (l local) Seal(scope string, b []byte) ([]byte, error) {
	return l.AEAD.Seal(nil, nil, b, []byte(scope)), nil
}
func (l local) Open(scope string, b []byte) ([]byte, error) {
	return l.AEAD.Open(nil, nil, b, []byte(scope))
}
func fromKey(key []byte) (Provider, error) {
	if len(key) != 32 {
		return nil, errors.New("missing platform key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return local{a}, nil
}

var mu sync.Mutex
var native Provider

func Install(p Provider) { mu.Lock(); defer mu.Unlock(); native = p }
func ForProfile(dir string) Provider {
	mu.Lock()
	defer mu.Unlock()
	if native != nil {
		return native
	}
	key := platformKey(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(dir)))))
	defer clear(key)
	v, _ := fromKey(key)
	return v
}

// DownloadVault protects signed URLs in persisted intents. Without a host key
// they intentionally expire on process exit.
func DownloadVault(dir string) Provider {
	if p := ForProfile(dir); p != nil {
		return p
	}
	var key [32]byte
	rand.Read(key[:])
	defer clear(key[:])
	p, err := fromKey(key[:])
	if err != nil {
		panic(err)
	}
	return p
}
