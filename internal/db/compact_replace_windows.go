package db

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func replaceCompactedSQLite(source, target string) (bool, error) {
	from, err := sqliteWindowsPath(source)
	if err != nil {
		return false, fmt.Errorf("prepare compact copy path: %w", err)
	}
	to, err := sqliteWindowsPath(target)
	if err != nil {
		return false, fmt.Errorf("prepare database path: %w", err)
	}
	// Windows 不支持以只读目录句柄 FlushFileBuffers。
	// 副本已 Sync；同卷替换使用 WRITE_THROUGH，等待移动落盘后再返回。
	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return false, fmt.Errorf("replace database file: %w", err)
	}
	return true, nil
}

func sqliteWindowsPath(path string) (*uint16, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// 保留 Go 文件操作支持的长路径和 UNC 路径。
	if !strings.HasPrefix(abs, `\\?\`) && !strings.HasPrefix(abs, `\\.\`) {
		if strings.HasPrefix(abs, `\\`) {
			abs = `\\?\UNC\` + abs[2:]
		} else {
			abs = `\\?\` + abs
		}
	}
	return windows.UTF16PtrFromString(abs)
}
