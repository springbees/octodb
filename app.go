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

	// 查询取消:RunQuery 派生可取消 ctx 并存其 cancel;CancelQuery 调用以终止长查询。
	// 用单独 queryMu 保护(不走 a.mu),否则 CancelQuery 会被正持有 a.mu 的长查询阻塞而死锁。
	queryMu     sync.Mutex
	queryCancel context.CancelFunc
}

// NewApp 创建 App 并注册所有驱动。新增数据库支持时在此注册其 Driver。
func NewApp() *App {
	return &App{
		drivers: map[string]Driver{
			"postgresql": pgDriver{},
			"mysql":      mysqlDriver{},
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
// 按 cfg.Driver 路由到对应驱动;driver 为空兜底 postgresql(向后兼容)。
func (a *App) connectLocked(cfg ConnConfig) error {
	driver := cfg.Driver
	if driver == "" {
		driver = "postgresql" // 向后兼容:旧前端/旧配置不含 driver 字段
	}
	d, ok := a.drivers[driver]
	if !ok {
		return fmt.Errorf("未找到驱动 %q", driver)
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
		Driver:   saved.Driver,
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
// driver 取 cfg.Driver,空则兜底 postgresql(向后兼容)。
func (a *App) SaveConnection(name string, cfg ConnConfig) error {
	if name == "" {
		return errors.New("连接名不能为空")
	}
	driver := cfg.Driver
	if driver == "" {
		driver = "postgresql"
	}
	return a.store.Save(SavedConnection{
		Name:     name,
		Driver:   driver,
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
// 先取消正在跑的查询:否则 a.mu 被该查询持有,这里 Lock 会一直阻塞到查询结束。
func (a *App) Disconnect() error {
	a.CancelQuery()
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
// 用可取消的派生 ctx:CancelQuery 可中断长查询,避免大数据查询卡死整个应用
// (前端 await 转圈 + 后端 a.mu 被占,其它操作全阻塞)。
func (a *App) RunQuery(sqlText string) (QueryResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return QueryResult{}, errors.New("尚未连接,请先 Connect")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.setQueryCancel(cancel)
	defer a.clearQueryCancel()
	res, err := a.active.RunQuery(ctx, sqlText)
	if ctx.Err() == context.Canceled {
		// 用户主动终止:返回友好提示,而非底层 "context canceled"
		return QueryResult{}, errors.New("查询已取消")
	}
	return res, err
}

// CancelQuery 终止当前正在执行的查询(若有)。
// 只取 queryMu(不取 a.mu),故能打断正持有 a.mu 的长查询,让 RunQuery 的 rows 循环提前返回。
func (a *App) CancelQuery() error {
	a.queryMu.Lock()
	c := a.queryCancel
	a.queryCancel = nil
	a.queryMu.Unlock()
	if c != nil {
		c()
	}
	return nil
}

// setQueryCancel / clearQueryCancel 在 queryMu 保护下存/清当前查询的取消函数。
func (a *App) setQueryCancel(c context.CancelFunc) {
	a.queryMu.Lock()
	a.queryCancel = c
	a.queryMu.Unlock()
}
func (a *App) clearQueryCancel() {
	a.queryMu.Lock()
	a.queryCancel = nil
	a.queryMu.Unlock()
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

// DescribeSchema 一次性返回当前连接所有用户表及其列名(供前端 SQL 编辑器补全)。
func (a *App) DescribeSchema() ([]TableColumns, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return nil, errors.New("尚未连接,请先 Connect")
	}
	return a.active.DescribeSchema(a.ctx)
}

// UseSchema 把当前活跃连接的默认 schema/database 切到指定值(供按库隔离的 console)。
func (a *App) UseSchema(schema string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return errors.New("尚未连接,请先 Connect")
	}
	return a.active.UseSchema(a.ctx, schema)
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
