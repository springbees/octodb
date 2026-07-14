package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestConnectionStoreCRUD 验证连接配置的 JSON 存取、去重更新、删除、文件权限。
// 用 OCTODB_HOME 隔离到临时目录,不碰真实 ~/.octodb;password="" 跳过 keyring。
func TestConnectionStoreCRUD(t *testing.T) {
	t.Setenv("OCTODB_HOME", t.TempDir())
	s := ConnectionStore{}

	// 初始应为空
	conns, err := s.Load()
	if err != nil || len(conns) != 0 {
		t.Fatalf("初始应为空, got %v (err %v)", conns, err)
	}

	// Save 一条(无密码,跳过 keyring)
	if err := s.Save(SavedConnection{Name: "ci", Host: "h", Port: 5432, User: "u", Database: "d"}, ""); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	conns, _ = s.Load()
	if len(conns) != 1 || conns[0].Name != "ci" || conns[0].Host != "h" {
		t.Fatalf("期望 1 条 ci/h, got %v", conns)
	}

	// 同名 Save = 更新(非新增)
	if err := s.Save(SavedConnection{Name: "ci", Host: "h2", Port: 5432}, ""); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	conns, _ = s.Load()
	if len(conns) != 1 || conns[0].Host != "h2" {
		t.Fatalf("期望更新为 h2 且仍 1 条, got %v", conns)
	}

	// Delete
	if err := s.Delete("ci"); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	conns, _ = s.Load()
	if len(conns) != 0 {
		t.Fatalf("删除后应为空, got %v", conns)
	}

	// 文件权限应为 0600
	path := filepath.Join(os.Getenv("OCTODB_HOME"), "connections.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat 失败: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("文件权限期望 0600, got %v", info.Mode().Perm())
	}
}
