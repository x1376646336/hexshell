package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"hexshell/internal/model"
	"hexshell/internal/secret"
	"hexshell/internal/sshx"
	"hexshell/internal/store"
)

func TestLocalFileURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file with spaces.txt")
	if err := os.WriteFile(path, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	raw, info, err := localFileURL(path)
	if err != nil {
		t.Fatalf("localFileURL: %v", err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse file URL: %v", err)
	}
	if parsed.Scheme != "file" || parsed.Path != path || info.IsDir() {
		t.Fatalf("unexpected file URL result: url=%q path=%q dir=%v", raw, parsed.Path, info.IsDir())
	}
	if _, _, err := localFileURL("relative.txt"); err == nil {
		t.Fatal("relative path should be rejected")
	}
}

func TestExtractParams(t *testing.T) {
	cases := []struct {
		content string
		want    []string
	}{
		{"tail -f {{path}}", []string{"path"}},
		{"ssh {{user}}@{{host}} -p {{port}}", []string{"user", "host", "port"}},
		{"echo {{a}} {{a}} {{b}}", []string{"a", "b"}},
		{"no params here", nil},
		{"broken {{name", nil},
		{"spaced {{ name }}", []string{"name"}},
	}
	for _, c := range cases {
		got := extractParams(c.content)
		if len(got) != len(c.want) {
			t.Fatalf("extractParams(%q) = %v, want %v", c.content, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("extractParams(%q) = %v, want %v", c.content, got, c.want)
			}
		}
	}
}

func TestParseRemoteStatsOutput(t *testing.T) {
	raw := "banner from remote profile\n" +
		"cpu=1000 200\n" +
		"cores=8\n" +
		"net=123456 654321\n" +
		"mem=2147483648 4294967296\n" +
		"disk=10737418240 21474836480\n"
	stats, err := parseRemoteStatsOutput(raw, 1234)
	if err != nil {
		t.Fatalf("parseRemoteStatsOutput: %v", err)
	}
	if stats.CPUCores != 8 || stats.CPUTotal != 1000 || stats.CPUIdle != 200 ||
		stats.NetworkRxBytes != 123456 || stats.NetworkTxBytes != 654321 ||
		stats.MemoryUsed != 2147483648 || stats.DiskTotal != 21474836480 || stats.SampledAt != 1234 {
		t.Fatalf("remote stats parsed incorrectly: %+v", stats)
	}
	if _, err := parseRemoteStatsOutput("cpu=1 1\ncores=2\n", 1); err == nil {
		t.Fatal("incomplete remote stats should be rejected")
	}
	for _, tc := range []struct {
		line string
		want int64
	}{
		{"", -1}, {"uptime=304560\n", 304560}, {"uptime=0\n", 0},
		{"uptime=invalid\n", -1}, {"uptime=-3\n", -1},
	} {
		got, err := parseRemoteStatsOutput(raw+tc.line, 1234)
		if err != nil || got.UptimeSec != tc.want {
			t.Fatalf("optional uptime %q: got %+v, err %v", tc.line, got, err)
		}
	}
}

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		path string
		raw  string
		want string
	}{
		{"a.json", `{"assets":[]}`, "hexshell"},
		{"a.json", `[{"host":"1.2.3.4"}]`, "hexshell"},
		{"a.csv", "host,port,user\n1.2.3.4,22,root\n", "csv"},
		{"config", "Host web\n  HostName 10.0.0.1\n  User root\n", "sshconfig"},
		{"hosts.txt", "Host db\n  HostName 10.0.0.2\n", "sshconfig"},
	}
	for _, c := range cases {
		if got := detectFormat(c.path, []byte(c.raw)); got != c.want {
			t.Fatalf("detectFormat(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

func TestParseCSVWithHeader(t *testing.T) {
	raw := "name,host,port,user,note\nweb,10.0.0.1,2222,deploy,生产\n,10.0.0.2,,,\n"
	assets, err := parseCSVAssets([]byte(raw), "fallback")
	if err != nil {
		t.Fatalf("parseCSVAssets: %v", err)
	}
	if len(assets) != 2 {
		t.Fatalf("expected 2 assets, got %d", len(assets))
	}
	if assets[0].Name != "web" || assets[0].Host != "10.0.0.1" || assets[0].Port != 2222 || assets[0].User != "deploy" {
		t.Fatalf("first row parsed wrong: %+v", assets[0])
	}
	if assets[1].User != "fallback" || assets[1].Port != 22 {
		t.Fatalf("defaults not applied: %+v", assets[1])
	}
}

func TestParseSSHConfig(t *testing.T) {
	raw := `
# comment
Host web
  HostName 10.0.0.1
  User deploy
  Port 2222
  IdentityFile ~/.ssh/id_ed25519

Host db
  HostName 10.0.0.2
  ProxyJump bastion
`
	assets, err := parseSSHConfig([]byte(raw), "root")
	if err != nil {
		t.Fatalf("parseSSHConfig: %v", err)
	}
	if len(assets) != 2 {
		t.Fatalf("expected 2 hosts, got %d (%+v)", len(assets), assets)
	}
	if assets[0].Name != "web" || assets[0].Port != 2222 || assets[0].AuthType != "privateKey" {
		t.Fatalf("web parsed wrong: %+v", assets[0])
	}
	if assets[1].Host != "10.0.0.2" || assets[1].User != "root" {
		t.Fatalf("db parsed wrong: %+v", assets[1])
	}
}

func TestAssetFromForeignJSON(t *testing.T) {
	item := map[string]any{
		"title":    "foreign",
		"hostname": "192.168.1.5",
		"port":     float64(2200),
		"username": "admin",
		"remark":   "imported",
	}
	asset := assetFromMap(item)
	if asset.Name != "foreign" || asset.Host != "192.168.1.5" || asset.Port != 2200 || asset.User != "admin" {
		t.Fatalf("foreign JSON mapped wrong: %+v", asset)
	}
	if asset.Note != "imported" {
		t.Fatalf("note not mapped: %+v", asset)
	}
}

func TestParseJSONAssetsWrapper(t *testing.T) {
	raw := `{"version":1,"assets":[{"name":"a","host":"1.1.1.1","port":22,"user":"u"}]}`
	assets, err := parseJSONAssets([]byte(raw))
	if err != nil {
		t.Fatalf("parseJSONAssets: %v", err)
	}
	if len(assets) != 1 || assets[0].Host != "1.1.1.1" {
		t.Fatalf("wrapper parse failed: %+v", assets)
	}
}

// newTestApp prepares an App backed by a temporary data directory.
func newTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return &App{
		dataDir: dir,
		store:   st,
		secrets: secret.New("hexshell-unit-test"),
		ssh:     sshx.NewManager(),
	}
}

func TestBuildConfigDefaultsAndHostKeyPolicy(t *testing.T) {
	app := newTestApp(t)
	asset := model.Asset{
		ID: "a1", Name: "web", Host: "10.0.0.1", Port: 22, User: "root",
		AuthType: model.AuthPassword, VerifyHostKey: true,
		TerminalType: "xterm-256color", Charset: "auto", Timeout: 12,
	}
	cfg, err := app.buildConfig(asset, "pw", "", "")
	if err != nil {
		t.Fatalf("buildConfig: %v", err)
	}
	if cfg.SkipHostKeyVerify {
		t.Fatal("host key verification must stay on when VerifyHostKey is true")
	}
	if cfg.Secret != "pw" || cfg.User != "root" || cfg.Port != 22 {
		t.Fatalf("basic fields not carried over: %+v", cfg)
	}
	if cfg.KnownHostsPath == "" || len(cfg.ExtraKnownHosts) == 0 {
		t.Fatalf("known_hosts wiring missing: %+v", cfg)
	}
	if cfg.Proxy.Method != "" && cfg.Proxy.Method != model.ProxyNone {
		t.Fatalf("unexpected proxy: %+v", cfg.Proxy)
	}

	// "不验证" is the explicit opt-out.
	asset.VerifyHostKey = false
	cfg, err = app.buildConfig(asset, "pw", "", "")
	if err != nil {
		t.Fatalf("buildConfig: %v", err)
	}
	if !cfg.SkipHostKeyVerify {
		t.Fatal("VerifyHostKey=false must disable verification")
	}
}

func TestBuildConfigProxyAndJump(t *testing.T) {
	app := newTestApp(t)

	// HTTP proxy carries credentials and timeout through.
	asset := model.Asset{
		ID: "a2", Host: "10.0.0.2", Port: 22, User: "root",
		AuthType: model.AuthPassword, VerifyHostKey: true,
		Proxy: model.ProxyConfig{Method: model.ProxyHTTP, Host: "proxy.local", Port: 3128, User: "u", Timeout: 5},
	}
	cfg, err := app.buildConfig(asset, "pw", "proxy-pw", "")
	if err != nil {
		t.Fatalf("buildConfig http proxy: %v", err)
	}
	if cfg.Proxy.Method != model.ProxyHTTP || cfg.Proxy.Host != "proxy.local" ||
		cfg.Proxy.Port != 3128 || cfg.Proxy.Password != "proxy-pw" {
		t.Fatalf("proxy not wired: %+v", cfg.Proxy)
	}

	// An SSH jump resolves the referenced connection.
	jump := model.Asset{
		ID: "bastion", Name: "bastion", Host: "1.2.3.4", Port: 2222, User: "ops",
		AuthType: model.AuthPrivateKey, PrivateKeyPath: "~/.ssh/id_ed25519",
		VerifyHostKey: true,
	}
	if err := app.store.UpsertAsset(jump); err != nil {
		t.Fatal(err)
	}
	asset.Proxy = model.ProxyConfig{Method: model.ProxySSH, SSHID: "bastion"}
	cfg, err = app.buildConfig(asset, "pw", "", "bastion-secret")
	if err != nil {
		t.Fatalf("buildConfig ssh jump: %v", err)
	}
	if cfg.Jump == nil {
		t.Fatal("jump config missing")
	}
	if cfg.Jump.Host != "1.2.3.4" || cfg.Jump.Port != 2222 || cfg.Jump.User != "ops" ||
		cfg.Jump.AuthType != model.AuthPrivateKey || cfg.Jump.Secret != "bastion-secret" {
		t.Fatalf("jump not wired: %+v", cfg.Jump)
	}

	// A dedicated jump key overrides the bastion's own key (跳板机私钥).
	asset.JumpPrivateKeyPath = "~/.ssh/bastion_key"
	cfg, err = app.buildConfig(asset, "pw", "", "")
	if err != nil {
		t.Fatalf("buildConfig jump key: %v", err)
	}
	if cfg.Jump.PrivateKeyPath != "~/.ssh/bastion_key" || cfg.Jump.AuthType != model.AuthPrivateKey {
		t.Fatalf("dedicated jump key not applied: %+v", cfg.Jump)
	}

	// A dangling reference must be reported, not silently turned into a direct
	// connection.
	asset.Proxy.SSHID = "missing"
	if _, err := app.buildConfig(asset, "pw", "", ""); err == nil {
		t.Fatal("expected an error for an unresolved jump host")
	}
}

func TestSaveAssetValidation(t *testing.T) {
	app := newTestApp(t)

	// Missing host / user.
	if _, err := app.SaveAsset(model.AssetInput{Asset: model.Asset{Host: "", User: "u"}}); err == nil {
		t.Fatal("expected an error for an empty host")
	}
	if _, err := app.SaveAsset(model.AssetInput{Asset: model.Asset{Host: "h", User: ""}}); err == nil {
		t.Fatal("expected an error for an empty user")
	}
	// A private key connection needs a path.
	if _, err := app.SaveAsset(model.AssetInput{Asset: model.Asset{
		Host: "h", User: "u", AuthType: model.AuthPrivateKey,
	}}); err == nil {
		t.Fatal("expected an error for privateKey without a key path")
	}
	// An SSH jump must reference an existing connection, and not itself.
	if _, err := app.SaveAsset(model.AssetInput{Asset: model.Asset{
		Host: "h", User: "u", AuthType: model.AuthPassword,
		Proxy: model.ProxyConfig{Method: model.ProxySSH, SSHID: "nope"},
	}}); err == nil {
		t.Fatal("expected an error for a missing jump connection")
	}

	saved, err := app.SaveAsset(model.AssetInput{Asset: model.Asset{
		Host: "10.1.1.1", Port: 2222, User: "deploy", AuthType: model.AuthPassword,
		VerifyHostKey: true,
	}})
	if err != nil {
		t.Fatalf("SaveAsset: %v", err)
	}
	if saved.ID == "" || saved.Name != "deploy@10.1.1.1" || saved.Port != 2222 {
		t.Fatalf("unexpected saved asset: %+v", saved)
	}
	if saved.TerminalType != "xterm-256color" || saved.Charset != "auto" || saved.Timeout != 12 {
		t.Fatalf("defaults not applied: %+v", saved)
	}

	// Updating must preserve identity and creation time.
	created := saved.CreatedAt
	saved.Name = "renamed"
	updated, err := app.SaveAsset(model.AssetInput{Asset: saved})
	if err != nil {
		t.Fatalf("SaveAsset update: %v", err)
	}
	if updated.ID != saved.ID || updated.CreatedAt != created || updated.Name != "renamed" {
		t.Fatalf("update lost identity: %+v", updated)
	}

	// A duplicate gets a new identity and no secret.
	copied, err := app.DuplicateAsset(saved.ID)
	if err != nil {
		t.Fatalf("DuplicateAsset: %v", err)
	}
	if copied.ID == saved.ID || copied.HasSecret {
		t.Fatalf("duplicate should be independent and secret-free: %+v", copied)
	}

	// Deleting removes it.
	if err := app.DeleteAsset(copied.ID); err != nil {
		t.Fatalf("DeleteAsset: %v", err)
	}
	list, _ := app.store.ListAssets()
	if len(list) != 1 {
		t.Fatalf("expected 1 asset after delete, got %d", len(list))
	}
}

// 版本号以 app.go 的 version 为准；wails.json 的 productVersion 必须同步，
// 否则打包产物的 Finder 简介与应用内「关于」会对不上。
func TestVersionMatchesWailsManifest(t *testing.T) {
	raw, err := os.ReadFile("wails.json")
	if err != nil {
		t.Fatalf("read wails.json: %v", err)
	}
	var manifest struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse wails.json: %v", err)
	}
	if manifest.Info.ProductVersion != version {
		t.Fatalf("wails.json productVersion = %q，应与 app.go 的 version %q 一致",
			manifest.Info.ProductVersion, version)
	}
}

func TestRecordHistoryHonorsLeadingSpaceAndSkipsSecrets(t *testing.T) {
	app := newTestApp(t)
	cases := []struct {
		cmd        string
		shouldSave bool
	}{
		{"ls -la", true},
		{"systemctl status nginx", true},
		{"mysql -uroot -p", true}, // prompts interactively, no embedded password
		{" secret-leading-space", false},
		{"\tindented-secret", false},
		{"export DB_PASSWORD=supersecret", false},
		{"API_TOKEN=tok_12345 curl https://example.com", false},
		{"mysql -uroot -pMySecret123", false},
		{"sshpass -p hunter2 ssh ops@10.0.0.1", false},
		{"echo mypass | sudo -S systemctl restart app", false},
		{"curl -u admin:pass123 https://internal/api", false},
		{"curl -H 'Authorization: Bearer eyJ123' https://internal/api", false},
		{"redis-cli -a redispass ping", false},
	}
	for _, tc := range cases {
		if err := app.RecordHistory("asset-1", tc.cmd); err != nil {
			t.Fatalf("RecordHistory(%q): %v", tc.cmd, err)
		}
	}
	got, err := app.History("asset-1", "", 100)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 recorded commands, got %d: %+v", len(got), got)
	}
}

func TestBatchUpdateAssetsPreservesHeartbeatWhenOmitted(t *testing.T) {
	app := newTestApp(t)
	saved, err := app.SaveAsset(model.AssetInput{Asset: model.Asset{
		Name: "prod-1", Host: "10.0.0.1", Port: 22, User: "ops",
		AuthType: model.AuthAgent, Heartbeat: 45, Timeout: 15, VerifyHostKey: true,
	}})
	if err != nil {
		t.Fatalf("SaveAsset: %v", err)
	}

	// Patch leaves Heartbeat at zero value (omitted from BatchEditDialog).
	changed, err := app.BatchUpdateAssets([]string{saved.ID}, model.AssetInput{
		Asset: model.Asset{Environment: model.EnvProd},
	})
	if err != nil || changed != 1 {
		t.Fatalf("BatchUpdateAssets: changed=%d err=%v", changed, err)
	}
	after, err := app.store.GetAsset(saved.ID)
	if err != nil {
		t.Fatalf("GetAsset: %v", err)
	}
	if after.Heartbeat != 45 || after.Environment != model.EnvProd {
		t.Fatalf("batch update unexpectedly modified heartbeat: %+v", after)
	}

	// Explicit positive Heartbeat still updates.
	if _, err := app.BatchUpdateAssets([]string{saved.ID}, model.AssetInput{
		Asset: model.Asset{Heartbeat: 60},
	}); err != nil {
		t.Fatalf("BatchUpdateAssets heartbeat: %v", err)
	}
	after, _ = app.store.GetAsset(saved.ID)
	if after.Heartbeat != 60 {
		t.Fatalf("expected heartbeat 60, got %d", after.Heartbeat)
	}
}

func TestTestAssetTrustFingerprintReplacesChangedHostKey(t *testing.T) {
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
			return nil, os.ErrPermission
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc, _, _, err := ssh.NewServerConn(c, cfg)
				if err == nil {
					_ = sc.Close()
				}
			}(conn)
		}
	}()

	host, portText, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portText)
	app := newTestApp(t)

	// Plant a stale host key to simulate a reinstalled server.
	_, oldPriv, _ := ed25519.GenerateKey(rand.Reader)
	oldPub, _ := ssh.NewPublicKey(oldPriv.Public())
	line := knownhosts.Line([]string{knownhosts.Normalize(ln.Addr().String())}, oldPub)
	if err := os.WriteFile(app.knownHostsPath(), []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	input := model.AssetInput{
		Asset: model.Asset{
			Host: host, Port: port, User: "tester",
			AuthType: model.AuthPassword, VerifyHostKey: true,
		},
		Secret: "secret",
	}
	first, err := app.TestAsset(input)
	if err != nil {
		t.Fatalf("first TestAsset: %v", err)
	}
	if first.OK || !first.HostKeyChanged || first.PresentedKey == "" || first.ExpectedKey == "" {
		t.Fatalf("expected host key mismatch details, got %+v", first)
	}

	// Explicit confirmation with the presented fingerprint updates known_hosts.
	input.TrustFingerprint = first.PresentedKey
	second, err := app.TestAsset(input)
	if err != nil || !second.OK || second.HostKeyChanged {
		t.Fatalf("trusting presented fingerprint failed: res=%+v err=%v", second, err)
	}

	// Subsequent normal test succeeds without TrustFingerprint.
	input.TrustFingerprint = ""
	third, err := app.TestAsset(input)
	if err != nil || !third.OK {
		t.Fatalf("subsequent TestAsset should trust updated key: res=%+v err=%v", third, err)
	}
}
