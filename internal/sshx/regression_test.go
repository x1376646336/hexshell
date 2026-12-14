package sshx

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/text/transform"

	"hexshell/internal/model"
)

// stdout 与 stderr 两条泵并发 feed 同一个解析器（deliver 的真实调用形态）。
// 该测试主要在 -race 下抓 oscParser 的数据竞态；每条 feed 都含完整序列，
// 因此解析出的路径数量是确定的。
func TestOscParserConcurrentFeed(t *testing.T) {
	var p oscParser
	const workers, perWorker = 8, 200

	var wg sync.WaitGroup
	results := make([][]string, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				got := p.feed([]byte("\x1b]7;file://host/tmp/osc\x07ok"))
				results[w] = append(results[w], got...)
			}
		}(w)
	}
	wg.Wait()

	total := 0
	for _, got := range results {
		for _, path := range got {
			if path != "/tmp/osc" {
				t.Fatalf("解析出意外路径 %q", path)
			}
			total++
		}
	}
	if total != workers*perWorker {
		t.Fatalf("解析出 %d 条路径，应为 %d", total, workers*perWorker)
	}
}

// 启动脚本里的环境变量名必须被白名单约束：值有 shellQuote，名没有，
// 含元字符的名会把 `export` 行拼成任意命令（导入/复制的资产也走这条路）。
func TestEnvExportCommandsRejectsUnsafeNames(t *testing.T) {
	commands, rejected := envExportCommands([]model.EnvVar{
		{Key: "GOOD_VAR", Value: "ok"},
		{Key: "ALSO_GOOD", Value: "with 'quotes'"},
		{Key: "BAD; rm -rf /", Value: "x"},
		{Key: "BAD\nEVIL=1", Value: "x"},
		{Key: "9INVALID", Value: "x"},
		{Key: "  ", Value: "x"},
	})
	joined := strings.Join(commands, "\n")
	for _, forbidden := range []string{"rm -rf", "EVIL=1", "9INVALID"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("非法变量名进入了启动脚本：%q", joined)
		}
	}
	if !strings.Contains(joined, "export GOOD_VAR=") || !strings.Contains(joined, "export ALSO_GOOD=") {
		t.Fatalf("合法变量名被误伤：%q", joined)
	}
	if len(rejected) != 3 {
		t.Fatalf("应拒绝 3 个非法名，实际 %v", rejected)
	}
}

// 会话结束必须执行 connect 返回的 cleanup：它还要关掉跳板机的连接，
// 只关 s.client 会让 bastion 连接活到进程退出。
func TestFinishRunsSessionCleanupOnce(t *testing.T) {
	m := NewManager()
	closes := 0
	s := &Session{
		ID:      "s-finish-test",
		tunnels: map[string]*runningTunnel{},
		cleanup: func() { closes++ },
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	m.finish(s.ID, "测试")
	m.finish(s.ID, "测试")

	if closes != 1 {
		t.Fatalf("cleanup 执行 %d 次，应恰好 1 次", closes)
	}
	if _, ok := m.get(s.ID); ok {
		t.Fatal("finish 之后会话应已移除")
	}
}

// 输出按短窗口聚合成一个事件发出：字节与顺序必须原样保留，
// 事件数必须明显少于写入次数。该测试同时在 -race 下覆盖并发 emit/flush。
func TestOutputCoalescingPreservesOrderAndBytes(t *testing.T) {
	m := NewManager()
	s := &Session{ID: "s-coalesce", tunnels: map[string]*runningTunnel{}}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	var mu sync.Mutex
	var got []byte
	events := 0
	m.OnData = func(e model.SessionDataEvent) {
		raw, err := base64.StdEncoding.DecodeString(e.DataB64)
		if err != nil {
			t.Errorf("decode: %v", err)
			return
		}
		mu.Lock()
		got = append(got, raw...)
		events++
		mu.Unlock()
	}

	const chunks = 400
	want := make([]byte, 0, chunks*8)
	for i := 0; i < chunks; i++ {
		part := []byte(fmt.Sprintf("c%04d;", i))
		want = append(want, part...)
		m.emit(s, part)
	}
	// 并发泵也要能安全地继续喂。
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.emit(s, []byte("x"))
		}()
	}
	wg.Wait()
	s.flushOutput(m)

	mu.Lock()
	defer mu.Unlock()
	if !bytes.Equal(got, append(want, []byte("xxxx")...)) {
		t.Fatalf("聚合后字节或顺序被破坏：got %q", got)
	}
	if events > chunks/2 {
		t.Fatalf("聚合无效：%d 个事件对应 %d 次写入", events, chunks)
	}
}

// 不手动 flush 时，定时器要在短时间内把尾部数据送出去（不能留在缓冲里）。
func TestOutputFlushesOnTimer(t *testing.T) {
	m := NewManager()
	s := &Session{ID: "s-timer", tunnels: map[string]*runningTunnel{}}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	done := make(chan string, 1)
	m.OnData = func(e model.SessionDataEvent) {
		raw, _ := base64.StdEncoding.DecodeString(e.DataB64)
		select {
		case done <- string(raw):
		default:
		}
	}
	m.emit(s, []byte("hello"))

	select {
	case got := <-done:
		if got != "hello" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("缓冲的输出没有被定时器送出")
	}
}

// 软链条目要解析出链接目标与真实类型；解析是并发补齐的，-race 覆盖其安全性。
func TestSFTPListResolvesSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "target-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "target-dir"), filepath.Join(root, "link-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(root, "link-broken")); err != nil {
		t.Fatal(err)
	}

	serverAddr, stop := startRichServer(t, root)
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	entries, err := m.SFTPList(id, root)
	if err != nil {
		t.Fatalf("SFTPList: %v", err)
	}
	byName := map[string]model.SFTPEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	linkDir, ok := byName["link-dir"]
	if !ok || !linkDir.Symlink || !linkDir.Dir || linkDir.LinkTarget == "" {
		t.Fatalf("指向目录的软链应解析出目标与目录类型: %+v", linkDir)
	}
	broken, ok := byName["link-broken"]
	if !ok || !broken.Symlink || broken.Dir || broken.LinkTarget != "nowhere" {
		t.Fatalf("悬空软链应保留目标且不算目录: %+v", broken)
	}
	if target, ok := byName["target-dir"]; !ok || target.Symlink || !target.Dir {
		t.Fatalf("真实目录不应被标成软链: %+v", target)
	}
}

// ssh-agent 的 unix 连接在认证结束后必须关闭，否则每次连接尝试泄漏一个 FD。
func TestBuildAuthAgentClosesSocket(t *testing.T) {
	// macOS 的 unix socket 路径长度上限约 104 字节，t.TempDir() 太深，
	// 这里用短路径目录。
	dir, err := os.MkdirTemp("/tmp", "hexshell-agent")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "a.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	served := make(chan struct{})
	go func() {
		defer close(served)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		// ServeAgent 在连接被对端关闭后返回。
		_ = agent.ServeAgent(agent.NewKeyring(), conn)
	}()

	auths, closeAuth, err := buildAuth(model.AuthAgent, "tester", "", "", sock, false, nil)
	if err != nil {
		t.Fatalf("buildAuth: %v", err)
	}
	if closeAuth == nil || len(auths) != 1 {
		t.Fatalf("agent 认证应产出 1 个 auth 方法与非空 closer，实际 %v", auths)
	}
	closeAuth()

	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("agent 连接未随 closer 关闭（FD 泄漏）")
	}
}

func startCustomSSHServer(t *testing.T, handler func(ch ssh.Channel, reqs <-chan *ssh.Request)) (string, func()) {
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
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "tester" && string(pass) == "secret" {
				return nil, nil
			}
			return nil, fmt.Errorf("rejected")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					if nc.ChannelType() != "session" {
						_ = nc.Reject(ssh.UnknownChannelType, "only session")
						continue
					}
					ch, chReqs, err := nc.Accept()
					if err != nil {
						continue
					}
					go handler(ch, chReqs)
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

// 纯终端模式不得注入 POSIX bootstrap 脚本，且必须立刻透传远端输出（交换机/堡垒机菜单）。
func TestPureTerminalSkipsBootstrapAndStreamsImmediately(t *testing.T) {
	var receivedInput atomic.Bool
	addr, stop := startCustomSSHServer(t, func(ch ssh.Channel, reqs <-chan *ssh.Request) {
		defer ch.Close()
		for req := range reqs {
			switch req.Type {
			case "pty-req":
				_ = req.Reply(true, nil)
			case "shell":
				_ = req.Reply(true, nil)
				_, _ = io.WriteString(ch, "SWITCH-MENU> ")
				buf := make([]byte, 256)
				for {
					n, err := ch.Read(buf)
					if n > 0 {
						receivedInput.Store(true)
					}
					if err != nil {
						return
					}
				}
			default:
				_ = req.Reply(false, nil)
			}
		}
	})
	defer stop()

	host, port := splitAddr(t, addr)
	rec := newRecorder()
	m := NewManager()
	rec.attach(m)

	info, err := m.Open(Config{
		AssetID:         "pure-1",
		Host:            host,
		Port:            port,
		User:            "tester",
		AuthType:        model.AuthPassword,
		Secret:          "secret",
		EnabledPureTerm: true,
		KnownHostsPath:  filepath.Join(t.TempDir(), "known_hosts"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer m.Close(info.ID)
	if err := m.Ready(info.ID); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	waitFor(t, "pure terminal banner", func() bool {
		return strings.Contains(rec.output(), "SWITCH-MENU>")
	})
	time.Sleep(250 * time.Millisecond)
	if receivedInput.Load() {
		t.Fatal("纯终端模式不应自动向远端注入任何 bootstrap 命令")
	}
}

// 普通模式下如果远端是非 POSIX shell/菜单永不返回 bootstrapMarker，超时兜底必须放行输出而不是永久黑屏。
func TestBootstrapTimeoutFlushesNonPosixOutput(t *testing.T) {
	addr, stop := startCustomSSHServer(t, func(ch ssh.Channel, reqs <-chan *ssh.Request) {
		defer ch.Close()
		for req := range reqs {
			switch req.Type {
			case "pty-req":
				_ = req.Reply(true, nil)
			case "shell":
				_ = req.Reply(true, nil)
				_, _ = io.WriteString(ch, "NON-POSIX-BANNER> ")
				_, _ = io.Copy(io.Discard, ch)
				return
			default:
				_ = req.Reply(false, nil)
			}
		}
	})
	defer stop()

	host, port := splitAddr(t, addr)
	rec := newRecorder()
	m := NewManager()
	m.bootstrapTimeout = 120 * time.Millisecond
	rec.attach(m)

	info, err := m.Open(Config{
		AssetID:        "nonposix-1",
		Host:           host,
		Port:           port,
		User:           "tester",
		AuthType:       model.AuthPassword,
		Secret:         "secret",
		KnownHostsPath: filepath.Join(t.TempDir(), "known_hosts"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer m.Close(info.ID)
	if err := m.Ready(info.ID); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	waitFor(t, "fallback banner after bootstrap timeout", func() bool {
		return strings.Contains(rec.output(), "NON-POSIX-BANNER>")
	})
}

// RunCommandWithTimeout 在远端挂死时必须在超时后取消并返回错误，避免协程与前端永久阻塞。
func TestRunCommandWithTimeoutCancelsHungRemote(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	addr, stop := startCustomSSHServer(t, func(ch ssh.Channel, reqs <-chan *ssh.Request) {
		defer ch.Close()
		for req := range reqs {
			switch req.Type {
			case "pty-req":
				_ = req.Reply(true, nil)
			case "shell":
				_ = req.Reply(true, nil)
				_, _ = io.Copy(io.Discard, ch)
				return
			case "exec":
				_ = req.Reply(true, nil)
				_, _ = io.WriteString(ch, "partial-before-hang")
				<-release
				return
			default:
				_ = req.Reply(false, nil)
			}
		}
	})
	defer stop()

	host, port := splitAddr(t, addr)
	m := NewManager()
	info, err := m.Open(Config{
		AssetID:         "hung-1",
		Host:            host,
		Port:            port,
		User:            "tester",
		AuthType:        model.AuthPassword,
		Secret:          "secret",
		EnabledPureTerm: true,
		KnownHostsPath:  filepath.Join(t.TempDir(), "known_hosts"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer m.Close(info.ID)

	start := time.Now()
	_, err = m.RunCommandWithTimeout(info.ID, "sleep 60", 150*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("期望超时错误，实际 err=%v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("超时取消耗时过长：%v", elapsed)
	}
}

// 设置界面暴露的所有字符集都必须可初始化并完成双向转码。
func TestNewCodecSupportsAllDeclaredCharsets(t *testing.T) {
	for _, cs := range []string{"", "auto", "UTF-8", "utf-8"} {
		c, err := newCodec(cs)
		if err != nil || c != nil {
			t.Fatalf("newCodec(%q) = (%v, %v), want (nil, nil)", cs, c, err)
		}
	}
	cases := []struct {
		charset string
		sample  string
	}{
		{"GBK", "运维日志测试"},
		{"GB18030", "运维日志测试"},
		{"BIG5", "運維日誌測試"},
		{"ISO-8859-1", "café résumé"},
	}
	for _, tc := range cases {
		c, err := newCodec(tc.charset)
		if err != nil || c == nil {
			t.Fatalf("newCodec(%q) failed: %v", tc.charset, err)
		}
		enc, _, err := transform.Bytes(c.encoder, []byte(tc.sample))
		if err != nil {
			t.Fatalf("encode %s: %v", tc.charset, err)
		}
		dec, _, err := transform.Bytes(c.newDecoder(), enc)
		if err != nil || string(dec) != tc.sample {
			t.Fatalf("round-trip %s: got %q err=%v, want %q", tc.charset, string(dec), err, tc.sample)
		}
	}
}

// SFTPWriteFile 必须走原子临时文件替换并保留原文件权限位，不残留 .part 文件。
func TestSFTPWriteFileAtomicAndPreservesPermissions(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "nginx.conf")
	if err := os.WriteFile(target, []byte("old-config\n"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o750); err != nil {
		t.Fatal(err)
	}

	serverAddr, stop := startRichServer(t, root)
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	if err := m.SFTPWriteFile(id, target, "new-config\n"); err != nil {
		t.Fatalf("SFTPWriteFile: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "new-config\n" {
		t.Fatalf("content mismatch: got %q err=%v", got, err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("file mode changed: got %o, want 750", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatalf("expected no leftover temp files, found %d entries", len(entries))
	}
}

// sftpFor 首次打开失败不能永久锁死，服务端恢复后再次调用必须成功。
func TestSFTPForRetriesAfterTransientFailure(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	addr, stop := startCustomSSHServer(t, func(ch ssh.Channel, reqs <-chan *ssh.Request) {
		for req := range reqs {
			switch req.Type {
			case "pty-req":
				_ = req.Reply(true, nil)
			case "shell":
				_ = req.Reply(true, nil)
				go func() {
					_, _ = io.Copy(io.Discard, ch)
					_ = ch.Close()
				}()
				return
			case "subsystem":
				if len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp" {
					if attempts.Add(1) == 1 {
						_ = req.Reply(false, nil)
						_ = ch.Close()
						return
					}
					_ = req.Reply(true, nil)
					go func() {
						srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(root))
						if err == nil {
							_ = srv.Serve()
						}
						_ = ch.Close()
					}()
					return
				}
				_ = req.Reply(false, nil)
			default:
				_ = req.Reply(false, nil)
			}
		}
		_ = ch.Close()
	})
	defer stop()

	host, port := splitAddr(t, addr)
	m := NewManager()
	info, err := m.Open(Config{
		AssetID:         "sftp-retry",
		Host:            host,
		Port:            port,
		User:            "tester",
		AuthType:        model.AuthPassword,
		Secret:          "secret",
		EnabledPureTerm: true,
		KnownHostsPath:  filepath.Join(t.TempDir(), "known_hosts"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer m.Close(info.ID)

	if _, err := m.SFTPList(info.ID, root); err == nil {
		t.Fatal("首次 SFTP 子系统被拒绝时应报错")
	}
	entries, err := m.SFTPList(info.ID, root)
	if err != nil {
		t.Fatalf("SFTP 恢复后重试应成功，实际失败: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "ok.txt" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}

func TestBuildSFTPSudoCommandCoversDistros(t *testing.T) {
	pwCmd := buildSFTPSudoCommand("", false)
	for _, want := range []string{"/usr/lib/openssh/sftp-server", "/usr/libexec/openssh/sftp-server", "sudo -S -p"} {
		if !strings.Contains(pwCmd, want) {
			t.Fatalf("password sudo command missing %q: %s", want, pwCmd)
		}
	}
	nopassCmd := buildSFTPSudoCommand("", true)
	if !strings.Contains(nopassCmd, "sudo -n") || strings.Contains(nopassCmd, "sudo -S") {
		t.Fatalf("passwordless sudo command wrong: %s", nopassCmd)
	}
}

// ProxyHTTPS 必须与代理服务器建立 TLS 握手（首字节 0x16 0x03），而不能明文发 CONNECT。
func TestDialHTTPSProxyInitiatesTLSHandshake(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	firstBytes := make(chan []byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 5)
		n, _ := io.ReadFull(conn, buf)
		firstBytes <- buf[:n]
	}()

	host, port := splitAddr(t, ln.Addr().String())
	_, _ = dialHTTPProxy(ProxyConfig{
		Method: model.ProxyHTTPS,
		Host:   host,
		Port:   port,
	}, "10.0.0.1:22", 2*time.Second)

	select {
	case b := <-firstBytes:
		// TLS record layer: ContentType=22 (Handshake, 0x16), LegacyVersion=0x03 0x01..0x03
		if len(b) < 2 || b[0] != 0x16 || b[1] != 0x03 {
			t.Fatalf("ProxyHTTPS 未发起 TLS 握手，收到明文前缀 %x (%q)", b, string(b))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未收到代理连接请求")
	}
}
