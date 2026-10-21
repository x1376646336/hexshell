//go:build darwin

package pasteboard

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freshPasteboard 返回一个本次运行专属的命名剪贴板，
// 避免测试读写用户的真实剪贴板。
func freshPasteboard(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("hexshell-test-%d", time.Now().UnixNano())
}

// Finder 复制的文件以 file URL 在剪贴板上，必须被原样还原成路径。
func TestFilesFromNamedPasteboard(t *testing.T) {
	name := freshPasteboard(t)
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "hello.txt"),
		filepath.Join(dir, "含空格 与中文.txt"),
	}
	for _, p := range paths {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := setFiles(name, paths); err != nil {
		t.Fatalf("setFiles: %v", err)
	}

	got, err := filesFrom(name)
	if err != nil {
		t.Fatalf("filesFrom: %v", err)
	}
	if len(got) != len(paths) {
		t.Fatalf("读到 %d 个路径，应为 %d：%v", len(got), len(paths), got)
	}
	for i := range paths {
		if got[i] != paths[i] {
			t.Fatalf("路径 %d = %q，应为 %q", i, got[i], paths[i])
		}
	}
}

// 截图等纯位图没有对应文件：应落成临时 .png 再交给上传。
func TestImagePasteBecomesTempFile(t *testing.T) {
	name := freshPasteboard(t)
	// 真实 PNG 头部 + 任意负载；写入与读回都是同一段数据。
	payload := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3, 4}
	if err := setPNG(name, payload); err != nil {
		t.Fatalf("setPNG: %v", err)
	}

	got, err := filesFrom(name)
	if err != nil {
		t.Fatalf("filesFrom: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("截图应落成 1 个临时文件，实际 %v", got)
	}
	if !strings.HasSuffix(got[0], ".png") {
		t.Fatalf("临时文件应为 .png：%q", got[0])
	}
	content, err := os.ReadFile(got[0])
	if err != nil {
		t.Fatalf("read temp image: %v", err)
	}
	if !bytes.Equal(content, payload) {
		t.Fatal("临时图片内容与剪贴板数据不一致")
	}
	t.Cleanup(func() { _ = os.Remove(got[0]) })
}

// 剪贴板里没有文件时必须安静地返回空：粘贴文本永远不会触发上传。
func TestEmptyPasteboardHasNoFiles(t *testing.T) {
	got, err := filesFrom(freshPasteboard(t))
	if err != nil {
		t.Fatalf("filesFrom: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("空剪贴板应返回空列表，实际 %v", got)
	}
}
