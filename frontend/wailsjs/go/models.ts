export namespace model {
	
	export class AppInfo {
	    version: string;
	    dataDir: string;
	    assetsPath: string;
	    knownHostsPath: string;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.dataDir = source["dataDir"];
	        this.assetsPath = source["assetsPath"];
	        this.knownHostsPath = source["knownHostsPath"];
	    }
	}
	export class Tunnel {
	    id: string;
	    name: string;
	    type: string;
	    bindIp: string;
	    bindPort: number;
	    targetHost: string;
	    targetPort: number;
	    autoStart: boolean;
	    disabled: boolean;
	    note: string;
	    color: string;
	
	    static createFrom(source: any = {}) {
	        return new Tunnel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.type = source["type"];
	        this.bindIp = source["bindIp"];
	        this.bindPort = source["bindPort"];
	        this.targetHost = source["targetHost"];
	        this.targetPort = source["targetPort"];
	        this.autoStart = source["autoStart"];
	        this.disabled = source["disabled"];
	        this.note = source["note"];
	        this.color = source["color"];
	    }
	}
	export class EnvVar {
	    key: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new EnvVar(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	    }
	}
	export class ProxyConfig {
	    method: string;
	    host: string;
	    port: number;
	    user: string;
	    timeout: number;
	    sshId: string;
	    hasSecret: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProxyConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.method = source["method"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.user = source["user"];
	        this.timeout = source["timeout"];
	        this.sshId = source["sshId"];
	        this.hasSecret = source["hasSecret"];
	    }
	}
	export class Asset {
	    id: string;
	    name: string;
	    host: string;
	    port: number;
	    user: string;
	    authType: string;
	    proxy: ProxyConfig;
	    enableInteractiveAuth: boolean;
	    privateKeyPath: string;
	    jumpPrivateKeyPath: string;
	    agentSocket: string;
	    terminalType: string;
	    charset: string;
	    heartbeat: number;
	    timeout: number;
	    initialCommand: string;
	    workDir: string;
	    envVars: EnvVar[];
	    enabledEnhanced: boolean;
	    enabledPureTerm: boolean;
	    enableSftp: boolean;
	    enableLog: boolean;
	    enableZmodem: boolean;
	    enableTrzsz: boolean;
	    enableX11: boolean;
	    sftpRoot: boolean;
	    initPath: string;
	    sftpCommand: string;
	    verifyHostKey: boolean;
	    environment: string;
	    category: string;
	    color: string;
	    note: string;
	    expiry: string;
	    tunnels: Tunnel[];
	    hasSecret: boolean;
	    createdAt: string;
	    updatedAt: string;
	    lastUsedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Asset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.user = source["user"];
	        this.authType = source["authType"];
	        this.proxy = this.convertValues(source["proxy"], ProxyConfig);
	        this.enableInteractiveAuth = source["enableInteractiveAuth"];
	        this.privateKeyPath = source["privateKeyPath"];
	        this.jumpPrivateKeyPath = source["jumpPrivateKeyPath"];
	        this.agentSocket = source["agentSocket"];
	        this.terminalType = source["terminalType"];
	        this.charset = source["charset"];
	        this.heartbeat = source["heartbeat"];
	        this.timeout = source["timeout"];
	        this.initialCommand = source["initialCommand"];
	        this.workDir = source["workDir"];
	        this.envVars = this.convertValues(source["envVars"], EnvVar);
	        this.enabledEnhanced = source["enabledEnhanced"];
	        this.enabledPureTerm = source["enabledPureTerm"];
	        this.enableSftp = source["enableSftp"];
	        this.enableLog = source["enableLog"];
	        this.enableZmodem = source["enableZmodem"];
	        this.enableTrzsz = source["enableTrzsz"];
	        this.enableX11 = source["enableX11"];
	        this.sftpRoot = source["sftpRoot"];
	        this.initPath = source["initPath"];
	        this.sftpCommand = source["sftpCommand"];
	        this.verifyHostKey = source["verifyHostKey"];
	        this.environment = source["environment"];
	        this.category = source["category"];
	        this.color = source["color"];
	        this.note = source["note"];
	        this.expiry = source["expiry"];
	        this.tunnels = this.convertValues(source["tunnels"], Tunnel);
	        this.hasSecret = source["hasSecret"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.lastUsedAt = source["lastUsedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AssetInput {
	    asset: Asset;
	    secret: string;
	    proxySecret: string;
	    jumpSecret: string;
	    clearSecret: boolean;
	    trustFingerprint?: string;
	
	    static createFrom(source: any = {}) {
	        return new AssetInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.asset = this.convertValues(source["asset"], Asset);
	        this.secret = source["secret"];
	        this.proxySecret = source["proxySecret"];
	        this.jumpSecret = source["jumpSecret"];
	        this.clearSecret = source["clearSecret"];
	        this.trustFingerprint = source["trustFingerprint"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectTest {
	    ok: boolean;
	    message: string;
	    serverVersion: string;
	    authMethods: string[];
	    fingerprint: string;
	    hostKeyChanged: boolean;
	    expectedKey: string;
	    presentedKey: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectTest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.message = source["message"];
	        this.serverVersion = source["serverVersion"];
	        this.authMethods = source["authMethods"];
	        this.fingerprint = source["fingerprint"];
	        this.hostKeyChanged = source["hostKeyChanged"];
	        this.expectedKey = source["expectedKey"];
	        this.presentedKey = source["presentedKey"];
	    }
	}
	export class DeployJar {
	    name: string;
	    path: string;
	    size: number;
	    modTime: string;
	
	    static createFrom(source: any = {}) {
	        return new DeployJar(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.size = source["size"];
	        this.modTime = source["modTime"];
	    }
	}
	export class JarProcess {
	    pid: number;
	    startTime: string;
	    jarPath: string;
	    cwd: string;
	    cmdline: string;
	    uptimeSec: number;
	    service: string;
	    logPath: string;
	
	    static createFrom(source: any = {}) {
	        return new JarProcess(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pid = source["pid"];
	        this.startTime = source["startTime"];
	        this.jarPath = source["jarPath"];
	        this.cwd = source["cwd"];
	        this.cmdline = source["cmdline"];
	        this.uptimeSec = source["uptimeSec"];
	        this.service = source["service"];
	        this.logPath = source["logPath"];
	    }
	}
	export class DeployRequest {
	    sessionID: string;
	    dir: string;
	    jar: string;
	    jarPath: string;
	    processes: JarProcess[];
	    pids: number[];
	    command: string;
	    logPath: string;
	
	    static createFrom(source: any = {}) {
	        return new DeployRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionID = source["sessionID"];
	        this.dir = source["dir"];
	        this.jar = source["jar"];
	        this.jarPath = source["jarPath"];
	        this.processes = this.convertValues(source["processes"], JarProcess);
	        this.pids = source["pids"];
	        this.command = source["command"];
	        this.logPath = source["logPath"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DeployResult {
	    ok: boolean;
	    pending: boolean;
	    message: string;
	    log: string;
	    pid: number;
	    logPath: string;
	
	    static createFrom(source: any = {}) {
	        return new DeployResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.pending = source["pending"];
	        this.message = source["message"];
	        this.log = source["log"];
	        this.pid = source["pid"];
	        this.logPath = source["logPath"];
	    }
	}
	
	export class ExternalLaunchRequest {
	    id: string;
	    source: string;
	    receivedAt: string;
	    status: string;
	    message: string;
	    host: string;
	    port: number;
	    user: string;
	    title: string;
	    authType: string;
	    hasCredential: boolean;
	    diagnosticPath: string;
	
	    static createFrom(source: any = {}) {
	        return new ExternalLaunchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.source = source["source"];
	        this.receivedAt = source["receivedAt"];
	        this.status = source["status"];
	        this.message = source["message"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.user = source["user"];
	        this.title = source["title"];
	        this.authType = source["authType"];
	        this.hasCredential = source["hasCredential"];
	        this.diagnosticPath = source["diagnosticPath"];
	    }
	}
	export class ExternalOpenOptions {
	    requestID: string;
	    cols: number;
	    rows: number;
	
	    static createFrom(source: any = {}) {
	        return new ExternalOpenOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestID = source["requestID"];
	        this.cols = source["cols"];
	        this.rows = source["rows"];
	    }
	}
	export class HighlightRule {
	    id: string;
	    pattern: string;
	    color: string;
	    regex: boolean;
	    caseSensitive: boolean;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HighlightRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.pattern = source["pattern"];
	        this.color = source["color"];
	        this.regex = source["regex"];
	        this.caseSensitive = source["caseSensitive"];
	        this.enabled = source["enabled"];
	    }
	}
	export class HistoryEntry {
	    id: string;
	    assetID: string;
	    command: string;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.assetID = source["assetID"];
	        this.command = source["command"];
	        this.at = source["at"];
	    }
	}
	export class ImportOptions {
	    path: string;
	    format: string;
	    overwrite: boolean;
	    defaultUser: string;
	
	    static createFrom(source: any = {}) {
	        return new ImportOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.format = source["format"];
	        this.overwrite = source["overwrite"];
	        this.defaultUser = source["defaultUser"];
	    }
	}
	export class ImportResult {
	    imported: number;
	    skipped: number;
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new ImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.imported = source["imported"];
	        this.skipped = source["skipped"];
	        this.errors = source["errors"];
	    }
	}
	export class JarProbe {
	    dir: string;
	    jars: DeployJar[];
	    processes: JarProcess[];
	    pids: number[];
	    otherPids: number[];
	    runningJar: string;
	    cmdline: string;
	    uptimeSec: number;
	    service: string;
	    logPath: string;
	
	    static createFrom(source: any = {}) {
	        return new JarProbe(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.jars = this.convertValues(source["jars"], DeployJar);
	        this.processes = this.convertValues(source["processes"], JarProcess);
	        this.pids = source["pids"];
	        this.otherPids = source["otherPids"];
	        this.runningJar = source["runningJar"];
	        this.cmdline = source["cmdline"];
	        this.uptimeSec = source["uptimeSec"];
	        this.service = source["service"];
	        this.logPath = source["logPath"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class OpenOptions {
	    skipAutoStartTunnels: boolean;
	    assetID: string;
	    cols: number;
	    rows: number;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new OpenOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.skipAutoStartTunnels = source["skipAutoStartTunnels"];
	        this.assetID = source["assetID"];
	        this.cols = source["cols"];
	        this.rows = source["rows"];
	        this.title = source["title"];
	    }
	}
	
	export class QuickCmd {
	    id: string;
	    name: string;
	    content: string;
	    note: string;
	    params: string[];
	    paramHistory: Record<string, Array<string>>;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new QuickCmd(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.content = source["content"];
	        this.note = source["note"];
	        this.params = source["params"];
	        this.paramHistory = source["paramHistory"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class RemoteFileTail {
	    content: string;
	    nextOffset: number;
	    size: number;
	    reset: boolean;
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RemoteFileTail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.content = source["content"];
	        this.nextOffset = source["nextOffset"];
	        this.size = source["size"];
	        this.reset = source["reset"];
	        this.truncated = source["truncated"];
	    }
	}
	export class RemoteStats {
	    cpuCores: number;
	    cpuTotal: number;
	    cpuIdle: number;
	    memoryUsed: number;
	    memoryTotal: number;
	    diskUsed: number;
	    diskTotal: number;
	    networkRxBytes: number;
	    networkTxBytes: number;
	    uptimeSec: number;
	    sampledAt: number;
	
	    static createFrom(source: any = {}) {
	        return new RemoteStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cpuCores = source["cpuCores"];
	        this.cpuTotal = source["cpuTotal"];
	        this.cpuIdle = source["cpuIdle"];
	        this.memoryUsed = source["memoryUsed"];
	        this.memoryTotal = source["memoryTotal"];
	        this.diskUsed = source["diskUsed"];
	        this.diskTotal = source["diskTotal"];
	        this.networkRxBytes = source["networkRxBytes"];
	        this.networkTxBytes = source["networkTxBytes"];
	        this.uptimeSec = source["uptimeSec"];
	        this.sampledAt = source["sampledAt"];
	    }
	}
	export class SFTPEntry {
	    name: string;
	    path: string;
	    dir: boolean;
	    symlink: boolean;
	    size: number;
	    mode: string;
	    modTime: string;
	    linkTarget: string;
	
	    static createFrom(source: any = {}) {
	        return new SFTPEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.dir = source["dir"];
	        this.symlink = source["symlink"];
	        this.size = source["size"];
	        this.mode = source["mode"];
	        this.modTime = source["modTime"];
	        this.linkTarget = source["linkTarget"];
	    }
	}
	export class SelfTest {
	    enabled: boolean;
	    assetID: string;
	    command: string;
	
	    static createFrom(source: any = {}) {
	        return new SelfTest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.assetID = source["assetID"];
	        this.command = source["command"];
	    }
	}
	export class SessionInfo {
	    id: string;
	    assetID: string;
	    title: string;
	    host: string;
	    openedAt: string;
	    recording: boolean;
	    sftpReady: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SessionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.assetID = source["assetID"];
	        this.title = source["title"];
	        this.host = source["host"];
	        this.openedAt = source["openedAt"];
	        this.recording = source["recording"];
	        this.sftpReady = source["sftpReady"];
	    }
	}
	export class Settings {
	    theme: string;
	    uiFontFamily: string;
	    enableAnimations: boolean;
	    fontFamily: string;
	    fontSize: number;
	    lineHeight: number;
	    scrollback: number;
	    cursorBlink: boolean;
	    cursorStyle: string;
	    copyOnSelect: boolean;
	    showRemoteStats: boolean;
	    confirmMultiLinePaste: boolean;
	    confirmCloseTab: boolean;
	    logDir: string;
	    sftpLocalDir: string;
	    sftpPanelWidth: number;
	    heartbeat: number;
	    timeout: number;
	    terminalType: string;
	    charset: string;
	    categories: string[];
	    highlightRules: HighlightRule[];
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.uiFontFamily = source["uiFontFamily"];
	        this.enableAnimations = source["enableAnimations"];
	        this.fontFamily = source["fontFamily"];
	        this.fontSize = source["fontSize"];
	        this.lineHeight = source["lineHeight"];
	        this.scrollback = source["scrollback"];
	        this.cursorBlink = source["cursorBlink"];
	        this.cursorStyle = source["cursorStyle"];
	        this.copyOnSelect = source["copyOnSelect"];
	        this.showRemoteStats = source["showRemoteStats"];
	        this.confirmMultiLinePaste = source["confirmMultiLinePaste"];
	        this.confirmCloseTab = source["confirmCloseTab"];
	        this.logDir = source["logDir"];
	        this.sftpLocalDir = source["sftpLocalDir"];
	        this.sftpPanelWidth = source["sftpPanelWidth"];
	        this.heartbeat = source["heartbeat"];
	        this.timeout = source["timeout"];
	        this.terminalType = source["terminalType"];
	        this.charset = source["charset"];
	        this.categories = source["categories"];
	        this.highlightRules = this.convertValues(source["highlightRules"], HighlightRule);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SyncRecord {
	    id: string;
	    assetID: string;
	    name: string;
	    direction: string;
	    srcPath: string;
	    dstPath: string;
	    size: number;
	    at: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.assetID = source["assetID"];
	        this.name = source["name"];
	        this.direction = source["direction"];
	        this.srcPath = source["srcPath"];
	        this.dstPath = source["dstPath"];
	        this.size = source["size"];
	        this.at = source["at"];
	        this.error = source["error"];
	    }
	}
	
	export class TunnelInput {
	    assetID: string;
	    tunnel: Tunnel;
	
	    static createFrom(source: any = {}) {
	        return new TunnelInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.assetID = source["assetID"];
	        this.tunnel = this.convertValues(source["tunnel"], Tunnel);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TunnelStatus {
	    sessionID: string;
	    tunnelID: string;
	    assetID: string;
	    name: string;
	    state: string;
	    message: string;
	    bindIp: string;
	    bindPort: number;
	    startedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new TunnelStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionID = source["sessionID"];
	        this.tunnelID = source["tunnelID"];
	        this.assetID = source["assetID"];
	        this.name = source["name"];
	        this.state = source["state"];
	        this.message = source["message"];
	        this.bindIp = source["bindIp"];
	        this.bindPort = source["bindPort"];
	        this.startedAt = source["startedAt"];
	    }
	}

}

