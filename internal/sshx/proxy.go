package sshx

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"hexshell/internal/model"
)

// bufferedConn preserves bytes already read into the header reader.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// dialHTTPProxy performs an HTTP CONNECT tunnel, optionally with basic auth.
// When Method is ProxyHTTPS it establishes TLS to the proxy server before
// sending CONNECT.
func dialHTTPProxy(cfg ProxyConfig, target string, timeout time.Duration) (net.Conn, error) {
	addr := hostPort(cfg.Host, cfg.Port)
	var (
		conn net.Conn
		err  error
	)
	if cfg.Method == model.ProxyHTTPS {
		dialer := &net.Dialer{Timeout: timeout}
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: cfg.Host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = net.DialTimeout("tcp", addr, timeout)
	}
	if err != nil {
		return nil, fmt.Errorf("连接代理 %s: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))

	req := strings.Builder{}
	req.WriteString("CONNECT " + target + " HTTP/1.1\r\n")
	req.WriteString("Host: " + target + "\r\n")
	if cfg.User != "" {
		token := base64.StdEncoding.EncodeToString([]byte(cfg.User + ":" + cfg.Password))
		req.WriteString("Proxy-Authorization: Basic " + token + "\r\n")
	}
	req.WriteString("Proxy-Connection: Keep-Alive\r\n\r\n")

	if _, err := conn.Write([]byte(req.String())); err != nil {
		conn.Close()
		return nil, fmt.Errorf("发送 CONNECT 失败: %w", err)
	}

	reader := bufio.NewReader(conn)
	status, err := reader.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("读取代理响应失败: %w", err)
	}
	if !strings.Contains(status, " 200") {
		conn.Close()
		return nil, fmt.Errorf("代理拒绝 CONNECT: %s", strings.TrimSpace(status))
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("读取代理响应头失败: %w", err)
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	_ = conn.SetDeadline(time.Time{})
	if reader.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: reader}, nil
	}
	return conn, nil
}

// dialSOCKS5Proxy tunnels through a SOCKS5 proxy.
func dialSOCKS5Proxy(cfg ProxyConfig, target string, timeout time.Duration) (net.Conn, error) {
	addr := hostPort(cfg.Host, cfg.Port)
	var auth *proxy.Auth
	if cfg.User != "" {
		auth = &proxy.Auth{User: cfg.User, Password: cfg.Password}
	}
	dialer, err := proxy.SOCKS5("tcp", addr, auth, &net.Dialer{Timeout: timeout})
	if err != nil {
		return nil, fmt.Errorf("创建 SOCKS5 拨号器: %w", err)
	}
	conn, err := dialer.Dial("tcp", target)
	if err != nil {
		return nil, fmt.Errorf("经 SOCKS5 %s 连接 %s: %w", addr, target, err)
	}
	return conn, nil
}

// ---------- minimal SOCKS5 server (for dynamic forwarding) ----------

const (
	socksVersion   = 0x05
	socksNoAuth    = 0x00
	socksUserPass  = 0x02
	socksNoAccept  = 0xff
	socksCmdSocket = 0x01
	socksAtypIPv4  = 0x01
	socksAtypFQDN  = 0x03
	socksAtypIPv6  = 0x04
)

// socks5Handshake negotiates a SOCKS5 CONNECT and returns the requested target.
// It supports no-auth and username/password, which is what browsers offer.
func socks5Handshake(conn net.Conn, user, password string) (string, error) {
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	defer conn.SetDeadline(time.Time{})

	header := make([]byte, 2)
	if _, err := readFull(conn, header); err != nil {
		return "", err
	}
	if header[0] != socksVersion {
		return "", errors.New("不是 SOCKS5 请求")
	}
	methods := make([]byte, int(header[1]))
	if _, err := readFull(conn, methods); err != nil {
		return "", err
	}

	wantUserPass := user != ""
	chosen := byte(socksNoAccept)
	for _, m := range methods {
		if !wantUserPass && m == socksNoAuth {
			chosen = socksNoAuth
			break
		}
		if wantUserPass && m == socksUserPass {
			chosen = socksUserPass
			break
		}
	}
	if chosen == socksNoAccept {
		_, _ = conn.Write([]byte{socksVersion, socksNoAccept})
		return "", errors.New("客户端未提供可接受的认证方式")
	}
	if _, err := conn.Write([]byte{socksVersion, chosen}); err != nil {
		return "", err
	}

	if chosen == socksUserPass {
		ver := make([]byte, 1)
		if _, err := readFull(conn, ver); err != nil {
			return "", err
		}
		if ver[0] != 0x01 {
			return "", errors.New("不支持的认证版本")
		}
		ulen := make([]byte, 1)
		if _, err := readFull(conn, ulen); err != nil {
			return "", err
		}
		uname := make([]byte, int(ulen[0]))
		if _, err := readFull(conn, uname); err != nil {
			return "", err
		}
		plen := make([]byte, 1)
		if _, err := readFull(conn, plen); err != nil {
			return "", err
		}
		pass := make([]byte, int(plen[0]))
		if _, err := readFull(conn, pass); err != nil {
			return "", err
		}
		if string(uname) != user || string(pass) != password {
			_, _ = conn.Write([]byte{0x01, 0x01})
			return "", errors.New("SOCKS5 认证失败")
		}
		if _, err := conn.Write([]byte{0x01, 0x00}); err != nil {
			return "", err
		}
	}

	req := make([]byte, 4)
	if _, err := readFull(conn, req); err != nil {
		return "", err
	}
	if req[1] != socksCmdSocket {
		_, _ = conn.Write([]byte{socksVersion, 0x07, 0x00, socksAtypIPv4, 0, 0, 0, 0, 0, 0})
		return "", errors.New("只支持 CONNECT 命令")
	}

	var host string
	switch req[3] {
	case socksAtypIPv4:
		buf := make([]byte, 4)
		if _, err := readFull(conn, buf); err != nil {
			return "", err
		}
		host = net.IP(buf).String()
	case socksAtypIPv6:
		buf := make([]byte, 16)
		if _, err := readFull(conn, buf); err != nil {
			return "", err
		}
		host = net.IP(buf).String()
	case socksAtypFQDN:
		l := make([]byte, 1)
		if _, err := readFull(conn, l); err != nil {
			return "", err
		}
		buf := make([]byte, int(l[0]))
		if _, err := readFull(conn, buf); err != nil {
			return "", err
		}
		host = string(buf)
	default:
		return "", errors.New("不支持的地址类型")
	}

	portBuf := make([]byte, 2)
	if _, err := readFull(conn, portBuf); err != nil {
		return "", err
	}
	port := int(portBuf[0])<<8 | int(portBuf[1])
	return net.JoinHostPort(host, fmt.Sprintf("%d", port)), nil
}

// socks5Reply sends the CONNECT result back to the client.
func socks5Reply(conn net.Conn, ok bool) error {
	code := byte(0x00)
	if !ok {
		code = 0x05 // connection refused
	}
	_, err := conn.Write([]byte{socksVersion, code, 0x00, socksAtypIPv4, 0, 0, 0, 0, 0, 0})
	return err
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// copyBoth pumps bytes in both directions until either side closes.
func copyBoth(a, b net.Conn) { copyStreams(a, b) }

// copyStreams is the transport-agnostic form: an ssh.Channel is an
// io.ReadWriteCloser but not a net.Conn.
func copyStreams(a, b io.ReadWriteCloser) {
	done := make(chan struct{}, 2)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := a.Read(buf)
			if n > 0 {
				if _, werr := b.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		done <- struct{}{}
	}()
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := b.Read(buf)
			if n > 0 {
				if _, werr := a.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		done <- struct{}{}
	}()
	<-done
}
