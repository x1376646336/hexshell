package main

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/browser"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"hexshell/internal/model"
	"hexshell/internal/pasteboard"
	"hexshell/internal/secret"
	"hexshell/internal/sshx"
	"hexshell/internal/store"
)

// version defaults to the local dev release and can be overridden at build time
// via -ldflags "-X main.version=x.y.z".
var version = "0.2.0"

// uploadWorkers is the file-level parallelism of 批量上传。
const uploadWorkers = 4

// secretAccount returns the keychain account for a kind of secret.
// "" is the login password / key passphrase, the others are per-feature.
func secretAccount(assetID, kind string) string {
	if kind == "" {
		return assetID
	}
	return assetID + ":" + kind
}

// App is the Wails-bound backend.
type App struct {
	ctx     context.Context
	dataDir string

	store   *store.Store
	secrets *secret.Store
	ssh     *sshx.Manager

	nativeMenuMu               sync.Mutex
	nativeShortcutAccelerators map[*menu.MenuItem]*keys.Accelerator
	nativeShortcutsEnabled     bool

	externalMu       sync.Mutex
	externalRequests map[string]*externalRequest
}

// NewApp creates the backend.
func NewApp() *App {
	return &App{
		nativeShortcutAccelerators: make(map[*menu.MenuItem]*keys.Accelerator),
		nativeShortcutsEnabled:     true,
		externalRequests:           make(map[string]*externalRequest),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	dir, err := appDataDir()
	if err != nil {
		runtime.LogErrorf(ctx, "无法确定数据目录: %v", err)
		return
	}
	a.dataDir = dir

	st, err := store.New(dir)
	if err != nil {
		runtime.LogErrorf(ctx, "初始化数据存储失败: %v", err)
		return
	}
	a.store = st
	a.secrets = secret.New("hexshell")

	mgr := sshx.NewManager()
	mgr.OnData = func(e model.SessionDataEvent) { runtime.EventsEmit(a.ctx, "session:data", e) }
	mgr.OnClosed = func(e model.SessionClosedEvent) { runtime.EventsEmit(a.ctx, "session:closed", e) }
	mgr.OnHostKey = func(e model.HostKeyEvent) { runtime.EventsEmit(a.ctx, "session:hostkey", e) }
	mgr.OnCwd = func(e model.CwdEvent) { runtime.EventsEmit(a.ctx, "session:cwd", e) }
	mgr.OnRecording = func(e model.RecordingEvent) { runtime.EventsEmit(a.ctx, "session:recording", e) }
	mgr.OnTunnel = func(e model.TunnelStatus) { runtime.EventsEmit(a.ctx, "tunnel:status", e) }
	mgr.OnTransfer = func(e model.TransferProgress) { runtime.EventsEmit(a.ctx, "sftp:progress", e) }
	mgr.OnFileOperation = func(e model.FileOperationProgress) { runtime.EventsEmit(a.ctx, "sftp:operation-progress", e) }
	mgr.OnAuthPrompt = func(e model.AuthPromptEvent) { runtime.EventsEmit(a.ctx, "session:auth-prompt", e) }
	mgr.OnAuthPromptDone = func(id string) { runtime.EventsEmit(a.ctx, "session:auth-prompt-done", id) }
	a.ssh = mgr
	a.flushExternalLaunches()

	fmt.Fprintf(os.Stderr, "hexshell: backend ready, data dir %s\n", dir)
}

func (a *App) shutdown(ctx context.Context) {
	if a.ssh != nil {
		a.ssh.CloseAll()
	}
}

func appDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "hexshell"), nil
}

func (a *App) ready() error {
	if a.store == nil || a.ssh == nil {
		return errors.New("后端尚未初始化完成，请重试")
	}
	return nil
}

func (a *App) knownHostsPath() string { return filepath.Join(a.dataDir, "known_hosts") }

func (a *App) userKnownHosts() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".ssh", "known_hosts")}
}

// SelfTest reports an optional headless verification run requested through the
// environment. It exists because the terminal can only be proven to render and
// accept input by actually mounting it, which a screenshot cannot do here.
func (a *App) SelfTest() model.SelfTest {
	id := strings.TrimSpace(os.Getenv("HEXSHELL_SELFTEST"))
	if id == "" {
		return model.SelfTest{}
	}
	command := strings.TrimSpace(os.Getenv("HEXSHELL_SELFTEST_CMD"))
	if command == "" {
		command = "echo hexshell-selftest-ok"
	}
	return model.SelfTest{Enabled: true, AssetID: id, Command: command}
}

// ClientLog records a frontend diagnostic in the backend log. Wails' own
// runtime logging does not reach stdout in a packaged build, so UI failures
// would otherwise be invisible outside the webview.
func (a *App) ClientLog(level, message string) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error":
		fmt.Fprintf(os.Stderr, "hexshell[ui/error]: %s\n", message)
	case "warn", "warning":
		fmt.Fprintf(os.Stderr, "hexshell[ui/warn]: %s\n", message)
	default:
		fmt.Fprintf(os.Stderr, "hexshell[ui]: %s\n", message)
	}
}

// AnswerAuthPrompt returns keyboard-interactive answers to the SSH handshake.
// Answers live only long enough to unblock that challenge and are never saved.
func (a *App) AnswerAuthPrompt(id string, answers []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.AnswerAuthPrompt(strings.TrimSpace(id), answers)
}

// SetNativeShortcutsEnabled removes native accelerators while a pure terminal
// is active. Ignoring an already captured menu event is not enough: macOS must
// leave the original key event available to the remote terminal.
func (a *App) SetNativeShortcutsEnabled(enabled bool) {
	a.nativeMenuMu.Lock()
	if a.nativeShortcutsEnabled == enabled {
		a.nativeMenuMu.Unlock()
		return
	}
	for item, accelerator := range a.nativeShortcutAccelerators {
		if enabled {
			item.Accelerator = accelerator
		} else {
			item.Accelerator = nil
		}
	}
	a.nativeShortcutsEnabled = enabled
	ctx := a.ctx
	a.nativeMenuMu.Unlock()
	if ctx != nil {
		runtime.MenuUpdateApplicationMenu(ctx)
	}
}

// Info reports version and storage locations. The frontend calls this on
// mount, so the diagnostic line also confirms that the webview reached Go.
func (a *App) Info() (model.AppInfo, error) {
	fmt.Fprintln(os.Stderr, "hexshell: frontend attached")
	if a.dataDir == "" {
		return model.AppInfo{Version: version}, errors.New("数据目录不可用")
	}
	return model.AppInfo{
		Version:        version,
		DataDir:        a.dataDir,
		AssetsPath:     a.store.AssetsPath(),
		KnownHostsPath: a.knownHostsPath(),
	}, nil
}

// ---------- assets ----------

// Assets lists saved connection profiles, most recently used first.
func (a *App) Assets() ([]model.Asset, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ListAssets()
}

// SaveAsset creates or updates a profile. Non-empty secret fields are written
// to the Keychain; empty ones keep whatever is already stored.
func (a *App) SaveAsset(in model.AssetInput) (model.Asset, error) {
	if err := a.ready(); err != nil {
		return model.Asset{}, err
	}
	asset := in.Asset
	host := strings.TrimSpace(asset.Host)
	user := strings.TrimSpace(asset.User)
	if host == "" {
		return model.Asset{}, errors.New("主机地址不能为空")
	}
	if user == "" && asset.AuthType != model.AuthNone {
		return model.Asset{}, errors.New("用户名不能为空")
	}
	asset.Host = host
	asset.User = user
	if strings.TrimSpace(asset.Name) == "" {
		asset.Name = user + "@" + host
	}
	if asset.Port == 0 {
		asset.Port = 22
	}
	if asset.Port < 1 || asset.Port > 65535 {
		return model.Asset{}, errors.New("端口必须在 1-65535 之间")
	}
	if asset.AuthType == "" {
		asset.AuthType = model.AuthPassword
	}
	if asset.AuthType == model.AuthPrivateKey && strings.TrimSpace(asset.PrivateKeyPath) == "" {
		return model.Asset{}, errors.New("私钥认证需要填写私钥文件路径")
	}
	if asset.Proxy.Method == model.ProxySSH {
		id := strings.TrimSpace(asset.Proxy.SSHID)
		if id == "" {
			return model.Asset{}, errors.New("代理方式为 SSH 跳板时必须选择一个跳板连接")
		}
		if id == asset.ID {
			return model.Asset{}, errors.New("跳板连接不能是自己")
		}
		if _, err := a.store.GetAsset(id); err != nil {
			return model.Asset{}, errors.New("所选的跳板连接不存在")
		}
	}
	if asset.TerminalType == "" {
		asset.TerminalType = "xterm-256color"
	}
	if asset.Charset == "" {
		asset.Charset = "auto"
	}
	if asset.Timeout <= 0 {
		asset.Timeout = 12
	}
	if asset.Heartbeat < 0 {
		asset.Heartbeat = 0
	}

	now := time.Now().UTC().Format(time.RFC3339)
	isNew := asset.ID == ""
	if isNew {
		asset.ID = uuid.NewString()
		asset.CreatedAt = now
	} else {
		existing, err := a.store.GetAsset(asset.ID)
		switch {
		case err == nil:
			asset.CreatedAt = existing.CreatedAt
			asset.LastUsedAt = existing.LastUsedAt
			asset.HasSecret = existing.HasSecret
			asset.Proxy.HasSecret = existing.Proxy.HasSecret
			if asset.Tunnels == nil {
				asset.Tunnels = existing.Tunnels
			}
		case errors.Is(err, store.ErrNotFound):
			isNew = true
			asset.CreatedAt = now
		default:
			return model.Asset{}, err
		}
	}
	asset.UpdatedAt = now

	var writtenSecrets []string
	rollbackNewSecrets := func() {
		if !isNew {
			return
		}
		for _, account := range writtenSecrets {
			_ = a.secrets.Delete(account)
		}
	}

	// Secrets: "" means unchanged, ClearSecret wipes the login secret.
	switch {
	case in.ClearSecret:
		if err := a.secrets.Delete(asset.ID); err != nil {
			return model.Asset{}, err
		}
		asset.HasSecret = false
	case in.Secret != "":
		if err := a.secrets.Set(asset.ID, in.Secret); err != nil {
			return model.Asset{}, err
		}
		writtenSecrets = append(writtenSecrets, asset.ID)
		asset.HasSecret = true
	}
	if in.ProxySecret != "" {
		acc := secretAccount(asset.ID, "proxy")
		if err := a.secrets.Set(acc, in.ProxySecret); err != nil {
			rollbackNewSecrets()
			return model.Asset{}, err
		}
		writtenSecrets = append(writtenSecrets, acc)
		asset.Proxy.HasSecret = true
	} else if asset.Proxy.Method == model.ProxyNone {
		_ = a.secrets.Delete(secretAccount(asset.ID, "proxy"))
		asset.Proxy.HasSecret = false
	}
	if in.JumpSecret != "" {
		acc := secretAccount(asset.ID, "jump")
		if err := a.secrets.Set(acc, in.JumpSecret); err != nil {
			rollbackNewSecrets()
			return model.Asset{}, err
		}
		writtenSecrets = append(writtenSecrets, acc)
	}

	if err := a.store.UpsertAsset(asset); err != nil {
		rollbackNewSecrets()
		return model.Asset{}, err
	}
	return asset, nil
}

// DeleteAsset removes a profile, its tunnels and any secrets it owns.
func (a *App) DeleteAsset(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("资产 ID 为空")
	}
	if err := a.store.DeleteAsset(id); err != nil {
		return err
	}
	for _, kind := range []string{"", "proxy", "jump"} {
		_ = a.secrets.Delete(secretAccount(id, kind))
	}
	return nil
}

// DuplicateAsset copies a profile (without its secrets).
func (a *App) DuplicateAsset(id string) (model.Asset, error) {
	src, err := a.store.GetAsset(id)
	if err != nil {
		return model.Asset{}, errors.New("资产不存在")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	src.ID = uuid.NewString()
	src.Name = src.Name + " 副本"
	src.HasSecret = false
	src.Proxy.HasSecret = false
	src.CreatedAt = now
	src.UpdatedAt = now
	src.LastUsedAt = ""
	for i := range src.Tunnels {
		src.Tunnels[i].ID = uuid.NewString()
	}
	if err := a.store.UpsertAsset(src); err != nil {
		return model.Asset{}, err
	}
	return src, nil
}

// ---------- connection building ----------

// resolveSecret reads a keychain entry, treating "missing" as empty.
func (a *App) resolveSecret(assetID, kind string) (string, error) {
	value, err := a.secrets.Get(secretAccount(assetID, kind))
	if errors.Is(err, secret.ErrNotFound) {
		return "", nil
	}
	return value, err
}

// buildConfig turns a stored asset into a fully resolved session config.
func (a *App) buildConfig(asset model.Asset, secret, proxySecret, jumpSecret string) (sshx.Config, error) {
	cfg := sshx.Config{
		AssetID:           asset.ID,
		Title:             asset.Name,
		Host:              asset.Host,
		Port:              asset.Port,
		User:              asset.User,
		AuthType:          asset.AuthType,
		InteractiveAuth:   asset.EnableInteractiveAuth,
		PrivateKeyPath:    asset.PrivateKeyPath,
		AgentSocket:       asset.AgentSocket,
		Secret:            secret,
		TerminalType:      asset.TerminalType,
		Charset:           asset.Charset,
		Heartbeat:         asset.Heartbeat,
		Timeout:           asset.Timeout,
		InitialCommand:    asset.InitialCommand,
		WorkDir:           asset.WorkDir,
		EnvVars:           asset.EnvVars,
		EnabledEnhanced:   asset.EnabledEnhanced,
		EnabledPureTerm:   asset.EnabledPureTerm,
		EnableLog:         asset.EnableLog,
		EnableX11:         asset.EnableX11,
		SkipHostKeyVerify: !asset.VerifyHostKey,
		KnownHostsPath:    a.knownHostsPath(),
		ExtraKnownHosts:   a.userKnownHosts(),
	}

	switch asset.Proxy.Method {
	case model.ProxyHTTP, model.ProxyHTTPS, model.ProxySOCKS5:
		cfg.Proxy = sshx.ProxyConfig{
			Method:   asset.Proxy.Method,
			Host:     asset.Proxy.Host,
			Port:     asset.Proxy.Port,
			User:     asset.Proxy.User,
			Password: proxySecret,
			Timeout:  asset.Proxy.Timeout,
		}
		if asset.Proxy.Port == 0 {
			cfg.Proxy.Port = 8080
		}

	case model.ProxySSH:
		jump, err := a.store.GetAsset(asset.Proxy.SSHID)
		if err != nil {
			return cfg, errors.New("跳板连接不存在，请重新配置代理")
		}
		jumpSecretValue := jumpSecret
		if jumpSecretValue == "" {
			if jumpSecretValue, err = a.resolveSecret(jump.ID, ""); err != nil {
				return cfg, err
			}
		}
		cfg.Proxy = sshx.ProxyConfig{Method: model.ProxySSH, Timeout: asset.Proxy.Timeout}
		cfg.Jump = &sshx.JumpConfig{
			AssetID:         jump.ID,
			Host:            jump.Host,
			Port:            jump.Port,
			User:            jump.User,
			AuthType:        jump.AuthType,
			PrivateKeyPath:  jump.PrivateKeyPath,
			Secret:          jumpSecretValue,
			AgentSocket:     jump.AgentSocket,
			InteractiveAuth: jump.EnableInteractiveAuth,
		}
		// A dedicated jump key overrides the bastion's own key, matching the
		// "跳板机私钥" field in the connection editor.
		if strings.TrimSpace(asset.JumpPrivateKeyPath) != "" {
			cfg.Jump.PrivateKeyPath = asset.JumpPrivateKeyPath
			cfg.Jump.AuthType = model.AuthPrivateKey
		}
	}

	return cfg, nil
}

// TestAsset tests the connection described by an unsaved editor form.
func (a *App) TestAsset(in model.AssetInput) (model.ConnectTest, error) {
	if err := a.ready(); err != nil {
		return model.ConnectTest{}, err
	}
	asset := in.Asset
	secret := in.Secret
	proxySecret := in.ProxySecret
	jumpSecret := in.JumpSecret

	// Fall back to stored secrets when the editor left them blank.
	// Surface genuine keychain failures instead of silently dialing with empty secrets.
	if asset.ID != "" {
		if secret == "" && !in.ClearSecret {
			v, err := a.resolveSecret(asset.ID, "")
			if err != nil {
				return model.ConnectTest{Message: err.Error()}, nil
			}
			secret = v
		}
		if proxySecret == "" {
			v, err := a.resolveSecret(asset.ID, "proxy")
			if err != nil {
				return model.ConnectTest{Message: err.Error()}, nil
			}
			proxySecret = v
		}
		if jumpSecret == "" {
			v, err := a.resolveSecret(asset.ID, "jump")
			if err != nil {
				return model.ConnectTest{Message: err.Error()}, nil
			}
			jumpSecret = v
		}
	}
	cfg, err := a.buildConfig(asset, secret, proxySecret, jumpSecret)
	if err != nil {
		return model.ConnectTest{Message: err.Error()}, nil
	}
	cfg.TrustFingerprint = strings.TrimSpace(in.TrustFingerprint)
	return a.ssh.TestConnection(cfg), nil
}

// TestConnection tests a saved profile.
func (a *App) TestConnection(assetID string) (model.ConnectTest, error) {
	if err := a.ready(); err != nil {
		return model.ConnectTest{}, err
	}
	asset, err := a.store.GetAsset(assetID)
	if err != nil {
		return model.ConnectTest{}, errors.New("资产不存在")
	}
	secret, err := a.resolveSecret(asset.ID, "")
	if err != nil {
		return model.ConnectTest{}, err
	}
	proxySecret, _ := a.resolveSecret(asset.ID, "proxy")
	jumpSecret, _ := a.resolveSecret(asset.ID, "jump")
	cfg, err := a.buildConfig(asset, secret, proxySecret, jumpSecret)
	if err != nil {
		return model.ConnectTest{Message: err.Error()}, nil
	}
	return a.ssh.TestConnection(cfg), nil
}

// BatchUpdateAssets applies a patch to several profiles at once (批量配置).
// Assets are collected and saved in one write: one document rewrite per asset
// made a large batch noticeably slow.
func (a *App) BatchUpdateAssets(ids []string, patch model.AssetInput) (int, error) {
	if err := a.ready(); err != nil {
		return 0, err
	}
	all, err := a.store.ListAssets()
	if err != nil {
		return 0, err
	}
	byID := make(map[string]model.Asset, len(all))
	for _, asset := range all {
		byID[asset.ID] = asset
	}
	src := patch.Asset
	changed := 0
	updated := make([]model.Asset, 0, len(ids))
	flush := func() error { return a.store.UpsertAssetsBatch(updated) }
	for _, id := range ids {
		asset, ok := byID[id]
		if !ok {
			continue
		}
		if src.AuthType != "" {
			asset.AuthType = src.AuthType
		}
		if src.PrivateKeyPath != "" {
			asset.PrivateKeyPath = src.PrivateKeyPath
		}
		if src.AgentSocket != "" {
			asset.AgentSocket = src.AgentSocket
		}
		if src.TerminalType != "" {
			asset.TerminalType = src.TerminalType
		}
		if src.Charset != "" {
			asset.Charset = src.Charset
		}
		if src.Timeout > 0 {
			asset.Timeout = src.Timeout
		}
		if src.Heartbeat > 0 {
			asset.Heartbeat = src.Heartbeat
		}
		if src.Environment != "" {
			asset.Environment = src.Environment
		}
		if src.Color != "" {
			asset.Color = src.Color
		}
		if src.Proxy.Method != "" {
			asset.Proxy = src.Proxy
		}
		if patch.Secret != "" {
			if err := a.secrets.Set(asset.ID, patch.Secret); err != nil {
				_ = flush()
				return changed, err
			}
			asset.HasSecret = true
		}
		if patch.ProxySecret != "" {
			if err := a.secrets.Set(secretAccount(asset.ID, "proxy"), patch.ProxySecret); err != nil {
				_ = flush()
				return changed, err
			}
			asset.Proxy.HasSecret = true
		}
		asset.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		updated = append(updated, asset)
		changed++
	}
	return changed, flush()
}

// ---------- import / export ----------

// ExportAssets writes every profile (without secrets) to a JSON file.
func (a *App) ExportAssets() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	assets, err := a.store.ListAssets()
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出连接配置",
		DefaultFilename: "hexshell-connections.json",
		Filters:         []runtime.FileFilter{{DisplayName: "JSON", Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	payload := map[string]any{"version": 1, "exportedAt": time.Now().Format(time.RFC3339), "assets": assets}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// PickImportFile asks for an import file.
func (a *App) PickImportFile() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择要导入的连接文件",
		Filters: []runtime.FileFilter{
			{DisplayName: "连接配置", Pattern: "*.json;*.csv;*.txt;*.conf"},
			{DisplayName: "全部文件", Pattern: "*.*"},
		},
	})
}

// ImportAssets imports connection profiles from a JSON export, a CSV file or
// an OpenSSH config file. Format "auto" detects by content.
func (a *App) ImportAssets(opts model.ImportOptions) (model.ImportResult, error) {
	if err := a.ready(); err != nil {
		return model.ImportResult{}, err
	}
	result := model.ImportResult{Errors: []string{}}
	raw, err := os.ReadFile(opts.Path)
	if err != nil {
		return result, fmt.Errorf("读取文件失败: %w", err)
	}
	format := opts.Format
	if format == "" || format == "auto" {
		format = detectFormat(opts.Path, raw)
	}

	var incoming []model.Asset
	switch format {
	case "hexshell", "json":
		incoming, err = parseJSONAssets(raw)
	case "csv":
		incoming, err = parseCSVAssets(raw, opts.DefaultUser)
	case "sshconfig":
		incoming, err = parseSSHConfig(raw, opts.DefaultUser)
	default:
		return result, fmt.Errorf("无法识别的文件格式: %s", format)
	}
	if err != nil {
		return result, err
	}

	existing, _ := a.store.ListAssets()
	now := time.Now().UTC().Format(time.RFC3339)
	toImport := make([]model.Asset, 0, len(incoming))
	for _, asset := range incoming {
		if asset.Host == "" {
			result.Skipped++
			continue
		}
		if asset.Port == 0 {
			asset.Port = 22
		}
		if asset.User == "" {
			asset.User = opts.DefaultUser
		}
		if asset.User == "" {
			asset.User = "root"
		}
		if asset.Name == "" {
			asset.Name = asset.User + "@" + asset.Host
		}
		if asset.AuthType == "" {
			asset.AuthType = model.AuthPassword
		}
		asset.VerifyHostKey = true
		asset.ID = uuid.NewString()
		asset.CreatedAt = now
		asset.UpdatedAt = now
		asset.HasSecret = false

		duplicate := false
		for _, e := range existing {
			if strings.EqualFold(e.Host, asset.Host) && e.Port == asset.Port && strings.EqualFold(e.User, asset.User) {
				duplicate = true
				if opts.Overwrite {
					asset.ID = e.ID
					asset.CreatedAt = e.CreatedAt
				}
				break
			}
		}
		if duplicate && !opts.Overwrite {
			result.Skipped++
			continue
		}
		toImport = append(toImport, asset)
	}
	// One document rewrite for the whole batch; per-asset writes made a large
	// import quadratic.
	if err := a.store.UpsertAssetsBatch(toImport); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("保存失败: %v", err))
		return result, nil
	}
	result.Imported = len(toImport)
	return result, nil
}

func detectFormat(path string, raw []byte) string {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "hexshell"
	}
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".csv"):
		return "csv"
	case strings.HasSuffix(lower, ".conf"), strings.HasSuffix(lower, ".txt"):
		return "sshconfig"
	}
	if strings.Contains(trimmed, "Host ") || strings.Contains(trimmed, "Hostname ") {
		return "sshconfig"
	}
	return "hexshell"
}

func parseJSONAssets(raw []byte) ([]model.Asset, error) {
	var wrapper struct {
		Assets []model.Asset `json:"assets"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && len(wrapper.Assets) > 0 {
		return wrapper.Assets, nil
	}
	var list []model.Asset
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	// Tolerate other clients' export shapes.
	var generic []map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("解析 JSON 失败: %w", err)
	}
	out := make([]model.Asset, 0, len(generic))
	for _, item := range generic {
		out = append(out, assetFromMap(item))
	}
	return out, nil
}

func assetFromMap(item map[string]any) model.Asset {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := item[k]; ok {
				if s, ok := v.(string); ok && s != "" {
					return s
				}
			}
		}
		return ""
	}
	num := func(keys ...string) int {
		for _, k := range keys {
			if v, ok := item[k]; ok {
				switch t := v.(type) {
				case float64:
					return int(t)
				case string:
					if n, err := strconv.Atoi(t); err == nil {
						return n
					}
				}
			}
		}
		return 0
	}
	port := num("port", "Port", "portNumber")
	if port == 0 {
		port = 22
	}
	return model.Asset{
		Name:           str("name", "Name", "title", "label"),
		Host:           str("host", "Host", "hostname", "HostName", "address", "ip"),
		Port:           port,
		User:           str("user", "User", "username", "UserName"),
		AuthType:       model.AuthPassword,
		PrivateKeyPath: str("keyPath", "privateKey", "identityFile", "IdentityFile"),
		Note:           str("note", "remark", "description"),
	}
}

func parseCSVAssets(raw []byte, defaultUser string) ([]model.Asset, error) {
	reader := csv.NewReader(strings.NewReader(string(raw)))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析 CSV 失败: %w", err)
	}
	out := []model.Asset{}
	header := map[string]int{}
	start := 0
	if len(rows) > 0 {
		for i, cell := range rows[0] {
			header[strings.ToLower(strings.TrimSpace(cell))] = i
		}
		if _, ok := header["host"]; ok {
			start = 1
		} else if _, ok := header["主机"]; ok {
			start = 1
		}
	}
	pick := func(row []string, names ...string) string {
		for _, n := range names {
			if idx, ok := header[n]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
		}
		return ""
	}
	for _, row := range rows[start:] {
		if len(row) == 0 {
			continue
		}
		asset := model.Asset{AuthType: model.AuthPassword}
		if start == 1 {
			asset.Name = pick(row, "name", "名称")
			asset.Host = pick(row, "host", "主机", "ip", "地址")
			asset.User = pick(row, "user", "username", "用户名", "账号")
			asset.Port, _ = strconv.Atoi(pick(row, "port", "端口"))
			asset.Note = pick(row, "note", "备注")
		} else if len(row) >= 1 {
			asset.Host = strings.TrimSpace(row[0])
			if len(row) > 1 {
				asset.Port, _ = strconv.Atoi(strings.TrimSpace(row[1]))
			}
			if len(row) > 2 {
				asset.User = strings.TrimSpace(row[2])
			}
		}
		if asset.Port == 0 {
			asset.Port = 22
		}
		if asset.User == "" {
			asset.User = defaultUser
		}
		out = append(out, asset)
	}
	return out, nil
}

func parseSSHConfig(raw []byte, defaultUser string) ([]model.Asset, error) {
	out := []model.Asset{}
	var current *model.Asset
	flush := func() {
		if current != nil && current.Host != "" {
			if current.Port == 0 {
				current.Port = 22
			}
			if current.AuthType == "" {
				current.AuthType = model.AuthPassword
			}
			out = append(out, *current)
		}
		current = nil
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		value := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		switch key {
		case "host":
			flush()
			name := strings.Fields(value)
			if len(name) == 0 || name[0] == "*" {
				continue
			}
			current = &model.Asset{Name: name[0], AuthType: model.AuthPassword}
		case "hostname":
			if current != nil {
				current.Host = fields[1]
			}
		case "user":
			if current != nil {
				current.User = fields[1]
			}
		case "port":
			if current != nil {
				current.Port, _ = strconv.Atoi(fields[1])
			}
		case "identityfile":
			if current != nil {
				current.PrivateKeyPath = strings.Trim(value, "\"")
				current.AuthType = model.AuthPrivateKey
			}
		case "proxyjump":
			if current != nil {
				current.Note = strings.TrimSpace(current.Note + " ProxyJump=" + fields[1])
			}
		}
	}
	flush()
	for i := range out {
		if out[i].User == "" {
			out[i].User = defaultUser
		}
		if out[i].Host == "" {
			out[i].Host = out[i].Name
		}
	}
	return out, nil
}

// ---------- tunnels ----------

// SaveTunnel creates or updates one forwarding rule for an asset.
func (a *App) SaveTunnel(in model.TunnelInput) (model.Tunnel, error) {
	if err := a.ready(); err != nil {
		return model.Tunnel{}, err
	}
	t := in.Tunnel
	if t.BindPort <= 0 || t.BindPort > 65535 {
		return model.Tunnel{}, errors.New("绑定端口必须在 1-65535 之间")
	}
	if (t.Type == model.TunnelLocal || t.Type == model.TunnelRemote) && (t.TargetHost == "" || t.TargetPort <= 0) {
		return model.Tunnel{}, errors.New("本地/远程转发需要填写目标地址与端口")
	}
	if t.Name == "" {
		t.Name = fmt.Sprintf("%s:%d", t.BindIP, t.BindPort)
	}
	return a.store.UpsertTunnel(in.AssetID, t)
}

// DeleteTunnel removes one forwarding rule.
func (a *App) DeleteTunnel(assetID, tunnelID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.DeleteTunnel(assetID, tunnelID)
}

// StartTunnel starts one rule on a live session.
func (a *App) StartTunnel(sessionID, tunnelID string) (model.TunnelStatus, error) {
	if err := a.ready(); err != nil {
		return model.TunnelStatus{}, err
	}
	info, found := a.findSession(sessionID)
	if !found {
		return model.TunnelStatus{}, errors.New("会话不存在")
	}
	asset, err := a.store.GetAsset(info.AssetID)
	if err != nil {
		return model.TunnelStatus{}, err
	}
	for _, t := range asset.Tunnels {
		if t.ID == tunnelID {
			return a.ssh.StartTunnel(sessionID, t)
		}
	}
	return model.TunnelStatus{}, errors.New("隧道配置不存在")
}

// StopTunnel stops one running rule.
func (a *App) StopTunnel(sessionID, tunnelID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.StopTunnel(sessionID, tunnelID)
}

// TunnelStatuses lists every running tunnel.
func (a *App) TunnelStatuses() ([]model.TunnelStatus, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.ssh.TunnelStatuses(), nil
}

func (a *App) findSession(sessionID string) (model.SessionInfo, bool) {
	for _, s := range a.ssh.List() {
		if s.ID == sessionID {
			return s, true
		}
	}
	return model.SessionInfo{}, false
}

const remoteStatsCommand = `LC_ALL=C
if [ ! -r /proc/stat ] || [ ! -r /proc/meminfo ] || [ ! -r /proc/net/dev ]; then
  echo "hexshell: remote resource monitoring requires Linux /proc" >&2
  exit 64
fi
printf 'cpu='
awk '$1 == "cpu" { total=0; for (i=2; i<=NF; i++) total+=$i; printf "%.0f %.0f\n", total, $5+$6; exit }' /proc/stat
printf 'cores='
(getconf _NPROCESSORS_ONLN 2>/dev/null || awk '/^processor[[:space:]]*:/ { n++ } END { print n+0 }' /proc/cpuinfo)
printf 'net='
iface=$(awk '$2 == "00000000" { print $1; exit }' /proc/net/route 2>/dev/null)
if [ -n "$iface" ]; then
  awk -F: -v iface="$iface" '{ name=$1; gsub(/[[:space:]]/, "", name); if (name == iface) { split($2, v, " "); printf "%.0f %.0f\n", v[1], v[9]; found=1; exit } } END { if (!found) print "0 0" }' /proc/net/dev
else
  awk -F: 'NR > 2 { name=$1; gsub(/[[:space:]]/, "", name); if (name == "lo") next; split($2, v, " "); rx+=v[1]; tx+=v[9] } END { printf "%.0f %.0f\n", rx, tx }' /proc/net/dev
fi
printf 'mem='
awk '$1 == "MemTotal:" { total=$2 } $1 == "MemAvailable:" { available=$2 } $1 == "MemFree:" { free=$2 } $1 == "Buffers:" { buffers=$2 } $1 == "Cached:" { cached=$2 } END { if (!available) available=free+buffers+cached; printf "%.0f %.0f\n", (total-available)*1024, total*1024 }' /proc/meminfo
printf 'disk='
df -Pk / 2>/dev/null | awk 'NR == 2 { printf "%.0f %.0f\n", $3*1024, $2*1024 }'
if [ -r /proc/uptime ]; then
  awk '{ printf "uptime=%.0f\n", int($1) }' /proc/uptime
fi`

func parseRemoteStatsPair(value string) (int64, int64, error) {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return 0, 0, errors.New("远程状态数据格式错误")
	}
	first, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || first < 0 {
		return 0, 0, errors.New("远程状态数据格式错误")
	}
	second, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || second < 0 {
		return 0, 0, errors.New("远程状态数据格式错误")
	}
	return first, second, nil
}

func parseRemoteStatsOutput(raw string, sampledAt int64) (model.RemoteStats, error) {
	stats := model.RemoteStats{SampledAt: sampledAt, UptimeSec: -1}
	seen := make(map[string]bool, 5)
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "uptime":
			// 运行时间是可选信息；受限环境读不到时仍保留其他监控数据。
			if seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && seconds >= 0 {
				stats.UptimeSec = seconds
			}
		case "cpu":
			var err error
			stats.CPUTotal, stats.CPUIdle, err = parseRemoteStatsPair(value)
			if err != nil {
				return model.RemoteStats{}, err
			}
			seen[key] = true
		case "cores":
			cores, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || cores <= 0 {
				return model.RemoteStats{}, errors.New("远程 CPU 核心数无效")
			}
			stats.CPUCores = cores
			seen[key] = true
		case "net":
			var err error
			stats.NetworkRxBytes, stats.NetworkTxBytes, err = parseRemoteStatsPair(value)
			if err != nil {
				return model.RemoteStats{}, err
			}
			seen[key] = true
		case "mem":
			var err error
			stats.MemoryUsed, stats.MemoryTotal, err = parseRemoteStatsPair(value)
			if err != nil {
				return model.RemoteStats{}, err
			}
			seen[key] = true
		case "disk":
			var err error
			stats.DiskUsed, stats.DiskTotal, err = parseRemoteStatsPair(value)
			if err != nil {
				return model.RemoteStats{}, err
			}
			seen[key] = true
		}
	}
	for _, key := range []string{"cpu", "cores", "net", "mem", "disk"} {
		if !seen[key] {
			return model.RemoteStats{}, fmt.Errorf("远程状态缺少 %s 数据", key)
		}
	}
	if stats.CPUTotal <= 0 || stats.MemoryTotal <= 0 || stats.DiskTotal <= 0 {
		return model.RemoteStats{}, errors.New("远程状态数据无效")
	}
	return stats, nil
}

// ---------- sessions ----------

// OpenSession starts an interactive shell for one asset.
func (a *App) OpenSession(opts model.OpenOptions) (model.SessionInfo, error) {
	if err := a.ready(); err != nil {
		return model.SessionInfo{}, err
	}
	asset, err := a.store.GetAsset(strings.TrimSpace(opts.AssetID))
	if err != nil {
		return model.SessionInfo{}, errors.New("资产不存在，可能已被删除")
	}
	secret, err := a.resolveSecret(asset.ID, "")
	if err != nil {
		return model.SessionInfo{}, err
	}
	proxySecret, _ := a.resolveSecret(asset.ID, "proxy")
	jumpSecret, _ := a.resolveSecret(asset.ID, "jump")

	cfg, err := a.buildConfig(asset, secret, proxySecret, jumpSecret)
	if err != nil {
		return model.SessionInfo{}, err
	}
	cfg.Cols = opts.Cols
	cfg.Rows = opts.Rows
	if opts.Title != "" {
		cfg.Title = opts.Title
	}
	if settings, err := a.store.LoadSettings(); err == nil {
		if cfg.LogDir == "" {
			cfg.LogDir = settings.LogDir
		}
	}

	info, err := a.ssh.Open(cfg)
	if err != nil {
		return model.SessionInfo{}, err
	}
	// Start the SFTP subsystem in parallel with the terminal's first render.
	// The panel can reuse this channel when it performs its initial listing.
	if asset.EnableSFTP && !asset.EnabledPureTerm {
		go func(sessionID string) {
			if err := a.ssh.WarmSFTP(sessionID); err != nil {
				runtime.LogDebugf(a.ctx, "SFTP 预热失败（%s）: %v", sessionID, err)
			}
		}(info.ID)
	}
	if err := a.store.TouchAsset(asset.ID); err != nil {
		runtime.LogWarningf(a.ctx, "更新最近使用时间失败: %v", err)
	}
	// SFTP-SUDO: connections configured to manage files as root must elevate
	// once the session is up, because the SFTP channel is per session.
	if asset.SFTPRoot {
		go func() {
			time.Sleep(1200 * time.Millisecond)
			if _, err := a.SftpAsRoot(info.ID); err != nil {
				runtime.EventsEmit(a.ctx, "sftp:root", map[string]string{
					"sessionID": info.ID, "error": err.Error(),
				})
				return
			}
			runtime.EventsEmit(a.ctx, "sftp:root", map[string]string{"sessionID": info.ID, "ok": "1"})
		}()
	}
	// Start tunnels marked for automatic startup.
	if !opts.SkipAutoStartTunnels && len(asset.Tunnels) > 0 {
		go func() {
			time.Sleep(1200 * time.Millisecond)
			latest, err := a.store.GetAsset(asset.ID)
			if err != nil {
				return
			}
			for _, st := range a.ssh.AutoStartTunnels(info.ID, latest.Tunnels) {
				if st.State == "error" {
					runtime.EventsEmit(a.ctx, "tunnel:status", st)
				}
			}
		}()
	}
	return info, nil
}

// ReadySession tells the backend the terminal is mounted so buffered output
// can be flushed.
func (a *App) ReadySession(sessionID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.Ready(sessionID)
}

// WriteSession forwards base64 encoded terminal input to a session.
func (a *App) WriteSession(sessionID string, dataB64 string) error {
	if err := a.ready(); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return fmt.Errorf("输入解码失败: %w", err)
	}
	return a.ssh.Write(sessionID, data)
}

// BroadcastWrite sends the same input to several sessions (输入广播).
func (a *App) BroadcastWrite(sessionIDs []string, dataB64 string) error {
	if err := a.ready(); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return fmt.Errorf("输入解码失败: %w", err)
	}
	return a.ssh.Broadcast(sessionIDs, data)
}

// ResizeSession reports a new terminal size.
func (a *App) ResizeSession(sessionID string, cols int, rows int) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.Resize(sessionID, cols, rows)
}

// CloseSession ends one session.
func (a *App) CloseSession(sessionID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.Close(sessionID)
}

// Sessions lists live sessions, used to restore state after a UI reload.
func (a *App) Sessions() ([]model.SessionInfo, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.ssh.List(), nil
}

// SessionCwd reports the directory the remote shell last reported.
func (a *App) SessionCwd(sessionID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.ssh.Cwd(sessionID), nil
}

// ProbeJar reports the jars in a directory together with every running
// `java -jar` process on the host, so the deploy dialog can show what exists
// before anything is stopped.
func (a *App) ProbeJar(sessionID, dir string) (model.JarProbe, error) {
	if err := a.ready(); err != nil {
		return model.JarProbe{}, err
	}
	return a.ssh.ProbeJar(sessionID, dir)
}

// DeployJar stops the given processes and starts the chosen jar.
func (a *App) DeployJar(req model.DeployRequest) (model.DeployResult, error) {
	if err := a.ready(); err != nil {
		return model.DeployResult{}, err
	}
	return a.ssh.DeployJar(req)
}

// TailRemoteLog incrementally reads a growing deployment log without routing
// it through the interactive shell or downloading the whole file each time.
func (a *App) TailRemoteLog(sessionID, path string, offset int64, limit int) (model.RemoteFileTail, error) {
	if err := a.ready(); err != nil {
		return model.RemoteFileTail{}, err
	}
	if strings.TrimSpace(path) == "" {
		return model.RemoteFileTail{}, errors.New("日志文件路径不能为空")
	}
	return a.ssh.SFTPTailFile(sessionID, path, offset, limit)
}

// SessionStats samples Linux resource counters through a separate SSH command
// channel so the interactive terminal input and output remain untouched.
func (a *App) SessionStats(sessionID string) (model.RemoteStats, error) {
	if err := a.ready(); err != nil {
		return model.RemoteStats{}, err
	}
	out, err := a.ssh.RunCommandWithTimeout(sessionID, remoteStatsCommand, 8*time.Second)
	if err != nil {
		message := strings.TrimSpace(out)
		if message != "" {
			return model.RemoteStats{}, errors.New(message)
		}
		return model.RemoteStats{}, fmt.Errorf("读取远程状态失败: %w", err)
	}
	return parseRemoteStatsOutput(out, time.Now().UnixMilli())
}

// ---------- recording ----------

// StartRecording tees a session's output into a log file.
func (a *App) StartRecording(sessionID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dir := ""
	if settings, err := a.store.LoadSettings(); err == nil {
		dir = settings.LogDir
	}
	if err := a.ssh.StartRecording(sessionID, dir); err != nil {
		return "", err
	}
	return a.ssh.RecordingPath(sessionID), nil
}

// StopRecording stops logging and returns the finished file path.
func (a *App) StopRecording(sessionID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.ssh.StopRecording(sessionID)
}

func localFileURL(path string) (string, os.FileInfo, error) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "." || !filepath.IsAbs(clean) {
		return "", nil, errors.New("本地路径无效")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return "", nil, fmt.Errorf("本地路径不可用: %w", err)
	}
	return (&url.URL{Scheme: "file", Path: clean}).String(), info, nil
}

// OpenPath opens a local file with its default application, or a folder in Finder.
func (a *App) OpenPath(path string) error {
	target, _, err := localFileURL(path)
	if err != nil {
		return err
	}
	if err := browser.OpenURL(target); err != nil {
		return fmt.Errorf("调用系统默认应用失败: %w", err)
	}
	return nil
}

// RevealPath opens the containing folder for a local file, or the folder itself.
func (a *App) RevealPath(path string) error {
	target, info, err := localFileURL(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		target = (&url.URL{Scheme: "file", Path: filepath.Dir(filepath.Clean(path))}).String()
	}
	if err := browser.OpenURL(target); err != nil {
		return fmt.Errorf("打开本地目录失败: %w", err)
	}
	return nil
}

// ---------- sftp ----------

// SftpAsRoot switches a session's SFTP channel to root through sudo
// (SFTP-SUDO). The login password is reused for sudo, which is why the profile
// has to store one.
func (a *App) SftpAsRoot(sessionID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	info, found := a.findSession(sessionID)
	if !found {
		return "", errors.New("会话不存在")
	}
	asset, err := a.store.GetAsset(info.AssetID)
	if err != nil {
		return "", errors.New("资产不存在")
	}
	secret, err := a.resolveSecret(asset.ID, "")
	if err != nil {
		return "", err
	}
	if err := a.ssh.SFTPSudo(sessionID, secret, asset.SftpCommand); err != nil {
		return "", err
	}
	return "已切换为 root 权限（SFTP-SUDO）", nil
}

// SudoActive reports whether a session is currently managing files as root.
func (a *App) SudoActive(sessionID string) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	return a.ssh.SudoActive(sessionID), nil
}

// SftpHome returns the remote login directory.
func (a *App) SftpHome(sessionID string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.ssh.SFTPHome(sessionID)
}

// SftpList lists a remote directory.
func (a *App) SftpList(sessionID, dir string) ([]model.SFTPEntry, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.ssh.SFTPList(sessionID, dir)
}

// SftpMkdir creates a remote directory.
func (a *App) SftpMkdir(sessionID, dir string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.SFTPMkdir(sessionID, dir)
}

// SftpRename renames a remote path.
func (a *App) SftpRename(sessionID, oldPath, newPath string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.SFTPRename(sessionID, oldPath, newPath)
}

// SftpChmod changes remote permissions (octal string such as "644").
func (a *App) SftpChmod(sessionID, path, mode string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.SFTPChmod(sessionID, path, mode)
}

// SftpDelete removes a remote file or directory.
func (a *App) SftpDelete(sessionID, path string, recursive bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.SFTPDelete(sessionID, path, recursive)
}

// SftpExtract extracts a supported archive directly on the remote host.
func (a *App) SftpExtract(sessionID, archivePath, targetPath string, overwrite bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.SFTPExtract(sessionID, archivePath, targetPath, overwrite)
}

// SftpReadFile reads a remote text file for the built-in editor.
func (a *App) SftpReadFile(sessionID, path string, limit int) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.ssh.SFTPReadFile(sessionID, path, limit)
}

// SftpReadFileBase64 reads a remote binary file (such as an image) and returns
// its base64-encoded bytes so the frontend can preview it without UTF-8 corruption.
func (a *App) SftpReadFileBase64(sessionID, path string, limit int) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if limit <= 0 {
		limit = 10 * 1024 * 1024
	}
	raw, err := a.ssh.SFTPReadFileBytes(sessionID, path, limit+1)
	if err != nil {
		return "", err
	}
	if len(raw) > limit {
		return "", fmt.Errorf("文件超过 %d MB 预览上限，请下载后查看", limit/(1024*1024))
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// SftpWriteFile saves text back to a remote file.
func (a *App) SftpWriteFile(sessionID, path, content string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.SFTPWriteFile(sessionID, path, content)
}

func (a *App) recordSync(rec model.SyncRecord) {
	if err := a.store.AppendSync(rec); err != nil {
		runtime.LogWarningf(a.ctx, "记录传输历史失败: %v", err)
	}
}

func (a *App) recordSyncBatch(recs []model.SyncRecord) {
	if err := a.store.AppendSyncBatch(recs); err != nil {
		runtime.LogWarningf(a.ctx, "记录传输历史失败: %v", err)
	}
}

// SftpDownload copies a remote file or directory to a local directory.
func (a *App) SftpDownload(sessionID, remotePath, localDir string) (model.SyncRecord, error) {
	if err := a.ready(); err != nil {
		return model.SyncRecord{}, err
	}
	rec, err := a.ssh.SFTPDownload(sessionID, remotePath, localDir)
	a.recordSync(rec)
	return rec, err
}

// SftpCopyRemote copies a remote file or directory from one open SSH session
// to another through the local SFTP bridge.
func (a *App) SftpCopyRemote(sourceSessionID, destinationSessionID, sourcePath, destinationDir string, overwrite bool) (model.SyncRecord, error) {
	if err := a.ready(); err != nil {
		return model.SyncRecord{}, err
	}
	rec, err := a.ssh.SFTPCopy(sourceSessionID, destinationSessionID, sourcePath, destinationDir, overwrite)
	a.recordSync(rec)
	return rec, err
}

// CancelTransfer requests cancellation of an active SFTP upload or download.
func (a *App) CancelTransfer(sessionID, transferID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.ssh.CancelTransfer(sessionID, transferID)
}

// SftpUpload copies a local file or directory to a remote directory.
func (a *App) SftpUpload(sessionID, localPath, remoteDir string, overwrite bool) (model.SyncRecord, error) {
	if err := a.ready(); err != nil {
		return model.SyncRecord{}, err
	}
	rec, err := a.ssh.SFTPUpload(sessionID, localPath, remoteDir, overwrite)
	a.recordSync(rec)
	return rec, err
}

// SftpUploadMany uploads several selected paths with a small worker pool
// (批量上传) and records the whole batch in one history update. Records keep
// the input order; the first failure is returned after every path had its
// chance, so one bad file no longer stalls the rest.
func (a *App) SftpUploadMany(sessionID string, localPaths []string, remoteDir string, overwrite bool) ([]model.SyncRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	recs := make([]model.SyncRecord, len(localPaths))
	errs := make([]error, len(localPaths))
	workers := uploadWorkers
	if len(localPaths) < workers {
		workers = len(localPaths)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				recs[i], errs[i] = a.ssh.SFTPUpload(sessionID, localPaths[i], remoteDir, overwrite)
			}
		}()
	}
	for i := range localPaths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	a.recordSyncBatch(recs)
	for _, err := range errs {
		if err != nil {
			return recs, err
		}
	}
	return recs, nil
}

// PickLocalFiles opens the native picker for files to upload.
func (a *App) PickLocalFiles() ([]string, error) {
	files, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择要上传的文件"})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// PickLocalDir opens the native picker for a directory to upload or to receive
// downloads.
func (a *App) PickLocalDir(title string) (string, error) {
	if title == "" {
		title = "选择本地目录"
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
	if err != nil {
		return "", err
	}
	return dir, nil
}

// ClipboardFiles returns the local files currently copied on the system
// clipboard (files from Finder, screenshots materialised as temp images).
// It powers 「粘贴上传」: the web view cannot see the path of a copied file,
// so the list is read from NSPasteboard instead. Empty when there is none.
func (a *App) ClipboardFiles() ([]string, error) {
	return pasteboard.Files()
}

// SyncHistory lists completed transfers.
func (a *App) SyncHistory(assetID string, limit int) ([]model.SyncRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ListSync(assetID, limit)
}

// ClearSyncHistory removes the transfer history.
func (a *App) ClearSyncHistory() error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.ClearSync()
}

// ---------- command history and quick commands ----------

// History lists recorded commands.
func (a *App) History(assetID, filter string, limit int) ([]model.HistoryEntry, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ListHistory(assetID, filter, limit)
}

// sensitiveCommandPatterns matches shell lines that clearly embed plaintext
// credentials or tokens so they are never persisted in local history.json.
var sensitiveCommandPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:^|[\s;|&])(?:export\s+)?[A-Z0-9_]*(?:PASS(?:WD|WORD)?|SECRET|TOKEN|API_?KEY|ACCESS_?KEY|PRIVATE_?KEY)\s*=\s*\S+`),
	regexp.MustCompile(`(?i)\bsshpass\s+[^\n]*-p\s*\S+`),
	regexp.MustCompile(`(?i)\b(?:mysql|mysqldump|mariadb)\b[^\n]*\s(?:-p|--password=)\S+`),
	regexp.MustCompile(`(?i)\bredis-cli\b[^\n]*\s(?:-a|--pass)\s+\S+`),
	regexp.MustCompile(`(?i)\bcurl\b[^\n]*(?:\s(?:-u|--user)\s+\S+:\S+|\bAuthorization:\s*(?:Bearer|Basic)\s+\S+)`),
	regexp.MustCompile(`(?i)\|\s*sudo\s+[^\n]*-S\b`),
}

func isSensitiveCommand(command string) bool {
	for _, pattern := range sensitiveCommandPatterns {
		if pattern.MatchString(command) {
			return true
		}
	}
	return false
}

// RecordHistory stores one executed command.
func (a *App) RecordHistory(assetID, command string) error {
	if err := a.ready(); err != nil {
		return err
	}
	// Check leading whitespace before trimming: a leading space explicitly
	// opts out of history recording (standard bash/zsh ignorespace semantics).
	if strings.HasPrefix(command, " ") || strings.HasPrefix(command, "\t") {
		return nil
	}
	command = strings.TrimSpace(command)
	if command == "" || isSensitiveCommand(command) {
		return nil
	}
	return a.store.AppendHistory(assetID, command)
}

// ClearHistory removes recorded commands, optionally for one asset.
func (a *App) ClearHistory(assetID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.ClearHistory(assetID)
}

// QuickCmds lists saved snippets.
func (a *App) QuickCmds() ([]model.QuickCmd, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ListQuickCmds()
}

// SaveQuickCmd creates or updates a snippet. Parameters are derived from the
// {{name}} placeholders in the content.
func (a *App) SaveQuickCmd(cmd model.QuickCmd) (model.QuickCmd, error) {
	if err := a.ready(); err != nil {
		return model.QuickCmd{}, err
	}
	if strings.TrimSpace(cmd.Content) == "" {
		return model.QuickCmd{}, errors.New("命令内容不能为空")
	}
	cmd.Params = extractParams(cmd.Content)
	return a.store.UpsertQuickCmd(cmd)
}

// DeleteQuickCmd removes a snippet.
func (a *App) DeleteQuickCmd(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.DeleteQuickCmd(id)
}

// RememberQuickParam stores a previously used parameter value.
func (a *App) RememberQuickParam(cmdID, param, value string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.RememberParam(cmdID, param, value)
}

// extractParams finds {{name}} placeholders in order, without duplicates.
func extractParams(content string) []string {
	var out []string
	seen := map[string]bool{}
	for {
		start := strings.Index(content, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(content[start:], "}}")
		if end < 0 {
			break
		}
		name := strings.TrimSpace(content[start+2 : start+end])
		content = content[start+end+2:]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// ---------- settings ----------

// Settings returns the application configuration.
func (a *App) Settings() (model.Settings, error) {
	if err := a.ready(); err != nil {
		return model.Settings{}, err
	}
	return a.store.LoadSettings()
}

// SaveSettings persists the application configuration.
func (a *App) SaveSettings(settings model.Settings) error {
	if err := a.ready(); err != nil {
		return err
	}
	if settings.FontSize < 8 || settings.FontSize > 32 {
		settings.FontSize = 13
	}
	if settings.Scrollback < 100 {
		settings.Scrollback = 10000
	}
	return a.store.SaveSettings(settings)
}

// ---------- ssh-copy-id ----------

// CopyID appends the local public key to the remote authorized_keys.
func (a *App) CopyID(sessionID string, applyToConfig bool) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	info, found := a.findSession(sessionID)
	if !found {
		return "", errors.New("会话不存在")
	}
	asset, err := a.store.GetAsset(info.AssetID)
	if err != nil {
		return "", errors.New("资产不存在")
	}

	pubKey, keyPath, err := a.findPublicKey(asset)
	if err != nil {
		return "", err
	}
	script := `umask 077; mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys && ` +
		`grep -qxF ` + shellQuote(pubKey) + ` ~/.ssh/authorized_keys 2>/dev/null || ` +
		`echo ` + shellQuote(pubKey) + ` >> ~/.ssh/authorized_keys; ` +
		`chmod 600 ~/.ssh/authorized_keys; echo HEXSHELL_COPYID_OK`
	out, err := a.ssh.RunCommandWithTimeout(sessionID, script, 20*time.Second)
	if err != nil {
		return "", fmt.Errorf("上传公钥失败: %w", err)
	}
	if !strings.Contains(out, "HEXSHELL_COPYID_OK") {
		return out, errors.New("远端未确认写入，请检查 ~/.ssh 权限")
	}

	if applyToConfig {
		asset.AuthType = model.AuthPrivateKey
		asset.PrivateKeyPath = keyPath
		asset.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := a.store.UpsertAsset(asset); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("已上传公钥 %s 到 %s 的 ~/.ssh/authorized_keys", filepath.Base(keyPath), asset.Name), nil
}

// findPublicKey returns the public key text matching the asset's private key,
// falling back to the usual ~/.ssh names.
func (a *App) findPublicKey(asset model.Asset) (string, string, error) {
	candidates := []string{}
	if asset.PrivateKeyPath != "" {
		candidates = append(candidates, asset.PrivateKeyPath+".pub")
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, name := range []string{"id_ed25519.pub", "id_ecdsa.pub", "id_rsa.pub"} {
			candidates = append(candidates, filepath.Join(home, ".ssh", name))
		}
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(expandHomePath(path))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(raw))
		if text == "" || !strings.Contains(text, "ssh-") {
			continue
		}
		keyPath := strings.TrimSuffix(path, ".pub")
		return text, keyPath, nil
	}
	return "", "", errors.New("找不到可用的公钥（~/.ssh/id_ed25519.pub 等），请先 ssh-keygen 生成")
}

func expandHomePath(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func shellQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

// sortAssets is a small helper used by tests and future callers.
func sortAssets(assets []model.Asset) {
	sort.SliceStable(assets, func(i, j int) bool { return assets[i].Name < assets[j].Name })
}
