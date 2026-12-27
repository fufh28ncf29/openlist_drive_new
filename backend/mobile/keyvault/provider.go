// Package keyvault is a separate gomobile binding. Install the Android
// Keystore-backed provider before mobile.Start. No raw key crosses the bridge.
package keyvault

import "github.com/fufh28ncf29/openlist_drive_new/backend/internal/secrets"

type Provider interface {
	Seal(scope string, clear []byte) ([]byte, error)
	Open(scope string, sealed []byte) ([]byte, error)
}

func Install(p Provider) { secrets.Install(p) }
