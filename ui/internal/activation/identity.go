package activation

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
)

// WindowIdentity keeps connect-only and managed Linux windows separate so a
// connect-only relaunch does not start the service through a managed window.
func WindowIdentity(socket string, managedLinux bool) string {
	digest := sha256.Sum256([]byte(filepath.Clean(socket)))
	identity := "org.panora.client." + hex.EncodeToString(digest[:16])
	if managedLinux {
		identity += ".managed"
	}
	return identity
}
