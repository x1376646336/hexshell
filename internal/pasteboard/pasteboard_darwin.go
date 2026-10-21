//go:build darwin

// Package pasteboard 读取 macOS 剪贴板里的本地文件。
//
// WKWebView 不会把 Finder 复制的文件路径交给 JavaScript（粘贴事件里通常只剩
// 文件名文本），所以「粘贴上传」的文件清单由 Go 侧直接读 NSPasteboard 得到，
// 前端只负责触发与上传。
package pasteboard

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit -framework Foundation

#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

// hexshellPasteboard 按名字取剪贴板；空名字表示系统通用剪贴板。
// 测试用命名剪贴板，不去打扰用户剪贴板里的内容。
static NSPasteboard *hexshellPasteboard(const char *name) {
	if (name == NULL || name[0] == '\0') {
		return [NSPasteboard generalPasteboard];
	}
	return [NSPasteboard pasteboardWithName:[NSString stringWithUTF8String:name]];
}

// hexshellPasteboardPaths 返回剪贴板里的本地文件路径（换行分隔）。
// 只认 file URL：粘贴文本永远不会被当成文件路径。
// 没有文件但有位图（截图、「复制图片」）时，先落成临时 .png 再返回其路径。
// 返回值用 hexshellStringFree 释放。
char *hexshellPasteboardPaths(const char *name) {
	@autoreleasepool {
		NSPasteboard *pb = hexshellPasteboard(name);
		NSMutableArray<NSString *> *paths = [NSMutableArray array];

		NSArray *classes = @[[NSURL class]];
		NSDictionary *options = @{NSPasteboardURLReadingFileURLsOnlyKey: @YES};
		for (NSURL *url in [pb readObjectsForClasses:classes options:options]) {
			NSString *path = url.path;
			if (path.length > 0) {
				[paths addObject:path];
			}
		}

		if (paths.count == 0) {
			NSData *png = [pb dataForType:NSPasteboardTypePNG];
			if (png == nil) {
				NSData *tiff = [pb dataForType:NSPasteboardTypeTIFF];
				if (tiff != nil) {
					NSBitmapImageRep *rep = [NSBitmapImageRep imageRepWithData:tiff];
					png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
				}
			}
			if (png.length > 0) {
				NSString *fileName = [NSString stringWithFormat:@"hexshell-paste-%llu.png",
					(unsigned long long)([NSDate date].timeIntervalSince1970 * 1000.0)];
				NSString *tmp = [NSTemporaryDirectory() stringByAppendingPathComponent:fileName];
				if ([png writeToFile:tmp atomically:YES]) {
					[paths addObject:tmp];
				}
			}
		}

		return strdup([[paths componentsJoinedByString:@"\n"] UTF8String]);
	}
}

// hexshellPasteboardSetFiles 把本地文件写成 file URL 放进剪贴板（测试用）。
// 成功返回 1。
int hexshellPasteboardSetFiles(const char *name, const char *paths) {
	@autoreleasepool {
		NSPasteboard *pb = hexshellPasteboard(name);
		[pb clearContents];
		NSMutableArray<NSURL *> *urls = [NSMutableArray array];
		for (NSString *line in [[NSString stringWithUTF8String:paths] componentsSeparatedByString:@"\n"]) {
			if (line.length == 0) {
				continue;
			}
			[urls addObject:[NSURL fileURLWithPath:line]];
		}
		return [pb writeObjects:urls] ? 1 : 0;
	}
}

// hexshellPasteboardSetPNG 把一段 PNG 数据放进剪贴板（测试用）。成功返回 1。
int hexshellPasteboardSetPNG(const char *name, const char *bytes, int len) {
	@autoreleasepool {
		NSPasteboard *pb = hexshellPasteboard(name);
		[pb clearContents];
		[pb declareTypes:@[NSPasteboardTypePNG] owner:nil];
		NSData *data = [NSData dataWithBytes:bytes length:(NSUInteger)len];
		return [pb setData:data forType:NSPasteboardTypePNG] ? 1 : 0;
	}
}

void hexshellStringFree(char *s) {
	free(s);
}
*/
import "C"

import (
	"errors"
	"strings"
	"unsafe"
)

// Files 返回通用剪贴板里可供上传的本地文件路径（Finder 复制的文件/文件夹、
// 截图落成的临时图片）；剪贴板里没有文件时返回空列表。
func Files() ([]string, error) {
	return filesFrom("")
}

// filesFrom 从指定剪贴板读取；name 为空表示系统通用剪贴板。
func filesFrom(name string) ([]string, error) {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	raw := C.hexshellPasteboardPaths(cName)
	if raw == nil {
		return nil, nil
	}
	defer C.hexshellStringFree(raw)
	var out []string
	for _, line := range strings.Split(C.GoString(raw), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}

func setFiles(name string, paths []string) error {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	cPaths := C.CString(strings.Join(paths, "\n"))
	defer C.free(unsafe.Pointer(cPaths))
	if C.hexshellPasteboardSetFiles(cName, cPaths) == 0 {
		return errors.New("写入剪贴板失败")
	}
	return nil
}

func setPNG(name string, data []byte) error {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	if len(data) == 0 {
		return errors.New("图片数据为空")
	}
	buf := C.CBytes(data)
	defer C.free(buf)
	if C.hexshellPasteboardSetPNG(cName, (*C.char)(buf), C.int(len(data))) == 0 {
		return errors.New("写入剪贴板失败")
	}
	return nil
}
