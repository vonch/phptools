package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"phptools/internal/model"
)

var nginxDeniedLogPattern = regexp.MustCompile(`(?i)CreateFile\(\)\s+"([^"]+\.log)"\s+failed\s+\(5:`)

func (m *Manager) prepareNginxLogs(i model.Instance) error {
	if err := ensureLogsDirectory(filepath.Join(m.root, "logs")); err != nil {
		return err
	}
	if i.LogPath != "" {
		if err := ensureLogsDirectory(filepath.Dir(i.LogPath)); err != nil {
			return errors.New("无法创建 Nginx 实例日志目录")
		}
		if err := ensureWritableLogFile(i.LogPath); err != nil {
			return err
		}
	}
	var paths []string
	err := m.inspectNginxConfig(i, func(d nginxDirective) error {
		if len(d.args) < 2 {
			return nil
		}
		key, path := d.args[0], d.args[1]
		if key != "access_log" && key != "error_log" {
			return nil
		}
		if key == "access_log" && path == "off" {
			return nil
		}
		paths = append(paths, filepath.FromSlash(path))
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := ensureWritableLogFile(path); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) testNginxConfig(ctx context.Context, exe string, i model.Instance) error {
	args := nginxArgs(i, "-t")
	output, err := collectCommandOutput(ctx, exe, args)
	if err == nil {
		return nil
	}
	if missingRuntimeLibrary(err) {
		return fmt.Errorf("%s 无法启动：系统缺少 Visual C++ 运行库。安装文件已保留。请到设置中的运行依赖，安装 Visual C++ v14 x64 后重新启动该实例", filepath.Base(exe))
	}
	if path := nginxDeniedLogPath(output); path != "" {
		_ = recoverDeniedLogFile(path)
		if sibling := logSiblingPath(path); sibling != "" {
			_ = recoverDeniedLogFile(sibling)
		}
		_ = ensureLogsDirectory(filepath.Dir(path))
		_ = m.prepareNginxLogs(i)
		output, err = collectCommandOutput(ctx, exe, args)
		if err == nil {
			return nil
		}
	}
	if msg := describeCommandFailure(exe, output); msg != "" {
		return errors.New(msg)
	}
	trimmed := strings.TrimSpace(output)
	if len(trimmed) > 2000 {
		trimmed = trimmed[:2000]
	}
	return fmt.Errorf("%s 执行失败：%w %s", filepath.Base(exe), err, trimmed)
}

func ensureLogsDirectory(dir string) error {
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		if remErr := os.Remove(dir); remErr != nil {
			return errors.New("日志目录路径被文件占用，无法自动重建")
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法访问日志目录")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建站点日志目录")
	}
	_ = repairLogAccess(dir, true)
	probe := filepath.Join(dir, ".phptools-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0600); err != nil {
		bak := dir + ".bak-" + time.Now().Format("20060102150405")
		if renameErr := os.Rename(dir, bak); renameErr != nil {
			return errors.New("无法写入站点日志目录，自动修复失败")
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			_ = os.Rename(bak, dir)
			return errors.New("无法重建站点日志目录")
		}
		_ = repairLogAccess(dir, true)
		if err := os.WriteFile(probe, []byte("ok"), 0600); err != nil {
			return errors.New("无法写入站点日志目录，自动修复失败")
		}
	}
	_ = os.Remove(probe)
	return nil
}

func ensureWritableLogFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" || path == "off" {
		return nil
	}
	if err := ensureLogsDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("日志路径 %s 不能是链接", filepath.Base(path))
		}
		if info.IsDir() {
			return fmt.Errorf("日志路径 %s 是目录，无法写入", filepath.Base(path))
		}
		if info.Mode().Perm()&0200 == 0 {
			_ = os.Chmod(path, 0600)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("无法检查日志文件 %s", filepath.Base(path))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		_ = os.Chmod(path, 0600)
		_ = repairLogAccess(path, false)
		f, err = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	}
	if err != nil {
		if recoverErr := recoverDeniedLogFile(path); recoverErr == nil {
			f, err = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
		}
	}
	if err != nil {
		if accessDenied(err) {
			return fmt.Errorf("无法写入站点日志 %s：自动修复后仍拒绝访问", filepath.Base(path))
		}
		return fmt.Errorf("无法写入站点日志 %s", filepath.Base(path))
	}
	return f.Close()
}

func recoverDeniedLogFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" || path == "off" {
		return nil
	}
	dir := filepath.Dir(path)
	_ = ensureLogsDirectory(dir)
	_ = os.Chmod(path, 0600)
	_ = repairLogAccess(path, false)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		bak := path + ".denied-" + time.Now().Format("150405")
		_ = os.Remove(bak)
		if renameErr := os.Rename(path, bak); renameErr != nil {
			return err
		}
	}
	_ = repairLogAccess(dir, true)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	_ = repairLogAccess(path, false)
	return f.Close()
}

func nginxDeniedLogPath(output string) string {
	match := nginxDeniedLogPattern.FindStringSubmatch(output)
	if len(match) < 2 {
		return ""
	}
	return filepath.FromSlash(match[1])
}

func logSiblingPath(path string) string {
	base := filepath.Base(path)
	dir := filepath.Dir(path)
	switch {
	case strings.HasSuffix(base, "-access.log"):
		return filepath.Join(dir, strings.TrimSuffix(base, "-access.log")+"-error.log")
	case strings.HasSuffix(base, "-error.log"):
		return filepath.Join(dir, strings.TrimSuffix(base, "-error.log")+"-access.log")
	default:
		return ""
	}
}

func accessDenied(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "access is denied") || strings.Contains(text, "permission denied")
}

func describeCommandFailure(name string, output string) string {
	lower := strings.ToLower(output)
	base := strings.ToLower(filepath.Base(name))
	if base != "nginx.exe" && base != "nginx" {
		return ""
	}
	if strings.Contains(lower, "access is denied") || strings.Contains(lower, "permission denied") {
		if strings.Contains(lower, ".log") || strings.Contains(lower, "createfile") || strings.Contains(lower, "open()") {
			return "Nginx 无法写入日志文件。已自动尝试修复，仍然失败。请确认环境目录下的 logs 未被安全软件锁定。"
		}
		return "Nginx 配置校验失败：拒绝访问。已自动尝试修复，仍然失败。"
	}
	return ""
}
