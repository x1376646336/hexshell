package secret

import (
	"errors"
	"os"
	"runtime"
	"testing"
)

// TestKeychainRoundTrip exercises the real macOS Keychain. It uses its own
// service name and deletes everything it creates.
func TestKeychainRoundTrip(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("keychain storage is macOS only")
	}
	if os.Getenv("HEXSHELL_SKIP_KEYCHAIN_TEST") != "" {
		t.Skip("skipped via HEXSHELL_SKIP_KEYCHAIN_TEST")
	}

	s := New("hexshell-unit-test")
	const account = "round-trip-account"
	t.Cleanup(func() { _ = s.Delete(account) })

	// A missing item must be reported as ErrNotFound, not as a hard failure.
	if _, err := s.Get(account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for an absent secret, got %v", err)
	}

	const want = "p@ssw0rd-with-ünicode-和中文"
	if err := s.Set(account, want); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := s.Get(account)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != want {
		t.Fatalf("round trip mismatch: got %q want %q", got, want)
	}

	// Overwriting must replace rather than duplicate.
	if err := s.Set(account, "second-value"); err != nil {
		t.Fatalf("Set (overwrite): %v", err)
	}
	if got, _ := s.Get(account); got != "second-value" {
		t.Fatalf("overwrite failed: %q", got)
	}

	if err := s.Delete(account); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	// Deleting twice is fine.
	if err := s.Delete(account); err != nil {
		t.Fatalf("second Delete should be a no-op, got %v", err)
	}
}
