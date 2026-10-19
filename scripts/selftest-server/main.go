// Command hexshell-selftest-server is a throwaway SSH server used by
// scripts/selftest.sh to verify the HexShell terminal end to end: it accepts a
// password, opens a shell, and echoes each input line back with an "echo:"
// marker the self-test asserts on. It is deliberately tiny and does not ship
// with the application.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func main() {
	port := os.Getenv("HEXSHELL_SELFTEST_PORT")
	if port == "" {
		port = "2222"
	}
	user := os.Getenv("HEXSHELL_SELFTEST_USER")
	if user == "" {
		user = "tester"
	}
	password := os.Getenv("HEXSHELL_SELFTEST_PASSWORD")
	if password == "" {
		password = "secret"
	}

	// The SFTP root backs the file-browser and upload assertions.
	rootDir, err := os.MkdirTemp("", "hexshell-selftest-sftp-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create sftp root: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Join(rootDir, "docs"), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create sftp subdir: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "welcome.txt"), []byte("hexshell selftest server\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "create sftp sample: %v\n", err)
		os.Exit(1)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate host key: %v\n", err)
		os.Exit(1)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "signer: %v\n", err)
		os.Exit(1)
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == user && string(pass) == password {
				return nil, nil
			}
			return nil, fmt.Errorf("password rejected")
		},
	}
	cfg.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("READY addr=%s fingerprint=%s sftp_root=%s\n",
		listener.Addr(), ssh.FingerprintSHA256(signer.PublicKey()), rootDir)

	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go handle(conn, cfg, rootDir)
	}
}

func handle(conn net.Conn, cfg *ssh.ServerConfig, sftpRoot string) {
	defer conn.Close()
	serverConn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer serverConn.Close()
	go ssh.DiscardRequests(reqs)

	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "session only")
			continue
		}
		ch, chReqs, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go serveShell(ch, chReqs, sftpRoot)
	}
}

func serveShell(ch ssh.Channel, reqs <-chan *ssh.Request, sftpRoot string) {
	for req := range reqs {
		switch req.Type {
		case "pty-req", "window-change":
			_ = req.Reply(true, nil)
		case "subsystem":
			if len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp" {
				_ = req.Reply(true, nil)
				// The SFTP server owns the channel from here; returning through
				// a deferred ch.Close() would kill the session immediately.
				go serveSFTP(ch, sftpRoot)
				return
			}
			_ = req.Reply(false, nil)
		case "exec":
			var payload struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			// Stand in for `sudo -S -p '' /usr/lib/openssh/sftp-server`: consume
			// the password line, then speak SFTP on the same channel.
			if strings.Contains(payload.Command, "sftp-server") {
				_ = req.Reply(true, nil)
				go serveSudoSFTP(ch, sftpRoot)
				return
			}
			_ = req.Reply(false, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go serveEchoShell(ch)
		default:
			_ = req.Reply(false, nil)
		}
	}
	_ = ch.Close()
}

func serveSFTP(ch ssh.Channel, root string) {
	server, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		_ = ch.Close()
		return
	}
	_ = server.Serve()
	_ = ch.Close()
}

// readWriteCloser adapts a buffered reader plus the channel for the SFTP server.
type readWriteCloser struct {
	io.Reader
	io.Writer
}

func (readWriteCloser) Close() error { return nil }

// serveSudoSFTP mimics `sudo -S`: the first line on the channel is the password,
// everything after it is the SFTP protocol.
func serveSudoSFTP(ch ssh.Channel, root string) {
	reader := bufio.NewReader(ch)
	line, err := reader.ReadString('\n')
	if err != nil {
		_ = ch.Close()
		return
	}
	fmt.Printf("SUDO password line received=%t\n", strings.TrimSpace(line) != "")
	server, err := sftp.NewServer(readWriteCloser{reader, ch}, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		_ = ch.Close()
		return
	}
	_ = server.Serve()
	_ = ch.Close()
}

func serveEchoShell(ch ssh.Channel) {
	_, _ = io.WriteString(ch, "HexShell selftest server ready\r\n$ ")
	buf := make([]byte, 1024)
	for {
		n, err := ch.Read(buf)
		if n > 0 {
			line := strings.TrimRight(string(buf[:n]), "\r\n")
			// The fixture does not run a real shell, so explicitly reproduce the
			// OSC marker emitted by HexShell's hidden bootstrap command. Without it
			// the client correctly keeps startup output buffered forever.
			if strings.Contains(line, "hexshell-bootstrap") {
				_, _ = io.WriteString(ch, "\r\n\x1b]777;hexshell-bootstrap\x07$ ")
				continue
			}
			_, _ = io.WriteString(ch, line)
			_, _ = io.WriteString(ch, "\r\necho:"+line+"\r\n$ ")
		}
		if err != nil {
			return
		}
	}
}
