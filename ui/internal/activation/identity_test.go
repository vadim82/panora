package activation

import "testing"

func TestWindowIdentityIsolatesPrivateSocketsAndManagedWindows(t *testing.T) {
	if WindowIdentity("/tmp/a/control.sock", false) != WindowIdentity("/tmp/a/./control.sock", false) ||
		WindowIdentity("/tmp/a/control.sock", false) == WindowIdentity("/tmp/b/control.sock", false) ||
		WindowIdentity("/tmp/a/control.sock", false) == WindowIdentity("/tmp/a/control.sock", true) {
		t.Fatal("window identity does not isolate private sockets or managed Linux windows")
	}
}
