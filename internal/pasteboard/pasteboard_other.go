//go:build !darwin

// Package pasteboard 读取系统剪贴板里的本地文件。
package pasteboard

// Files 在非 macOS 平台没有剪贴板文件支持，恒返回空。
func Files() ([]string, error) {
	return nil, nil
}
