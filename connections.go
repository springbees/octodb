package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

// SavedConnection 一条已保存的连接配置(不含密码——密码存 OS keyring)。
// Name 是主键,同时作为 keyring 的 account。
type SavedConnection struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"` // "postgresql"
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	SSLMode  string `json:"sslMode"`
}

// keyringService keyring 的 service 标识;account 用连接 Name。
const keyringService = "octodb"

// ConnectionStore 管理连接配置(JSON 文件)+ 密码(OS keyring)。
type ConnectionStore struct{}

// connectionsFile 返回配置文件路径,目录不存在则创建(0700)。
// 默认 ~/.octodb/connections.json;可用 OCTODB_HOME 覆盖目录(测试隔离用)。
func connectionsFile() (string, error) {
	base := os.Getenv("OCTODB_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".octodb")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(base, "connections.json"), nil
}

// Load 读取所有已保存连接(不含密码)。文件不存在视为空列表(首次运行)。
func (ConnectionStore) Load() ([]SavedConnection, error) {
	path, err := connectionsFile()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []SavedConnection{}, nil
	}
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Connections []SavedConnection `json:"connections"`
	}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return nil, fmt.Errorf("解析连接配置失败: %w", err)
	}
	return wrapper.Connections, nil
}

// saveAll 覆写整个配置文件(0600,仅属主可读写)。
func (ConnectionStore) saveAll(conns []SavedConnection) error {
	path, err := connectionsFile()
	if err != nil {
		return err
	}
	wrapper := struct {
		Connections []SavedConnection `json:"connections"`
	}{Connections: conns}
	data, err := json.MarshalIndent(wrapper, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Save 保存或更新一条连接(按 Name 去重),密码单独存 keyring。
// password 为空时不写 keyring(允许保存无密码连接)。
func (s ConnectionStore) Save(c SavedConnection, password string) error {
	conns, err := s.Load()
	if err != nil {
		return err
	}
	updated := false
	for i := range conns {
		if conns[i].Name == c.Name {
			conns[i] = c
			updated = true
			break
		}
	}
	if !updated {
		conns = append(conns, c)
	}
	if err := s.saveAll(conns); err != nil {
		return err
	}
	if password != "" {
		if err := keyring.Set(keyringService, c.Name, password); err != nil {
			return fmt.Errorf("保存密码到 keyring 失败: %w", err)
		}
	}
	return nil
}

// Delete 删除一条连接配置及其 keyring 密码。keyring 不存在视为成功。
func (s ConnectionStore) Delete(name string) error {
	conns, err := s.Load()
	if err != nil {
		return err
	}
	filtered := make([]SavedConnection, 0, len(conns))
	for _, c := range conns {
		if c.Name != name {
			filtered = append(filtered, c)
		}
	}
	if err := s.saveAll(filtered); err != nil {
		return err
	}
	_ = keyring.Delete(keyringService, name) // 不存在不算错
	return nil
}

// Password 从 keyring 取某连接的密码。
func (ConnectionStore) Password(name string) (string, error) {
	pw, err := keyring.Get(keyringService, name)
	if err != nil {
		return "", fmt.Errorf("从 keyring 取密码失败: %w", err)
	}
	return pw, nil
}
