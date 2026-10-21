package sshx

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh/agent"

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
