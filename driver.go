package main

import (
	"context"
	"errors"
)

// ErrNotImplemented 表示该 DB 能力尚未实现。
// introspection 方法在迭代1-1 留桩,迭代1-3(Task #7)查 information_schema 填真实实现。
var ErrNotImplemented = errors.New("该功能尚未实现")

// ConnConfig 前端运行时传入的连接参数。
// 密码只在运行时流转,绝不写进会被 git 提交的源码。
type ConnConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password"`
	SSLMode  string `json:"sslMode"` // 内网默认 "disable"
}

// QueryResult 查询结果。失败由 Go error 表达(Wails 转成前端 Promise reject)。
type QueryResult struct {
	Columns []string        `json:"columns"`
	Rows    [][]interface{} `json:"rows"`
	Count   int             `json:"count"`
	Elapsed string          `json:"elapsed"` // 耗时,顺手验证"轻快"这个卖点
}

// Schema 数据库 schema(PG 里就是 namespace,如 public)。
type Schema struct {
	Name string `json:"name"`
}

// Table 一张表或视图。Type 区分 BASE TABLE / VIEW。
type Table struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Column 表的一列。字段在迭代1-3(#7)introspection 时按需补全。
type Column struct {
	Name     string `json:"name"`
	DataType string `json:"dataType"`
	Nullable bool   `json:"nullable"`
}

// Driver 是某类数据库的工厂。每类 DB 一个实现(pg / mysql / sqlite)。
// 职责仅限:按配置建立一条连接,不关心 schema/查询细节。
// 加新数据库 = 新增一个 Driver 实现 + 在 NewApp 注册,不动现有代码。
type Driver interface {
	// Name 返回驱动标识,如 "postgresql"。
	Name() string
	// Connect 建立并返回一条活跃连接。
	Connect(ctx context.Context, cfg ConnConfig) (Connection, error)
}

// Connection 是一条活跃的数据库会话。
// 持有底层连接,在其上做 introspection 与查询。
// 生命周期:Connect 后持有,直到显式 Close;一条连接被多次查询/introspection 复用。
type Connection interface {
	ListSchemas(ctx context.Context) ([]Schema, error)
	ListTables(ctx context.Context, schema string) ([]Table, error)
	DescribeTable(ctx context.Context, schema, table string) ([]Column, error)
	RunQuery(ctx context.Context, sql string) (QueryResult, error)
	// TableData 分页查看表数据(LIMIT/OFFSET,offset 从 0 起)。
	TableData(ctx context.Context, schema, table string, offset, limit int) (QueryResult, error)
	Close(ctx context.Context) error
}
