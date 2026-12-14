package sshx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/pkg/sftp"
	"hexshell/internal/model"
)

// SFTPCopy copies a remote file or directory between two already-open SSH
// sessions. Data is streamed through the local process; no temporary local
// file is created and the destination never receives source credentials.
func (m *Manager) SFTPCopy(sourceID, destinationID, sourcePath, destinationDir string, overwrite bool) (model.SyncRecord, error) {
	if strings.TrimSpace(sourceID) == "" || strings.TrimSpace(destinationID) == "" {
		return model.SyncRecord{}, errors.New("源服务器和目标服务器不能为空")
	}
	if sourceID == destinationID {
		return model.SyncRecord{}, errors.New("源服务器和目标服务器不能相同")
	}
	src, err := m.sftpFor(sourceID)
	if err != nil {
		return model.SyncRecord{}, err
	}
	dst, err := m.sftpFor(destinationID)
	if err != nil {
		return model.SyncRecord{}, err
	}
	if strings.TrimSpace(sourcePath) == "" {
		return model.SyncRecord{}, errors.New("源文件为空")
	}
	if strings.TrimSpace(destinationDir) == "" {
		destinationDir = "."
	}
	info, err := src.Stat(sourcePath)
	if err != nil {
		return model.SyncRecord{}, fmt.Errorf("读取源路径失败: %w", err)
	}
	if err := dst.MkdirAll(destinationDir); err != nil {
		return model.SyncRecord{}, fmt.Errorf("创建目标目录失败: %w", err)
	}

	rec := model.SyncRecord{Name: path.Base(sourcePath), Direction: "copy", SrcPath: sourcePath, DstPath: path.Join(destinationDir, path.Base(sourcePath))}
	transferID, transferCtx := m.startTransfer(sourceID)
	defer m.finishTransfer(transferID)
	if info.IsDir() {
		target := path.Join(destinationDir, path.Base(sourcePath))
		rec.DstPath = target
		if err := copyRemoteTree(m, src, dst, sourceID, destinationID, transferID, transferCtx, sourcePath, target, overwrite, &rec); err != nil {
			rec.Error = err.Error()
			m.emitTransfer(model.TransferProgress{ID: transferID, SessionID: sourceID, Name: rec.Name, Direction: "copy", Error: err.Error(), SrcPath: sourcePath, DstPath: target, Current: rec.Size, Total: rec.Size})
			return rec, err
		}
		m.emitTransfer(model.TransferProgress{ID: transferID, SessionID: sourceID, Name: rec.Name, Direction: "copy", Done: true, SrcPath: sourcePath, DstPath: target, Current: rec.Size, Total: rec.Size})
		return rec, nil
	}
	target := path.Join(destinationDir, path.Base(sourcePath))
	rec.DstPath = target
	written, err := copyRemoteFile(m, src, dst, sourceID, destinationID, transferID, transferCtx, sourcePath, target, info.Size(), overwrite)
	rec.Size = written
	if err != nil {
		rec.Error = err.Error()
		m.emitTransfer(model.TransferProgress{ID: transferID, SessionID: sourceID, Name: rec.Name, Direction: "copy", Error: err.Error(), SrcPath: sourcePath, DstPath: target, Current: written, Total: info.Size()})
		return rec, err
	}
	m.emitTransfer(model.TransferProgress{ID: transferID, SessionID: sourceID, Name: rec.Name, Direction: "copy", Done: true, SrcPath: sourcePath, DstPath: target, Current: written, Total: written})
	return rec, nil
}

func copyRemoteFile(m *Manager, src, dst *sftp.Client, sourceID, destinationID, transferID string, ctx context.Context, sourcePath, destinationPath string, size int64, overwrite bool) (int64, error) {
	pr := &transferProgress{meta: model.TransferProgress{ID: transferID, SessionID: sourceID, Name: path.Base(sourcePath), Direction: "copy", SrcPath: sourcePath, DstPath: destinationPath, Total: size}, emit: m.emitTransfer, ctx: ctx}
	pr.flush()
	var existingMode os.FileMode
	var hasExistingMode bool
	if info, err := dst.Stat(destinationPath); err == nil {
		if !overwrite {
			return 0, fmt.Errorf("目标已存在 %s", destinationPath)
		}
		existingMode = info.Mode().Perm()
		hasExistingMode = true
	}
	in, err := src.Open(sourcePath)
	if err != nil {
		return 0, fmt.Errorf("打开源文件失败: %w", err)
	}
	defer in.Close()
	tmp := remoteTempPath(destinationPath)
	out, err := dst.Create(tmp)
	if err != nil {
		return 0, fmt.Errorf("创建目标文件失败: %w", err)
	}
	written, err := transferThrough(out, in, size, pr, func() (transferTarget, error) {
		_ = out.Close()
		f, e := dst.Create(tmp)
		if e != nil {
			_ = dst.Remove(tmp)
			return nil, e
		}
		out = f
		return f, nil
	})
	if err != nil {
		_ = out.Close()
		_ = dst.Remove(tmp)
		return written, err
	}
	if err := out.Close(); err != nil {
		_ = dst.Remove(tmp)
		return written, err
	}
	if hasExistingMode {
		_ = dst.Chmod(tmp, existingMode)
	}
	if err := atomicReplaceRemoteFile(dst, tmp, destinationPath, overwrite); err != nil {
		_ = dst.Remove(tmp)
		return written, fmt.Errorf("重命名目标临时文件失败: %w", err)
	}
	return written, nil
}

func copyRemoteTree(m *Manager, src, dst *sftp.Client, sourceID, destinationID, transferID string, ctx context.Context, sourceRoot, destinationRoot string, overwrite bool, rec *model.SyncRecord) error {
	if err := dst.MkdirAll(destinationRoot); err != nil {
		return err
	}
	walker := src.Walk(sourceRoot)
	for walker.Step() {
		select {
		case <-ctx.Done():
			return errTransferCanceled
		default:
		}
		if err := walker.Err(); err != nil {
			return fmt.Errorf("遍历源目录失败: %w", err)
		}
		rel := strings.TrimPrefix(walker.Path(), strings.TrimSuffix(sourceRoot, "/")+"/")
		if rel == walker.Path() {
			rel = "."
		}
		target := path.Join(destinationRoot, rel)
		if walker.Stat().IsDir() {
			if err := dst.MkdirAll(target); err != nil {
				return err
			}
			continue
		}
		n, err := copyRemoteFile(m, src, dst, sourceID, destinationID, transferID, ctx, walker.Path(), target, walker.Stat().Size(), overwrite)
		rec.Size += n
		if err != nil {
			return err
		}
	}
	return nil
}
