package main

import (
	"context"
	"errors"
	"fmt"
)

// App 是 Wails 绑定到前端的根对象。
// 持有 wails ctx、已注册的驱动表、当前活跃连接。
// 前端通过 App 的公开方法与后端交互(Connect / RunQuery / Greet)。
type App struct {
	ctx     context.Context
	drivers map[string]Driver // 驱动注册表:"postgresql" → pgDriver{}
	active  Connection        // 当前活跃连接(迭代1-1 单连接;1-2 连接管理后变 map)
}

// NewApp 创建 App 并注册所有驱动。新增数据库支持时在此注册其 Driver。
func NewApp() *App {
	return &App{
		drivers: map[string]Driver{
			"postgresql": pgDriver{},
		},
	}
}

// startup 是 Wails 启动回调,保存运行时 ctx。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// Connect 按配置建立连接并设为当前活跃连接。
// 驱动暂固定 postgresql(迭代1-2 加连接管理后再做驱动选择)。
func (a *App) Connect(cfg ConnConfig) error {
	d, ok := a.drivers["postgresql"]
	if !ok {
		return errors.New("未找到 postgresql 驱动")
	}
	conn, err := d.Connect(a.ctx, cfg)
	if err != nil {
		return err
	}
	// 单连接阶段:新连接覆盖旧的,先关掉旧连接避免泄漏
	if a.active != nil {
		_ = a.active.Close(a.ctx)
	}
	a.active = conn
	return nil
}

// RunQuery 在当前活跃连接上执行 SQL。未连接则报错。
func (a *App) RunQuery(sqlText string) (QueryResult, error) {
	if a.active == nil {
		return QueryResult{}, errors.New("尚未连接,请先 Connect")
	}
	return a.active.RunQuery(a.ctx, sqlText)
}

// Greet Wails 模板遗留 demo,保留以免破坏现有绑定。
func (a *App) Greet(name string) string {
	return fmt.Sprintf("Hello %s, It's show time!", name)
}
