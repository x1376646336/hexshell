//go:build !windows

package sshx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeJava stands in for a JVM: /proc/<pid>/exe has to be named "java", so a
// shell script cannot be used, and it must accept -jar and stay alive.
const fakeJava = `package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	fmt.Println("fake java", os.Args[1:])
	os.Stdout.Sync()
	time.Sleep(10 * time.Minute)
}
`

// TestDeployScriptsOnLinuxContainer runs probeScript and deployScript against a
// real /proc in a container. It is skipped unless HEXSHELL_DOCKER_TEST=1 so the
// normal test run stays fast and does not need Docker.
func TestDeployScriptsOnLinuxContainer(t *testing.T) {
	if os.Getenv("HEXSHELL_DOCKER_TEST") != "1" {
		t.Skip("set HEXSHELL_DOCKER_TEST=1 to exercise the scripts in a Linux container")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	arch := dockerArch(t)

	work := t.TempDir()
	mustWrite(t, filepath.Join(work, "main.go"), fakeJava)
	mustWrite(t, filepath.Join(work, "probe.sh"), probeScript)
	mustWrite(t, filepath.Join(work, "deploy.sh"), deployScript)

	build := exec.Command("go", "build", "-o", filepath.Join(work, "java"), "main.go")
	build.Dir = work
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the fake java failed: %v\n%s", err, out)
	}

	mustWrite(t, filepath.Join(work, "run.sh"), `set -u
mkdir -p /opt/custom-jdk/bin
cp /work/java /opt/custom-jdk/bin/java
chmod +x /opt/custom-jdk/bin/java
printf '%s\n' 'export JAVA_HOME=/opt/custom-jdk' > /root/.bash_profile
printf '%s\n' 'export PATH="$JAVA_HOME/bin:$PATH"' > /root/.bashrc
mkdir -p /opt/app
for v in 1.0 2.0 3.0; do echo "jar $v" > "/opt/app/app-$v.jar"; done
cd /opt/app

/opt/custom-jdk/bin/java '-Dodd=literal"value' -Xmx1g -jar /opt/app/app-1.0.jar > /opt/app/app-1.0.log 2>&1 &
sleep 1

echo "===PROBE1==="
sh /work/probe.sh
echo "===ENDPROBE1==="

pids=$(HEX_DIR=/opt/app sh /work/probe.sh | sed -n 's/^PID=//p' | head -n1)
starts=$(HEX_DIR=/opt/app sh /work/probe.sh | sed -n 's/^START=//p' | head -n1)
[ -n "$pids" ] || { echo "FAIL: probe found no java process"; exit 1; }
[ -n "$starts" ] || { echo "FAIL: probe found no process start time"; exit 1; }
cmd_raw=$(sh /work/probe.sh | sed -n 's/^CMD64=//p' | head -n1 | base64 -d | tr '\0' ' ')
case "$cmd_raw" in
  *app-1.0.jar*) ;;
  *) echo "FAIL: probe reported the wrong command line"; exit 1 ;;
esac
case "$cmd_raw" in
  *'-Dodd=literal"value'*) ;;
  *) echo "FAIL: probe lost a literal quote"; exit 1 ;;
esac

bad_cmd=$(printf "java -jar 'app-3.0.jar")
if HEX_DIR=/opt/app \
   HEX_JAR=app-3.0.jar \
   HEX_JAR_PATH=/opt/app/app-3.0.jar \
   HEX_CMD="$bad_cmd" \
   HEX_LOG=/opt/app/app-3.0.log \
   HEX_PIDS="$pids" \
   HEX_TARGETS="$pids:$starts" \
   sh /work/deploy.sh; then
  echo "FAIL: invalid command was accepted"
  exit 1
fi
kill -0 "$pids" 2>/dev/null || { echo "FAIL: invalid command stopped the old service"; exit 1; }

echo "===DEPLOY==="
HEX_DIR=/opt/app \
HEX_JAR=app-3.0.jar \
HEX_JAR_PATH=/opt/app/app-3.0.jar \
HEX_CMD="java '-Dodd=literal\"value' -Xmx1g -jar app-3.0.jar" \
HEX_LOG=/opt/app/app-3.0.log \
HEX_PIDS="$pids" \
HEX_TARGETS="$pids:$starts" \
sh /work/deploy.sh
echo "===ENDDEPLOY==="

echo "===PROBE2==="
sh /work/probe.sh
echo "===ENDPROBE2==="
`)

	run := exec.Command("docker", "run", "--rm", "--platform", "linux/"+arch,
		"-v", work+":/work", "-w", "/work", "python:3.12-slim-bookworm", "sh", "/work/run.sh")
	out, err := run.CombinedOutput()
	report := string(out)
	if err != nil {
		t.Fatalf("container run failed: %v\n%s", err, report)
	}

	// Probe must have seen the process that was started before it ran.
	probe1 := between(report, "===PROBE1===", "===ENDPROBE1===")
	if !strings.Contains(probe1, "PID=") {
		t.Fatalf("first probe found no process:\n%s", report)
	}
	if !strings.Contains(probe1, "app-1.0.jar") {
		t.Fatalf("first probe missed the running jar:\n%s", probe1)
	}

	// Deploy must report that the replacement survived its first seconds.
	deployOut := between(report, "===DEPLOY===", "===ENDDEPLOY===")
	if !strings.Contains(deployOut, "ALIVE=1") {
		t.Fatalf("deploy did not confirm a live process:\n%s", deployOut)
	}
	if !strings.Contains(deployOut, "STOPPED=1") {
		t.Fatalf("deploy did not report the stop phase:\n%s", deployOut)
	}

	// And afterwards only the new jar may be running.
	probe2 := between(report, "===PROBE2===", "===ENDPROBE2===")
	if strings.Contains(probe2, "app-1.0.jar") {
		t.Fatalf("old process still running after deploy:\n%s", probe2)
	}
	if !strings.Contains(probe2, "app-3.0.jar") {
		t.Fatalf("new jar is not running after deploy:\n%s", probe2)
	}
	pids := strings.Count(probe2, "PID=")
	if pids != 1 {
		t.Fatalf("expected exactly one java process, got %d:\n%s", pids, probe2)
	}
}

func dockerArch(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("docker", "info", "--format", "{{.Architecture}}").Output()
	if err != nil {
		t.Skipf("docker info failed: %v", err)
	}
	switch strings.TrimSpace(string(out)) {
	case "aarch64", "arm64":
		return "arm64"
	case "x86_64", "amd64":
		return "amd64"
	}
	t.Skipf("unsupported docker architecture %q", out)
	return ""
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func between(text, start, end string) string {
	_, after, ok := strings.Cut(text, start)
	if !ok {
		return ""
	}
	before, _, ok := strings.Cut(after, end)
	if !ok {
		return after
	}
	return before
}
