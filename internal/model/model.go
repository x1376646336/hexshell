// Package model holds the shapes shared between the Go backend and the Vue
// frontend. Field names and semantics follow the connection model the original
// tool exposes in its UI, so the two stay comparable.
//
// Secrets never live here: passwords and passphrases are only referenced by
// "HasSecret"-style flags and stored in the macOS Keychain by package secret.
package model

// AuthType selects how a session authenticates.
type AuthType string

const (
	AuthPassword   AuthType = "password"
	AuthPrivateKey AuthType = "privateKey"
	AuthAgent      AuthType = "agent"
	AuthNone       AuthType = "none"
)

// ProxyMethod selects how the TCP connection to the target is established.
// ProxySSH means "tunnel through another saved SSH connection" (SSH 跳板).
type ProxyMethod string

const (
	ProxyNone   ProxyMethod = "none"
	ProxyHTTP   ProxyMethod = "http"
	ProxyHTTPS  ProxyMethod = "https"
	ProxySOCKS5 ProxyMethod = "socks5"
	ProxySSH    ProxyMethod = "ssh"
)

// Environment is the colour-coded stage label shown next to a connection.
type Environment string

const (
	EnvNone Environment = "none"
	EnvAuto Environment = "auto"
	EnvDev  Environment = "dev"
	EnvTest Environment = "test"
	EnvProd Environment = "prod"
)

// ProxyConfig describes the pre-connection hop.
type ProxyConfig struct {
	Method    ProxyMethod `json:"method"`
	Host      string      `json:"host"`
	Port      int         `json:"port"`
	User      string      `json:"user"`
	Timeout   int         `json:"timeout"`
	SSHID     string      `json:"sshId"`
	HasSecret bool        `json:"hasSecret"`
}

// EnvVar is one environment variable injected into the remote shell.
type EnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// TunnelType selects the forwarding direction and mode.
type TunnelType string

const (
	TunnelLocal        TunnelType = "local"       // -L  single TCP port
	TunnelRemote       TunnelType = "remote"      // -R  single TCP port
	TunnelLocalSOCKS5  TunnelType = "localSocks5" // -D  all TCP traffic
	TunnelRemoteSOCKS5 TunnelType = "remoteSocks5"
)

// Tunnel is one saved port-forwarding rule belonging to an asset.
type Tunnel struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Type       TunnelType `json:"type"`
	BindIP     string     `json:"bindIp"`
	BindPort   int        `json:"bindPort"`
	TargetHost string     `json:"targetHost"`
	TargetPort int        `json:"targetPort"`
	AutoStart  bool       `json:"autoStart"`
	Disabled   bool       `json:"disabled"`
	Note       string     `json:"note"`
	Color      string     `json:"color"`
}

// Asset is a saved SSH connection profile.
type Asset struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Host     string      `json:"host"`
	Port     int         `json:"port"`
	User     string      `json:"user"`
	AuthType AuthType    `json:"authType"`
	Proxy    ProxyConfig `json:"proxy"`
	// EnableInteractiveAuth asks the UI for keyboard-interactive answers even
	// when the server presents only one question. With it disabled, one prompt
	// retains the historical saved-password fallback.
	EnableInteractiveAuth bool `json:"enableInteractiveAuth"`

	// PrivateKeyPath is used for the target, JumpPrivateKeyPath for the
	// bastion when Proxy.Method is "ssh" and the bastion uses its own key.
	PrivateKeyPath     string `json:"privateKeyPath"`
	JumpPrivateKeyPath string `json:"jumpPrivateKeyPath"`
	AgentSocket        string `json:"agentSocket"`

	// Terminal behaviour.
	TerminalType    string   `json:"terminalType"`
	Charset         string   `json:"charset"`
	Heartbeat       int      `json:"heartbeat"`
	Timeout         int      `json:"timeout"`
	InitialCommand  string   `json:"initialCommand"`
	WorkDir         string   `json:"workDir"`
	EnvVars         []EnvVar `json:"envVars"`
	EnabledEnhanced bool     `json:"enabledEnhanced"`
	EnabledPureTerm bool     `json:"enabledPureTerm"`

	// Optional capabilities.
	EnableSFTP   bool   `json:"enableSftp"`
	EnableLog    bool   `json:"enableLog"`
	EnableZModem bool   `json:"enableZmodem"`
	EnableTrzsz  bool   `json:"enableTrzsz"`
	EnableX11    bool   `json:"enableX11"`
	SFTPRoot     bool   `json:"sftpRoot"` // operate files as root through sudo
	InitPath     string `json:"initPath"` // SFTP landing directory
	SftpCommand  string `json:"sftpCommand"`

	// Security and presentation.
	VerifyHostKey bool        `json:"verifyHostKey"`
	Environment   Environment `json:"environment"`
	Category      string      `json:"category"`
	Color         string      `json:"color"`
	Note          string      `json:"note"`
	Expiry        string      `json:"expiry"`

	Tunnels   []Tunnel `json:"tunnels"`
	HasSecret bool     `json:"hasSecret"`

	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
	LastUsedAt string `json:"lastUsedAt"`
}

// AssetInput is what the UI submits when creating or updating an asset.
// Empty Secret fields keep whatever is already stored.
type AssetInput struct {
	Asset            Asset  `json:"asset"`
	Secret           string `json:"secret"` // password or key passphrase
	ProxySecret      string `json:"proxySecret"`
	JumpSecret       string `json:"jumpSecret"` // bastion key passphrase
	ClearSecret      bool   `json:"clearSecret"`
	TrustFingerprint string `json:"trustFingerprint,omitempty"` // explicit host-key replacement during TestAsset
}

// TunnelInput is the request to create or update a tunnel rule.
type TunnelInput struct {
	AssetID string `json:"assetID"`
	Tunnel  Tunnel `json:"tunnel"`
}

// AppInfo reports version and storage locations plus resolved defaults.
type AppInfo struct {
	Version        string `json:"version"`
	DataDir        string `json:"dataDir"`
	AssetsPath     string `json:"assetsPath"`
	KnownHostsPath string `json:"knownHostsPath"`
}

// ---------- sessions ----------

// SessionInfo describes one live terminal.
type SessionInfo struct {
	ID        string `json:"id"`
	AssetID   string `json:"assetID"`
	Title     string `json:"title"`
	Host      string `json:"host"`
	OpenedAt  string `json:"openedAt"`
	Recording bool   `json:"recording"`
	SFTPReady bool   `json:"sftpReady"`
}

// RemoteStats is one raw Linux resource sample. CPU and network counters are
// cumulative so the UI can calculate usage and transfer rates between polls.
type RemoteStats struct {
	CPUCores       int   `json:"cpuCores"`
	CPUTotal       int64 `json:"cpuTotal"`
	CPUIdle        int64 `json:"cpuIdle"`
	MemoryUsed     int64 `json:"memoryUsed"`
	MemoryTotal    int64 `json:"memoryTotal"`
	DiskUsed       int64 `json:"diskUsed"`
	DiskTotal      int64 `json:"diskTotal"`
	NetworkRxBytes int64 `json:"networkRxBytes"`
	NetworkTxBytes int64 `json:"networkTxBytes"`
	UptimeSec      int64 `json:"uptimeSec"`
	SampledAt      int64 `json:"sampledAt"`
}

// OpenOptions is the request to start a session.
type OpenOptions struct {
	SkipAutoStartTunnels bool   `json:"skipAutoStartTunnels"`
	AssetID              string `json:"assetID"`
	Cols                 int    `json:"cols"`
	Rows                 int    `json:"rows"`
	Title                string `json:"title"`
}

// ExternalLaunchRequest 是本地客户端适配器产生的脱敏连接请求；凭据不进入 UI 模型。
type ExternalLaunchRequest struct {
	ID             string   `json:"id"`
	Source         string   `json:"source"`
	ReceivedAt     string   `json:"receivedAt"`
	Status         string   `json:"status"` // ready | unsupported
	Message        string   `json:"message"`
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	User           string   `json:"user"`
	Title          string   `json:"title"`
	AuthType       AuthType `json:"authType"`
	HasCredential  bool     `json:"hasCredential"`
	DiagnosticPath string   `json:"diagnosticPath"`
}

// ExternalOpenOptions 确认外部请求并提供终端尺寸，真实凭据只留在后端内存中。
type ExternalOpenOptions struct {
	RequestID string `json:"requestID"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
}

// AuthQuestion is one keyboard-interactive challenge from the SSH server.
type AuthQuestion struct {
	Prompt string `json:"prompt"`
	Echo   bool   `json:"echo"`
}

// AuthPromptEvent asks the frontend to collect time-sensitive authentication
// answers. Answers are never included in events or persisted by the backend.
type AuthPromptEvent struct {
	ID             string         `json:"id"`
	AssetID        string         `json:"assetID"`
	Name           string         `json:"name"`
	Instruction    string         `json:"instruction"`
	Questions      []AuthQuestion `json:"questions"`
	TimeoutSeconds int            `json:"timeoutSeconds"`
}

// ConnectTest is the result of "测试连接": the handshake is performed but no
// shell is started.
type ConnectTest struct {
	OK            bool     `json:"ok"`
	Message       string   `json:"message"`
	ServerVersion string   `json:"serverVersion"`
	AuthMethods   []string `json:"authMethods"`
	Fingerprint   string   `json:"fingerprint"`

	// HostKeyChanged is set when the presented key differs from the stored one,
	// so the UI can offer an explicit re-trust instead of silently failing.
	HostKeyChanged bool   `json:"hostKeyChanged"`
	ExpectedKey    string `json:"expectedKey"`
	PresentedKey   string `json:"presentedKey"`
}

// ---------- sftp ----------

// SFTPEntry is one remote directory entry.
type SFTPEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Dir        bool   `json:"dir"`
	Symlink    bool   `json:"symlink"`
	Size       int64  `json:"size"`
	Mode       string `json:"mode"`
	ModTime    string `json:"modTime"`
	LinkTarget string `json:"linkTarget"`
}

// TransferProgress is emitted while a file is uploaded, downloaded, or copied
// between two remote SFTP sessions.
type TransferProgress struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionID"`
	Name      string `json:"name"`
	Direction string `json:"direction"` // upload | download | copy
	Current   int64  `json:"current"`
	Total     int64  `json:"total"`
	SrcPath   string `json:"srcPath"`
	DstPath   string `json:"dstPath"`
	Done      bool   `json:"done"`
	Error     string `json:"error"`
}

// FileOperationProgress reports remote file mutations such as recursive delete
// and archive extraction. Total is zero when the remote tool cannot provide a
// trustworthy item count in advance.
type FileOperationProgress struct {
	SessionID   string `json:"sessionID"`
	Kind        string `json:"kind"` // delete | extract
	RootPath    string `json:"rootPath"`
	CurrentPath string `json:"currentPath"`
	Current     int    `json:"current"`
	Total       int    `json:"total"`
	Bytes       int64  `json:"bytes"`
	Done        bool   `json:"done"`
	Error       string `json:"error"`
}

// SyncRecord is one completed transfer, kept as file-sync history.
type SyncRecord struct {
	ID        string `json:"id"`
	AssetID   string `json:"assetID"`
	Name      string `json:"name"`
	Direction string `json:"direction"`
	SrcPath   string `json:"srcPath"`
	DstPath   string `json:"dstPath"`
	Size      int64  `json:"size"`
	At        string `json:"at"`
	Error     string `json:"error"`
}

// ---------- tunnels ----------

// TunnelStatus reports one running or stopped forwarding rule.
type TunnelStatus struct {
	SessionID string `json:"sessionID"`
	TunnelID  string `json:"tunnelID"`
	AssetID   string `json:"assetID"`
	Name      string `json:"name"`
	State     string `json:"state"` // running | stopped | error
	Message   string `json:"message"`
	BindIP    string `json:"bindIp"`
	BindPort  int    `json:"bindPort"`
	StartedAt string `json:"startedAt"`
}

// ---------- command history and quick commands ----------

// HistoryEntry is one command the user ran in a session.
type HistoryEntry struct {
	ID      string `json:"id"`
	AssetID string `json:"assetID"`
	Command string `json:"command"`
	At      string `json:"at"`
}

// QuickCmd is a saved snippet. Params are the placeholders found in Content;
// ParamHistory stores previously used values per placeholder.
type QuickCmd struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Content      string              `json:"content"`
	Note         string              `json:"note"`
	Params       []string            `json:"params"`
	ParamHistory map[string][]string `json:"paramHistory"`
	UpdatedAt    string              `json:"updatedAt"`
}

// ---------- jar deploy ----------

// DeployJar is one candidate package found in the session's working directory.
type DeployJar struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

// JarProcess 描述部署目录中的一个 java -jar 实例。StartTime 取自
// /proc/<pid>/stat，与 PID 一起校验可避免 PID 被复用后误停其他进程。
type JarProcess struct {
	PID       int    `json:"pid"`
	StartTime string `json:"startTime"`
	JarPath   string `json:"jarPath"`
	Cwd       string `json:"cwd"`
	Cmdline   string `json:"cmdline"`
	UptimeSec int64  `json:"uptimeSec"`
	Service   string `json:"service"`
	LogPath   string `json:"logPath"`
}

// JarProbe is what the app learns about a directory before deploying.
//
// Processes 仅包含启动参数中的 Jar 路径属于当前目录的进程；OtherPIDs
// 保存主机上的其他 Java 进程，部署操作不得触碰它们。
type JarProbe struct {
	Dir        string       `json:"dir"`
	Jars       []DeployJar  `json:"jars"`
	Processes  []JarProcess `json:"processes"`
	PIDs       []int        `json:"pids"`
	OtherPIDs  []int        `json:"otherPids"`
	RunningJar string       `json:"runningJar"`
	Cmdline    string       `json:"cmdline"`
	UptimeSec  int64        `json:"uptimeSec"`
	Service    string       `json:"service"`
	LogPath    string       `json:"logPath"`
}

// DeployRequest is a confirmed deploy: stop PIDs, then start Command detached
// from the SSH channel with its output redirected to LogPath.
type DeployRequest struct {
	SessionID string       `json:"sessionID"`
	Dir       string       `json:"dir"`
	Jar       string       `json:"jar"`
	JarPath   string       `json:"jarPath"`
	Processes []JarProcess `json:"processes"`
	PIDs      []int        `json:"pids"`
	Command   string       `json:"command"`
	LogPath   string       `json:"logPath"`
}

// DeployResult reports the outcome of a deploy, including the tail of the log
// so a process that dies immediately after starting is visible.
type DeployResult struct {
	OK      bool   `json:"ok"`
	Pending bool   `json:"pending"`
	Message string `json:"message"`
	Log     string `json:"log"`
	PID     int    `json:"pid"`
	LogPath string `json:"logPath"`
}

// RemoteFileTail carries one incremental read of a growing remote text file.
// NextOffset is a byte offset because SFTP seeks in bytes; Reset tells the UI
// that the file was truncated or recreated and its display must be replaced.
type RemoteFileTail struct {
	Content    string `json:"content"`
	NextOffset int64  `json:"nextOffset"`
	Size       int64  `json:"size"`
	Reset      bool   `json:"reset"`
	Truncated  bool   `json:"truncated"`
}

// ---------- settings ----------

// HighlightRule colours terminal output matching Pattern.
type HighlightRule struct {
	ID            string `json:"id"`
	Pattern       string `json:"pattern"`
	Color         string `json:"color"`
	Regex         bool   `json:"regex"`
	CaseSensitive bool   `json:"caseSensitive"`
	Enabled       bool   `json:"enabled"`
}

// Settings is the application-wide configuration.
type Settings struct {
	Theme            string  `json:"theme"`
	UIFontFamily     string  `json:"uiFontFamily"`
	EnableAnimations bool    `json:"enableAnimations"`
	FontFamily       string  `json:"fontFamily"`
	FontSize         int     `json:"fontSize"`
	LineHeight       float64 `json:"lineHeight"`
	Scrollback       int     `json:"scrollback"`
	CursorBlink      bool    `json:"cursorBlink"`
	CursorStyle      string  `json:"cursorStyle"`
	CopyOnSelect     bool    `json:"copyOnSelect"`
	ShowRemoteStats  bool    `json:"showRemoteStats"`

	ConfirmMultiLinePaste bool `json:"confirmMultiLinePaste"`
	ConfirmCloseTab       bool `json:"confirmCloseTab"`

	LogDir         string   `json:"logDir"`
	SFTPLocalDir   string   `json:"sftpLocalDir"`
	SFTPPanelWidth int      `json:"sftpPanelWidth"`
	Heartbeat      int      `json:"heartbeat"`
	Timeout        int      `json:"timeout"`
	TerminalType   string   `json:"terminalType"`
	Charset        string   `json:"charset"`
	Categories     []string `json:"categories"`

	HighlightRules []HighlightRule `json:"highlightRules"`
}

// ---------- asset import / export ----------

// ImportOptions describes how an import file should be applied.
type ImportOptions struct {
	Path        string `json:"path"`
	Format      string `json:"format"` // auto | hexshell | sshjson | csv
	Overwrite   bool   `json:"overwrite"`
	DefaultUser string `json:"defaultUser"`
}

// ImportResult summarises an import run.
type ImportResult struct {
	Imported int      `json:"imported"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors"`
}

// ---------- events ----------

// SelfTest describes an optional headless verification run. When the
// HEXSHELL_SELFTEST environment variable names a connection, the UI connects to
// it on startup, reports the terminal geometry it measured, and drives one
// command through the input path — so the whole chain can be checked without a
// human at the keyboard.
type SelfTest struct {
	Enabled bool   `json:"enabled"`
	AssetID string `json:"assetID"`
	Command string `json:"command"`
}

// SessionDataEvent carries terminal output. Bytes are base64 because terminal
// streams are not valid UTF-8 in general.
type SessionDataEvent struct {
	SessionID string `json:"sessionID"`
	DataB64   string `json:"dataB64"`
}

// SessionClosedEvent reports that a terminal ended.
type SessionClosedEvent struct {
	Reconnect bool     `json:"reconnect"`
	TunnelIDs []string `json:"tunnelIDs"`
	SessionID string   `json:"sessionID"`
	Reason    string   `json:"reason"`
}

// HostKeyEvent reports a host-key trust decision:
// trusted | added | mismatch | rejected.
type HostKeyEvent struct {
	SessionID   string `json:"sessionID"`
	Host        string `json:"host"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

// CwdEvent reports the remote working directory, used for path sync between
// the terminal and the SFTP panel.
type CwdEvent struct {
	SessionID string `json:"sessionID"`
	Path      string `json:"path"`
}

// TunnelEvent reports an automatic tunnel start.
type TunnelEvent struct {
	Status TunnelStatus `json:"status"`
}

// RecordingEvent reports terminal logging state.
type RecordingEvent struct {
	SessionID string `json:"sessionID"`
	Active    bool   `json:"active"`
	Path      string `json:"path"`
	Message   string `json:"message"`
}
