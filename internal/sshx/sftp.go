package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"hexshell/internal/model"
)

// sftpFor lazily opens (and caches on success) the SFTP subsystem for a session.
// Failures are not permanently memoised so transient subsystem glitches or a
// remote sshd reload can recover on the next attempt.
func (m *Manager) sftpFor(id string) (*sftp.Client, error) {
	s, ok := m.get(id)
	if !ok {
		return nil, fmt.Errorf("会话 %s 不存在", id)
	}
	s.sftpMu.Lock()
	defer s.sftpMu.Unlock()
	if s.sftpClient != nil {
		return s.sftpClient, nil
	}
	client, err := sftp.NewClient(s.client,
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
	)
	if err != nil {
		s.sftpErr = fmt.Errorf("打开 SFTP 通道失败（服务端可能未启用 sftp 子系统）: %w", err)
		return nil, s.sftpErr
	}
	s.sftpTried = true
	s.sftpClient = client
	s.sftpErr = nil
	return client, nil
}

// SFTPClose releases the SFTP channel of a session so it can be reopened.
func (m *Manager) SFTPClose(id string) {
	s, ok := m.get(id)
	if !ok {
		return
	}
	m.closeSessionSFTP(s)
}

func (m *Manager) closeSessionSFTP(s *Session) {
	if s == nil {
		return
	}
	s.sftpMu.Lock()
	client := s.sftpClient
	sudo := s.sudoSession
	s.sftpClient = nil
	s.sudoSession = nil
	s.sftpErr = nil
	s.sftpTried = false
	s.sftpMu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	if sudo != nil {
		_ = sudo.Close()
	}
}

// WarmSFTP opens the SFTP subsystem in the background after an SSH session is
// ready. The first file listing can then reuse the channel instead of paying
// the subsystem startup cost on the UI's critical path.
func (m *Manager) WarmSFTP(id string) error {
	_, err := m.sftpFor(id)
	return err
}

// defaultSFTPServerPaths covers Debian/Ubuntu, RHEL/CentOS/Rocky/Alma/openEuler/Kylin,
// Arch/SUSE and macOS OpenSSH default locations.
var defaultSFTPServerPaths = []string{
	"/usr/lib/openssh/sftp-server",
	"/usr/libexec/openssh/sftp-server",
	"/usr/lib/ssh/sftp-server",
	"/usr/libexec/sftp-server",
}

func buildSFTPSudoCommand(serverCommand string, passwordless bool) string {
	sudoPrefix := "sudo -S -p ''"
	if passwordless {
		sudoPrefix = "sudo -n"
	}
	command := strings.TrimSpace(serverCommand)
	if command != "" {
		return sudoPrefix + " " + command
	}
	// Resolve the distro's sftp-server path before invoking sudo so sudoers
	// rules restricted to the sftp-server binary still match.
	return fmt.Sprintf(
		`sh -c 'for p in %s; do if [ -x "$p" ]; then exec %s "$p"; fi; done; echo "未找到 sftp-server，请在连接高级设置中指定 SFTP 命令" >&2; exit 127'`,
		strings.Join(defaultSFTPServerPaths, " "),
		sudoPrefix,
	)
}

// SFTPSudo replaces a session's SFTP channel with one running the SFTP subsystem
// through sudo, so a non-root login can manage root-owned files.
//
// When password is empty, it probes whether passwordless `sudo -n` is allowed
// (common for key-based production accounts). Otherwise `sudo -S` reads
// exactly one line from stdin for the password before SFTP frames begin.
func (m *Manager) SFTPSudo(id, password, serverCommand string) error {
	s, ok := m.get(id)
	if !ok {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	passwordless := strings.TrimSpace(password) == ""
	if passwordless {
		if _, err := m.RunCommandWithTimeout(id, "sudo -n true", 5*time.Second); err != nil {
			return errors.New("sudo 提权需要登录密码（请在连接配置里保存密码，或为当前账号配置免密 sudo）")
		}
	}

	sess, err := s.client.NewSession()
	if err != nil {
		return fmt.Errorf("创建提权通道失败: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return fmt.Errorf("提权通道 stdin 失败: %w", err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return fmt.Errorf("提权通道 stdout 失败: %w", err)
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		_ = sess.Close()
		return fmt.Errorf("提权通道 stderr 失败: %w", err)
	}

	stderrText := &lockedBuffer{limit: 16 * 1024}
	go func() { _, _ = io.Copy(stderrText, stderr) }()

	if err := sess.Start(buildSFTPSudoCommand(serverCommand, passwordless)); err != nil {
		_ = sess.Close()
		return fmt.Errorf("执行 sudo 失败: %w", err)
	}
	if !passwordless {
		if _, err := io.WriteString(stdin, password+"\n"); err != nil {
			_ = sess.Close()
			return fmt.Errorf("发送 sudo 密码失败: %w", err)
		}
	}

	client, err := sftp.NewClientPipe(stdout, stdin,
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
	)
	if err != nil {
		_ = sess.Close()
		if msg := strings.TrimSpace(stderrText.String()); msg != "" {
			return fmt.Errorf("sudo 提权失败：%s", msg)
		}
		return fmt.Errorf("在提权通道上建立 SFTP 失败: %w", err)
	}
	// Prove the elevated channel really works before replacing the old one, and
	// surface sudo's own message (wrong password, not in sudoers, ...).
	if _, err := client.Getwd(); err != nil {
		_ = client.Close()
		_ = sess.Close()
		time.Sleep(150 * time.Millisecond)
		if msg := strings.TrimSpace(stderrText.String()); msg != "" {
			return fmt.Errorf("sudo 提权失败：%s", msg)
		}
		return fmt.Errorf("sudo 提权失败: %w", err)
	}

	s.sftpMu.Lock()
	oldClient := s.sftpClient
	oldSudo := s.sudoSession
	s.sftpClient = client
	s.sftpErr = nil
	s.sftpTried = true
	s.sudoSession = sess
	s.sftpMu.Unlock()

	if oldClient != nil {
		_ = oldClient.Close()
	}
	if oldSudo != nil {
		_ = oldSudo.Close()
	}
	return nil
}

// SudoActive reports whether a session's SFTP channel currently runs as root.
func (m *Manager) SudoActive(id string) bool {
	s, ok := m.get(id)
	if !ok {
		return false
	}
	s.sftpMu.Lock()
	defer s.sftpMu.Unlock()
	return s.sudoSession != nil
}

// lockedBuffer collects subprocess output safely across goroutines with an
// optional byte limit so a noisy remote stderr cannot grow unbounded.
type lockedBuffer struct {
	mu    sync.Mutex
	buf   strings.Builder
	limit int
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) <= remain {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:remain])
		}
	}
	return len(p), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// SFTPHome reports the login directory.
func (m *Manager) SFTPHome(id string) (string, error) {
	client, err := m.sftpFor(id)
	if err != nil {
		return "", err
	}
	wd, err := client.Getwd()
	if err != nil || wd == "" {
		return "/", nil
	}
	return wd, nil
}

// SFTPList lists a remote directory, directories first then name order.
func (m *Manager) SFTPList(id, dir string) ([]model.SFTPEntry, error) {
	client, err := m.sftpFor(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(dir) == "" {
		if dir, err = m.SFTPHome(id); err != nil {
			return nil, err
		}
	}
	entries, err := client.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取目录 %s 失败: %w", dir, err)
	}
	out := make([]model.SFTPEntry, 0, len(entries))
	symlinks := make([]int, 0, 8)
	for _, e := range entries {
		item := model.SFTPEntry{
			Name:    e.Name(),
			Path:    path.Join(dir, e.Name()),
			Dir:     e.IsDir(),
			Symlink: e.Mode()&os.ModeSymlink != 0,
			Size:    e.Size(),
			Mode:    e.Mode().String(),
			ModTime: e.ModTime().Format("2006-01-02 15:04:05"),
		}
		if item.Symlink {
			symlinks = append(symlinks, len(out))
		}
		out = append(out, item)
	}
	// Resolving one symlink costs two round trips (ReadLink + Stat). Serial
	// they dominate the listing of a link-heavy directory, so fill them in
	// concurrently; a failed link only affects its own row.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, i := range symlinks {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			item := &out[i]
			if target, err := client.ReadLink(item.Path); err == nil {
				item.LinkTarget = target
				if info, err := client.Stat(item.Path); err == nil {
					item.Dir = info.IsDir()
				}
			}
		}(i)
	}
	wg.Wait()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// SFTPMkdir creates a directory (and parents).
func (m *Manager) SFTPMkdir(id, dir string) error {
	client, err := m.sftpFor(id)
	if err != nil {
		return err
	}
	if err := client.MkdirAll(dir); err != nil {
		return fmt.Errorf("创建目录失败: %w", err)
	}
	return nil
}

// SFTPRename moves or renames a path.
func (m *Manager) SFTPRename(id, oldPath, newPath string) error {
	client, err := m.sftpFor(id)
	if err != nil {
		return err
	}
	if err := client.Rename(oldPath, newPath); err != nil {
		return fmt.Errorf("重命名失败: %w", err)
	}
	return nil
}

// SFTPChmod changes permissions.
func (m *Manager) SFTPChmod(id, remotePath, mode string) error {
	client, err := m.sftpFor(id)
	if err != nil {
		return err
	}
	parsed, err := parseFileMode(mode)
	if err != nil {
		return err
	}
	if err := client.Chmod(remotePath, parsed); err != nil {
		return fmt.Errorf("修改权限失败: %w", err)
	}
	return nil
}

func parseFileMode(text string) (os.FileMode, error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "0"))
	if text == "" {
		return 0, errors.New("权限为空")
	}
	var value uint32
	for _, r := range text {
		if r < '0' || r > '7' {
			return 0, fmt.Errorf("非法权限 %q，请使用八进制如 644", text)
		}
		value = value*8 + uint32(r-'0')
	}
	return os.FileMode(value), nil
}

// SFTPDelete removes a file, or a directory tree when recursive is set.
func (m *Manager) SFTPDelete(id, remotePath string, recursive bool) error {
	client, err := m.sftpFor(id)
	if err != nil {
		return err
	}
	info, err := client.Stat(remotePath)
	if err != nil {
		err = fmt.Errorf("路径不存在: %w", err)
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Done: true, Error: err.Error(),
		})
		return err
	}
	if !info.IsDir() {
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Total: 1,
		})
		if err := client.Remove(remotePath); err != nil {
			err = fmt.Errorf("删除文件失败: %w", err)
			m.emitFileOperation(model.FileOperationProgress{
				SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Total: 1, Done: true, Error: err.Error(),
			})
			return err
		}
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Current: 1, Total: 1, Done: true,
		})
		return nil
	}
	if !recursive {
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Total: 1,
		})
		if err := client.RemoveDirectory(remotePath); err != nil {
			err = fmt.Errorf("删除目录失败（非空目录需勾选递归删除）: %w", err)
			m.emitFileOperation(model.FileOperationProgress{
				SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Total: 1, Done: true, Error: err.Error(),
			})
			return err
		}
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: remotePath, Current: 1, Total: 1, Done: true,
		})
		return nil
	}
	current, total, currentPath, commandErr := m.removeTreeCommand(id, remotePath)
	if commandErr == nil {
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: currentPath,
			Current: current, Total: total, Done: true,
		})
		return nil
	}
	if current > 0 {
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: currentPath,
			Current: current, Total: total, Done: true, Error: commandErr.Error(),
		})
		return commandErr
	}

	// Older or restricted servers may not provide find -delete. Keep the SFTP
	// implementation as a compatibility fallback, but use it only before the
	// command has reported any mutation so a partial failure is never hidden.
	lastEmit := time.Time{}
	if err := removeTreeProgress(client, remotePath, func(done, count int, item string) {
		current, total, currentPath = done, count, item
		if done == count || lastEmit.IsZero() || time.Since(lastEmit) >= 100*time.Millisecond {
			lastEmit = time.Now()
			m.emitFileOperation(model.FileOperationProgress{
				SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: item, Current: done, Total: count,
			})
		}
	}); err != nil {
		m.emitFileOperation(model.FileOperationProgress{
			SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: currentPath,
			Current: current, Total: total, Done: true, Error: err.Error(),
		})
		return err
	}
	m.emitFileOperation(model.FileOperationProgress{
		SessionID: id, Kind: "delete", RootPath: remotePath, CurrentPath: currentPath,
		Current: current, Total: total, Done: true,
	})
	return nil
}

func (m *Manager) removeTreeCommand(id, root string) (current, total int, currentPath string, err error) {
	currentPath = root
	m.emitFileOperation(model.FileOperationProgress{
		SessionID: id, Kind: "delete", RootPath: root, CurrentPath: root,
	})
	countCommand := fmt.Sprintf(
		"if command -v find >/dev/null 2>&1; then find %s -depth -print | wc -l; else exit 127; fi",
		shellQuote(root),
	)
	countOutput, countErr := m.runSFTPCommand(id, countCommand)
	if countErr != nil {
		return 0, 0, root, countErr
	}
	total = lastInteger(countOutput)
	if total <= 0 {
		return 0, 0, root, errors.New("远端 find 未返回可用的目录条目数")
	}
	m.emitFileOperation(model.FileOperationProgress{
		SessionID: id, Kind: "delete", RootPath: root, CurrentPath: root, Total: total,
	})

	lastEmit := time.Time{}
	deleteCommand := fmt.Sprintf("find %s -depth -print -delete", shellQuote(root))
	output, commandErr := m.runSFTPCommandStreaming(id, deleteCommand, func(line string) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "find:") {
			return
		}
		current++
		currentPath = line
		if lastEmit.IsZero() || time.Since(lastEmit) >= 100*time.Millisecond {
			lastEmit = time.Now()
			m.emitFileOperation(model.FileOperationProgress{
				SessionID: id, Kind: "delete", RootPath: root, CurrentPath: currentPath,
				Current: current, Total: total,
			})
		}
	})
	if commandErr != nil {
		message := strings.TrimSpace(output)
		if message != "" {
			return current, total, currentPath, fmt.Errorf("远端删除失败：%s", message)
		}
		return current, total, currentPath, fmt.Errorf("远端删除失败: %w", commandErr)
	}
	return current, total, currentPath, nil
}

func lastInteger(text string) int {
	fields := strings.Fields(text)
	for i := len(fields) - 1; i >= 0; i-- {
		if value, err := strconv.Atoi(fields[i]); err == nil {
			return value
		}
	}
	return 0
}

func removeTree(client *sftp.Client, root string) error {
	return removeTreeProgress(client, root, nil)
}

func removeTreeProgress(client *sftp.Client, root string, progress func(current, total int, currentPath string)) error {
	walker := client.Walk(root)
	var files []string
	var dirs []string
	lastScanReport := time.Time{}
	for walker.Step() {
		if err := walker.Err(); err != nil {
			return fmt.Errorf("遍历 %s 失败: %w", root, err)
		}
		p := walker.Path()
		if progress != nil && (lastScanReport.IsZero() || time.Since(lastScanReport) >= 150*time.Millisecond) {
			progress(0, 0, p)
			lastScanReport = time.Now()
		}
		if walker.Stat().IsDir() {
			dirs = append(dirs, p)
			continue
		}
		files = append(files, p)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	total := len(files) + len(dirs)
	current := 0
	if progress != nil {
		progress(0, total, root)
	}
	for _, p := range files {
		if err := client.Remove(p); err != nil {
			return fmt.Errorf("删除 %s 失败: %w", p, err)
		}
		current++
		if progress != nil {
			progress(current, total, p)
		}
	}
	for _, d := range dirs {
		if err := client.RemoveDirectory(d); err != nil {
			return fmt.Errorf("删除目录 %s 失败: %w", d, err)
		}
		current++
		if progress != nil {
			progress(current, total, d)
		}
	}
	return nil
}

func (m *Manager) emitFileOperation(event model.FileOperationProgress) {
	if m.OnFileOperation != nil {
		m.OnFileOperation(event)
	}
}

func (m *Manager) emitTransfer(p model.TransferProgress) {
	if m.OnTransfer != nil {
		m.OnTransfer(p)
	}
}

// SFTPDownload copies a remote file (or directory tree) into a local directory.
func (m *Manager) SFTPDownload(id, remotePath, localDir string) (model.SyncRecord, error) {
	client, err := m.sftpFor(id)
	if err != nil {
		return model.SyncRecord{}, err
	}
	s, _ := m.get(id)
	assetID := ""
	if s != nil {
		assetID = s.AssetID
	}
	if strings.TrimSpace(localDir) == "" {
		return model.SyncRecord{}, errors.New("本地目录为空")
	}
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		return model.SyncRecord{}, fmt.Errorf("创建本地目录失败: %w", err)
	}
	info, err := client.Stat(remotePath)
	if err != nil {
		return model.SyncRecord{}, fmt.Errorf("远端路径无效: %w", err)
	}

	rec := model.SyncRecord{
		AssetID: assetID, Name: path.Base(remotePath), Direction: "download",
		SrcPath: remotePath, DstPath: localDir,
	}
	transferID, transferCtx := m.startTransfer(id)
	defer m.finishTransfer(transferID)
	if info.IsDir() {
		localPath := filepath.Join(localDir, path.Base(remotePath))
		rec.DstPath = localPath
		if err := downloadTree(m, client, id, transferID, transferCtx, remotePath, localPath, &rec); err != nil {
			rec.Error = err.Error()
			m.emitTransfer(model.TransferProgress{
				ID: transferID, SessionID: id, Name: rec.Name, Direction: "download", Error: err.Error(),
				SrcPath: remotePath, DstPath: localPath, Current: rec.Size, Total: rec.Size,
			})
			return rec, err
		}
		m.emitTransfer(model.TransferProgress{
			ID: transferID, SessionID: id, Name: rec.Name, Direction: "download", Done: true,
			SrcPath: rec.SrcPath, DstPath: rec.DstPath, Current: rec.Size, Total: rec.Size,
		})
		return rec, nil
	}

	localPath := filepath.Join(localDir, path.Base(remotePath))
	written, err := downloadFile(m, client, id, transferID, transferCtx, remotePath, localPath, info.Size())
	rec.Size = written
	rec.DstPath = localPath
	if err != nil {
		rec.Error = err.Error()
		m.emitTransfer(model.TransferProgress{
			ID: transferID, SessionID: id, Name: rec.Name, Direction: "download", Error: err.Error(),
			SrcPath: remotePath, DstPath: localPath, Current: written, Total: info.Size(),
		})
		return rec, err
	}
	m.emitTransfer(model.TransferProgress{
		ID: transferID, SessionID: id, Name: rec.Name, Direction: "download", Done: true,
		SrcPath: remotePath, DstPath: localPath, Current: written, Total: written,
	})
	return rec, nil
}

func downloadFile(m *Manager, client *sftp.Client, sessionID, transferID string, transferCtx context.Context, remotePath, localPath string, size int64) (int64, error) {
	pr := &transferProgress{
		meta: model.TransferProgress{
			ID: transferID, SessionID: sessionID, Name: path.Base(remotePath), Direction: "download",
			SrcPath: remotePath, DstPath: localPath, Total: size,
		},
		emit: m.emitTransfer,
		ctx:  transferCtx,
	}
	pr.flush()
	src, err := client.Open(remotePath)
	if err != nil {
		return 0, fmt.Errorf("打开远端文件失败: %w", err)
	}
	defer src.Close()

	// Write to a temporary file first so an interrupted transfer never looks
	// like a finished download.
	tmp := localPath + ".part"
	dst, err := os.Create(tmp)
	if err != nil {
		return 0, fmt.Errorf("创建本地文件失败: %w", err)
	}
	written, err := transferThrough(dst, src, size, pr, func() (transferTarget, error) {
		// 回退单流前丢弃半截文件（Create 截断），重传从头开始。
		_ = dst.Close()
		f, createErr := os.Create(tmp)
		if createErr != nil {
			return nil, createErr
		}
		dst = f
		return f, nil
	})
	closeErr := dst.Close()
	if err != nil {
		os.Remove(tmp)
		return written, err
	}
	if closeErr != nil {
		os.Remove(tmp)
		return written, closeErr
	}
	if err := os.Rename(tmp, localPath); err != nil {
		return written, err
	}
	return written, nil
}

func downloadTree(m *Manager, client *sftp.Client, sessionID, transferID string, transferCtx context.Context, remoteRoot, localRoot string, rec *model.SyncRecord) error {
	walker := client.Walk(remoteRoot)
	for walker.Step() {
		select {
		case <-transferCtx.Done():
			return errTransferCanceled
		default:
		}
		if err := walker.Err(); err != nil {
			return fmt.Errorf("遍历远端目录失败: %w", err)
		}
		remote := walker.Path()
		rel, err := filepath.Rel(remoteRoot, remote)
		if err != nil {
			continue
		}
		local := filepath.Join(localRoot, rel)
		if walker.Stat().IsDir() {
			if err := os.MkdirAll(local, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
			return err
		}
		n, err := downloadFile(m, client, sessionID, transferID, transferCtx, remote, local, walker.Stat().Size())
		rec.Size += n
		if err != nil {
			return err
		}
	}
	return nil
}

// SFTPUpload copies a local file (or directory tree) into a remote directory.
func (m *Manager) SFTPUpload(id, localPath, remoteDir string, overwrite bool) (model.SyncRecord, error) {
	client, err := m.sftpFor(id)
	if err != nil {
		return model.SyncRecord{}, err
	}
	s, _ := m.get(id)
	assetID := ""
	if s != nil {
		assetID = s.AssetID
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return model.SyncRecord{}, fmt.Errorf("本地路径无效: %w", err)
	}
	if strings.TrimSpace(remoteDir) == "" {
		remoteDir = "."
	}
	if err := client.MkdirAll(remoteDir); err != nil {
		return model.SyncRecord{}, fmt.Errorf("创建远端目录失败: %w", err)
	}

	rec := model.SyncRecord{
		AssetID: assetID, Name: filepath.Base(localPath), Direction: "upload",
		SrcPath: localPath, DstPath: remoteDir,
	}
	transferID, transferCtx := m.startTransfer(id)
	defer m.finishTransfer(transferID)
	if info.IsDir() {
		target := path.Join(remoteDir, filepath.Base(localPath))
		if err := uploadTree(m, client, id, transferID, transferCtx, localPath, target, overwrite, &rec); err != nil {
			rec.Error = err.Error()
			m.emitTransfer(model.TransferProgress{
				ID: transferID, SessionID: id, Name: rec.Name, Direction: "upload", Error: err.Error(),
				SrcPath: localPath, DstPath: target, Current: rec.Size, Total: rec.Size,
			})
			return rec, err
		}
		m.emitTransfer(model.TransferProgress{
			ID: transferID, SessionID: id, Name: rec.Name, Direction: "upload", Done: true,
			SrcPath: localPath, DstPath: target, Current: rec.Size, Total: rec.Size,
		})
		return rec, nil
	}

	target := path.Join(remoteDir, filepath.Base(localPath))
	written, err := uploadFile(m, client, id, transferID, transferCtx, localPath, target, info.Size(), overwrite)
	rec.Size = written
	rec.DstPath = target
	if err != nil {
		rec.Error = err.Error()
		m.emitTransfer(model.TransferProgress{
			ID: transferID, SessionID: id, Name: rec.Name, Direction: "upload", Error: err.Error(),
			SrcPath: localPath, DstPath: target, Current: written, Total: info.Size(),
		})
		return rec, err
	}
	m.emitTransfer(model.TransferProgress{
		ID: transferID, SessionID: id, Name: rec.Name, Direction: "upload", Done: true,
		SrcPath: localPath, DstPath: target, Current: written, Total: written,
	})
	return rec, nil
}

func uploadFile(m *Manager, client *sftp.Client, sessionID, transferID string, transferCtx context.Context, localPath, remotePath string, size int64, overwrite bool) (int64, error) {
	pr := &transferProgress{
		meta: model.TransferProgress{
			ID: transferID, SessionID: sessionID, Name: path.Base(remotePath), Direction: "upload",
			SrcPath: localPath, DstPath: remotePath, Total: size,
		},
		emit: m.emitTransfer,
		ctx:  transferCtx,
	}
	pr.flush()
	var existingMode os.FileMode
	var hasExistingMode bool
	if info, err := client.Stat(remotePath); err == nil {
		if !overwrite {
			return 0, fmt.Errorf("远端已存在 %s", remotePath)
		}
		existingMode = info.Mode().Perm()
		hasExistingMode = true
	}
	src, err := os.Open(localPath)
	if err != nil {
		return 0, fmt.Errorf("打开本地文件失败: %w", err)
	}
	defer src.Close()

	tmp := remoteTempPath(remotePath)
	dst, err := client.Create(tmp)
	if err != nil {
		return 0, fmt.Errorf("创建远端文件失败: %w", err)
	}
	written, err := transferThrough(dst, src, size, pr, func() (transferTarget, error) {
		// 回退单流前丢弃半截文件（Create 会截断），重传从头开始。
		_ = dst.Close()
		f, createErr := client.Create(tmp)
		if createErr != nil {
			_ = client.Remove(tmp)
			return nil, createErr
		}
		dst = f
		return f, nil
	})
	if err != nil {
		_ = dst.Close()
		_ = client.Remove(tmp)
		return written, err
	}
	if err := dst.Close(); err != nil {
		_ = client.Remove(tmp)
		return written, err
	}
	if hasExistingMode {
		_ = client.Chmod(tmp, existingMode)
	}
	if err := atomicReplaceRemoteFile(client, tmp, remotePath, overwrite); err != nil {
		_ = client.Remove(tmp)
		return written, fmt.Errorf("重命名远端临时文件失败: %w", err)
	}
	return written, nil
}

func remoteTempPath(remotePath string) string {
	return remotePath + ".hexshell-" + newID() + ".part"
}

// atomicReplaceRemoteFile replaces dstPath with tmpPath atomically when the
// remote SFTP server supports OpenSSH's posix-rename extension, falling back to
// Remove+Rename only for servers without it.
func atomicReplaceRemoteFile(client *sftp.Client, tmpPath, dstPath string, overwrite bool) error {
	if !overwrite {
		return client.Rename(tmpPath, dstPath)
	}
	if err := client.PosixRename(tmpPath, dstPath); err == nil {
		return nil
	}
	if err := client.Rename(tmpPath, dstPath); err == nil {
		return nil
	}
	_ = client.Remove(dstPath)
	return client.Rename(tmpPath, dstPath)
}

func uploadTree(m *Manager, client *sftp.Client, sessionID, transferID string, transferCtx context.Context, localRoot, remoteRoot string, overwrite bool, rec *model.SyncRecord) error {
	return filepath.WalkDir(localRoot, func(p string, d os.DirEntry, err error) error {
		select {
		case <-transferCtx.Done():
			return errTransferCanceled
		default:
		}
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(localRoot, p)
		if relErr != nil {
			return relErr
		}
		remote := path.Join(remoteRoot, filepath.ToSlash(rel))
		if d.IsDir() {
			return client.MkdirAll(remote)
		}
		info, statErr := d.Info()
		if statErr != nil {
			return statErr
		}
		n, upErr := uploadFile(m, client, sessionID, transferID, transferCtx, p, remote, info.Size(), overwrite)
		rec.Size += n
		return upErr
	})
}

// SFTPReadFile returns up to limit bytes of a remote text file, for preview and
// for the built-in text editor.
func (m *Manager) SFTPReadFile(id, remotePath string, limit int) (string, error) {
	raw, err := m.SFTPReadFileBytes(id, remotePath, limit)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SFTPReadFileBytes reads up to limit bytes of a remote file for text or binary preview.
func (m *Manager) SFTPReadFileBytes(id, remotePath string, limit int) ([]byte, error) {
	client, err := m.sftpFor(id)
	if err != nil {
		return nil, err
	}
	f, err := client.Open(remotePath)
	if err != nil {
		return nil, fmt.Errorf("打开远端文件失败: %w", err)
	}
	defer f.Close()
	if limit <= 0 {
		limit = 2 * 1024 * 1024
	}
	return io.ReadAll(io.LimitReader(f, int64(limit)))
}

const maxRemoteTailChunk = 512 * 1024

// SFTPTailFile reads only bytes added after offset. Passing a negative offset
// returns the newest chunk, which makes opening a large log cheap. A deployed
// service commonly truncates its old log on restart, so that case is reported
// explicitly and the caller can replace instead of append its display.
func (m *Manager) SFTPTailFile(id, remotePath string, offset int64, limit int) (model.RemoteFileTail, error) {
	result := model.RemoteFileTail{}
	client, err := m.sftpFor(id)
	if err != nil {
		return result, err
	}
	f, err := client.Open(remotePath)
	if err != nil {
		return result, fmt.Errorf("打开远端日志失败: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return result, fmt.Errorf("读取远端日志信息失败: %w", err)
	}
	result.Size = info.Size()
	if limit <= 0 {
		limit = 64 * 1024
	}
	if limit > maxRemoteTailChunk {
		limit = maxRemoteTailChunk
	}
	chunkSize := int64(limit)
	start, reset, truncated := remoteTailWindow(result.Size, offset, chunkSize)
	result.Reset = reset
	result.Truncated = truncated

	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return result, fmt.Errorf("定位远端日志失败: %w", err)
	}
	raw, err := io.ReadAll(io.LimitReader(f, chunkSize))
	if err != nil {
		return result, fmt.Errorf("读取远端日志失败: %w", err)
	}
	result.Content = strings.ToValidUTF8(string(raw), "�")
	result.NextOffset = start + int64(len(raw))
	return result, nil
}

func remoteTailWindow(size, offset, limit int64) (start int64, reset, truncated bool) {
	start = offset
	if start < 0 {
		start = 0
		if size > limit {
			start = size - limit
			truncated = true
		}
	} else if start > size {
		// `nohup ... > log` truncates the previous file during a restart.
		reset = true
		start = 0
	}
	if size-start > limit {
		start = size - limit
		truncated = true
	}
	return start, reset, truncated
}

// SFTPWriteFile replaces a remote text file atomically via a temp sibling file
// while preserving the existing file's permission bits. If the parent directory
// is not writable (e.g. a writable config file inside a root-owned directory),
// it falls back to direct in-place writing.
func (m *Manager) SFTPWriteFile(id, remotePath, content string) error {
	client, err := m.sftpFor(id)
	if err != nil {
		return err
	}
	existingInfo, statErr := client.Stat(remotePath)
	tmp := remoteTempPath(remotePath)
	f, err := client.Create(tmp)
	if err != nil {
		if statErr == nil && errors.Is(err, os.ErrPermission) {
			return writeRemoteFileDirect(client, remotePath, []byte(content))
		}
		return fmt.Errorf("创建远端临时文件失败: %w", err)
	}
	if _, err := f.Write([]byte(content)); err != nil {
		_ = f.Close()
		_ = client.Remove(tmp)
		return fmt.Errorf("写入远端文件失败: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = client.Remove(tmp)
		return fmt.Errorf("关闭远端临时文件失败: %w", err)
	}
	if statErr == nil && existingInfo != nil {
		_ = client.Chmod(tmp, existingInfo.Mode().Perm())
	}
	if err := atomicReplaceRemoteFile(client, tmp, remotePath, true); err != nil {
		_ = client.Remove(tmp)
		return fmt.Errorf("替换远端文件失败: %w", err)
	}
	return nil
}

func writeRemoteFileDirect(client *sftp.Client, remotePath string, data []byte) error {
	f, err := client.OpenFile(remotePath, os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("写入远端文件失败: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("写入远端文件失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("保存远端文件失败: %w", err)
	}
	return nil
}
