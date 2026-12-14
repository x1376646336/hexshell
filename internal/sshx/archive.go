package sshx

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"hexshell/internal/model"
)

type archiveKind string

const (
	archiveZip    archiveKind = "zip"
	archiveTar    archiveKind = "tar"
	archiveTarGz  archiveKind = "tar.gz"
	archiveTarBz2 archiveKind = "tar.bz2"
	archiveTarXz  archiveKind = "tar.xz"
	archiveTarZst archiveKind = "tar.zst"
	archive7z     archiveKind = "7z"
	archiveRar    archiveKind = "rar"
	archiveGz     archiveKind = "gz"
	archiveBz2    archiveKind = "bz2"
	archiveXz     archiveKind = "xz"
	archiveZst    archiveKind = "zst"
)

type archiveFormat struct {
	kind   archiveKind
	suffix string
	single bool
}

var archiveFormats = []archiveFormat{
	{kind: archiveTarBz2, suffix: ".tar.bz2"},
	{kind: archiveTarGz, suffix: ".tar.gz"},
	{kind: archiveTarXz, suffix: ".tar.xz"},
	{kind: archiveTarZst, suffix: ".tar.zst"},
	{kind: archiveTarBz2, suffix: ".tbz2"},
	{kind: archiveTarBz2, suffix: ".tbz"},
	{kind: archiveTarGz, suffix: ".tgz"},
	{kind: archiveTarXz, suffix: ".txz"},
	{kind: archiveTarZst, suffix: ".tzst"},
	{kind: archiveZip, suffix: ".zip"},
	{kind: archiveTar, suffix: ".tar"},
	{kind: archive7z, suffix: ".7z"},
	{kind: archiveRar, suffix: ".rar"},
	{kind: archiveBz2, suffix: ".bz2", single: true},
	{kind: archiveGz, suffix: ".gz", single: true},
	{kind: archiveXz, suffix: ".xz", single: true},
	{kind: archiveZst, suffix: ".zst", single: true},
}

func detectArchiveFormat(name string) (archiveFormat, error) {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, format := range archiveFormats {
		if strings.HasSuffix(lower, format.suffix) && len(lower) > len(format.suffix) {
			return format, nil
		}
	}
	return archiveFormat{}, fmt.Errorf("不支持的压缩包类型：%s", path.Base(name))
}

// SFTPExtract extracts an archive on the remote host. Container archives use
// targetPath as a directory; single-stream formats such as .gz use it as the
// output file. Existing targets are rejected unless overwrite is explicit.
func (m *Manager) SFTPExtract(id, archivePath, targetPath string, overwrite bool) error {
	client, err := m.sftpFor(id)
	if err != nil {
		return err
	}
	archivePath = strings.TrimSpace(archivePath)
	targetPath = strings.TrimSpace(targetPath)
	if archivePath == "" || targetPath == "" {
		return errors.New("压缩包路径和解压目标不能为空")
	}
	format, err := detectArchiveFormat(archivePath)
	if err != nil {
		return err
	}
	archiveInfo, err := client.Stat(archivePath)
	if err != nil {
		return fmt.Errorf("读取压缩包失败: %w", err)
	}
	if archiveInfo.IsDir() {
		return errors.New("只能解压文件，不能解压目录")
	}

	targetPath = path.Clean(targetPath)
	if targetPath == path.Clean(archivePath) {
		return errors.New("解压目标不能与压缩包路径相同")
	}
	targetExists, targetInfo, err := remotePathInfo(client, targetPath)
	if err != nil {
		return err
	}
	if targetExists {
		if format.single && targetInfo.IsDir() {
			return fmt.Errorf("输出路径是目录：%s", targetPath)
		}
		if !format.single && !targetInfo.IsDir() {
			return fmt.Errorf("解压目标不是目录：%s", targetPath)
		}
		if !overwrite {
			return fmt.Errorf("目标已存在：%s；如需继续，请勾选覆盖选项", targetPath)
		}
	}

	createdTarget := false
	if format.single {
		if err := client.MkdirAll(path.Dir(targetPath)); err != nil {
			return fmt.Errorf("创建输出目录失败: %w", err)
		}
	} else if !targetExists {
		if err := client.MkdirAll(targetPath); err != nil {
			return fmt.Errorf("创建解压目录失败: %w", err)
		}
		createdTarget = true
	}

	reporter := newExtractProgressReporter(m, id, archivePath, targetPath, format.single)
	m.emitFileOperation(model.FileOperationProgress{
		SessionID: id, Kind: "extract", RootPath: archivePath, CurrentPath: targetPath, Total: reporter.total,
	})

	command := archiveExtractCommand(format, archivePath, targetPath, overwrite)
	output, commandErr := m.runSFTPCommandStreaming(id, command, reporter.consume)
	if commandErr == nil {
		if format.single {
			if info, statErr := client.Stat(targetPath); statErr == nil && !info.IsDir() {
				reporter.finishSingle(info.Size())
			}
		}
		reporter.finish("")
		return nil
	}
	if createdTarget {
		_ = removeTree(client, targetPath)
	}
	var extractErr error
	if message := strings.TrimSpace(output); message != "" {
		extractErr = fmt.Errorf("远端解压失败：%s", message)
	} else {
		extractErr = fmt.Errorf("远端解压失败: %w", commandErr)
	}
	reporter.finish(extractErr.Error())
	return extractErr
}

type extractProgressReporter struct {
	mu          sync.Mutex
	manager     *Manager
	sessionID   string
	archivePath string
	targetPath  string
	single      bool
	currentPath string
	current     int
	total       int
	bytes       int64
	lastEmit    time.Time
}

func newExtractProgressReporter(m *Manager, sessionID, archivePath, targetPath string, single bool) *extractProgressReporter {
	reporter := &extractProgressReporter{
		manager: m, sessionID: sessionID, archivePath: archivePath,
		targetPath: targetPath, single: single, currentPath: targetPath,
	}
	if single {
		reporter.total = 1
	}
	return reporter
}

func (r *extractProgressReporter) consume(line string) {
	if r.single {
		return
	}
	entry, ok := extractEntryFromLine(line, r.targetPath)
	if !ok {
		return
	}
	r.mu.Lock()
	r.current++
	r.currentPath = entry
	shouldEmit := r.lastEmit.IsZero() || time.Since(r.lastEmit) >= 100*time.Millisecond
	if shouldEmit {
		r.lastEmit = time.Now()
	}
	event := r.event(false, "")
	r.mu.Unlock()
	if shouldEmit {
		r.manager.emitFileOperation(event)
	}
}

func (r *extractProgressReporter) finishSingle(size int64) {
	r.mu.Lock()
	r.current = 1
	r.currentPath = r.targetPath
	r.bytes = size
	r.mu.Unlock()
}

func (r *extractProgressReporter) finish(errorText string) {
	r.mu.Lock()
	event := r.event(true, errorText)
	r.mu.Unlock()
	r.manager.emitFileOperation(event)
}

func (r *extractProgressReporter) event(done bool, errorText string) model.FileOperationProgress {
	return model.FileOperationProgress{
		SessionID: r.sessionID, Kind: "extract", RootPath: r.archivePath, CurrentPath: r.currentPath,
		Current: r.current, Total: r.total, Bytes: r.bytes, Done: done, Error: errorText,
	}
}

func extractEntryFromLine(line, targetPath string) (string, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", false
	}
	lower := strings.ToLower(line)
	for _, prefix := range []string{"extracting:", "inflating:", "creating:", "linking:"} {
		if strings.HasPrefix(lower, prefix) {
			return resolveExtractEntry(strings.TrimSpace(line[len(prefix):]), targetPath)
		}
	}
	for _, prefix := range []string{"extracting ", "creating "} {
		if strings.HasPrefix(lower, prefix) {
			entry := strings.TrimSpace(line[len(prefix):])
			entry = strings.TrimSpace(strings.TrimSuffix(entry, " OK"))
			return resolveExtractEntry(entry, targetPath)
		}
	}
	if strings.HasPrefix(line, "- ") {
		return resolveExtractEntry(strings.TrimSpace(line[2:]), targetPath)
	}
	if isArchiveToolStatusLine(lower) {
		return "", false
	}
	// tar's verbose mode writes one archive entry per otherwise unadorned line.
	return resolveExtractEntry(line, targetPath)
}

func isArchiveToolStatusLine(lower string) bool {
	prefixes := []string{
		"archive:", "7-zip", "p7zip", "scanning", "extracting archive", "path =", "type =",
		"physical size =", "headers size =", "method =", "solid =", "blocks =", "everything is ok",
		"folders:", "files:", "size:", "compressed:", "tar:", "warning:", "error:", "cannot ",
		"copyright ", "all ok", "would you like to replace", "with the file from archive",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if strings.HasPrefix(lower, "--") || strings.HasPrefix(lower, "unrar ") || strings.HasPrefix(lower, "extracting from ") {
		return true
	}
	if strings.Contains(lower, "%") || (strings.Contains(lower, " file") && lower[0] >= '0' && lower[0] <= '9') {
		return true
	}
	return false
}

func resolveExtractEntry(entry, targetPath string) (string, bool) {
	entry = strings.TrimSpace(strings.Trim(entry, "\""))
	if entry == "" || entry == "." || entry == "./" {
		return "", false
	}
	if strings.HasPrefix(entry, "/") {
		return path.Clean(entry), true
	}
	return path.Join(targetPath, strings.TrimPrefix(entry, "./")), true
}

func remotePathInfo(client *sftp.Client, remotePath string) (bool, os.FileInfo, error) {
	info, err := client.Stat(remotePath)
	if err == nil {
		return true, info, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil, nil
	}
	return false, nil, fmt.Errorf("检查目标路径失败: %w", err)
}

func archiveExtractCommand(format archiveFormat, archivePath, targetPath string, overwrite bool) string {
	archive := shellQuote(archivePath)
	target := shellQuote(targetPath)
	switch format.kind {
	case archiveZip:
		unzipFlag := "-n"
		sevenZipFlag := "-aos"
		if overwrite {
			unzipFlag = "-o"
			sevenZipFlag = "-aoa"
		}
		return fmt.Sprintf(
			"if command -v unzip >/dev/null 2>&1; then unzip %s %s -d %s; "+
				"elif command -v 7zz >/dev/null 2>&1; then 7zz x -bb1 -y %s %s %s; "+
				"elif command -v 7z >/dev/null 2>&1; then 7z x -bb1 -y %s %s %s; "+
				"elif command -v 7za >/dev/null 2>&1; then 7za x -bb1 -y %s %s %s; "+
				"else printf '远程主机未安装 unzip 或 7z\\n' >&2; exit 127; fi",
			unzipFlag, archive, target,
			sevenZipFlag, shellQuote("-o"+targetPath), archive,
			sevenZipFlag, shellQuote("-o"+targetPath), archive,
			sevenZipFlag, shellQuote("-o"+targetPath), archive,
		)
	case archiveTar:
		return tarCommand("-xvf", archive, target)
	case archiveTarGz:
		return tarCommand("-xzvf", archive, target)
	case archiveTarBz2:
		return tarCommand("-xjvf", archive, target)
	case archiveTarXz:
		return tarCommand("-xJvf", archive, target)
	case archiveTarZst:
		return fmt.Sprintf(
			"if ! command -v tar >/dev/null 2>&1; then printf '远程主机未安装 tar\\n' >&2; exit 127; "+
				"elif tar --help 2>/dev/null | grep -q -- '--zstd'; then tar --zstd -xvf %s -C %s; "+
				"elif command -v zstd >/dev/null 2>&1; then zstd -dc %s | tar -xvf - -C %s; "+
				"else printf '远程主机的 tar 不支持 zstd，且未安装 zstd\\n' >&2; exit 127; fi",
			archive, target, archive, target,
		)
	case archive7z:
		flag := "-aos"
		if overwrite {
			flag = "-aoa"
		}
		return sevenZipCommand(archive, targetPath, flag, "远程主机未安装 7zz、7z 或 7za")
	case archiveRar:
		flag := "-aos"
		unrarFlag := "-o-"
		if overwrite {
			flag = "-aoa"
			unrarFlag = "-o+"
		}
		return fmt.Sprintf(
			"if command -v unrar >/dev/null 2>&1; then unrar x -idp %s %s %s; "+
				"elif command -v 7zz >/dev/null 2>&1; then 7zz x -bb1 -y %s %s %s; "+
				"elif command -v 7z >/dev/null 2>&1; then 7z x -bb1 -y %s %s %s; "+
				"elif command -v 7za >/dev/null 2>&1; then 7za x -bb1 -y %s %s %s; "+
				"else printf '远程主机未安装 unrar 或 7z\\n' >&2; exit 127; fi",
			unrarFlag, archive, shellQuote(strings.TrimRight(targetPath, "/")+"/"),
			flag, shellQuote("-o"+targetPath), archive,
			flag, shellQuote("-o"+targetPath), archive,
			flag, shellQuote("-o"+targetPath), archive,
		)
	case archiveGz:
		return singleStreamCommand("gzip", archive, targetPath, overwrite)
	case archiveBz2:
		return singleStreamCommand("bzip2", archive, targetPath, overwrite)
	case archiveXz:
		return singleStreamCommand("xz", archive, targetPath, overwrite)
	case archiveZst:
		return singleStreamCommand("zstd", archive, targetPath, overwrite)
	default:
		return "printf '不支持的压缩包类型\\n' >&2; exit 2"
	}
}

func tarCommand(flag, archive, target string) string {
	return fmt.Sprintf(
		"if command -v tar >/dev/null 2>&1; then tar %s %s -C %s; "+
			"else printf '远程主机未安装 tar\\n' >&2; exit 127; fi",
		flag, archive, target,
	)
}

func sevenZipCommand(archive, targetPath, overwriteFlag, missingMessage string) string {
	target := shellQuote("-o" + targetPath)
	return fmt.Sprintf(
		"if command -v 7zz >/dev/null 2>&1; then 7zz x -bb1 -y %s %s %s; "+
			"elif command -v 7z >/dev/null 2>&1; then 7z x -bb1 -y %s %s %s; "+
			"elif command -v 7za >/dev/null 2>&1; then 7za x -bb1 -y %s %s %s; "+
			"else printf '%s\\n' >&2; exit 127; fi",
		overwriteFlag, target, archive,
		overwriteFlag, target, archive,
		overwriteFlag, target, archive,
		missingMessage,
	)
}

func singleStreamCommand(tool, archive, targetPath string, overwrite bool) string {
	target := shellQuote(targetPath)
	tmpPrefix := shellQuote(targetPath + ".hexshell-part-")
	existsGuard := ""
	if !overwrite {
		existsGuard = fmt.Sprintf("if [ -e %s ]; then printf '目标文件已存在：%%s\\n' %s >&2; exit 3; fi; ", target, target)
	}
	return fmt.Sprintf(
		"if ! command -v %s >/dev/null 2>&1; then printf '远程主机未安装 %s\\n' >&2; exit 127; fi; "+
			"%stmp=%s$$; %s -dc %s > \"$tmp\" && mv -f \"$tmp\" %s; status=$?; "+
			"if [ $status -ne 0 ]; then rm -f \"$tmp\"; fi; exit $status",
		tool, tool, existsGuard, tmpPrefix, tool, archive, target,
	)
}

// runSFTPCommand mirrors the SFTP privilege level. When the panel is using its
// sudo-backed channel, extraction must also run through sudo or it would fail
// on the same root-owned paths that the user can otherwise manage.
func (m *Manager) runSFTPCommand(id, command string) (string, error) {
	return m.runSFTPCommandStreaming(id, command, nil)
}

func (m *Manager) runSFTPCommandStreaming(id, command string, onLine func(string)) (string, error) {
	s, ok := m.get(id)
	if !ok {
		return "", fmt.Errorf("会话 %s 不存在", id)
	}
	s.sftpMu.Lock()
	elevated := s.sudoSession != nil
	s.sftpMu.Unlock()

	sess, err := s.client.NewSession()
	if err != nil {
		return "", fmt.Errorf("创建解压命令通道失败: %w", err)
	}
	defer sess.Close()

	output := &commandOutputCollector{onLine: onLine}
	sess.Stdout = output
	sess.Stderr = output
	remoteCommand := command
	if elevated {
		if strings.TrimSpace(s.cfg.Secret) == "" {
			remoteCommand = "sudo -n sh -c " + shellQuote(command)
		} else {
			sess.Stdin = strings.NewReader(s.cfg.Secret + "\n")
			remoteCommand = "sudo -S -p '' sh -c " + shellQuote(command)
		}
	}
	err = sess.Run(remoteCommand)
	output.flush()
	return strings.TrimSpace(output.String()), err
}

const commandOutputLimit = 64 * 1024

type commandOutputCollector struct {
	mu         sync.Mutex
	callbackMu sync.Mutex
	tail       []byte
	pending    string
	onLine     func(string)
}

func (c *commandOutputCollector) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.tail = append(c.tail, p...)
	if len(c.tail) > commandOutputLimit {
		c.tail = append([]byte(nil), c.tail[len(c.tail)-commandOutputLimit:]...)
	}
	text := c.pending + strings.ReplaceAll(string(p), "\r", "\n")
	parts := strings.Split(text, "\n")
	c.pending = parts[len(parts)-1]
	lines := append([]string(nil), parts[:len(parts)-1]...)
	c.mu.Unlock()
	if c.onLine != nil {
		c.callbackMu.Lock()
		defer c.callbackMu.Unlock()
		for _, line := range lines {
			if line = strings.TrimSpace(line); line != "" {
				c.onLine(line)
			}
		}
	}
	return len(p), nil
}

func (c *commandOutputCollector) flush() {
	c.mu.Lock()
	line := strings.TrimSpace(c.pending)
	c.pending = ""
	c.mu.Unlock()
	if line != "" && c.onLine != nil {
		c.callbackMu.Lock()
		c.onLine(line)
		c.callbackMu.Unlock()
	}
}

func (c *commandOutputCollector) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.tail)
}
