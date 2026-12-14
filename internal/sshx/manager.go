package sshx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"

	"hexshell/internal/model"
)

const (
	readChunk             = 32 * 1024
	maxPendingBytes       = 512 * 1024
	bootstrapMaxBytes     = 256 * 1024
	defaultBootstrapWait  = 3 * time.Second
	defaultTimeout        = 12 * time.Second
	defaultKeep           = 30 * time.Second
	defaultAuthWait       = 60 * time.Second
	defaultCommandTimeout = 30 * time.Second
	maxRunCommandBytes    = 2 * 1024 * 1024
	bootstrapMarker       = "\x1b]777;hexshell-bootstrap\x07"
	outputFlushDelay      = 10 * time.Millisecond
	outputFlushBytes      = 256 * 1024
)

// Session is a live SSH shell plus everything attached to it.
type Session struct {
	ID      string
	AssetID string
	Title   string
	Opened  time.Time

	client  *ssh.Client
	session *ssh.Session
	stdinMu sync.Mutex
	stdin   io.WriteCloser
	// cleanup comes from connect: it closes the SSH client and, for jump
	// connections, the bastion client as well.
	cleanup func()

	// Output towards the UI is coalesced in outBuf and flushed shortly after,
	// see emit/flushOutput. outFlush serialises flushes so two of them can
	// never deliver their buffers out of order.
	outMu    sync.Mutex
	outFlush sync.Mutex
	outBuf   []byte
	outTimer *time.Timer

	mu             sync.Mutex
	once           sync.Once
	ready          bool
	bootstrapped   bool
	bootstrapTimer *time.Timer
	pending        [][]byte
	pendingBytes   int

	cfg   Config
	codec *codec

	recMu sync.Mutex
	rec   *recorder

	cwdMu sync.Mutex
	cwd   string

	osc oscParser

	sftpMu     sync.Mutex
	sftpTried  bool
	sftpClient *sftp.Client
	sftpErr    error
	// sudoSession carries the SFTP subsystem when it runs as root through sudo.
	sudoSession *ssh.Session

	tunnelMu sync.Mutex
	closed   bool // protected by tunnelMu; prevents starts racing session teardown
	tunnels  map[string]*runningTunnel
}

// Manager owns every live session and forwards their streams to callbacks.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session

	OnData           func(model.SessionDataEvent)
	OnClosed         func(model.SessionClosedEvent)
	OnHostKey        func(model.HostKeyEvent)
	OnCwd            func(model.CwdEvent)
	OnRecording      func(model.RecordingEvent)
	OnTunnel         func(model.TunnelStatus)
	OnTransfer       func(model.TransferProgress)
	OnFileOperation  func(model.FileOperationProgress)
	OnAuthPrompt     func(model.AuthPromptEvent)
	OnAuthPromptDone func(string)

	authMu            sync.Mutex
	authPrompts       map[string]*authPromptWaiter
	authPromptTimeout time.Duration
	bootstrapTimeout  time.Duration

	transferMu sync.Mutex
	transfers  map[string]transferTask
}

type transferTask struct {
	sessionID string
	cancel    context.CancelFunc
}

type authPromptReply struct {
	answers  []string
	canceled bool
}

type authPromptWaiter struct {
	questionCount int
	replies       chan authPromptReply
}

// NewManager returns an empty manager.
func NewManager() *Manager {
	return &Manager{
		sessions:          make(map[string]*Session),
		authPrompts:       make(map[string]*authPromptWaiter),
		authPromptTimeout: defaultAuthWait,
		bootstrapTimeout:  defaultBootstrapWait,
		transfers:         make(map[string]transferTask),
	}
}

func (m *Manager) startTransfer(sessionID string) (string, context.Context) {
	id := newID()
	ctx, cancel := context.WithCancel(context.Background())
	m.transferMu.Lock()
	m.transfers[id] = transferTask{sessionID: sessionID, cancel: cancel}
	m.transferMu.Unlock()
	return id, ctx
}

func (m *Manager) finishTransfer(id string) {
	m.transferMu.Lock()
	if task, ok := m.transfers[id]; ok {
		delete(m.transfers, id)
		task.cancel()
	}
	m.transferMu.Unlock()
}

// CancelTransfer interrupts an active SFTP transfer. The task remains visible
// to the UI through its final sftp:progress event, but no partial file is kept.
func (m *Manager) CancelTransfer(sessionID, transferID string) error {
	transferID = strings.TrimSpace(transferID)
	if transferID == "" {
		return errors.New("传输任务标识为空")
	}
	m.transferMu.Lock()
	task, ok := m.transfers[transferID]
	if !ok {
		m.transferMu.Unlock()
		return errors.New("传输任务已结束或不存在")
	}
	if task.sessionID != sessionID {
		m.transferMu.Unlock()
		return errors.New("传输任务不属于当前会话")
	}
	task.cancel()
	m.transferMu.Unlock()
	return nil
}

func (m *Manager) prepareAuth(cfg *Config) {
	cfg.AuthPromptTimeout = m.authPromptTimeout
	cfg.AuthPrompt = m.authPromptChallenge(cfg.AssetID, cfg.Secret, cfg.InteractiveAuth)
	if cfg.Jump != nil {
		cfg.Jump.AuthPromptTimeout = m.authPromptTimeout
		cfg.Jump.AuthPrompt = m.authPromptChallenge(cfg.Jump.AssetID, cfg.Jump.Secret, cfg.Jump.InteractiveAuth)
	}
}

func (m *Manager) authPromptChallenge(assetID, secret string, interactive bool) ssh.KeyboardInteractiveChallenge {
	return func(name, instruction string, questions []string, echos []bool) ([]string, error) {
		if len(questions) == 0 {
			return []string{}, nil
		}
		if len(questions) == 1 && !interactive {
			return []string{secret}, nil
		}

		id := newID()
		waiter := &authPromptWaiter{
			questionCount: len(questions),
			replies:       make(chan authPromptReply, 1),
		}
		m.authMu.Lock()
		m.authPrompts[id] = waiter
		m.authMu.Unlock()
		defer func() {
			m.authMu.Lock()
			delete(m.authPrompts, id)
			m.authMu.Unlock()
			if m.OnAuthPromptDone != nil {
				m.OnAuthPromptDone(id)
			}
		}()

		if m.OnAuthPrompt == nil {
			return nil, errors.New("交互认证界面尚未就绪")
		}
		promptQuestions := make([]model.AuthQuestion, len(questions))
		for i, question := range questions {
			promptQuestions[i] = model.AuthQuestion{Prompt: question, Echo: i < len(echos) && echos[i]}
		}
		timeout := m.authPromptTimeout
		if timeout <= 0 {
			timeout = defaultAuthWait
		}
		m.OnAuthPrompt(model.AuthPromptEvent{
			ID:             id,
			AssetID:        assetID,
			Name:           name,
			Instruction:    instruction,
			Questions:      promptQuestions,
			TimeoutSeconds: int(timeout / time.Second),
		})

		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case reply := <-waiter.replies:
			if reply.canceled {
				return nil, errors.New("用户取消了交互认证")
			}
			if len(reply.answers) != len(questions) {
				return nil, errors.New("交互认证回答数量不正确")
			}
			return reply.answers, nil
		case <-timer.C:
			return nil, fmt.Errorf("交互认证等待输入超时（%d 秒）", int(timeout/time.Second))
		}
	}
}

// AnswerAuthPrompt unblocks one SSH keyboard-interactive challenge. Passing no
// answers is an explicit cancellation, distinct from one empty answer.
func (m *Manager) AnswerAuthPrompt(id string, answers []string) error {
	m.authMu.Lock()
	waiter, ok := m.authPrompts[id]
	m.authMu.Unlock()
	if !ok {
		return errors.New("认证请求已结束或不存在")
	}
	if len(answers) != 0 && len(answers) != waiter.questionCount {
		return errors.New("交互认证回答数量不正确")
	}
	reply := authPromptReply{answers: append([]string(nil), answers...), canceled: len(answers) == 0}
	select {
	case waiter.replies <- reply:
		return nil
	default:
		return errors.New("认证请求已提交，请勿重复操作")
	}
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

// List returns every live session.
func (m *Manager) List() []model.SessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.SessionInfo, 0, len(m.sessions))
	for _, s := range m.sessions {
		s.recMu.Lock()
		recording := s.rec != nil
		s.recMu.Unlock()
		out = append(out, model.SessionInfo{
			ID:        s.ID,
			AssetID:   s.AssetID,
			Title:     s.Title,
			Host:      s.cfg.Host,
			OpenedAt:  s.Opened.UTC().Format(time.RFC3339),
			Recording: recording,
			SFTPReady: s.sftpReady(),
		})
	}
	return out
}

func (s *Session) sftpReady() bool {
	s.sftpMu.Lock()
	defer s.sftpMu.Unlock()
	return s.sftpClient != nil && s.sftpErr == nil
}

func (m *Manager) get(id string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	return s, ok
}

// Open dials the host, starts an interactive shell and applies the connection's
// environment, working directory and initial command.
func (m *Manager) Open(cfg Config) (model.SessionInfo, error) {
	normalizeConfig(&cfg)
	m.prepareAuth(&cfg)

	rec := &hostKeyRecorder{}
	client, res, cleanup, err := connect(cfg, rec)
	if res != nil {
		m.reportHostKey(cfg.AssetID, "", res)
	}
	if err != nil {
		return model.SessionInfo{}, describeAuthError(err)
	}

	sess, err := client.NewSession()
	if err != nil {
		cleanup()
		return model.SessionInfo{}, fmt.Errorf("创建会话失败: %w", err)
	}

	echoMode := uint32(0)
	if cfg.EnabledPureTerm {
		// Pure terminal sessions target network appliances, bastion menus and
		// restricted shells where we must not inject POSIX bootstrap commands
		// or suppress local echo.
		echoMode = 1
	}
	modes := ssh.TerminalModes{
		// Keep bootstrap commands out of the user's terminal. bootstrap restores
		// echo before any configured initial command is executed.
		ssh.ECHO:          echoMode,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty(cfg.TerminalType, cfg.Rows, cfg.Cols, modes); err != nil {
		sess.Close()
		cleanup()
		return model.SessionInfo{}, fmt.Errorf("申请 PTY 失败: %w", err)
	}

	stdin, err := sess.StdinPipe()
	if err != nil {
		sess.Close()
		cleanup()
		return model.SessionInfo{}, fmt.Errorf("stdin 管道失败: %w", err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		sess.Close()
		cleanup()
		return model.SessionInfo{}, fmt.Errorf("stdout 管道失败: %w", err)
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		sess.Close()
		cleanup()
		return model.SessionInfo{}, fmt.Errorf("stderr 管道失败: %w", err)
	}

	if err := sess.Shell(); err != nil {
		sess.Close()
		cleanup()
		return model.SessionInfo{}, fmt.Errorf("启动 shell 失败: %w", err)
	}

	codec, err := newCodec(cfg.Charset)
	if err != nil {
		sess.Close()
		cleanup()
		return model.SessionInfo{}, err
	}

	s := &Session{
		ID:           newID(),
		AssetID:      cfg.AssetID,
		Title:        cfg.Title,
		Opened:       time.Now(),
		client:       client,
		session:      sess,
		stdin:        stdin,
		cleanup:      cleanup,
		bootstrapped: cfg.EnabledPureTerm,
		cfg:          cfg,
		codec:        codec,
		tunnels:      map[string]*runningTunnel{},
	}
	if s.Title == "" {
		s.Title = cfg.User + "@" + cfg.Host
	}

	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	if cfg.EnableLog {
		if err := m.StartRecording(s.ID, cfg.LogDir); err != nil {
			m.emitLog(s.ID, fmt.Sprintf("开始录制失败: %v", err))
		}
	}

	if !cfg.EnabledPureTerm {
		wait := m.bootstrapTimeout
		if wait <= 0 {
			wait = defaultBootstrapWait
		}
		s.mu.Lock()
		s.bootstrapTimer = time.AfterFunc(wait, func() { m.releaseBootstrap(s) })
		s.mu.Unlock()
	}

	go m.pump(s, stdout)
	go m.pump(s, stderr)
	go m.keepalive(s)
	go func() {
		err := sess.Wait()
		m.finishSession(s.ID, exitReason(err), shouldReconnect(err))
	}()

	// Apply shell configuration after the shell exists, unless pure terminal
	// mode explicitly opts out of shell probing/injection.
	if !cfg.EnabledPureTerm {
		go m.bootstrap(s)
	}

	return model.SessionInfo{
		ID:        s.ID,
		AssetID:   s.AssetID,
		Title:     s.Title,
		Host:      cfg.Host,
		OpenedAt:  s.Opened.UTC().Format(time.RFC3339),
		Recording: s.rec != nil,
	}, nil
}

// bootstrap sends the working directory, environment and initial command, and
// installs a prompt hook so the SFTP panel can follow the shell's directory.
func (m *Manager) bootstrap(s *Session) {
	time.Sleep(150 * time.Millisecond)

	// The marker separates the shell's first, unconfigured prompt from the
	// prompt rendered after bootstrap. It is removed in deliver, together with
	// that stale prompt, so login banners remain visible without showing two
	// prompts. Keep the escape sequence quoted: if a server unexpectedly echoes
	// the command text, it must not look like the real marker.
	commands := []string{`printf '\033]777;hexshell-bootstrap\007'`, `export COLORTERM=truecolor CLICOLOR=1`}
	if s.cfg.WorkDir != "" {
		commands = append(commands, "cd "+shellQuote(s.cfg.WorkDir)+" 2>/dev/null")
	}
	exports, rejected := envExportCommands(s.cfg.EnvVars)
	for _, key := range rejected {
		m.emitLog(s.ID, fmt.Sprintf("已忽略非法环境变量名 %q（只允许 [A-Za-z_][A-Za-z0-9_]*）", key))
	}
	commands = append(commands, exports...)
	// bash/zsh report the working directory over OSC 7 so the SFTP panel can
	// follow `cd` even when the user has not enabled the separate terminal
	// enhancement features. The client-side "路径联动" switch decides whether
	// to consume these events.
	// A restrained coloured prompt is installed only when the remote prompt has
	// no colour of its own. Nothing is written to the remote shell profile.
	commands = append(commands, `if [ -n "$BASH_VERSION" ]; then __hexshell_osc7(){ printf '\033]7;file://%s%s\007' "${HOSTNAME:-localhost}" "$PWD"; }; case ";${PROMPT_COMMAND:-};" in *";__hexshell_osc7;"*) ;; *) PROMPT_COMMAND="__hexshell_osc7${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;; esac; case "${PS1:-}" in *'\033['*|*'\e['*) ;; *) PS1='\[\033[1;34m\]\u@\h\[\033[0m\]:\[\033[1;36m\]\w\[\033[0m\]\$ ' ;; esac; elif [ -n "$ZSH_VERSION" ]; then __hexshell_osc7(){ printf '\033]7;file://%s%s\007' "${HOST:-localhost}" "$PWD"; }; autoload -Uz add-zsh-hook 2>/dev/null; add-zsh-hook precmd __hexshell_osc7 2>/dev/null || true; case "${PROMPT:-}" in *'%F{'*|*'\033['*|*'\e['*) ;; *) PROMPT='%F{blue}%n@%m%f:%F{cyan}%~%f%# ' ;; esac; fi`)
	commands = append(commands, "stty echo 2>/dev/null")
	if s.cfg.InitialCommand != "" {
		commands = append(commands, s.cfg.InitialCommand)
	}
	_ = m.Write(s.ID, []byte(strings.Join(commands, "; ")+"\n"))
}

// envKeyPattern is the POSIX portable environment variable name. A name that
// does not match can turn the generated `export` line into arbitrary command
// execution: values are shell-quoted, names cannot be.
var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envExportCommands renders the configured environment as `export` statements,
// rejecting names outside the portable set. Rejected names are returned so the
// caller can tell the user instead of dropping them silently.
func envExportCommands(vars []model.EnvVar) (commands []string, rejected []string) {
	for _, kv := range vars {
		key := strings.TrimSpace(kv.Key)
		if key == "" {
			continue
		}
		if !envKeyPattern.MatchString(key) {
			rejected = append(rejected, key)
			continue
		}
		commands = append(commands, "export "+key+"="+shellQuote(kv.Value))
	}
	return commands, rejected
}

func shellQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

func normalizeConfig(cfg *Config) {
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	if cfg.Cols <= 0 {
		cfg.Cols = 80
	}
	if cfg.Rows <= 0 {
		cfg.Rows = 24
	}
	if cfg.TerminalType == "" {
		cfg.TerminalType = "xterm-256color"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = int(defaultTimeout / time.Second)
	}
	if cfg.User == "" {
		cfg.User = "root"
	}
}

// reportHostKey emits the trust decision for the UI.
func (m *Manager) reportHostKey(assetID, sessionID string, res *handshakeResult) {
	if m.OnHostKey == nil || res == nil {
		return
	}
	m.OnHostKey(model.HostKeyEvent{
		SessionID:   sessionID,
		Host:        assetID,
		Fingerprint: res.Fingerprint,
		Status:      res.HostKeyStatus,
		Message:     res.HostKeyMsg,
	})
}

func (m *Manager) emitLog(sessionID, msg string) {
	if m.OnRecording != nil {
		m.OnRecording(model.RecordingEvent{SessionID: sessionID, Message: msg})
	}
}

func shouldReconnect(err error) bool {
	var exit *ssh.ExitError
	return err != nil && !errors.As(err, &exit)
}

func exitReason(err error) string {
	if err == nil {
		return "会话已结束（远端 shell 退出）"
	}
	var ee *ssh.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf("远端退出，状态码 %d", ee.ExitStatus())
	}
	return "会话中断：" + err.Error()
}

func (m *Manager) pump(s *Session, r io.Reader) {
	if s.codec != nil {
		// Each stream goroutine gets its own decoder instance because
		// transform.Transformer keeps mutable decoding state.
		r = transform.NewReader(r, s.codec.newDecoder())
	}
	buf := make([]byte, readChunk)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			m.deliver(s.ID, chunk)
		}
		if err != nil {
			return
		}
	}
}

func (m *Manager) deliver(id string, chunk []byte) {
	s, ok := m.get(id)
	if !ok {
		return
	}
	// Track the reported working directory, then record and forward.
	for _, p := range s.osc.feed(chunk) {
		s.cwdMu.Lock()
		s.cwd = p
		s.cwdMu.Unlock()
		if m.OnCwd != nil {
			m.OnCwd(model.CwdEvent{SessionID: id, Path: p})
		}
	}
	s.recMu.Lock()
	if s.rec != nil {
		s.rec.write(chunk)
	}
	s.recMu.Unlock()

	s.mu.Lock()
	if !s.bootstrapped || !s.ready {
		if !s.bootstrapped {
			s.pending = append(s.pending, chunk)
			s.pendingBytes += len(chunk)

			buffered := bytes.Join(s.pending, nil)
			cleaned, complete := cleanBootstrapOutput(buffered)
			switch {
			case complete:
				s.bootstrapped = true
				stopTimerLocked(&s.bootstrapTimer)
				s.pending = nil
				s.pendingBytes = len(cleaned)
				if len(cleaned) > 0 {
					s.pending = append(s.pending, cleaned)
				}
			case s.pendingBytes >= bootstrapMaxBytes:
				// Non-POSIX shells, bastion menus or forced commands never emit
				// the private bootstrap marker; stop holding output instead of
				// dropping bytes or showing a blank terminal.
				s.bootstrapped = true
				stopTimerLocked(&s.bootstrapTimer)
			default:
				s.mu.Unlock()
				return
			}
		} else if s.pendingBytes+len(chunk) <= maxPendingBytes {
			s.pending = append(s.pending, chunk)
			s.pendingBytes += len(chunk)
		}

		if !s.ready {
			s.mu.Unlock()
			return
		}

		pending := s.pending
		s.pending = nil
		s.pendingBytes = 0
		s.mu.Unlock()
		for _, buffered := range pending {
			m.emit(s, buffered)
		}
		return
	}
	s.mu.Unlock()
	m.emit(s, chunk)
}

func stopTimerLocked(t **time.Timer) {
	if *t != nil {
		(*t).Stop()
		*t = nil
	}
}

// releaseBootstrap gives up waiting for the private bootstrap marker after a
// bounded grace period so non-POSIX shells and interactive bastion menus never
// stall on a blank screen.
func (m *Manager) releaseBootstrap(s *Session) {
	if _, ok := m.get(s.ID); !ok {
		return
	}
	s.mu.Lock()
	if s.bootstrapped {
		s.mu.Unlock()
		return
	}
	s.bootstrapped = true
	stopTimerLocked(&s.bootstrapTimer)
	if !s.ready {
		s.mu.Unlock()
		return
	}
	pending := s.pending
	s.pending = nil
	s.pendingBytes = 0
	s.mu.Unlock()
	for _, buffered := range pending {
		m.emit(s, buffered)
	}
}

// cleanBootstrapOutput removes the private bootstrap marker and the stale
// prompt immediately before it. The final prompt is emitted by the shell after
// bootstrap and remains untouched. Startup banners end on earlier lines and
// are therefore preserved.
func cleanBootstrapOutput(data []byte) ([]byte, bool) {
	marker := []byte(bootstrapMarker)
	i := bytes.Index(data, marker)
	if i < 0 {
		return nil, false
	}

	prefix := data[:i]
	// Some SSH servers ignore the ECHO=0 PTY mode (or turn echo back on from
	// their profile), so the shell prints the entire bootstrap command before
	// executing it. The command contains the marker name in plain text while
	// the real marker at i is an OSC escape sequence. Remove that echoed line
	// as well; otherwise the private setup script leaks into the terminal.
	echoedCommand := false
	if echoed := bytes.Index(prefix, []byte("hexshell-bootstrap")); echoed >= 0 {
		echoedCommand = true
		lineStart := 0
		if j := bytes.LastIndexAny(prefix[:echoed], "\r\n"); j >= 0 {
			lineStart = j + 1
		}
		prefix = prefix[:lineStart]
	}
	lineStart := len(prefix)
	if !echoedCommand {
		lineStart = 0
		end := len(prefix)
		for end > 0 && (prefix[end-1] == '\r' || prefix[end-1] == '\n') {
			end--
		}
		if j := bytes.LastIndexAny(prefix[:end], "\r\n"); j >= 0 {
			lineStart = j + 1
		}
	}

	cleaned := make([]byte, 0, lineStart+len(data)-i-len(marker))
	cleaned = append(cleaned, prefix[:lineStart]...)
	cleaned = append(cleaned, data[i+len(marker):]...)
	return cleaned, true
}

// emit schedules terminal output for the UI. Chunks are coalesced over a short
// window and then sent as one event: one base64 encode plus one webview IPC
// event per 32 KiB read turns into a storm when a log file is scrolling.
func (m *Manager) emit(s *Session, chunk []byte) {
	if m.OnData == nil {
		return
	}
	s.outMu.Lock()
	s.outBuf = append(s.outBuf, chunk...)
	full := len(s.outBuf) >= outputFlushBytes
	if !full && s.outTimer == nil {
		s.outTimer = time.AfterFunc(outputFlushDelay, func() { s.flushOutput(m) })
	}
	s.outMu.Unlock()
	if full {
		s.flushOutput(m)
	}
}

// flushOutput sends whatever output is buffered as a single event.
func (s *Session) flushOutput(m *Manager) {
	s.outFlush.Lock()
	defer s.outFlush.Unlock()
	s.outMu.Lock()
	if s.outTimer != nil {
		s.outTimer.Stop()
		s.outTimer = nil
	}
	buf := s.outBuf
	s.outBuf = nil
	s.outMu.Unlock()
	if len(buf) == 0 || m.OnData == nil {
		return
	}
	m.OnData(model.SessionDataEvent{
		SessionID: s.ID,
		DataB64:   base64.StdEncoding.EncodeToString(buf),
	})
}

// Ready flushes output buffered before the UI attached its terminal.
func (m *Manager) Ready(id string) error {
	s, ok := m.get(id)
	if !ok {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	s.mu.Lock()
	s.ready = true
	if !s.bootstrapped {
		s.mu.Unlock()
		return nil
	}
	pending := s.pending
	s.pending = nil
	s.pendingBytes = 0
	s.mu.Unlock()

	for _, chunk := range pending {
		m.emit(s, chunk)
	}
	return nil
}

// Write forwards terminal input to the remote shell.
// stdin writes are serialised on stdinMu instead of s.mu so remote TCP backpressure
// never stalls output delivery or Ready().
func (m *Manager) Write(id string, data []byte) error {
	s, ok := m.get(id)
	if !ok {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	s.stdinMu.Lock()
	defer s.stdinMu.Unlock()
	if s.codec != nil {
		encoded, _, err := transform.Bytes(s.codec.encoder, data)
		if err == nil {
			data = encoded
		}
	}
	_, err := s.stdin.Write(data)
	return err
}

// Broadcast writes the same input to several sessions at once.
func (m *Manager) Broadcast(ids []string, data []byte) error {
	var firstErr error
	sent := 0
	for _, id := range ids {
		if err := m.Write(id, data); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		sent++
	}
	if firstErr != nil && sent == 0 {
		return firstErr
	}
	return nil
}

// Resize reports a new terminal size.
func (m *Manager) Resize(id string, cols, rows int) error {
	s, ok := m.get(id)
	if !ok {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return s.session.WindowChange(rows, cols)
}

// Close terminates one session; it is safe to call more than once.
func (m *Manager) Close(id string) error {
	if _, ok := m.get(id); !ok {
		return nil
	}
	m.finish(id, "会话已关闭")
	return nil
}

// CloseAll terminates every session, used on shutdown.
func (m *Manager) CloseAll() {
	m.authMu.Lock()
	for _, waiter := range m.authPrompts {
		select {
		case waiter.replies <- authPromptReply{canceled: true}:
		default:
		}
	}
	m.authMu.Unlock()
	for _, info := range m.List() {
		m.finish(info.ID, "应用退出")
	}
}

func (m *Manager) finish(id, reason string) {
	m.finishSession(id, reason, false)
}

func (m *Manager) finishSession(id, reason string, reconnect bool) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	var tunnelIDs []string
	s.once.Do(func() {
		s.mu.Lock()
		stopTimerLocked(&s.bootstrapTimer)
		s.mu.Unlock()
		// Deliver whatever terminal output is still buffered before the UI
		// stops listening for this session.
		s.flushOutput(m)
		// Unblock pending remote listener requests before acquiring tunnelMu.
		if s.client != nil {
			_ = s.client.Close()
		}
		tunnelIDs = m.stopSessionTunnels(s)
		m.closeSessionSFTP(s)
		s.recMu.Lock()
		if s.rec != nil {
			s.rec.close()
			s.rec = nil
		}
		s.recMu.Unlock()
		if s.session != nil {
			_ = s.session.Close()
		}
		// cleanup also closes the bastion client behind a jump connection;
		// closing only s.client leaked it for the lifetime of the process.
		if s.cleanup != nil {
			s.cleanup()
		} else if s.client != nil {
			_ = s.client.Close()
		}
	})
	if m.OnClosed != nil {
		m.OnClosed(model.SessionClosedEvent{SessionID: id, Reason: reason, Reconnect: reconnect, TunnelIDs: tunnelIDs})
	}
}

func (m *Manager) keepalive(s *Session) {
	interval := time.Duration(s.cfg.Heartbeat) * time.Second
	if interval <= 0 {
		interval = defaultKeep
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		if _, ok := m.get(s.ID); !ok {
			return
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				m.finishSession(s.ID, "连接已断开（心跳失败）", true)
				return
			}
		case <-time.After(30 * time.Second):
			// Allow three former timeout windows for transient network stalls.
			// Keep only one request in flight: SSH global replies are ordered.
			m.finishSession(s.ID, "连接已断开（心跳超时）", true)
			return
		}
	}
}

// RunCommand executes a one-off command over the session's connection with a
// default timeout and bounded output capture.
func (m *Manager) RunCommand(sessionID, command string) (string, error) {
	return m.RunCommandWithTimeout(sessionID, command, defaultCommandTimeout)
}

// RunCommandWithTimeout executes a one-off command over the session's SSH
// connection and cancels it if the remote host stalls beyond timeout.
func (m *Manager) RunCommandWithTimeout(sessionID, command string, timeout time.Duration) (string, error) {
	s, ok := m.get(sessionID)
	if !ok {
		return "", fmt.Errorf("会话 %s 不存在", sessionID)
	}
	if timeout <= 0 {
		timeout = defaultCommandTimeout
	}
	sess, err := s.client.NewSession()
	if err != nil {
		return "", fmt.Errorf("创建命令通道失败: %w", err)
	}
	defer sess.Close()

	out := &limitedBuffer{limit: maxRunCommandBytes}
	sess.Stdout = out
	sess.Stderr = out
	if err := sess.Start(command); err != nil {
		return out.String(), err
	}
	done := make(chan error, 1)
	go func() { done <- sess.Wait() }()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return out.String(), err
	case <-timer.C:
		_ = sess.Close()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
		return out.String(), fmt.Errorf("远端命令执行超时（%s）", timeout)
	}
}

// limitedBuffer captures command output up to a hard byte cap so runaway
// remote output cannot exhaust desktop memory.
type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) <= remain {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:remain])
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Cwd reports the last working directory the remote shell announced.
func (m *Manager) Cwd(id string) string {
	s, ok := m.get(id)
	if !ok {
		return ""
	}
	s.cwdMu.Lock()
	defer s.cwdMu.Unlock()
	return s.cwd
}

// TestConnection performs a full handshake without starting a shell.
func (m *Manager) TestConnection(cfg Config) model.ConnectTest {
	normalizeConfig(&cfg)
	m.prepareAuth(&cfg)
	rec := &hostKeyRecorder{}
	_, res, cleanup, err := connect(cfg, rec)
	result := model.ConnectTest{}
	if res != nil {
		result.Fingerprint = res.Fingerprint
		result.ServerVersion = res.ServerVersion
		result.ExpectedKey = res.ExpectedKey
		if res.HostKeyStatus == "mismatch" {
			result.HostKeyChanged = true
			result.PresentedKey = res.Fingerprint
		}
	}
	if err != nil {
		result.OK = false
		result.Message = describeAuthError(err).Error()
		return result
	}
	defer cleanup()

	result.OK = true
	if res != nil && res.ServerVersion != "" {
		result.Message = "连接成功：" + res.ServerVersion
	} else {
		result.Message = "连接成功"
	}
	if res != nil && res.HostKeyStatus == "added" {
		result.Message += "（首次连接，已记录主机指纹）"
	}
	return result
}

// ---------- recording ----------

type recorder struct {
	f    *os.File
	path string
}

func (r *recorder) write(p []byte) {
	if r.f == nil {
		return
	}
	_, _ = r.f.Write(p)
}

func (r *recorder) close() error {
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

// StartRecording tees this session's output into a log file.
func (m *Manager) StartRecording(id, dir string) error {
	s, ok := m.get(id)
	if !ok {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Documents", "hexshell-logs")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建日志目录失败: %w", err)
	}
	name := fmt.Sprintf("%s-%s.log", sanitizeName(s.Title), time.Now().Format("20060102-150405"))
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("创建日志文件失败: %w", err)
	}
	header := fmt.Sprintf("# HexShell 会话记录\n# 目标: %s@%s:%d\n# 开始: %s\n\n",
		s.cfg.User, s.cfg.Host, s.cfg.Port, time.Now().Format(time.RFC3339))
	_, _ = f.WriteString(header)

	s.recMu.Lock()
	if s.rec != nil {
		_ = s.rec.close()
	}
	s.rec = &recorder{f: f, path: path}
	s.recMu.Unlock()

	if m.OnRecording != nil {
		m.OnRecording(model.RecordingEvent{SessionID: id, Active: true, Path: path, Message: "已开始记录终端输出"})
	}
	return nil
}

// StopRecording stops logging and reports the file that holds the session.
func (m *Manager) StopRecording(id string) (string, error) {
	s, ok := m.get(id)
	if !ok {
		return "", fmt.Errorf("会话 %s 不存在", id)
	}
	s.recMu.Lock()
	path := ""
	if s.rec != nil {
		path = s.rec.path
		_ = s.rec.close()
		s.rec = nil
	}
	s.recMu.Unlock()

	if m.OnRecording != nil {
		m.OnRecording(model.RecordingEvent{SessionID: id, Active: false, Path: path, Message: "已停止记录终端输出"})
	}
	return path, nil
}

// RecordingPath reports the active log file, if any.
func (m *Manager) RecordingPath(id string) string {
	s, ok := m.get(id)
	if !ok {
		return ""
	}
	s.recMu.Lock()
	defer s.recMu.Unlock()
	if s.rec == nil {
		return ""
	}
	return s.rec.path
}

func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "session"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_", "@", "_")
	return replacer.Replace(name)
}

// ---------- charset ----------

type codec struct {
	enc     encoding.Encoding
	encoder transform.Transformer
}

func (c *codec) newDecoder() transform.Transformer {
	return c.enc.NewDecoder()
}

// newCodec returns a nil codec for UTF-8/auto, meaning "pass bytes through".
func newCodec(charset string) (*codec, error) {
	var enc encoding.Encoding
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "", "auto", "utf-8", "utf8":
		return nil, nil
	case "gbk", "gb2312":
		enc = simplifiedchinese.GBK
	case "gb18030":
		enc = simplifiedchinese.GB18030
	case "big5":
		enc = traditionalchinese.Big5
	case "iso-8859-1", "latin1", "latin-1":
		enc = charmap.ISO8859_1
	default:
		return nil, fmt.Errorf("暂不支持编码 %q（可用: auto、UTF-8、GB18030、GBK、BIG5、ISO-8859-1）", charset)
	}
	return &codec{
		enc:     enc,
		encoder: enc.NewEncoder(),
	}, nil
}

// ---------- OSC 7 parsing ----------

// oscParser extracts OSC 7 working-directory reports from the output stream,
// tolerating sequences that are split across reads. stdout and stderr are
// pumped by separate goroutines that feed the same parser, so feed must be
// safe for concurrent use.
type oscParser struct {
	mu   sync.Mutex
	tail []byte
}

func (p *oscParser) feed(chunk []byte) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	data := append(p.tail, chunk...)
	var paths []string
	const prefix = "\x1b]7;"
	for {
		i := bytes.Index(data, []byte(prefix))
		if i < 0 {
			if len(data) > 8 {
				data = data[len(data)-8:]
			}
			break
		}
		rest := data[i+len(prefix):]
		end := bytes.IndexByte(rest, 0x07)
		termLen := 1
		if j := bytes.Index(rest, []byte("\x1b\\")); j >= 0 && (end < 0 || j < end) {
			end = j
			termLen = 2
		}
		if end < 0 {
			data = data[i:]
			break
		}
		if p := oscPath(string(rest[:end])); p != "" {
			paths = append(paths, p)
		}
		data = rest[end+termLen:]
	}
	p.tail = append([]byte(nil), data...)
	return paths
}

func oscPath(payload string) string {
	payload = strings.TrimSpace(payload)
	if i := strings.Index(payload, "://"); i >= 0 {
		rest := payload[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			return rest[j:]
		}
		return ""
	}
	if strings.HasPrefix(payload, "/") {
		return payload
	}
	return ""
}
