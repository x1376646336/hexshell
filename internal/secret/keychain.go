// Package secret stores SSH passwords and key passphrases in the macOS
// Keychain, reached through /usr/bin/security.
//
// Secrets are written on stdin rather than as command arguments so they never
// appear in the process list. There is no plaintext fallback: if the Keychain
// is unavailable the caller gets an error instead of a silently insecure
// downgrade.
//
// This is deliberately not an account system: the Keychain is only used so
// that connection secrets are not sitting in a JSON file.
package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// ErrNotFound means no secret is stored for the given account.
var ErrNotFound = errors.New("secret not found")

// b64Prefix marks values this package encoded. `security -w` prints
// non-printable data as hex, so secrets are stored base64 encoded to keep the
// round trip byte-exact for any password, including non-ASCII ones.
const b64Prefix = "b64:"

func encodeSecret(value string) string {
	return b64Prefix + base64.StdEncoding.EncodeToString([]byte(value))
}

func decodeSecret(stored string) string {
	stored = strings.TrimRight(stored, "\n")
	if raw, ok := strings.CutPrefix(stored, b64Prefix); ok {
		if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil {
			return string(decoded)
		}
	}
	return stored
}

// Store is a Keychain-backed secret store scoped to one service name.
type Store struct {
	service string
}

// New returns a store whose items share the given Keychain service name.
func New(service string) *Store { return &Store{service: service} }

func (s *Store) available() error {
	if runtime.GOOS != "darwin" {
		return errors.New("当前平台未实现密钥存储（目前仅支持 macOS 钥匙串）")
	}
	if _, err := exec.LookPath("security"); err != nil {
		return errors.New("系统缺少 /usr/bin/security，无法使用钥匙串")
	}
	return nil
}

// Set stores or replaces the secret for account.
func (s *Store) Set(account, value string) error {
	if err := s.available(); err != nil {
		return err
	}
	if account == "" {
		return errors.New("账号标识为空，无法写入钥匙串")
	}
	// Omitting the value of -w makes `security` prompt twice on stdin.
	cmd := exec.Command("/usr/bin/security", "add-generic-password",
		"-a", account, "-s", s.service, "-U", "-w")
	encoded := encodeSecret(value)
	cmd.Stdin = strings.NewReader(encoded + "\n" + encoded + "\n")

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("写入钥匙串失败: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Get returns the stored secret, or ErrNotFound.
func (s *Store) Get(account string) (string, error) {
	if err := s.available(); err != nil {
		return "", err
	}
	cmd := exec.Command("/usr/bin/security", "find-generic-password",
		"-a", account, "-s", s.service, "-w")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := stderr.String()
		if strings.Contains(msg, "could not be found") || exitCode(cmd) == 44 {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("读取钥匙串失败: %v: %s", err, strings.TrimSpace(msg))
	}
	return decodeSecret(stdout.String()), nil
}

// Delete removes the secret for account. A missing item is not an error.
func (s *Store) Delete(account string) error {
	if err := s.available(); err != nil {
		return err
	}
	cmd := exec.Command("/usr/bin/security", "delete-generic-password",
		"-a", account, "-s", s.service)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "could not be found") {
			return nil
		}
		return fmt.Errorf("删除钥匙串条目失败: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func exitCode(cmd *exec.Cmd) int {
	if cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}
