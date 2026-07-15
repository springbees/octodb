package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// App 是 Wails 绑定到前端的根对象。
// 持有 wails ctx、驱动注册表、当前活跃连接、连接配置存储。
type App struct {
	mu      sync.Mutex         // 保护 active:单连接同一时刻只允许一个查询,避免 pgx 并发 "conn busy"
	ctx     context.Context
	drivers map[string]Driver  // 驱动注册表:"postgresql" → pgDriver{}
	active  Connection         // 当前活跃连接(单;路线甲:一次激活一个)
	store   ConnectionStore    // 连接配置(JSON)+ 密码(keyring)
}

// NewApp 创建 App 并注册所有驱动。新增数据库支持时在此注册其 Driver。
func NewApp() *App {
	return &App{
		drivers: map[string]Driver{
			"postgresql": pgDriver{},
		},
		store: ConnectionStore{},
	}
}

// startup 是 Wails 启动回调,保存运行时 ctx。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// Connect 按完整配置(含密码)直接连接,设为活跃。用于"手动填表单连接"。
func (a *App) Connect(cfg ConnConfig) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.connectLocked(cfg)
}

// connectLocked 连接逻辑(调用方已持锁,避免 Connect/ConnectByName 重入死锁)。
func (a *App) connectLocked(cfg ConnConfig) error {
	d, ok := a.drivers["postgresql"]
	if !ok {
		return errors.New("未找到 postgresql 驱动")
	}
	conn, err := d.Connect(a.ctx, cfg)
	if err != nil {
		return err
	}
	// 单连接阶段:新连接覆盖旧的,先关掉避免泄漏
	if a.active != nil {
		_ = a.active.Close(a.ctx)
	}
	a.active = conn
	return nil
}

// ConnectByName 按已保存的连接名连接:取配置 + keyring 密码,再连接。
func (a *App) ConnectByName(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	conns, err := a.store.Load()
	if err != nil {
		return err
	}
	var saved *SavedConnection
	for i := range conns {
		if conns[i].Name == name {
			saved = &conns[i]
			break
		}
	}
	if saved == nil {
		return fmt.Errorf("未找到连接 %q", name)
	}
	pw, err := a.store.Password(name)
	if err != nil {
		return err
	}
	return a.connectLocked(ConnConfig{
		Host:     saved.Host,
		Port:     saved.Port,
		Database: saved.Database,
		User:     saved.User,
		Password: pw,
		SSLMode:  saved.SSLMode,
	})
}

// ListConnections 返回所有已保存连接(不含密码),供前端渲染连接列表。
func (a *App) ListConnections() ([]SavedConnection, error) {
	return a.store.Load()
}

// SaveConnection 保存或更新一条连接:配置入 JSON,密码入 keyring。
func (a *App) SaveConnection(name string, cfg ConnConfig) error {
	if name == "" {
		return errors.New("连接名不能为空")
	}
	return a.store.Save(SavedConnection{
		Name:     name,
		Driver:   "postgresql",
		Host:     cfg.Host,
		Port:     cfg.Port,
		Database: cfg.Database,
		User:     cfg.User,
		SSLMode:  cfg.SSLMode,
	}, cfg.Password)
}

// DeleteConnection 删除一条已保存连接(配置 + keyring 密码)。
func (a *App) DeleteConnection(name string) error {
	return a.store.Delete(name)
}

// Disconnect 关闭当前活跃连接(不删除配置)。无活跃连接时安全无操作。
func (a *App) Disconnect() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active != nil {
		_ = a.active.Close(a.ctx)
		a.active = nil
	}
	return nil
}

// 以下查询方法都在当前活跃连接上执行。
// 单连接模型:同一时刻只允许一个查询,用 a.mu 串行化,避免 pgx 并发 "conn busy"
// (也兜底前端快速连点两张表等并发场景)。

// RunQuery 在当前活跃连接上执行 SQL。未连接则报错。
func (a *App) RunQuery(sqlText string) (QueryResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return QueryResult{}, errors.New("尚未连接,请先 Connect")
	}
	return a.active.RunQuery(a.ctx, sqlText)
}

// ListSchemas 列出当前连接的用户 schema。
func (a *App) ListSchemas() ([]Schema, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return nil, errors.New("尚未连接,请先 Connect")
	}
	return a.active.ListSchemas(a.ctx)
}

// ListTables 列出某 schema 下的表/视图。
func (a *App) ListTables(schema string) ([]Table, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return nil, errors.New("尚未连接,请先 Connect")
	}
	return a.active.ListTables(a.ctx, schema)
}

// DescribeTable 列出某表的列。
func (a *App) DescribeTable(schema, table string) ([]Column, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return nil, errors.New("尚未连接,请先 Connect")
	}
	return a.active.DescribeTable(a.ctx, schema, table)
}

// TableData 分页查看某表数据(offset 从 0 起)。
func (a *App) TableData(schema, table string, offset, limit int) (QueryResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return QueryResult{}, errors.New("尚未连接,请先 Connect")
	}
	return a.active.TableData(a.ctx, schema, table, offset, limit)
}

// Greet Wails 模板遗留 demo,保留以免破坏现有绑定。
func (a *App) Greet(name string) string {
	return fmt.Sprintf("Hello %s, It's show time!", name)
}
