package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureWritableLogFileCreatesAndClearsReadOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	path := filepath.Join(dir, "site-access.log")
	if err := ensureWritableLogFile(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("keep\n"), 0400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	if err := ensureWritableLogFile(path); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("more\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

func TestEnsureWritableLogFileRejectsDirectoryPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs", "bad-access.log")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	err := ensureWritableLogFile(dir)
	if err == nil || !strings.Contains(err.Error(), "是目录") {
		t.Fatalf("got %v", err)
	}
}

func TestDescribeCommandFailureHidesNginxAccessDeniedEnglish(t *testing.T) {
	output := `nginx: the configuration file D:/PHPTools/instances/x/conf/nginx.conf syntax is ok
nginx: [emerg] CreateFile() "D:/PHPTools/logs/2PII5MUSSIQQF5COPXF2JDKZC7-access.log" failed (5: Access is denied)
nginx: configuration file D:/PHPTools/instances/x/conf/nginx.conf test failed`
	msg := describeCommandFailure("nginx.exe", output)
	if msg == "" || strings.Contains(msg, "CreateFile") || strings.Contains(strings.ToLower(msg), "access is denied") {
		t.Fatalf("%q", msg)
	}
	if !strings.Contains(msg, "拒绝访问") {
		t.Fatalf("%q", msg)
	}
}
