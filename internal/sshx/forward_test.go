package sshx

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"hexshell/internal/model"
)

// startRichServer runs an in-process SSH server that supports an interactive
// shell, the SFTP subsystem and direct-tcpip forwarding, which is what the
// SFTP and tunnel features need to be exercised end to end.
func startRichServer(t *testing.T, sftpRoot string) (addr string, stop func()) {
	t.Helper()
	addr, stop, _ = startRichServerFull(t, sftpRoot)
	return addr, stop
}

// startRichServerFull additionally returns the recorder that captures anything
// an elevated (sudo) channel sent before its SFTP protocol began.
func startRichServerFull(t *testing.T, sftpRoot string) (addr string, stop func(), rec *sudoRecorder) {
	t.Helper()
	rec = &sudoRecorder{}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("host key: %v", err)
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
			return nil, errRejected
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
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
			// Connection goroutines are intentionally not joined: a test may
			// still hold a live session when it tears the listener down.
			go func() {
				defer conn.Close()
				sconn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					switch newChan.ChannelType() {
					case "session":
						ch, chReqs, err := newChan.Accept()
						if err != nil {
							continue
						}
						go serveRichSession(ch, chReqs, sftpRoot, rec)
					case "direct-tcpip":
						go serveDirectTCPIP(newChan)
					default:
						_ = newChan.Reject(ssh.UnknownChannelType, "unsupported")
					}
				}
			}()
		}
	}()

	return ln.Addr().String(), func() {
		_ = ln.Close()
		wg.Wait()
	}, rec
}

var errRejected = &authRejected{}

type authRejected struct{}

func (a *authRejected) Error() string { return "password rejected" }

func serveRichSession(ch ssh.Channel, reqs <-chan *ssh.Request, sftpRoot string, rec *sudoRecorder) {
	for req := range reqs {
		switch req.Type {
		case "pty-req", "window-change":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go func() {
				_, _ = io.WriteString(ch, "BANNER-READY\r\n")
				buf := make([]byte, 4096)
				for {
					n, err := ch.Read(buf)
					if n > 0 {
						_, _ = ch.Write([]byte("echo:" + string(buf[:n])))
					}
					if err != nil {
						return
					}
				}
			}()
		case "exec":
			var payload struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			// Stand in for `sudo -S -p '' /usr/lib/openssh/sftp-server`.
			if strings.Contains(payload.Command, "sftp-server") {
				_ = req.Reply(true, nil)
				go serveSudoSFTP(ch, sftpRoot, rec)
				return
			}
			_ = req.Reply(false, nil)
		case "subsystem":
			if len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp" {
				_ = req.Reply(true, nil)
				go func() {
					server, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(sftpRoot))
					if err == nil {
						_ = server.Serve()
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
}

// sudoRecorder remembers the password line the client sent before the SFTP
// protocol started on an elevated channel.
type sudoRecorder struct {
	mu        sync.Mutex
	passwords []string
}

func (r *sudoRecorder) record(password string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.passwords = append(r.passwords, password)
}

func (r *sudoRecorder) first() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.passwords) == 0 {
		return ""
	}
	return r.passwords[0]
}

// readWriteCloser adapts a buffered reader plus the channel into the
// io.ReadWriteCloser the SFTP server needs.
type readWriteCloser struct {
	io.Reader
	io.Writer
}

func (readWriteCloser) Close() error { return nil }

// serveSudoSFTP consumes the sudo password line and then speaks SFTP, exactly
// like `sudo -S` would on a real host.
func serveSudoSFTP(ch ssh.Channel, root string, rec *sudoRecorder) {
	reader := bufio.NewReader(ch)
	line, err := reader.ReadString('\n')
	if err != nil {
		_ = ch.Close()
		return
	}
	if rec != nil {
		rec.record(strings.TrimRight(line, "\r\n"))
	}
	server, err := sftp.NewServer(readWriteCloser{reader, ch}, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		_ = ch.Close()
		return
	}
	_ = server.Serve()
	_ = ch.Close()
}

// serveDirectTCPIP implements the forwarding side of -L/-D tunnels.
func serveDirectTCPIP(newChan ssh.NewChannel) {
	type directTCPIP struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	var payload directTCPIP
	if err := ssh.Unmarshal(newChan.ExtraData(), &payload); err != nil {
		_ = newChan.Reject(ssh.ConnectionFailed, "bad payload")
		return
	}
	target := net.JoinHostPort(payload.Host, itoa(int(payload.Port)))
	remote, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		_ = newChan.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := newChan.Accept()
	if err != nil {
		remote.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	copyStreams(ch, remote)
	remote.Close()
	ch.Close()
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func openTestSession(t *testing.T, serverAddr, knownHosts string) (*Manager, string) {
	t.Helper()
	host, port := splitAddr(t, serverAddr)
	m := NewManager()
	info, err := m.Open(Config{
		AssetID:        "asset-tunnel",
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
	t.Cleanup(func() { _ = m.Close(info.ID) })
	if err := m.Ready(info.ID); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	return m, info.ID
}

// startEchoServer replies with an upper-case-free echo of whatever it receives.
func startEchoServer(t *testing.T) (addr string, stop func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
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
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close(); wg.Wait() }
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// TestSFTPSudoRunsSubsystemAsRoot verifies SFTP-SUDO: the SFTP subsystem is
// started through sudo, the password is consumed as the first line of the
// channel, and file operations then run on that elevated channel.
func TestSFTPSudoRunsSubsystemAsRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "rootonly.txt"), []byte("top secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	serverAddr, stop, rec := startRichServerFull(t, root)
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	// Without a password nothing is attempted.
	if err := m.SFTPSudo(id, "", ""); err == nil {
		t.Fatal("expected an error when no sudo password is available")
	}
	if m.SudoActive(id) {
		t.Fatal("a failed elevation must not be reported as active")
	}

	if err := m.SFTPSudo(id, "secret", ""); err != nil {
		t.Fatalf("SFTPSudo: %v", err)
	}
	if !m.SudoActive(id) {
		t.Fatal("SudoActive should be true after a successful elevation")
	}

	entries, err := m.SFTPList(id, root)
	if err != nil {
		t.Fatalf("SFTPList over the elevated channel: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "rootonly.txt" {
		t.Fatalf("unexpected elevated listing: %+v", entries)
	}

	// The password must be the very first line; SFTP traffic follows it.
	if got := rec.first(); got != "secret" {
		t.Fatalf("server received %q as the first line, want the sudo password", got)
	}

	// Reading a file through the elevated channel round-trips.
	text, err := m.SFTPReadFile(id, filepath.Join(root, "rootonly.txt"), 1024)
	if err != nil {
		t.Fatalf("SFTPReadFile over the elevated channel: %v", err)
	}
	if text != "top secret\n" {
		t.Fatalf("read %q", text)
	}

	// Closing releases the elevated channel as well.
	m.SFTPClose(id)
	if m.SudoActive(id) {
		t.Fatal("SudoActive should be false after SFTPClose")
	}
}

func TestSFTPOperations(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcContent := []byte("hello sftp\nsecond line\n")
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), srcContent, 0o644); err != nil {
		t.Fatal(err)
	}

	serverAddr, stop := startRichServer(t, root)
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	home, err := m.SFTPHome(id)
	if err != nil {
		t.Fatalf("SFTPHome: %v", err)
	}
	if home == "" {
		t.Fatal("SFTPHome returned an empty path")
	}

	entries, err := m.SFTPList(id, root)
	if err != nil {
		t.Fatalf("SFTPList: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d (%+v)", len(entries), entries)
	}
	if !entries[0].Dir {
		t.Fatalf("directories should sort first, got %+v", entries[0])
	}

	// Download and compare bytes.
	localDir := t.TempDir()
	rec, err := m.SFTPDownload(id, filepath.Join(root, "hello.txt"), localDir)
	if err != nil {
		t.Fatalf("SFTPDownload: %v", err)
	}
	if rec.Direction != "download" || rec.Size != int64(len(srcContent)) {
		t.Fatalf("unexpected sync record: %+v", rec)
	}
	got, err := os.ReadFile(filepath.Join(localDir, "hello.txt"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if !bytes.Equal(got, srcContent) {
		t.Fatalf("downloaded content differs: %q", got)
	}
	if _, err := os.Stat(filepath.Join(localDir, "hello.txt.part")); err == nil {
		t.Fatal("temporary .part file should have been renamed away")
	}

	// Upload a new file, then read it back through SFTP.
	localFile := filepath.Join(t.TempDir(), "upload.txt")
	payload := []byte("uploaded from the client\n")
	if err := os.WriteFile(localFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SFTPUpload(id, localFile, root, false); err != nil {
		t.Fatalf("SFTPUpload: %v", err)
	}
	remoteUploaded, err := os.ReadFile(filepath.Join(root, "upload.txt"))
	if err != nil {
		t.Fatalf("read uploaded file: %v", err)
	}
	if !bytes.Equal(remoteUploaded, payload) {
		t.Fatalf("uploaded content differs: %q", remoteUploaded)
	}

	// Refusing to overwrite is the safe default.
	if _, err := m.SFTPUpload(id, localFile, root, false); err == nil {
		t.Fatal("expected the second upload to be refused without overwrite")
	}
	if _, err := m.SFTPUpload(id, localFile, root, true); err != nil {
		t.Fatalf("SFTPUpload with overwrite: %v", err)
	}

	// mkdir / rename / write / read / delete.
	if err := m.SFTPMkdir(id, filepath.Join(root, "newdir")); err != nil {
		t.Fatalf("SFTPMkdir: %v", err)
	}
	if err := m.SFTPRename(id, filepath.Join(root, "upload.txt"), filepath.Join(root, "renamed.txt")); err != nil {
		t.Fatalf("SFTPRename: %v", err)
	}
	target := filepath.Join(root, "written.txt")
	if err := m.SFTPWriteFile(id, target, "written by api\n"); err != nil {
		t.Fatalf("SFTPWriteFile: %v", err)
	}
	text, err := m.SFTPReadFile(id, target, 1024)
	if err != nil {
		t.Fatalf("SFTPReadFile: %v", err)
	}
	if text != "written by api\n" {
		t.Fatalf("read back %q", text)
	}

	// Deployment logs are read incrementally: opening starts at the tail,
	// appends continue at the previous byte offset, and restart truncation asks
	// the UI to replace its display.
	if err := os.WriteFile(target, []byte("line 1\nline 2\nline 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tail, err := m.SFTPTailFile(id, target, -1, 7)
	if err != nil {
		t.Fatalf("SFTPTailFile initial read: %v", err)
	}
	if tail.Content != "line 3\n" || !tail.Truncated || tail.NextOffset != tail.Size {
		t.Fatalf("unexpected initial tail: %+v", tail)
	}
	f, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("line 4\n"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
	next, err := m.SFTPTailFile(id, target, tail.NextOffset, 1024)
	if err != nil {
		t.Fatalf("SFTPTailFile incremental read: %v", err)
	}
	if next.Content != "line 4\n" || next.Reset || next.Truncated {
		t.Fatalf("unexpected incremental tail: %+v", next)
	}
	if err := os.WriteFile(target, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reset, err := m.SFTPTailFile(id, target, next.NextOffset, 1024)
	if err != nil {
		t.Fatalf("SFTPTailFile after truncation: %v", err)
	}
	if reset.Content != "new\n" || !reset.Reset {
		t.Fatalf("unexpected reset tail: %+v", reset)
	}
	if err := m.SFTPDelete(id, target, false); err != nil {
		t.Fatalf("SFTPDelete file: %v", err)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("file should have been deleted")
	}

	// A non-empty directory needs the recursive flag.
	if err := os.WriteFile(filepath.Join(root, "newdir", "inner.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.SFTPDelete(id, filepath.Join(root, "newdir"), false); err == nil {
		t.Fatal("expected non-empty directory removal to fail")
	}
	if err := m.SFTPDelete(id, filepath.Join(root, "newdir"), true); err != nil {
		t.Fatalf("recursive delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "newdir")); err == nil {
		t.Fatal("directory should have been removed recursively")
	}
}

func TestLocalTunnelForwardsTraffic(t *testing.T) {
	serverAddr, stop := startRichServer(t, t.TempDir())
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	echoAddr, stopEcho := startEchoServer(t)
	defer stopEcho()
	echoHost, echoPort := splitAddr(t, echoAddr)

	bindPort := freePort(t)
	status, err := m.StartTunnel(id, model.Tunnel{
		ID: "t1", Name: "echo", Type: model.TunnelLocal, BindIP: "127.0.0.1",
		BindPort: bindPort, TargetHost: echoHost, TargetPort: echoPort,
	})
	if err != nil {
		t.Fatalf("StartTunnel: %v", err)
	}
	if status.State != "running" {
		t.Fatalf("unexpected tunnel status: %+v", status)
	}
	defer func() { _ = m.StopTunnel(id, "t1") }()

	// Give the listener a moment, then push bytes through it.
	conn := dialWithRetry(t, net.JoinHostPort("127.0.0.1", itoa(bindPort)))
	defer conn.Close()
	if _, err := conn.Write([]byte("ping-through-tunnel")); err != nil {
		t.Fatalf("write through tunnel: %v", err)
	}
	buf := make([]byte, 64)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read through tunnel: %v", err)
	}
	if string(buf[:n]) != "ping-through-tunnel" {
		t.Fatalf("tunnel echoed %q", buf[:n])
	}

	if err := m.StopTunnel(id, "t1"); err != nil {
		t.Fatalf("StopTunnel: %v", err)
	}
	if conn2, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoa(bindPort)), 300*time.Millisecond); err == nil {
		conn2.Close()
		t.Fatal("the listener should be closed after StopTunnel")
	}
}

func TestSocks5TunnelForwardsTraffic(t *testing.T) {
	serverAddr, stop := startRichServer(t, t.TempDir())
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	echoAddr, stopEcho := startEchoServer(t)
	defer stopEcho()

	bindPort := freePort(t)
	if _, err := m.StartTunnel(id, model.Tunnel{
		ID: "d1", Name: "socks", Type: model.TunnelLocalSOCKS5,
		BindIP: "127.0.0.1", BindPort: bindPort,
	}); err != nil {
		t.Fatalf("StartTunnel socks5: %v", err)
	}
	defer func() { _ = m.StopTunnel(id, "d1") }()

	conn := dialWithRetry(t, net.JoinHostPort("127.0.0.1", itoa(bindPort)))
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))

	// Minimal SOCKS5 negotiation: no auth, then CONNECT to the echo server.
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 2)
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatalf("socks greeting: %v", err)
	}
	if reply[0] != 0x05 || reply[1] != 0x00 {
		t.Fatalf("unexpected socks reply %v", reply)
	}
	host, port := splitAddr(t, echoAddr)
	ip := net.ParseIP(host).To4()
	if ip == nil {
		t.Fatalf("echo server should be IPv4, got %s", host)
	}
	request := []byte{0x05, 0x01, 0x00, 0x01}
	request = append(request, ip...)
	request = append(request, byte(port>>8), byte(port&0xff))
	if _, err := conn.Write(request); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		t.Fatalf("socks connect reply: %v", err)
	}
	if head[1] != 0x00 {
		t.Fatalf("socks connect refused: %v", head)
	}
	tail := make([]byte, 6)
	if _, err := io.ReadFull(conn, tail); err != nil {
		t.Fatalf("socks bind address: %v", err)
	}

	if _, err := conn.Write([]byte("socks-echo")); err != nil {
		t.Fatal(err)
	}
	out := make([]byte, 32)
	n, err := conn.Read(out)
	if err != nil {
		t.Fatalf("read through socks: %v", err)
	}
	if string(out[:n]) != "socks-echo" {
		t.Fatalf("socks tunnel echoed %q", out[:n])
	}
}

func dialWithRetry(t *testing.T, addr string) net.Conn {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 400*time.Millisecond)
		if err == nil {
			return conn
		}
		if time.Now().After(deadline) {
			t.Fatalf("could not connect to %s: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
