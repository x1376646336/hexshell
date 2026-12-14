package sshx

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"hexshell/internal/model"
)

// JumpConfig is a resolved bastion (SSH 跳板).
type JumpConfig struct {
	AssetID           string
	Host              string
	Port              int
	User              string
	AuthType          model.AuthType
	PrivateKeyPath    string
	Secret            string
	AgentSocket       string
	InteractiveAuth   bool
	AuthPrompt        ssh.KeyboardInteractiveChallenge
	AuthPromptTimeout time.Duration
}

// ProxyConfig is a resolved pre-connection hop.
type ProxyConfig struct {
	Method   model.ProxyMethod
	Host     string
	Port     int
	User     string
	Password string
	Timeout  int
}

// Config is everything needed to reach and drive one host. Secrets are passed
// in already resolved; this package never reads the keychain itself.
type Config struct {
	AssetID string
	Title   string

	Host string
	Port int
	User string

	AuthType          model.AuthType
	PrivateKeyPath    string
	AgentSocket       string
	Secret            string
	InteractiveAuth   bool
	AuthPrompt        ssh.KeyboardInteractiveChallenge
	AuthPromptTimeout time.Duration

	Proxy ProxyConfig
	Jump  *JumpConfig

	TerminalType    string
	Charset         string
	Heartbeat       int
	Timeout         int
	InitialCommand  string
	WorkDir         string
	EnvVars         []model.EnvVar
	EnabledEnhanced bool
	EnabledPureTerm bool
	EnableX11       bool

	EnableLog bool
	LogDir    string

	// SkipHostKeyVerify disables host key verification (the UI exposes this as
	// "不验证"). The zero value keeps verification on, which is the safe default.
	SkipHostKeyVerify bool
	// TrustFingerprint re-trusts a host whose key changed, after the user saw
	// both fingerprints. Empty means "refuse on mismatch".
	TrustFingerprint string

	Cols int
	Rows int

	KnownHostsPath  string
	ExtraKnownHosts []string
}

// hostKeyRecorder captures the trust decision made during a handshake.
type hostKeyRecorder struct {
	mu          sync.Mutex
	status      string
	fingerprint string
	message     string
	want        string
}

func (h *hostKeyRecorder) set(status, fingerprint, message, want string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status, h.fingerprint, h.message, h.want = status, fingerprint, message, want
}

func (h *hostKeyRecorder) snapshot() (status, fingerprint, message, want string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status, h.fingerprint, h.message, h.want
}

func timeoutOrDefault(seconds int) time.Duration {
	if seconds <= 0 {
		return 12 * time.Second
	}
	return time.Duration(seconds) * time.Second
}

func hostPort(host string, port int) string {
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// hostKeyCallback builds the verification callback for one connection.
func hostKeyCallback(cfg Config, rec *hostKeyRecorder, label string) (ssh.HostKeyCallback, error) {
	if cfg.SkipHostKeyVerify {
		return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			rec.set("unverified", ssh.FingerprintSHA256(key), "", "")
			return nil
		}, nil
	}

	files := []string{}
	if cfg.KnownHostsPath != "" {
		if _, err := os.Stat(cfg.KnownHostsPath); errors.Is(err, os.ErrNotExist) {
			if f, err := os.OpenFile(cfg.KnownHostsPath, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				f.Close()
			}
		}
		files = append(files, cfg.KnownHostsPath)
	}
	for _, extra := range cfg.ExtraKnownHosts {
		if extra == "" {
			continue
		}
		if _, err := os.Stat(extra); err == nil {
			files = append(files, extra)
		}
	}
	if len(files) == 0 {
		return nil, errors.New("没有可用的 known_hosts 存储位置")
	}

	inner, err := knownhosts.New(files...)
	if err != nil {
		return nil, fmt.Errorf("加载 known_hosts: %w", err)
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		err := inner(hostname, remote, key)
		if err == nil {
			rec.set("trusted", fp, label+"主机密钥已信任", "")
			return nil
		}

		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) {
			rec.set("rejected", fp, "校验主机密钥失败: "+err.Error(), "")
			return fmt.Errorf("校验主机密钥失败: %w", err)
		}

		if len(keyErr.Want) > 0 {
			// A changed key. Accept only if the caller re-trusted exactly this
			// fingerprint, which the UI does after showing both values.
			if cfg.TrustFingerprint != "" && subtle.ConstantTimeCompare([]byte(cfg.TrustFingerprint), []byte(fp)) == 1 {
				if err := replaceKnownHost(cfg.KnownHostsPath, hostname, key); err != nil {
					rec.set("rejected", fp, "更新 known_hosts 失败: "+err.Error(), "")
					return err
				}
				rec.set("trusted", fp, label+"主机密钥已按用户确认更新", "")
				return nil
			}
			want := ssh.FingerprintSHA256(keyErr.Want[0].Key)
			msg := fmt.Sprintf("%s主机密钥已改变！已存指纹 %s，实际 %s。已拒绝连接。", label, want, fp)
			rec.set("mismatch", fp, msg, want)
			return fmt.Errorf("%s host key mismatch", label)
		}

		line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)
		f, ferr := os.OpenFile(cfg.KnownHostsPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if ferr != nil {
			rec.set("rejected", fp, "无法写入 known_hosts: "+ferr.Error(), "")
			return fmt.Errorf("首次连接但无法写入 known_hosts: %w", ferr)
		}
		defer f.Close()
		if _, werr := f.WriteString(line + "\n"); werr != nil {
			rec.set("rejected", fp, "写入 known_hosts: "+werr.Error(), "")
			return fmt.Errorf("写入 known_hosts: %w", werr)
		}
		rec.set("added", fp, label+"首次连接，已记录主机密钥 "+fp, "")
		return nil
	}, nil
}

// replaceKnownHost drops previous entries for hostname and appends the new key.
func replaceKnownHost(path, hostname string, key ssh.PublicKey) error {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	normalized := knownhosts.Normalize(hostname)
	host, _, _ := net.SplitHostPort(normalized)
	if host == "" {
		host = normalized
	}
	kept := make([]string, 0, 16)
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) > 0 && (fields[0] == normalized || fields[0] == host) {
			continue
		}
		kept = append(kept, trimmed)
	}
	kept = append(kept, knownhosts.Line([]string{normalized}, key))
	data := []byte(strings.Join(kept, "\n") + "\n")
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "known_hosts-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// buildAuth turns the resolved credentials into SSH auth methods. The returned
// closer releases auxiliary connections (the ssh-agent socket) and is non-nil
// on success; call it once the handshake is done, because signing happens
// during authentication only.
func buildAuth(authType model.AuthType, user, keyPath, secret, agentSocket string, interactive bool, prompt ssh.KeyboardInteractiveChallenge) ([]ssh.AuthMethod, func(), error) {
	var auths []ssh.AuthMethod
	closer := func() {}

	switch authType {
	case model.AuthNone:
		// Devices such as switches may accept the initial "none" attempt; the
		// SSH client sends it before any configured method.
		return nil, closer, nil

	case model.AuthAgent:
		sock := strings.TrimSpace(agentSocket)
		if sock == "" {
			sock = os.Getenv("SSH_AUTH_SOCK")
		}
		if sock == "" {
			return nil, nil, errors.New("SSH_AUTH_SOCK 未设置，无法使用 ssh-agent")
		}
		conn, err := net.Dial("unix", sock)
		if err != nil {
			return nil, nil, fmt.Errorf("连接 ssh-agent: %w", err)
		}
		ag := agent.NewClient(conn)
		auths = append(auths, ssh.PublicKeysCallback(ag.Signers))
		closer = func() { _ = conn.Close() }

	case model.AuthPrivateKey:
		path := expandHome(keyPath)
		if path == "" {
			return nil, nil, errors.New("私钥路径为空")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("读取私钥 %s: %w", path, err)
		}
		var signer ssh.Signer
		if secret != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(raw, []byte(secret))
		} else {
			signer, err = ssh.ParsePrivateKey(raw)
		}
		if err != nil {
			var missing *ssh.PassphraseMissingError
			if errors.As(err, &missing) {
				return nil, nil, errors.New("私钥已加密，请填写私钥密码")
			}
			return nil, nil, fmt.Errorf("解析私钥: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))

	default: // password
		if secret == "" && !interactive {
			return nil, nil, errors.New("密码为空")
		}
		if secret != "" {
			auths = append(auths, ssh.Password(secret))
		}
		if prompt == nil {
			prompt = func(_, _ string, questions []string, _ []bool) ([]string, error) {
				if len(questions) != 1 {
					return nil, errors.New("服务器要求多项交互认证，但认证界面尚未就绪")
				}
				return []string{secret}, nil
			}
		}
		auths = append(auths, ssh.KeyboardInteractive(prompt))
	}
	return auths, closer, nil
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + strings.TrimPrefix(p, "~")
		}
	}
	return p
}

// dialFunc returns a function that opens a TCP connection to the target,
// following the configured proxy method (including an SSH bastion).
func dialFunc(cfg Config, jumpRec **ssh.Client) (func() (net.Conn, error), error) {
	timeout := timeoutOrDefault(cfg.Timeout)
	proxyTimeout := timeout
	if cfg.Proxy.Timeout > 0 {
		proxyTimeout = timeoutOrDefault(cfg.Proxy.Timeout)
	}
	target := hostPort(cfg.Host, cfg.Port)

	switch cfg.Proxy.Method {
	case model.ProxySSH:
		if cfg.Jump == nil || cfg.Jump.Host == "" {
			return nil, errors.New("代理方式为 SSH 跳板，但没有选择跳板连接")
		}
		return func() (net.Conn, error) {
			bastion, err := dialBastion(cfg, proxyTimeout)
			if err != nil {
				return nil, err
			}
			if jumpRec != nil {
				*jumpRec = bastion
			}
			conn, err := bastion.Dial("tcp", target)
			if err != nil {
				bastion.Close()
				return nil, fmt.Errorf("经跳板机连接 %s: %w", target, err)
			}
			return conn, nil
		}, nil

	case model.ProxyHTTP, model.ProxyHTTPS:
		if cfg.Proxy.Host == "" {
			return nil, errors.New("代理地址为空")
		}
		return func() (net.Conn, error) {
			return dialHTTPProxy(cfg.Proxy, target, proxyTimeout)
		}, nil

	case model.ProxySOCKS5:
		if cfg.Proxy.Host == "" {
			return nil, errors.New("SOCKS5 代理地址为空")
		}
		return func() (net.Conn, error) {
			return dialSOCKS5Proxy(cfg.Proxy, target, proxyTimeout)
		}, nil

	default:
		return func() (net.Conn, error) {
			return net.DialTimeout("tcp", target, timeout)
		}, nil
	}
}

// dialBastion connects and authenticates to the SSH jump host, verifying its
// key with the same policy as the target.
func dialBastion(cfg Config, timeout time.Duration) (*ssh.Client, error) {
	jump := cfg.Jump
	auths, closeAuth, err := buildAuth(jump.AuthType, jump.User, jump.PrivateKeyPath, jump.Secret, jump.AgentSocket, jump.InteractiveAuth, jump.AuthPrompt)
	if err != nil {
		return nil, fmt.Errorf("跳板机认证配置: %w", err)
	}
	// Authentication (including agent signing) finishes inside the handshake,
	// so the agent socket can go as soon as this function returns.
	defer closeAuth()
	rec := &hostKeyRecorder{}
	cb, err := hostKeyCallback(cfg, rec, "跳板机 ")
	if err != nil {
		return nil, err
	}
	addr := hostPort(jump.Host, jump.Port)
	clientCfg := &ssh.ClientConfig{
		User:            jump.User,
		Auth:            auths,
		HostKeyCallback: cb,
		Timeout:         timeout,
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("连接跳板机 %s: %w", addr, err)
	}
	handshakeTimeout := timeout
	if jump.AuthPromptTimeout > 0 {
		handshakeTimeout += jump.AuthPromptTimeout
	}
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, clientCfg)
	if err != nil {
		conn.Close()
		if status, _, msg, _ := rec.snapshot(); status == "mismatch" || status == "rejected" {
			return nil, errors.New(msg)
		}
		return nil, fmt.Errorf("跳板机 %s 握手失败: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(sshConn, chans, reqs), nil
}

// handshakeResult carries what the UI needs to know about a connection.
type handshakeResult struct {
	ServerVersion string
	Fingerprint   string
	HostKeyStatus string
	HostKeyMsg    string
	ExpectedKey   string
}

// connect performs dialing plus the SSH handshake and returns a client.
func connect(cfg Config, rec *hostKeyRecorder) (*ssh.Client, *handshakeResult, func(), error) {
	auths, closeAuth, err := buildAuth(cfg.AuthType, cfg.User, cfg.PrivateKeyPath, cfg.Secret, cfg.AgentSocket, cfg.InteractiveAuth, cfg.AuthPrompt)
	if err != nil {
		return nil, nil, nil, err
	}
	// Authentication (including agent signing) finishes inside the handshake,
	// so the agent socket can go as soon as this function returns. Without
	// this every connection attempt leaked one file descriptor.
	defer closeAuth()
	cb, err := hostKeyCallback(cfg, rec, "")
	if err != nil {
		return nil, nil, nil, err
	}

	var jumpClient *ssh.Client
	dial, err := dialFunc(cfg, &jumpClient)
	if err != nil {
		return nil, nil, nil, err
	}

	addr := hostPort(cfg.Host, cfg.Port)
	timeout := timeoutOrDefault(cfg.Timeout)
	conn, err := dial()
	if err != nil {
		return nil, nil, nil, err
	}
	handshakeTimeout := timeout
	if cfg.AuthPromptTimeout > 0 {
		handshakeTimeout += cfg.AuthPromptTimeout
	}
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))

	clientCfg := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            auths,
		HostKeyCallback: cb,
		Timeout:         timeout,
		ClientVersion:   "SSH-2.0-HexShell_0.2",
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, clientCfg)
	if err != nil {
		conn.Close()
		if jumpClient != nil {
			jumpClient.Close()
		}
		status, fp, msg, want := rec.snapshot()
		if status == "mismatch" || status == "rejected" {
			return nil, &handshakeResult{Fingerprint: fp, HostKeyStatus: status, HostKeyMsg: msg, ExpectedKey: want}, nil, errors.New(msg)
		}
		return nil, nil, nil, fmt.Errorf("SSH 握手失败: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})

	client := ssh.NewClient(sshConn, chans, reqs)
	status, fp, msg, want := rec.snapshot()
	res := &handshakeResult{
		ServerVersion: string(sshConn.ServerVersion()),
		Fingerprint:   fp,
		HostKeyStatus: status,
		HostKeyMsg:    msg,
		ExpectedKey:   want,
	}
	cleanup := func() {
		client.Close()
		if jumpClient != nil {
			jumpClient.Close()
		}
	}
	return client, res, cleanup, nil
}

// describeAuthError turns an authentication failure into something actionable.
func describeAuthError(err error) error {
	msg := err.Error()
	for _, clearMessage := range []string{
		"交互认证等待输入超时",
		"用户取消了交互认证",
		"交互认证界面尚未就绪",
		"交互认证回答数量不正确",
	} {
		if strings.Contains(msg, clearMessage) {
			return errors.New(clearMessage)
		}
	}
	if strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods remain") {
		methods := ""
		if i := strings.Index(msg, "attempted methods ["); i >= 0 {
			rest := msg[i+len("attempted methods ["):]
			if j := strings.Index(rest, "]"); j > 0 {
				methods = rest[:j]
			}
		}
		if methods != "" {
			return fmt.Errorf("认证失败（已尝试: %s）。请检查用户名、密码/私钥，或改用 ssh-agent", methods)
		}
		return errors.New("认证失败：请检查用户名、密码/私钥，或改用 ssh-agent")
	}
	return err
}
