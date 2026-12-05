package sshx

import (
	"errors"
	"io"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"hexshell/internal/model"
)

func TestConcurrentTunnelStartIsIdempotent(t *testing.T) {
	addr, stop := startRichServer(t, t.TempDir())
	defer stop()
	m, id := openTestSession(t, addr, filepath.Join(t.TempDir(), "known_hosts"))
	rule := model.Tunnel{ID: "socks", Type: model.TunnelLocalSOCKS5, BindPort: freePort(t)}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := m.StartTunnel(id, rule)
			if err != nil || st.SessionID != id {
				t.Errorf("start: %+v, %v", st, err)
			}
		}()
	}
	wg.Wait()
	if statuses := m.TunnelStatuses(); len(statuses) != 1 {
		t.Fatalf("got %d running rules", len(statuses))
	}
	if err := m.Close(id); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StartTunnel(id, rule); err == nil {
		t.Fatal("started on closed session")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", itoa(rule.BindPort)))
	if err != nil {
		t.Fatalf("listener leaked after close: %v", err)
	}
	ln.Close()
}

func TestTransportDisconnectReportsRulesAndAllowsRecovery(t *testing.T) {
	addr, stop := startRichServer(t, t.TempDir())
	defer stop()
	m, id := openTestSession(t, addr, filepath.Join(t.TempDir(), "known_hosts"))
	echo, stopEcho := startEchoServer(t)
	defer stopEcho()
	host, port := splitAddr(t, echo)
	rule := model.Tunnel{ID: "echo", Type: model.TunnelLocal, BindPort: freePort(t), TargetHost: host, TargetPort: port}
	if _, err := m.StartTunnel(id, rule); err != nil {
		t.Fatal(err)
	}
	stopped := rule
	stopped.ID = "stopped"
	stopped.BindPort = freePort(t)
	if _, err := m.StartTunnel(id, stopped); err != nil {
		t.Fatal(err)
	}
	if err := m.StopTunnel(id, stopped.ID); err != nil {
		t.Fatal(err)
	}
	closed := make(chan model.SessionClosedEvent, 4)
	m.OnClosed = func(event model.SessionClosedEvent) { closed <- event }
	session, _ := m.get(id)
	cfg := session.cfg
	_ = session.client.Close() // Simulate the SSH transport disappearing.
	select {
	case event := <-closed:
		if !event.Reconnect || len(event.TunnelIDs) != 1 || event.TunnelIDs[0] != rule.ID {
			t.Fatalf("incorrect recovery event: %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no disconnect event")
	}
	info, err := m.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(info.ID)
	if _, err := m.StartTunnel(info.ID, rule); err != nil {
		t.Fatalf("restart: %v", err)
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoa(rule.BindPort)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("recovered")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 9)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "recovered" {
		t.Fatalf("bad echo %q", buf)
	}
}

func TestNormalExitDoesNotReconnect(t *testing.T) {
	if shouldReconnect(nil) || shouldReconnect(&ssh.ExitError{}) {
		t.Fatal("normal shell exit must not reconnect")
	}
	if !shouldReconnect(errors.New("connection lost")) {
		t.Fatal("transport failure should reconnect")
	}
	m := NewManager()
	m.sessions["s"] = &Session{ID: "s", tunnels: map[string]*runningTunnel{}}
	m.OnClosed = func(event model.SessionClosedEvent) {
		if event.Reconnect {
			t.Error("explicit close requested recovery")
		}
	}
	_ = m.Close("s")
}

func TestListenerFailureKeepsRecoveryIntent(t *testing.T) {
	addr, stop := startRichServer(t, t.TempDir())
	defer stop()
	m, id := openTestSession(t, addr, filepath.Join(t.TempDir(), "known_hosts"))
	rule := model.Tunnel{ID: "socks", Type: model.TunnelLocalSOCKS5, BindPort: freePort(t)}
	failed := make(chan model.TunnelStatus, 1)
	m.OnTunnel = func(st model.TunnelStatus) {
		if st.State == "error" {
			failed <- st
		}
	}
	if _, err := m.StartTunnel(id, rule); err != nil {
		t.Fatal(err)
	}
	s, _ := m.get(id)
	s.tunnelMu.Lock()
	rt := s.tunnels[rule.ID]
	s.tunnelMu.Unlock()
	_ = rt.listener.Close()
	select {
	case st := <-failed:
		if st.SessionID != id {
			t.Fatal("missing session scope")
		}
	case <-time.After(time.Second):
		t.Fatal("listener failure not reported")
	}
	if statuses := m.TunnelStatuses(); len(statuses) != 1 || statuses[0].State != "error" {
		t.Fatalf("incorrect failed status: %+v", statuses)
	}
	closed := make(chan model.SessionClosedEvent, 1)
	m.OnClosed = func(event model.SessionClosedEvent) { closed <- event }
	m.finishSession(id, "network lost", true)
	event := <-closed
	if len(event.TunnelIDs) != 1 || event.TunnelIDs[0] != rule.ID {
		t.Fatalf("lost recovery intent: %+v", event)
	}
}
