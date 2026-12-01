package services

import (
	"os"
	"path/filepath"
	"testing"

	"phptools/internal/model"
)

func TestUpdateConfiguredPortRewritesOnlyTheExactPort(t *testing.T) {
	dir := t.TempDir()
	mysqlPath := filepath.Join(dir, "my.ini")
	if err := os.WriteFile(mysqlPath, []byte("[mysqld]\r\nport=3306\r\nport=33060\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := updateConfiguredPort(model.Instance{Kind: "mysql", Port: 3306, ConfigPath: mysqlPath}, 3310); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(mysqlPath)
	if err != nil || string(got) != "[mysqld]\r\nport=3310\r\nport=33060\r\n" {
		t.Fatalf("%q %v", got, err)
	}

	nginxPath := filepath.Join(dir, "nginx.conf")
	if err := os.WriteFile(nginxPath, []byte("listen 127.0.0.1:80;\nlisten 127.0.0.1:8080;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := updateConfiguredPort(model.Instance{Kind: "nginx", Port: 80, ConfigPath: nginxPath}, 81); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(nginxPath)
	if err != nil || string(got) != "listen 127.0.0.1:81;\nlisten 127.0.0.1:8080;\n" {
		t.Fatalf("%q %v", got, err)
	}
	if err := updateConfiguredPort(model.Instance{Kind: "php", Port: 9105, ConfigPath: filepath.Join(dir, "missing.ini")}, 9106); err != nil {
		t.Fatal(err)
	}
}
