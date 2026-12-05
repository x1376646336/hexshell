package sshx

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"hexshell/internal/model"
)

// startTestServer runs a minimal in-process SSH server whose "shell" prints a
// banner and then echoes input back. It lets the session plumbing be tested
// without depending on a reachable SSH host.
func startTestServer(t *testing.T) (addr string, stop func()) {
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "tester" && string(pass) == "secret" {
				return nil, nil
			}
			return nil, fmt.Errorf("password rejected for %s", c.User())
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	var wg sync.WaitGroup
	stopping := make(chan struct{})

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				sconn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "only session supported")
						continue
					}
					ch, chReqs, err := newChan.Accept()
					if err != nil {
						continue
					}
					go serveSession(ch, chReqs)
				}
			}()
		}
	}()

	return ln.Addr().String(), func() {
		close(stopping)
		_ = ln.Close()
		wg.Wait()
	}
}

func startKeyboardInteractiveServer(t *testing.T, questions, answers []string) (addr string, stop func()) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		KeyboardInteractiveCallback: func(c ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if c.User() != "tester" {
				return nil, fmt.Errorf("unexpected user %s", c.User())
			}
			echos := make([]bool, len(questions))
			got, err := challenge("双因素认证", "请输入服务器要求的认证信息", questions, echos)
			if err != nil {
				return nil, err
			}
			if len(got) != len(answers) {
				return nil, fmt.Errorf("answer count %d, want %d", len(got), len(answers))
			}
			for i := range answers {
				if got[i] != answers[i] {
					return nil, fmt.Errorf("answer %d rejected", i)
				}
			}
			return nil, nil
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				serverConn, _, _, err := ssh.NewServerConn(conn, cfg)
				if err == nil {
					_ = serverConn.Close()
				}
			}()
		}
	}()
	return ln.Addr().String(), func() {
		_ = ln.Close()
		wg.Wait()
	}
}

func interactiveTestConfig(t *testing.T, addr string) Config {
	t.Helper()
	host, port := splitAddr(t, addr)
	return Config{
		AssetID:        "interactive-asset",
		Host:           host,
		Port:           port,
		User:           "tester",
		AuthType:       model.AuthPassword,
		Secret:         "secret",
		KnownHostsPath: filepath.Join(t.TempDir(), "known_hosts"),
	}
}

func TestKeyboardInteractiveMultipleQuestionsUsesUIAnswers(t *testing.T) {
	addr, stop := startKeyboardInteractiveServer(t, []string{"密码：", "动态验证码："}, []string{"secret", "123456"})
	defer stop()
	m := NewManager()
	prompted := false
	m.OnAuthPrompt = func(event model.AuthPromptEvent) {
		prompted = true
		if event.Name != "双因素认证" || len(event.Questions) != 2 || event.Questions[1].Prompt != "动态验证码：" {
			t.Errorf("unexpected auth prompt: %+v", event)
		}
		if err := m.AnswerAuthPrompt(event.ID, []string{"secret", "123456"}); err != nil {
			t.Errorf("AnswerAuthPrompt: %v", err)
		}
	}
	result := m.TestConnection(interactiveTestConfig(t, addr))
	if !result.OK || !prompted {
		t.Fatalf("interactive authentication failed: prompted=%v result=%+v", prompted, result)
	}
}

func TestKeyboardInteractiveSingleQuestionKeepsPasswordFallback(t *testing.T) {
	addr, stop := startKeyboardInteractiveServer(t, []string{"密码："}, []string{"secret"})
	defer stop()
	m := NewManager()
	m.OnAuthPrompt = func(event model.AuthPromptEvent) {
		t.Errorf("single question should use saved password when interactive mode is disabled: %+v", event)
	}
	result := m.TestConnection(interactiveTestConfig(t, addr))
	if !result.OK {
		t.Fatalf("saved-password fallback failed: %+v", result)
	}
}

func TestKeyboardInteractiveSingleQuestionCanPrompt(t *testing.T) {
	addr, stop := startKeyboardInteractiveServer(t, []string{"动态验证码："}, []string{"654321"})
	defer stop()
	m := NewManager()
	m.OnAuthPrompt = func(event model.AuthPromptEvent) {
		if err := m.AnswerAuthPrompt(event.ID, []string{"654321"}); err != nil {
			t.Errorf("AnswerAuthPrompt: %v", err)
		}
	}
	cfg := interactiveTestConfig(t, addr)
	cfg.InteractiveAuth = true
	result := m.TestConnection(cfg)
	if !result.OK {
		t.Fatalf("single-question interactive authentication failed: %+v", result)
	}
}

func TestKeyboardInteractivePromptTimesOutAndCleansUp(t *testing.T) {
	m := NewManager()
	m.authPromptTimeout = 20 * time.Millisecond
	prompted := false
	done := false
	m.OnAuthPrompt = func(model.AuthPromptEvent) { prompted = true }
	m.OnAuthPromptDone = func(string) { done = true }
	_, err := m.authPromptChallenge("asset", "secret", true)("认证", "", []string{"验证码："}, []bool{false})
	if err == nil || !strings.Contains(err.Error(), "交互认证等待输入超时") {
		t.Fatalf("expected a clear timeout error, got %v", err)
	}
	if !prompted || !done {
		t.Fatalf("prompt lifecycle incomplete: prompted=%v done=%v", prompted, done)
	}
	m.authMu.Lock()
	pending := len(m.authPrompts)
	m.authMu.Unlock()
	if pending != 0 {
		t.Fatalf("timed-out prompt leaked: %d pending", pending)
	}
}

func TestKeyboardInteractiveTimeoutIsReportedClearly(t *testing.T) {
	addr, stop := startKeyboardInteractiveServer(t, []string{"动态验证码："}, []string{"never-used"})
	defer stop()
	m := NewManager()
	m.authPromptTimeout = 20 * time.Millisecond
	m.OnAuthPrompt = func(model.AuthPromptEvent) {}
	cfg := interactiveTestConfig(t, addr)
	cfg.InteractiveAuth = true
	result := m.TestConnection(cfg)
	if result.OK || !strings.Contains(result.Message, "交互认证等待输入超时") {
		t.Fatalf("expected clear interactive timeout, got %+v", result)
	}
}

func serveSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		switch req.Type {
		case "pty-req", "window-change":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go func() {
				_, _ = io.WriteString(ch, "BANNER-READY\r\nOLD-PROMPT> ")
				reader := bufio.NewReader(ch)
				firstLine := true
				for {
					line, err := reader.ReadString('\n')
					if line != "" {
						if firstLine && strings.Contains(line, "hexshell-bootstrap") {
							// Reproduce a server that advances after the hidden bootstrap
							// command, then renders its newly configured prompt.
							_, _ = io.WriteString(ch, "\r\n"+bootstrapMarker+"FINAL-PROMPT> ")
							firstLine = false
						} else {
							_, _ = ch.Write([]byte("echo:" + line))
						}
					}
					if err != nil {
						return
					}
				}
			}()
		default:
			_ = req.Reply(false, nil)
		}
	}
}

type eventRecorder struct {
	mu        sync.Mutex
	data      []model.SessionDataEvent
	hostKeys  []model.HostKeyEvent
	closeOnce sync.Once
	closed    chan model.SessionClosedEvent
}

func newRecorder() *eventRecorder {
	return &eventRecorder{closed: make(chan model.SessionClosedEvent, 4)}
}

func (r *eventRecorder) attach(m *Manager) {
	m.OnData = func(e model.SessionDataEvent) {
		r.mu.Lock()
		r.data = append(r.data, e)
		r.mu.Unlock()
	}
	m.OnHostKey = func(e model.HostKeyEvent) {
		r.mu.Lock()
		r.hostKeys = append(r.hostKeys, e)
		r.mu.Unlock()
	}
	m.OnClosed = func(e model.SessionClosedEvent) {
		r.closeOnce.Do(func() { r.closed <- e })
	}
}

func (r *eventRecorder) output() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var sb strings.Builder
	for _, e := range r.data {
		raw, err := base64.StdEncoding.DecodeString(e.DataB64)
		if err == nil {
			sb.Write(raw)
		}
	}
	return sb.String()
}

func (r *eventRecorder) dataCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.data)
}

func (r *eventRecorder) hostKeyStatuses() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.hostKeys))
	for _, e := range r.hostKeys {
		out = append(out, e.Status)
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func splitAddr(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return host, port
}

func TestSessionLifecycle(t *testing.T) {
	addr, stop := startTestServer(t)
	defer stop()
	host, port := splitAddr(t, addr)
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")

	rec := newRecorder()
	m := NewManager()
	rec.attach(m)

	info, err := m.Open(Config{
		AssetID:        "asset-1",
		Title:          "tester",
		Host:           host,
		Port:           port,
		User:           "tester",
		AuthType:       model.AuthPassword,
		Secret:         "secret",
		Cols:           80,
		Rows:           24,
		KnownHostsPath: knownHosts,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if info.ID == "" {
		t.Fatal("Open returned an empty session id")
	}
	if len(m.List()) != 1 {
		t.Fatalf("expected 1 tracked session, got %d", len(m.List()))
	}

	// The remote banner is produced immediately, but the UI has not attached
	// yet: nothing may be delivered before Ready.
	time.Sleep(250 * time.Millisecond)
	if got := rec.dataCount(); got != 0 {
		t.Fatalf("expected output to be buffered before Ready, got %d events", got)
	}

	// Trust on first use must have recorded the host key.
	raw, err := os.ReadFile(knownHosts)
	if err != nil {
		t.Fatalf("read known_hosts: %v", err)
	}
	if !strings.Contains(string(raw), host) {
		t.Fatalf("known_hosts does not mention %s: %q", host, string(raw))
	}
	statuses := rec.hostKeyStatuses()
	if len(statuses) != 1 || statuses[0] != "added" {
		t.Fatalf("expected a single 'added' host key event, got %v", statuses)
	}

	if err := m.Ready(info.ID); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	waitFor(t, "buffered banner", func() bool {
		output := rec.output()
		return strings.Contains(output, "BANNER-READY") && strings.Contains(output, "FINAL-PROMPT>")
	})
	if output := rec.output(); strings.Contains(output, "OLD-PROMPT>") {
		t.Fatalf("bootstrap left the stale initial prompt visible: %q", output)
	}
	if count := strings.Count(rec.output(), "FINAL-PROMPT>"); count != 1 {
		t.Fatalf("expected exactly one final prompt, got %d in %q", count, rec.output())
	}

	// Terminal input must reach the remote shell and come back.
	if err := m.Write(info.ID, []byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	waitFor(t, "echoed input", func() bool {
		return strings.Contains(rec.output(), "echo:hello")
	})

	if err := m.Resize(info.ID, 120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}

	if err := m.Close(info.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case ev := <-rec.closed:
		if ev.SessionID != info.ID {
			t.Fatalf("close event for wrong session: %+v", ev)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("no session:closed event after Close")
	}
	if got := len(m.List()); got != 0 {
		t.Fatalf("session still tracked after Close: %d", got)
	}
}

func TestCleanBootstrapOutputPreservesBannerAndFinalPrompt(t *testing.T) {
	input := []byte("restart required\r\nLast login: today\r\nold prompt # \r\n" + bootstrapMarker + "\x1b]7;file://host/root\x07\x1b[34mroot@host\x1b[0m:# ")
	got, complete := cleanBootstrapOutput(input)
	if !complete {
		t.Fatal("bootstrap marker was not detected")
	}
	want := "restart required\r\nLast login: today\r\n\x1b]7;file://host/root\x07\x1b[34mroot@host\x1b[0m:# "
	if string(got) != want {
		t.Fatalf("cleaned output = %q, want %q", got, want)
	}
}

func TestCleanBootstrapOutputRemovesEchoedBootstrapCommand(t *testing.T) {
	input := []byte("Last login: today\r\n" +
		"printf '\\033]777;hexshell-bootstrap\\007'; export COLORTERM=truecolor\r\n" +
		bootstrapMarker + "\x1b]7;file://host/root\x07root@host:~# ")
	got, complete := cleanBootstrapOutput(input)
	if !complete {
		t.Fatal("bootstrap marker was not detected")
	}
	want := "Last login: today\r\n\x1b]7;file://host/root\x07root@host:~# "
	if string(got) != want {
		t.Fatalf("cleaned output = %q, want %q", got, want)
	}
}

func TestCleanBootstrapOutputWaitsForCompleteMarker(t *testing.T) {
	if got, complete := cleanBootstrapOutput([]byte("banner\r\nprompt # \x1b]777;hexshell")); complete || got != nil {
		t.Fatalf("partial marker should remain buffered, got %q complete=%v", got, complete)
	}
}

func TestHostKeyMismatchIsRefused(t *testing.T) {
	addr, stop := startTestServer(t)
	defer stop()
	host, port := splitAddr(t, addr)

	// Plant a different key for this host, as an attacker would.
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPub, err := ssh.NewPublicKey(otherPriv.Public())
	if err != nil {
		t.Fatal(err)
	}
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(addr)}, otherPub)
	if err := os.WriteFile(knownHosts, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := newRecorder()
	m := NewManager()
	rec.attach(m)

	_, err = m.Open(Config{
		AssetID:        "asset-2",
		Host:           host,
		Port:           port,
		User:           "tester",
		AuthType:       model.AuthPassword,
		Secret:         "secret",
		KnownHostsPath: knownHosts,
	})
	if err == nil {
		t.Fatal("expected the handshake to fail on a changed host key")
	}
	statuses := rec.hostKeyStatuses()
	if len(statuses) != 1 || statuses[0] != "mismatch" {
		t.Fatalf("expected a 'mismatch' host key event, got %v", statuses)
	}
	if len(m.List()) != 0 {
		t.Fatalf("a refused handshake must not leave a session tracked")
	}
}

func TestWrongPasswordFails(t *testing.T) {
	addr, stop := startTestServer(t)
	defer stop()
	host, port := splitAddr(t, addr)

	m := NewManager()
	_, err := m.Open(Config{
		AssetID:        "asset-3",
		Host:           host,
		Port:           port,
		User:           "tester",
		AuthType:       model.AuthPassword,
		Secret:         "not-the-password",
		KnownHostsPath: filepath.Join(t.TempDir(), "known_hosts"),
	})
	if err == nil {
		t.Fatal("expected authentication to fail")
	}
	if len(m.List()) != 0 {
		t.Fatal("failed authentication must not leave a session tracked")
	}
}

func TestWriteAndResizeRejectUnknownSession(t *testing.T) {
	m := NewManager()
	if err := m.Write("nope", []byte("x")); err == nil {
		t.Fatal("expected Write on unknown session to fail")
	}
	if err := m.Resize("nope", 80, 24); err == nil {
		t.Fatal("expected Resize on unknown session to fail")
	}
	if err := m.Ready("nope"); err == nil {
		t.Fatal("expected Ready on unknown session to fail")
	}
	// Closing something unknown is intentionally a no-op.
	if err := m.Close("nope"); err != nil {
		t.Fatalf("Close on unknown session should be a no-op, got %v", err)
	}
}
