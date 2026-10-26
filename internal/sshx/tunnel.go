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
}

// StartTunnel starts a forwarding rule on a live session.
func (m *Manager) StartTunnel(sessionID string, t model.Tunnel) (model.TunnelStatus, error) {
	s, ok := m.get(sessionID)
	if !ok {
		return model.TunnelStatus{}, fmt.Errorf("会话 %s 不存在", sessionID)
	}
	if t.BindPort <= 0 {
		return model.TunnelStatus{}, errors.New("绑定端口无效")
	}
	bindIP := t.BindIP
	if bindIP == "" {
		bindIP = "127.0.0.1"
	}
	bindAddr := net.JoinHostPort(bindIP, strconv.Itoa(t.BindPort))

	var (
		listener net.Listener
		err      error
	)
	switch t.Type {
	case model.TunnelLocal, model.TunnelLocalSOCKS5:
		listener, err = net.Listen("tcp", bindAddr)
	case model.TunnelRemote, model.TunnelRemoteSOCKS5:
		// Ask the remote side to listen; requires AllowTcpForwarding yes.
		listener, err = s.client.Listen("tcp", bindAddr)
	default:
		return model.TunnelStatus{}, fmt.Errorf("未知隧道类型 %q", t.Type)
	}
	if err != nil {
		st := model.TunnelStatus{
			TunnelID: t.ID, AssetID: s.AssetID, Name: t.Name, State: "error",
			BindIP: bindIP, BindPort: t.BindPort,
			Message: fmt.Sprintf("启动失败: %v", err),
		}
		m.reportTunnel(st)
		return st, fmt.Errorf("启动隧道失败: %w", err)
	}

	startedAt := time.Now().UTC()
	rt := &runningTunnel{tunnel: t, sessionID: sessionID, listener: listener, state: "running", startedAt: startedAt}
	s.tunnelMu.Lock()
	if s.tunnels == nil {
		s.tunnels = map[string]*runningTunnel{}
	}
	if existing, ok := s.tunnels[t.ID]; ok && existing != nil {
		_ = existing.listener.Close()
	}
	s.tunnels[t.ID] = rt
	s.tunnelMu.Unlock()

	go m.acceptLoop(s, rt)

	st := model.TunnelStatus{
		TunnelID: t.ID, AssetID: s.AssetID, Name: t.Name, State: "running",
		BindIP: bindIP, BindPort: t.BindPort,
		StartedAt: startedAt.Format(time.RFC3339),
		Message:   describeTunnel(t, bindIP, t.BindPort),
	}
	m.reportTunnel(st)
	return st, nil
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
			return
		}
		go m.handleTunnelConn(s, rt, conn)
	}
}

func (m *Manager) handleTunnelConn(s *Session, rt *runningTunnel, conn net.Conn) {
	defer conn.Close()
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
	_ = rt.listener.Close()
	rt.stopOnce.Do(func() { rt.state = "stopped" })

	st := model.TunnelStatus{
		TunnelID: tunnelID, AssetID: s.AssetID, Name: rt.tunnel.Name, State: "stopped",
		BindIP: rt.tunnel.BindIP, BindPort: rt.tunnel.BindPort, Message: "已停止",
		StartedAt: rt.startedAt.Format(time.RFC3339),
	}
	m.reportTunnel(st)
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
			out = append(out, model.TunnelStatus{
				TunnelID: rt.tunnel.ID, AssetID: s.AssetID, Name: rt.tunnel.Name,
				State: rt.state, Message: describeTunnel(rt.tunnel, rt.tunnel.BindIP, rt.tunnel.BindPort),
				BindIP: rt.tunnel.BindIP, BindPort: rt.tunnel.BindPort,
				StartedAt: rt.startedAt.Format(time.RFC3339),
			})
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
				TunnelID: t.ID, Name: t.Name, State: "error", Message: err.Error(),
			})
		}
	}
	return out
}

func (m *Manager) stopSessionTunnels(s *Session) {
	s.tunnelMu.Lock()
	tunnels := s.tunnels
	s.tunnels = map[string]*runningTunnel{}
	s.tunnelMu.Unlock()
	for _, rt := range tunnels {
		if rt != nil && rt.listener != nil {
			_ = rt.listener.Close()
		}
	}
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
