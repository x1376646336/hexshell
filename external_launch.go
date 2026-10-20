package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"hexshell/internal/model"
	"hexshell/internal/sshx"
)

const (
	externalEnvelopeFlag = "--hexshell-external-file"
	externalRequestTTL   = 10 * time.Minute
	maxExternalFileSize  = 1024 * 1024
)

// adapterEnvelope 是本地 ZOC 适配器写入的一次性交接数据。
// 文件权限固定为 0600，HexShell 读取后立即删除。
type adapterEnvelope struct {
	Version          int      `json:"version"`
	Source           string   `json:"source"`
	ReceivedAt       string   `json:"receivedAt"`
	Args             []string `json:"args"`
	URLs             []string `json:"urls"`
	Files            []string `json:"files"`
	WorkingDirectory string   `json:"workingDirectory"`
}

type externalRequest struct {
	Public         model.ExternalLaunchRequest
	Credential     string
	PrivateKeyPath string
	Charset        string
	ExpiresAt      time.Time
	Diagnostic     externalDiagnostic
}

type externalTarget struct {
	Host           string
	Port           int
	User           string
	Title          string
	Credential     string
	PrivateKeyPath string
	Charset        string
	AuthType       model.AuthType
}

// externalDiagnostic 只保留结构。URL、命令行与会话文件的字段值可能包含
// 短期堡垒机凭据，因此这里有意不记录任何值。
type externalDiagnostic struct {
	ReceivedAt    string   `json:"receivedAt"`
	Source        string   `json:"source"`
	Status        string   `json:"status"`
	Message       string   `json:"message"`
	ArgumentCount int      `json:"argumentCount"`
	URLSchemes    []string `json:"urlSchemes,omitempty"`
	QueryKeys     []string `json:"queryKeys,omitempty"`
	OptionKeys    []string `json:"optionKeys,omitempty"`
	FileTypes     []string `json:"fileTypes,omitempty"`
}

func (a *App) handleExternalURL(rawURL, source string) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return
	}
	a.queueExternalInput(source, nil, []string{rawURL}, nil, "")
}

func (a *App) handleExternalArgs(args []string, workingDirectory, source string) {
	args = dropSystemLaunchArgs(args)
	if len(args) == 0 {
		return
	}
	if args[0] == externalEnvelopeFlag {
		if len(args) < 2 {
			a.queueUnsupported(source, "兼容适配器未提供交接文件", nil, nil, nil)
			return
		}
		envelope, err := readAdapterEnvelope(args[1])
		if err != nil {
			a.queueUnsupported(source, "读取兼容适配器数据失败："+err.Error(), nil, nil, nil)
			return
		}
		if strings.TrimSpace(envelope.Source) != "" {
			source = displayExternalSource(envelope.Source)
		}
		a.queueExternalInput(source, envelope.Args, envelope.URLs, envelope.Files, envelope.WorkingDirectory)
		return
	}
	a.queueExternalInput(source, args, nil, nil, workingDirectory)
}

func dropSystemLaunchArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-psn_") || strings.TrimSpace(arg) == "" {
			continue
		}
		out = append(out, arg)
	}
	return out
}

func readAdapterEnvelope(path string) (adapterEnvelope, error) {
	var envelope adapterEnvelope
	path = filepath.Clean(strings.TrimSpace(path))
	info, err := os.Lstat(path)
	if err != nil {
		return envelope, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return envelope, errors.New("交接文件类型无效")
	}
	if info.Size() <= 0 || info.Size() > maxExternalFileSize {
		return envelope, errors.New("交接文件大小无效")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return envelope, errors.New("交接文件权限不安全")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return envelope, err
	}
	// 凭据只通过一次性文件进入进程，读取后立即删除，避免留在临时目录。
	_ = os.Remove(path)
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return envelope, errors.New("交接文件格式无效")
	}
	if envelope.Version != 1 {
		return envelope, errors.New("交接文件版本不受支持")
	}
	return envelope, nil
}

func displayExternalSource(source string) string {
	source = strings.ToLower(strings.TrimSpace(source))
	if strings.Contains(source, "zoc") {
		return "明御兼容适配器（ZOC）"
	}
	return "本地兼容适配器"
}

func (a *App) queueExternalInput(source string, args, urls, files []string, workingDirectory string) {
	now := time.Now()
	diagnostic := newExternalDiagnostic(source, now, args, urls, files)
	target, ok := parseExternalTarget(args, urls, files, workingDirectory, &diagnostic)
	request := &externalRequest{
		Public: model.ExternalLaunchRequest{
			ID:         uuid.NewString(),
			Source:     source,
			ReceivedAt: now.UTC().Format(time.RFC3339),
			Status:     "unsupported",
			Message:    "已收到堡垒机启动请求，但暂时无法识别目标参数",
		},
		Diagnostic: diagnostic,
		ExpiresAt:  now.Add(externalRequestTTL),
	}
	if ok {
		request.Public.Status = "ready"
		request.Public.Message = "请确认目标信息后再建立临时连接"
		request.Public.Host = target.Host
		request.Public.Port = target.Port
		request.Public.User = target.User
		request.Public.Title = target.Title
		request.Public.AuthType = target.AuthType
		request.Public.HasCredential = target.Credential != "" || target.PrivateKeyPath != ""
		request.Credential = target.Credential
		request.PrivateKeyPath = target.PrivateKeyPath
		request.Charset = target.Charset
		request.Diagnostic.Status = "ready"
		request.Diagnostic.Message = "已识别连接目标"
	} else {
		request.Diagnostic.Status = "unsupported"
		request.Diagnostic.Message = request.Public.Message
	}
	a.addExternalRequest(request)
}

func (a *App) queueUnsupported(source, message string, args, urls, files []string) {
	now := time.Now()
	diagnostic := newExternalDiagnostic(source, now, args, urls, files)
	diagnostic.Status = "unsupported"
	diagnostic.Message = message
	a.addExternalRequest(&externalRequest{
		Public: model.ExternalLaunchRequest{
			ID:         uuid.NewString(),
			Source:     source,
			ReceivedAt: now.UTC().Format(time.RFC3339),
			Status:     "unsupported",
			Message:    message,
		},
		Diagnostic: diagnostic,
		ExpiresAt:  now.Add(externalRequestTTL),
	})
}

func (a *App) addExternalRequest(request *externalRequest) {
	a.externalMu.Lock()
	a.expireExternalRequestsLocked(time.Now())
	a.externalRequests[request.Public.ID] = request
	if a.dataDir != "" {
		request.Public.DiagnosticPath = a.writeExternalDiagnostic(request)
	}
	ctx := a.ctx
	public := request.Public
	a.externalMu.Unlock()
	if ctx != nil {
		runtime.WindowShow(ctx)
		runtime.WindowUnminimise(ctx)
		runtime.EventsEmit(ctx, "external:launch", public)
	}
}

func (a *App) flushExternalLaunches() {
	a.externalMu.Lock()
	a.expireExternalRequestsLocked(time.Now())
	requests := make([]model.ExternalLaunchRequest, 0, len(a.externalRequests))
	for _, request := range a.externalRequests {
		if request.Public.DiagnosticPath == "" {
			request.Public.DiagnosticPath = a.writeExternalDiagnostic(request)
		}
		requests = append(requests, request.Public)
	}
	ctx := a.ctx
	a.externalMu.Unlock()
	if ctx == nil {
		return
	}
	for _, request := range requests {
		runtime.EventsEmit(ctx, "external:launch", request)
	}
}

func (a *App) expireExternalRequestsLocked(now time.Time) {
	for id, request := range a.externalRequests {
		if now.After(request.ExpiresAt) {
			request.Credential = ""
			delete(a.externalRequests, id)
		}
	}
}

func (a *App) writeExternalDiagnostic(request *externalRequest) string {
	if a.dataDir == "" {
		return ""
	}
	dir := filepath.Join(a.dataDir, "integration")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	path := filepath.Join(dir, "last-external-launch.json")
	raw, err := json.MarshalIndent(request.Diagnostic, "", "  ")
	if err != nil {
		return ""
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		return ""
	}
	_ = os.Chmod(path, 0o600)
	return path
}

// PendingExternalLaunches 供前端找回事件监听器挂载前已经到达的请求。
func (a *App) PendingExternalLaunches() []model.ExternalLaunchRequest {
	a.externalMu.Lock()
	defer a.externalMu.Unlock()
	a.expireExternalRequestsLocked(time.Now())
	out := make([]model.ExternalLaunchRequest, 0, len(a.externalRequests))
	for _, request := range a.externalRequests {
		out = append(out, request.Public)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReceivedAt < out[j].ReceivedAt })
	return out
}

// DismissExternalLaunch 拒绝请求并清除内存中的临时凭据。
func (a *App) DismissExternalLaunch(id string) {
	a.externalMu.Lock()
	if request := a.externalRequests[id]; request != nil {
		request.Credential = ""
	}
	delete(a.externalRequests, id)
	a.externalMu.Unlock()
}

// OpenExternalSession 仅在用户明确确认后打开临时会话，不创建资产，也不写入钥匙串。
func (a *App) OpenExternalSession(opts model.ExternalOpenOptions) (model.SessionInfo, error) {
	if err := a.ready(); err != nil {
		return model.SessionInfo{}, err
	}
	a.externalMu.Lock()
	a.expireExternalRequestsLocked(time.Now())
	request := a.externalRequests[strings.TrimSpace(opts.RequestID)]
	if request == nil {
		a.externalMu.Unlock()
		return model.SessionInfo{}, errors.New("外部连接请求已过期，请从堡垒机重新发起")
	}
	if request.Public.Status != "ready" {
		a.externalMu.Unlock()
		return model.SessionInfo{}, errors.New("当前启动参数尚未识别，无法建立连接")
	}
	public := request.Public
	credential := request.Credential
	privateKeyPath := request.PrivateKeyPath
	charset := request.Charset
	a.externalMu.Unlock()

	if charset == "" {
		charset = "auto"
	}
	cfg := sshx.Config{
		AssetID:           "external:" + public.ID,
		Title:             public.Title,
		Host:              public.Host,
		Port:              public.Port,
		User:              public.User,
		AuthType:          public.AuthType,
		PrivateKeyPath:    privateKeyPath,
		Secret:            credential,
		InteractiveAuth:   true,
		TerminalType:      "xterm-256color",
		Charset:           charset,
		Heartbeat:         30,
		Timeout:           20,
		EnabledEnhanced:   true,
		SkipHostKeyVerify: false,
		KnownHostsPath:    a.knownHostsPath(),
		ExtraKnownHosts:   a.userKnownHosts(),
		Cols:              opts.Cols,
		Rows:              opts.Rows,
	}
	if settings, err := a.store.LoadSettings(); err == nil {
		cfg.LogDir = settings.LogDir
	}
	info, err := a.ssh.Open(cfg)
	if err != nil {
		return model.SessionInfo{}, err
	}
	a.DismissExternalLaunch(public.ID)
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "external:launch-done", public.ID)
	}
	return info, nil
}

func newExternalDiagnostic(source string, now time.Time, args, urls, files []string) externalDiagnostic {
	diagnostic := externalDiagnostic{
		ReceivedAt:    now.UTC().Format(time.RFC3339),
		Source:        source,
		ArgumentCount: len(args),
	}
	for _, raw := range append([]string(nil), urls...) {
		if parsed, err := url.Parse(strings.TrimSpace(raw)); err == nil {
			diagnostic.URLSchemes = addUnique(diagnostic.URLSchemes, strings.ToLower(parsed.Scheme))
			for key := range parsed.Query() {
				diagnostic.QueryKeys = addUnique(diagnostic.QueryKeys, strings.ToLower(key))
			}
		}
	}
	for _, arg := range args {
		if parsed, err := url.Parse(strings.TrimSpace(arg)); err == nil && parsed.Scheme != "" {
			diagnostic.URLSchemes = addUnique(diagnostic.URLSchemes, strings.ToLower(parsed.Scheme))
			for key := range parsed.Query() {
				diagnostic.QueryKeys = addUnique(diagnostic.QueryKeys, strings.ToLower(key))
			}
		}
		if key, _, ok := splitExternalOption(arg); ok {
			diagnostic.OptionKeys = addUnique(diagnostic.OptionKeys, key)
		}
	}
	for _, path := range files {
		recordExternalFileShape(&diagnostic, path)
	}
	sort.Strings(diagnostic.URLSchemes)
	sort.Strings(diagnostic.QueryKeys)
	sort.Strings(diagnostic.OptionKeys)
	sort.Strings(diagnostic.FileTypes)
	return diagnostic
}

func addUnique(values []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func recordExternalFileShape(diagnostic *externalDiagnostic, path string) {
	if parsed, err := url.Parse(strings.TrimSpace(path)); err == nil && parsed.Scheme != "" {
		diagnostic.URLSchemes = addUnique(diagnostic.URLSchemes, strings.ToLower(parsed.Scheme))
		for key := range parsed.Query() {
			diagnostic.QueryKeys = addUnique(diagnostic.QueryKeys, strings.ToLower(key))
		}
		return
	}
	// 只接受短小的字母数字扩展名，避免堡垒机把凭据拼进文件名时被诊断信息持久化。
	clean := strings.SplitN(strings.SplitN(path, "?", 2)[0], "#", 2)[0]
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(clean)), ".")
	if ext == "" {
		diagnostic.FileTypes = addUnique(diagnostic.FileTypes, "无扩展名")
		return
	}
	if len(ext) > 12 {
		diagnostic.FileTypes = addUnique(diagnostic.FileTypes, "未知")
		return
	}
	for _, char := range ext {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			diagnostic.FileTypes = addUnique(diagnostic.FileTypes, "未知")
			return
		}
	}
	diagnostic.FileTypes = addUnique(diagnostic.FileTypes, "."+ext)
}

func parseExternalTarget(args, urls, files []string, workingDirectory string, diagnostic *externalDiagnostic) (externalTarget, bool) {
	var target externalTarget
	for _, raw := range urls {
		mergeExternalTarget(&target, parseExternalURL(raw, diagnostic))
	}
	mergeExternalTarget(&target, parseExternalArgs(args, diagnostic))
	for _, path := range files {
		if parsed := parseExternalURL(path, diagnostic); parsed.Host != "" {
			mergeExternalTarget(&target, parsed)
			continue
		}
		if !filepath.IsAbs(path) && workingDirectory != "" {
			path = filepath.Join(workingDirectory, path)
		}
		mergeExternalTarget(&target, parseExternalSessionFile(path, diagnostic))
	}
	normalizeExternalTarget(&target)
	return target, target.Host != "" && target.Port > 0 && target.Port <= 65535
}

func mergeExternalTarget(dst *externalTarget, src externalTarget) {
	if dst.Host == "" {
		dst.Host = src.Host
	}
	if dst.Port == 0 {
		dst.Port = src.Port
	}
	if dst.User == "" {
		dst.User = src.User
	}
	if dst.Title == "" {
		dst.Title = src.Title
	}
	if dst.Credential == "" {
		dst.Credential = src.Credential
	}
	if dst.PrivateKeyPath == "" {
		dst.PrivateKeyPath = src.PrivateKeyPath
	}
	if dst.Charset == "" {
		dst.Charset = src.Charset
	}
	if dst.AuthType == "" {
		dst.AuthType = src.AuthType
	}
}

func normalizeExternalTarget(target *externalTarget) {
	target.Host = strings.Trim(strings.TrimSpace(target.Host), "[]")
	target.User = strings.TrimSpace(target.User)
	if target.Port == 0 {
		target.Port = 22
	}
	if target.User == "" {
		target.User = "root"
	}
	if target.Title == "" {
		target.Title = target.User + "@" + target.Host
	}
	if target.Charset == "" {
		target.Charset = "auto"
	}
	if target.PrivateKeyPath != "" {
		target.AuthType = model.AuthPrivateKey
	} else if target.AuthType == "" || target.AuthType == model.AuthNone {
		target.AuthType = model.AuthPassword
	}
}

func parseExternalURL(raw string, diagnostic *externalDiagnostic) externalTarget {
	var target externalTarget
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" {
		return target
	}
	scheme := strings.ToLower(parsed.Scheme)
	diagnostic.URLSchemes = addUnique(diagnostic.URLSchemes, scheme)
	if scheme != "hexshell" && scheme != "zoc" && scheme != "zoc8" && scheme != "ssh" {
		return target
	}
	query := make(map[string]string)
	for key, values := range parsed.Query() {
		lower := strings.ToLower(strings.TrimSpace(key))
		diagnostic.QueryKeys = addUnique(diagnostic.QueryKeys, lower)
		if len(values) > 0 && query[lower] == "" {
			query[lower] = values[0]
		}
	}
	if parsed.User != nil {
		target.User = parsed.User.Username()
		if password, ok := parsed.User.Password(); ok {
			target.Credential = password
		}
	}
	if scheme == "ssh" || (parsed.Hostname() != "" && !strings.EqualFold(parsed.Hostname(), "connect")) {
		target.Host = parsed.Hostname()
		if port, _ := strconv.Atoi(parsed.Port()); port > 0 {
			target.Port = port
		}
	}
	target.Host = queryOr(target.Host, query, "host", "hostname", "server", "address", "addr", "ip")
	target.User = queryOr(target.User, query, "user", "username", "login", "account")
	target.Credential = queryOr(target.Credential, query, "password", "passwd", "pwd", "credential", "secret", "token")
	target.Title = queryOr(target.Title, query, "title", "name", "session", "label")
	target.PrivateKeyPath = queryOr(target.PrivateKeyPath, query, "identity", "identityfile", "key", "keyfile")
	target.Charset = queryOr(target.Charset, query, "charset", "encoding")
	if port, _ := strconv.Atoi(firstQuery(query, "port", "sshport")); port > 0 {
		target.Port = port
	}
	if nested := firstQuery(query, "url", "uri", "target"); nested != "" && target.Host == "" {
		if strings.Contains(nested, "://") {
			mergeExternalTarget(&target, parseExternalURL(nested, diagnostic))
		} else {
			applyExternalAddress(&target, nested)
		}
	}
	if command := firstQuery(query, "command", "cmd", "sshcommand"); command != "" && target.Host == "" {
		mergeExternalTarget(&target, parseExternalArgs(splitCommandLine(command), diagnostic))
	}
	return target
}

func firstQuery(values map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(values[key]); value != "" {
			return value
		}
	}
	return ""
}

func queryOr(current string, values map[string]string, keys ...string) string {
	if value := firstQuery(values, keys...); value != "" {
		return value
	}
	return current
}

func parseExternalArgs(args []string, diagnostic *externalDiagnostic) externalTarget {
	var target externalTarget
	for i := 0; i < len(args); i++ {
		token := strings.TrimSpace(args[i])
		if token == "" || strings.EqualFold(token, "ssh") || strings.HasSuffix(strings.ToLower(token), "/ssh") {
			continue
		}
		if parsed := parseExternalURL(token, diagnostic); parsed.Host != "" {
			mergeExternalTarget(&target, parsed)
			continue
		}
		key, value, isOption := splitExternalOption(token)
		if isOption {
			diagnostic.OptionKeys = addUnique(diagnostic.OptionKeys, key)
			if value == "" && externalOptionTakesValue(key) && i+1 < len(args) {
				i++
				value = args[i]
			}
			applyExternalOption(&target, key, value)
			continue
		}
		if target.Host == "" && !strings.ContainsAny(token, "/\\") {
			applyExternalAddress(&target, token)
		}
	}
	return target
}

func splitExternalOption(token string) (string, string, bool) {
	token = strings.TrimSpace(token)
	if token == "" || (!strings.HasPrefix(token, "-") && !strings.HasPrefix(token, "/")) {
		return "", "", false
	}
	trimmed := strings.TrimLeft(token, "-/")
	if trimmed == "" {
		return "", "", false
	}
	key, value := trimmed, ""
	if index := strings.IndexAny(trimmed, "=:"); index > 0 {
		key, value = trimmed[:index], trimmed[index+1:]
	}
	key = strings.ToLower(strings.TrimSpace(key))
	return key, strings.Trim(strings.TrimSpace(value), "\"'"), true
}

func externalOptionTakesValue(key string) bool {
	switch key {
	case "h", "host", "hostname", "server", "address", "ip", "p", "port", "sshport", "l", "user", "username", "login", "account", "pw", "password", "passwd", "pwd", "credential", "token", "i", "identity", "identityfile", "key", "keyfile", "title", "name", "session", "charset", "encoding", "connect":
		return true
	default:
		return false
	}
}

func applyExternalOption(target *externalTarget, key, value string) {
	value = strings.Trim(strings.TrimSpace(value), "\"'")
	switch key {
	case "h", "host", "hostname", "server", "address", "ip":
		target.Host = value
	case "p", "port", "sshport":
		if port, _ := strconv.Atoi(value); port > 0 {
			target.Port = port
		}
	case "l", "user", "username", "login", "account":
		target.User = value
	case "pw", "password", "passwd", "pwd", "credential", "token":
		target.Credential = value
	case "i", "identity", "identityfile", "key", "keyfile":
		target.PrivateKeyPath = value
	case "title", "name", "session":
		target.Title = value
	case "charset", "encoding":
		target.Charset = value
	case "connect":
		applyExternalAddress(target, value)
	}
}

func applyExternalAddress(target *externalTarget, address string) {
	address = strings.Trim(strings.TrimSpace(address), "\"'")
	if address == "" {
		return
	}
	if strings.Contains(address, "://") {
		diagnostic := externalDiagnostic{}
		mergeExternalTarget(target, parseExternalURL(address, &diagnostic))
		return
	}
	if at := strings.LastIndex(address, "@"); at >= 0 {
		if target.User == "" {
			target.User = address[:at]
		}
		address = address[at+1:]
	}
	if host, portText, err := net.SplitHostPort(address); err == nil {
		target.Host = host
		if port, _ := strconv.Atoi(portText); port > 0 {
			target.Port = port
		}
		return
	}
	if strings.Count(address, ":") == 1 {
		if host, portText, ok := strings.Cut(address, ":"); ok {
			if port, err := strconv.Atoi(portText); err == nil && port > 0 {
				target.Host, target.Port = host, port
				return
			}
		}
	}
	target.Host = strings.Trim(address, "[]")
}

func parseExternalSessionFile(path string, diagnostic *externalDiagnostic) externalTarget {
	var target externalTarget
	ext := strings.ToLower(filepath.Ext(path))
	recordExternalFileShape(diagnostic, path)
	switch ext {
	case ".zoc", ".zoc7", ".zoc8", ".ssh", ".session", ".url", ".ini", ".txt":
	default:
		return target
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxExternalFileSize {
		return target
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return target
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.Contains(line, "://") {
			mergeExternalTarget(&target, parseExternalURL(line, diagnostic))
			if target.Host != "" {
				continue
			}
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		diagnostic.OptionKeys = addUnique(diagnostic.OptionKeys, key)
		applyExternalOption(&target, key, value)
	}
	return target
}

func splitCommandLine(command string) []string {
	var tokens []string
	var current strings.Builder
	quote := rune(0)
	escaped := false
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, char := range command {
		if escaped {
			current.WriteRune(char)
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
			} else {
				current.WriteRune(char)
			}
			continue
		}
		if char == '\'' || char == '"' {
			quote = char
			continue
		}
		if unicode.IsSpace(char) {
			flush()
			continue
		}
		current.WriteRune(char)
	}
	if escaped {
		current.WriteRune('\\')
	}
	flush()
	return tokens
}
