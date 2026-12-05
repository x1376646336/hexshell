package sshx

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"hexshell/internal/model"
)

// runningTunnel is one active port-forwarding rule.
type runningTunnel struct {
	tunnel    model.Tunnel
	sessionID string
	listener  net.Listener
	stopOnce  sync.Once
	state     string
	message   string
	startedAt time.Time
	connMu    sync.Mutex
	conns     map[net.Conn]struct{}
	closed    bool
}

// StartTunnel starts a forwarding rule on a live session.
func (m *Manager) StartTunnel(sessionID string, t model.Tunnel) (model.TunnelStatus, error) {
	s, ok := m.get(sessionID)
	if !ok {
		return model.TunnelStatus{}, fmt.Errorf("会话 %s 不存在", sessionID)
	}
	if t.BindPort <= 0 || t.BindPort > 65535 {
		return model.TunnelStatus{}, errors.New("绑定端口无效")
	}
	if t.Disabled {
		return model.TunnelStatus{}, errors.New("隧道已禁用")
	}
	if t.BindIP == "" {
		t.BindIP = "127.0.0.1"
	}
	s.tunnelMu.Lock()
	if s.closed {
		s.tunnelMu.Unlock()
		return model.TunnelStatus{}, errors.New("会话已关闭")
	}
	if existing := s.tunnels[t.ID]; existing != nil {
		if existing.state == "running" {
			st := tunnelStatus(s, existing, "running", "")
			s.tunnelMu.Unlock()
			return st, nil
		}
		delete(s.tunnels, t.ID)
		existing.close()
	}
	var listener net.Listener
	var err error
	bindAddr := net.JoinHostPort(t.BindIP, strconv.Itoa(t.BindPort))
	switch t.Type {
	case model.TunnelLocal, model.TunnelLocalSOCKS5:
		listener, err = net.Listen("tcp", bindAddr)
	case model.TunnelRemote, model.TunnelRemoteSOCKS5:
		listener, err = s.client.Listen("tcp", bindAddr)
	default:
		err = fmt.Errorf("未知隧道类型 %q", t.Type)
	}
	if err != nil {
		s.tunnelMu.Unlock()
		st := model.TunnelStatus{SessionID: sessionID, TunnelID: t.ID, AssetID: s.AssetID,
			Name: t.Name, State: "error", BindIP: t.BindIP, BindPort: t.BindPort,
			Message: fmt.Sprintf("启动失败: %v", err)}
		m.reportTunnel(st)
		return st, fmt.Errorf("启动隧道失败: %w", err)
	}
	rt := &runningTunnel{tunnel: t, sessionID: sessionID, listener: listener,
		state: "running", startedAt: time.Now().UTC(), conns: map[net.Conn]struct{}{}}
	if s.tunnels == nil {
		s.tunnels = map[string]*runningTunnel{}
	}
	s.tunnels[t.ID] = rt
	st := tunnelStatus(s, rt, "running", "")
	s.tunnelMu.Unlock()
	go m.acceptLoop(s, rt)
	m.reportTunnel(st)
	return st, nil
}

func tunnelStatus(s *Session, rt *runningTunnel, state, message string) model.TunnelStatus {
	if message == "" {
		message = describeTunnel(rt.tunnel, rt.tunnel.BindIP, rt.tunnel.BindPort)
	}
	return model.TunnelStatus{SessionID: s.ID, TunnelID: rt.tunnel.ID, AssetID: s.AssetID,
		Name: rt.tunnel.Name, State: state, Message: message, BindIP: rt.tunnel.BindIP,
		BindPort: rt.tunnel.BindPort, StartedAt: rt.startedAt.Format(time.RFC3339)}
}

func (rt *runningTunnel) close() {
	rt.stopOnce.Do(func() {
		_ = rt.listener.Close()
		rt.connMu.Lock()
		rt.closed = true
		for conn := range rt.conns {
			_ = conn.Close()
		}
		rt.connMu.Unlock()
	})
}

func describeTunnel(t model.Tunnel, bindIP string, bindPort int) string {
	switch t.Type {
	case model.TunnelLocal:
		return fmt.Sprintf("本地 %s:%d → %s:%d", bindIP, bindPort, t.TargetHost, t.TargetPort)
	case model.TunnelRemote:
		return fmt.Sprintf("远程 %s:%d → 本机 %s:%d", bindIP, bindPort, t.TargetHost, t.TargetPort)
	case model.TunnelLocalSOCKS5:
		return fmt.Sprintf("本地 SOCKS5 %s:%d", bindIP, bindPort)
	case model.TunnelRemoteSOCKS5:
		return fmt.Sprintf("远程 SOCKS5 %s:%d", bindIP, bindPort)
	}
	return "运行中"
}

func (m *Manager) acceptLoop(s *Session, rt *runningTunnel) {
	for {
		conn, err := rt.listener.Accept()
		if err != nil {
			s.tunnelMu.Lock()
			active := !s.closed && s.tunnels[rt.tunnel.ID] == rt
			if active {
				// Keep the user's running intent until explicit stop or session teardown.
				// Remote listeners can fail before the SSH closed event arrives.
				rt.state = "error"
				rt.message = "隧道监听已中断：" + err.Error()
			}
			s.tunnelMu.Unlock()
			if active {
				rt.close()
				m.reportTunnel(tunnelStatus(s, rt, "error", "隧道监听已中断："+err.Error()))
			}
			return
		}
		rt.connMu.Lock()
		if rt.closed {
			rt.connMu.Unlock()
			_ = conn.Close()
			return
		}
		rt.conns[conn] = struct{}{}
		rt.connMu.Unlock()
		go m.handleTunnelConn(s, rt, conn)
	}
}

func (m *Manager) handleTunnelConn(s *Session, rt *runningTunnel, conn net.Conn) {
	defer func() {
		_ = conn.Close()
		rt.connMu.Lock()
		delete(rt.conns, conn)
		rt.connMu.Unlock()
	}()
	t := rt.tunnel

	switch t.Type {
	case model.TunnelLocal:
		remote, err := s.client.Dial("tcp", net.JoinHostPort(t.TargetHost, strconv.Itoa(t.TargetPort)))
		if err != nil {
			return
		}
		defer remote.Close()
		copyBoth(conn, remote)

	case model.TunnelLocalSOCKS5:
		target, err := socks5Handshake(conn, "", "")
		if err != nil {
			return
		}
		remote, err := s.client.Dial("tcp", target)
		if err != nil {
			_ = socks5Reply(conn, false)
			return
		}
		defer remote.Close()
		if err := socks5Reply(conn, true); err != nil {
			return
		}
		copyBoth(conn, remote)

	case model.TunnelRemote:
		local, err := net.DialTimeout("tcp", net.JoinHostPort(t.TargetHost, strconv.Itoa(t.TargetPort)), 10*time.Second)
		if err != nil {
			return
		}
		defer local.Close()
		copyBoth(conn, local)

	case model.TunnelRemoteSOCKS5:
		target, err := socks5Handshake(conn, "", "")
		if err != nil {
			return
		}
		local, err := net.DialTimeout("tcp", target, 10*time.Second)
		if err != nil {
			_ = socks5Reply(conn, false)
			return
		}
		defer local.Close()
		if err := socks5Reply(conn, true); err != nil {
			return
		}
		copyBoth(conn, local)
	}
}

// StopTunnel stops one forwarding rule.
func (m *Manager) StopTunnel(sessionID, tunnelID string) error {
	s, ok := m.get(sessionID)
	if !ok {
		return fmt.Errorf("会话 %s 不存在", sessionID)
	}
	s.tunnelMu.Lock()
	rt, found := s.tunnels[tunnelID]
	if found {
		delete(s.tunnels, tunnelID)
	}
	s.tunnelMu.Unlock()
	if !found || rt == nil {
		return nil
	}
	rt.close()
	m.reportTunnel(tunnelStatus(s, rt, "stopped", "已停止"))
	return nil
}

// TunnelStatuses reports every running tunnel across sessions.
func (m *Manager) TunnelStatuses() []model.TunnelStatus {
	m.mu.RLock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.RUnlock()

	out := []model.TunnelStatus{}
	for _, s := range sessions {
		s.tunnelMu.Lock()
		for _, rt := range s.tunnels {
			if rt == nil {
				continue
			}
			out = append(out, tunnelStatus(s, rt, rt.state, rt.message))
		}
		s.tunnelMu.Unlock()
	}
	return out
}

// AutoStartTunnels starts every rule marked for automatic startup.
func (m *Manager) AutoStartTunnels(sessionID string, tunnels []model.Tunnel) []model.TunnelStatus {
	var out []model.TunnelStatus
	for _, t := range tunnels {
		if !t.AutoStart || t.Disabled {
			continue
		}
		if st, err := m.StartTunnel(sessionID, t); err == nil {
			out = append(out, st)
		} else {
			out = append(out, model.TunnelStatus{
				SessionID: sessionID, TunnelID: t.ID, Name: t.Name, State: "error", Message: err.Error(),
			})
		}
	}
	return out
}

func (m *Manager) stopSessionTunnels(s *Session) []string {
	s.tunnelMu.Lock()
	s.closed = true
	tunnels := s.tunnels
	s.tunnels = map[string]*runningTunnel{}
	s.tunnelMu.Unlock()
	ids := make([]string, 0, len(tunnels))
	for id, rt := range tunnels {
		if rt != nil && rt.listener != nil {
			ids = append(ids, id)
			rt.close()
			m.reportTunnel(tunnelStatus(s, rt, "stopped", "所属 SSH 会话已断开"))
		}
	}
	return ids
}

func (m *Manager) reportTunnel(st model.TunnelStatus) {
	if m.OnTunnel != nil {
		m.OnTunnel(st)
	}
}

// ClientFor exposes the underlying SSH client for callers that need it (for
// example running a one-off command).
func (m *Manager) ClientFor(sessionID string) (*ssh.Client, bool) {
	s, ok := m.get(sessionID)
	if !ok {
		return nil, false
	}
	return s.client, true
}
