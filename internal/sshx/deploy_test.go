package sshx

import (
	"encoding/base64"
	"os/exec"
	"strings"
	"testing"

	"hexshell/internal/model"
)

// assertShellParses fails when cmd is not valid shell source.
func assertShellParses(t *testing.T, label, cmd string) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh available")
	}
	proc := exec.Command(sh, "-n")
	proc.Stdin = strings.NewReader(cmd)
	if out, err := proc.CombinedOutput(); err != nil {
		t.Fatalf("%s is not valid shell: %v\n%s", label, err, out)
	}
}

func TestEmbeddedScriptsParse(t *testing.T) {
	assertShellParses(t, "probeScript", probeScript)
	assertShellParses(t, "deployScript", deployScript)
}

// The deploy script disables pathname expansion around the launch. Leaving it
// off breaks the /proc glob used for the liveness check, and it fails silently:
// the loop body never runs, so every deploy reports ALIVE=0 even when the
// process came up. The probe script needs globbing throughout.
func TestEmbeddedScriptsKeepGlobbing(t *testing.T) {
	if off, on := strings.Count(deployScript, "set -f"), strings.Count(deployScript, "set +f"); off != on {
		t.Errorf("deployScript disables globbing %d time(s) but restores it %d time(s)", off, on)
	}
	if strings.Contains(probeScript, "set -f") && !strings.Contains(probeScript, "set +f") {
		t.Errorf("probeScript disables globbing without restoring it")
	}
}

func TestShellQuoteRoundTrips(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh available")
	}
	cases := []string{
		"/opt/app",
		"/opt/it's here",
		`java -jar "app-1.0.jar" --name='x y'`,
		"$HOME/`whoami`",
		"a\nb",
		"",
		`'\''`,
	}
	for _, value := range cases {
		script := "printf '%s' " + shellQuote(value)
		out, err := exec.Command(sh, "-c", script).Output()
		if err != nil {
			t.Fatalf("shellQuote(%q) produced an unrunnable command: %v", value, err)
		}
		if string(out) != value {
			t.Errorf("shellQuote(%q) round-tripped to %q", value, out)
		}
	}
}

func TestBuildDeployCommandIsInjectionSafe(t *testing.T) {
	req := model.DeployRequest{
		SessionID: "s1",
		Dir:       `/opt/it's here/$HOME`,
		Jar:       `app-1.0.jar`,
		JarPath:   `/opt/it's here/$HOME/app-1.0.jar`,
		Command:   `java -jar 'app-1.0.jar' --tag="$(rm -rf /)"`,
		LogPath:   "/tmp/a b.log",
		PIDs:      []int{11, 22},
		Processes: []model.JarProcess{{PID: 11, StartTime: "101"}, {PID: 22, StartTime: "202"}},
	}
	cmd := buildDeployCommand(req, req.LogPath)
	assertShellParses(t, "built deploy command", cmd)
	if !strings.Contains(cmd, "HEX_DEPLOY") {
		t.Fatalf("deploy command is missing its here-document:\n%s", cmd)
	}

	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh available")
	}
	// Assignments prefixed to an external command only reach that command's
	// environment, so read them back from inside a child shell - the same way
	// the deploy script sees them.
	inner := `printf '%s\n' "$HEX_DIR" "$HEX_CMD" "$HEX_PIDS" "$HEX_TARGETS"`
	out, err := exec.Command(sh, "-c", deployEnvPrefix(req, req.LogPath)+" sh -c "+shellQuote(inner)).Output()
	if err != nil {
		t.Fatalf("running the env prefix failed: %v", err)
	}
	want := req.Dir + "\n" + req.Command + "\n11 22\n11:101 22:202\n"
	if string(out) != want {
		t.Errorf("values did not survive quoting:\ngot  %q\nwant %q", out, want)
	}
}

func TestBuildDeployCommandPassesEmptyPIDs(t *testing.T) {
	cmd := buildDeployCommand(model.DeployRequest{Dir: "/opt/app", Jar: "a.jar", Command: "java -jar a.jar"}, "/opt/app/a.log")
	assertShellParses(t, "built deploy command", cmd)
	if !strings.Contains(cmd, "HEX_PIDS=''") {
		t.Errorf("empty PID list should be an empty assignment:\n%s", cmd)
	}
}

func TestParseProbeOutput(t *testing.T) {
	const sample = `BASE=/opt/app
PID=23145
START=99881
CWD=/opt/app
JAR=/opt/app/app-2.3.0.jar
CMD=java -Xmx2g -jar /opt/app/app-2.3.0.jar --spring.profiles.active=prod
UPTIME=518400
OUT=/opt/app/app.log
SVC=myapp.service
PID=23190
CMD=java -jar /opt/other/other-1.0.jar
UPTIME=100
OUT=/dev/null
SVC=
`
	procs := parseProbeOutput(sample)
	if len(procs) != 2 {
		t.Fatalf("got %d processes, want 2: %+v", len(procs), procs)
	}
	first := procs[0]
	if first.PID != 23145 || first.StartTime != "99881" || first.Cwd != "/opt/app" || first.Uptime != 518400 || first.Service != "myapp.service" {
		t.Errorf("first process = %+v", first)
	}
	if first.Jar != "/opt/app/app-2.3.0.jar" {
		t.Errorf("first jar = %q", first.Jar)
	}
	if first.Cmdline != "java -Xmx2g -jar /opt/app/app-2.3.0.jar --spring.profiles.active=prod" {
		t.Errorf("first cmdline = %q", first.Cmdline)
	}
	if procs[1].PID != 23190 || procs[1].Service != "" || procs[1].LogPath != "/dev/null" {
		t.Errorf("second process = %+v", procs[1])
	}
}

func TestParseProbeOutputPreservesArgvBoundaries(t *testing.T) {
	raw := []byte("java\x00-Dodd=literal\"value\x00-Dpath=/opt/my app\x00-jar\x00/opt/my app.jar\x00")
	sample := "PID=9\nCMD64=" + base64.StdEncoding.EncodeToString(raw) + "\nJAR=/opt/my app.jar\n"
	procs := parseProbeOutput(sample)
	if len(procs) != 1 {
		t.Fatalf("got %d processes: %+v", len(procs), procs)
	}
	want := `java '-Dodd=literal"value' '-Dpath=/opt/my app' -jar '/opt/my app.jar'`
	if procs[0].Cmdline != want {
		t.Fatalf("safe command = %q, want %q", procs[0].Cmdline, want)
	}
	if got := commandJarName(procs[0].Cmdline); got != "my app.jar" {
		t.Fatalf("commandJarName = %q", got)
	}
}

func TestParseProbeOutputEmpty(t *testing.T) {
	for _, sample := range []string{"", "\n", "NOPROC=1\n", "PID=\n", "PID=notanumber\nCMD=java -jar a.jar\n", "motd\nCMD=java -jar a.jar\n"} {
		if procs := parseProbeOutput(sample); len(procs) != 0 {
			t.Errorf("sample %q produced %+v, want none", sample, procs)
		}
	}
}

func TestParseProbeOutputIgnoresStrayLines(t *testing.T) {
	procs := parseProbeOutput("motd banner\nPID=7\nCMD=java -jar a.jar\nmore noise\nUPTIME=5\n")
	if len(procs) != 1 || procs[0].PID != 7 || procs[0].Uptime != 5 {
		t.Fatalf("procs = %+v", procs)
	}
}

// A shared host runs java services that have nothing to do with the directory
// being deployed; those must never end up in the stop list.
func TestSplitProbedProcesses(t *testing.T) {
	procs := []probedProcess{
		{PID: 1, Jar: "/opt/app/app-1.0.jar"},
		{PID: 2, Jar: "/opt/app/app-2.0.jar"},
		{PID: 3, Jar: "/opt/somewhere/app-1.0.jar"},
		{PID: 4, Jar: "/srv/other/other-9.9.jar"},
		{PID: 5, Jar: ""},
	}
	ours, others := splitProbedProcesses(procs, "/opt/app")
	if len(ours) != 2 {
		t.Fatalf("ours = %+v, want the two processes in /opt/app", ours)
	}
	if others[0] != 3 || others[1] != 4 || others[2] != 5 || len(others) != 3 {
		t.Errorf("others = %v, want [3 4 5]", others)
	}
}

func TestSplitProbedProcessesHandlesTrailingSlash(t *testing.T) {
	procs := []probedProcess{{PID: 1, Jar: "/opt/app/app.jar"}}
	ours, others := splitProbedProcesses(procs, "/opt/app/")
	if len(ours) != 1 || len(others) != 0 {
		t.Errorf("ours = %+v, others = %v", ours, others)
	}
}

func TestValidateDeployProcessesRejectsChangedState(t *testing.T) {
	live := []model.JarProcess{{PID: 7, StartTime: "100", JarPath: "/opt/app/app.jar"}}
	if err := validateDeployProcesses(live, live); err != nil {
		t.Fatalf("unchanged process rejected: %v", err)
	}
	for _, expected := range [][]model.JarProcess{
		nil,
		{{PID: 7, StartTime: "101", JarPath: "/opt/app/app.jar"}},
		{{PID: 7, StartTime: "100", JarPath: "/srv/other/app.jar"}},
	} {
		if err := validateDeployProcesses(expected, live); err == nil {
			t.Fatalf("changed process state accepted: %+v", expected)
		}
	}
}

func TestFindNewDeploymentProcess(t *testing.T) {
	previous := []model.JarProcess{{PID: 7, StartTime: "100", JarPath: "/opt/app/app.jar"}}
	current := []model.JarProcess{
		{PID: 7, StartTime: "100", JarPath: "/opt/app/app.jar"},
		{PID: 8, StartTime: "200", JarPath: "/opt/app/other.jar"},
		{PID: 9, StartTime: "300", JarPath: "/resolved/app/app.jar"},
	}
	got := findNewDeploymentProcess(current, "app.jar", previous)
	if got == nil || got.PID != 9 {
		t.Fatalf("new process = %+v, want PID 9", got)
	}
	if got := findNewDeploymentProcess(previous, "app.jar", previous); got != nil {
		t.Fatalf("old process was treated as new: %+v", got)
	}
}

func TestParseDeployPID(t *testing.T) {
	if got := parseDeployPID("STOPPED=1\nNEWPID=4321\nALIVE=1\n"); got != 4321 {
		t.Fatalf("parseDeployPID = %d, want 4321", got)
	}
	if got := parseDeployPID("STOPPED=1\nSTARTPID=1234\nSTARTING=1\n"); got != 1234 {
		t.Fatalf("pending parseDeployPID = %d, want 1234", got)
	}
	if got := parseDeployPID("STARTPID=1234\nNEWPID=4321\nALIVE=1\n"); got != 4321 {
		t.Fatalf("new Java PID should replace launcher PID, got %d", got)
	}
}

func TestCommandJarName(t *testing.T) {
	cases := map[string]string{
		"java -Xms512m -Xmx2g -jar app.jar --server.port=8080":               "app.jar",
		`/opt/jdk/bin/java -Dfile.encoding=UTF-8 -jar "/opt/app/my app.jar"`: "my app.jar",
		`env MODE=prod java -jar '/opt/app/app-2.0.jar'`:                     "app-2.0.jar",
		"java -cp app.jar com.example.Main":                                  "",
		"java -jar 'unterminated.jar":                                        "",
	}
	for command, want := range cases {
		if got := commandJarName(command); got != want {
			t.Errorf("commandJarName(%q) = %q, want %q", command, got, want)
		}
	}
}

func TestShellFieldsKeepsLiteralQuoteInsideQuotedArgument(t *testing.T) {
	command := `java '-Dodd=literal"value' -jar app.jar`
	fields, ok := shellFields(command)
	if !ok {
		t.Fatal("shellFields rejected a safely single-quoted double quote")
	}
	if len(fields) != 4 || fields[1] != `-Dodd=literal"value` {
		t.Fatalf("unexpected fields: %#v", fields)
	}
}

func TestRunningJarPreferenceOverDirectoryListing(t *testing.T) {
	jars := []model.DeployJar{{Name: "new.jar"}, {Name: "old.jar"}}
	// A running process identifies the real log file even when it is not the
	// newest jar in the directory.
	if got := defaultLogPath("/opt/app", "app-1.0.jar", jars); got != "/opt/app/app-1.0.log" {
		t.Errorf("with a running jar: %q", got)
	}
	if got := defaultLogPath("/opt/app/", "", jars); got != "/opt/app/new.log" {
		t.Errorf("without a running jar: %q", got)
	}
	if got := defaultLogPath("/opt/app", "/srv/deploy/deep/path/app-9.9.jar", nil); got != "/opt/app/app-9.9.log" {
		t.Errorf("running jar with a full path: %q", got)
	}
	if got := defaultLogPath("/opt/app", "", nil); got != "/opt/app/app.log" {
		t.Errorf("nothing to go on: %q", got)
	}
}

func TestJoinPIDsSkipsInvalid(t *testing.T) {
	if got := joinPIDs([]int{1, 0, 2, -3}); got != "1 2" {
		t.Errorf("joinPIDs = %q, want %q", got, "1 2")
	}
	if got := joinPIDs(nil); got != "" {
		t.Errorf("joinPIDs(nil) = %q, want empty", got)
	}
}
