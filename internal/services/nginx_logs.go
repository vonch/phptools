package services

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"phptools/internal/model"
)

func (m *Manager) prepareNginxLogs(i model.Instance) error {
	if err := os.MkdirAll(filepath.Join(m.root, "logs"), 0700); err != nil {
		return errors.New("无法创建站点日志目录")
	}
	if i.LogPath != "" {
		if err := os.MkdirAll(filepath.Dir(i.LogPath), 0700); err != nil {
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

func ensureWritableLogFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" || path == "off" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法准备日志目录")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return errors.New("无法访问日志目录")
	}
	if !info.IsDir() {
		return errors.New("日志目录路径被文件占用，请删除后重试")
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
		f, err = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	}
	if err != nil {
		if accessDenied(err) {
			return fmt.Errorf("无法写入站点日志 %s：拒绝访问。请检查环境目录下 logs 的权限，或去掉该文件的只读属性后重试", filepath.Base(path))
		}
		return fmt.Errorf("无法写入站点日志 %s", filepath.Base(path))
	}
	return f.Close()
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
			return "Nginx 无法写入日志文件（拒绝访问）。请检查环境目录下 logs 的权限，或去掉日志文件的只读属性后重试。"
		}
		return "Nginx 配置校验失败：拒绝访问。请检查环境目录权限后重试。"
	}
	return ""
}
