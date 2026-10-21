package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseExternalSSHURL(t *testing.T) {
	diagnostic := newExternalDiagnostic("test", time.Now(), nil, nil, nil)
	target, ok := parseExternalTarget(nil, []string{
		"ssh://ops:one-time-secret@10.20.30.40:2202?title=%E7%94%9F%E4%BA%A7%E6%9C%BA",
	}, nil, "", &diagnostic)
	if !ok {
		t.Fatal("expected URL to be recognized")
	}
	if target.Host != "10.20.30.40" || target.Port != 2202 || target.User != "ops" {
		t.Fatalf("unexpected target: %#v", target)
	}
	if target.Credential != "one-time-secret" || target.Title != "生产机" {
		t.Fatalf("credential or title not parsed: %#v", target)
	}
	raw, _ := json.Marshal(diagnostic)
	if strings.Contains(string(raw), "one-time-secret") || strings.Contains(string(raw), "10.20.30.40") {
		t.Fatalf("diagnostic leaked launch values: %s", raw)
	}
}

func TestParseExternalZOCURL(t *testing.T) {
	diagnostic := newExternalDiagnostic("test", time.Now(), nil, nil, nil)
	target, ok := parseExternalTarget(nil, []string{
		"zoc://connect?host=bastion.example.test&port=2222&username=audit&token=temporary&encoding=GBK",
	}, nil, "", &diagnostic)
	if !ok {
		t.Fatal("expected ZOC URL to be recognized")
	}
	if target.Host != "bastion.example.test" || target.Port != 2222 || target.User != "audit" {
		t.Fatalf("unexpected target: %#v", target)
	}
	if target.Credential != "temporary" || strings.ToLower(target.Charset) != "gbk" {
		t.Fatalf("unexpected authentication data: %#v", target)
	}
}

func TestParseExternalCommandLine(t *testing.T) {
	diagnostic := newExternalDiagnostic("test", time.Now(), nil, nil, nil)
	target, ok := parseExternalTarget([]string{
		"/SSH2", "/L", "operator", "/P", "2200", "/PASSWORD=short-lived", "gateway.example.test",
	}, nil, nil, "", &diagnostic)
	if !ok {
		t.Fatal("expected command line to be recognized")
	}
	if target.Host != "gateway.example.test" || target.Port != 2200 || target.User != "operator" {
		t.Fatalf("unexpected target: %#v", target)
	}
	if target.Credential != "short-lived" {
		t.Fatal("password option was not parsed")
	}
}

func TestReadAdapterEnvelopeDeletesSecureFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "handoff.json")
	raw := []byte(`{"version":1,"source":"zoc-adapter","args":["ssh","root@example.test"]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	envelope, err := readAdapterEnvelope(path)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Source != "zoc-adapter" || len(envelope.Args) != 2 {
		t.Fatalf("unexpected envelope: %#v", envelope)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("handoff file should be removed, stat error: %v", err)
	}
}

// 读取失败的交接文件（如权限被改坏）也必须删除：它携带明文凭据，
// 不能因为一次读取错误就留在临时目录里。
func TestReadAdapterEnvelopeRemovesUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 读得动 0000 权限的文件，无法模拟读取失败")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "handoff.json")
	if err := os.WriteFile(path, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := readAdapterEnvelope(path); err == nil {
		t.Fatal("unreadable envelope should fail")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("读取失败的交接文件应被删除，stat error: %v", err)
	}
}

func TestQueueExternalInputStoresOnlySanitizedDiagnostic(t *testing.T) {
	app := NewApp()
	app.dataDir = t.TempDir()
	app.queueExternalInput("test", nil, []string{
		"zoc://connect?host=secret-host.example&user=hidden-user&password=hidden-password",
	}, nil, "")
	requests := app.PendingExternalLaunches()
	if len(requests) != 1 || requests[0].Status != "ready" {
		t.Fatalf("unexpected requests: %#v", requests)
	}
	raw, err := os.ReadFile(requests[0].DiagnosticPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-host.example", "hidden-user", "hidden-password"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("diagnostic leaked %q: %s", secret, raw)
		}
	}
}

func TestDiagnosticDoesNotTreatCredentialBearingFilenameAsExtension(t *testing.T) {
	diagnostic := newExternalDiagnostic("test", time.Now(), nil, nil, []string{
		"zoc:/connect?host=127.0.0.1&username=tester&password=hidden-password",
	})
	raw, _ := json.Marshal(diagnostic)
	for _, secret := range []string{"127.0.0.1", "tester", "hidden-password"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("diagnostic leaked %q: %s", secret, raw)
		}
	}
}
