package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql" // 注册 mysql driver 到 database/sql
)

// mysqlDriver MySQL 驱动。无状态,每次 Connect 新建底层连接(基于 database/sql)。
type mysqlDriver struct{}

func (mysqlDriver) Name() string { return "mysql" }

// Connect 按 ConnConfig 拼 DSN 建连。
// DSN 关键参数:
//   - parseTime=true:让 datetime/timestamp 扫成 time.Time(JSON 友好)
//   - multiStatements=true:支持一次执行多条(与 pg 行为对齐,供 SQL 编辑器用)
//   - timeout=15s:内网不通时避免前端一直转圈
//   - tls:由 SSLMode 映射(空或 "disable" → false,否则 true;MVP 简化)
//
// pass 空按原样拼(MySQL 通常不允许空密码,这是部署方的事,这里不拦)。
func (mysqlDriver) Connect(ctx context.Context, cfg ConnConfig) (Connection, error) {
	// SSLMode → tls 简化映射(内网默认无 SSL)
	tlsVal := "false"
	if cfg.SSLMode != "" && cfg.SSLMode != "disable" {
		tlsVal = "true"
	}

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&multiStatements=true&timeout=15s&tls=%s",
		cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.Database, tlsVal)

	// 连接给个上限,避免内网不通时前端一直转圈(参考 pg 的 connCtx 写法)
	connCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("连接失败: %w", err)
	}
	// 限制为单连接:USE 切库才能在后续查询间持久(连接池下 USE 只作用于其中一条连接)。
	db.SetMaxOpenConns(1)
	// sql.Open 是惰性的,需 Ping 确认真正连通
	if err := db.PingContext(connCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接失败: %w", err)
	}
	return &mysqlConn{db: db}, nil
}

// mysqlConn 一条 MySQL 会话,持有底层 *sql.DB,后续查询/introspection 复用。
type mysqlConn struct {
	db *sql.DB
}

// RunQuery 执行一条 SQL,返回列与行。供前端"查看数据"和 SQL 编辑器复用。
//
// 关键坑:database/sql + go-sql-driver/mysql 默认把 VARCHAR/TEXT 等字符类型扫成
// []byte,会导致前端 JSON 把文本编码成 base64(不可读)。
// 因此 Scan 后遍历每行值,把 []byte 转成 string(用 type assertion)。
// 二进制 BLOB 也会被字符串化,这是 MVP 可接受的简化。
func (c *mysqlConn) RunQuery(ctx context.Context, query string) (QueryResult, error) {
	start := time.Now()

	rows, err := c.db.QueryContext(ctx, query)
	if err != nil {
		return QueryResult{}, fmt.Errorf("查询失败: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return QueryResult{}, fmt.Errorf("读取列失败: %w", err)
	}

	data := [][]interface{}{}
	truncated := false
	for rows.Next() {
		n := len(cols)
		values := make([]interface{}, n)
		ptrs := make([]interface{}, n)
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return QueryResult{}, fmt.Errorf("读取行失败: %w", err)
		}
		// []byte → string,避免前端 JSON base64 编码文本
		for i := range values {
			if b, ok := values[i].([]byte); ok {
				values[i] = string(b)
			}
		}
		data = append(data, values)
		// 主动检查取消:database/sql 不保证每行间检查 ctx,
		// 显式检查让 CancelQuery 能在行之间即时中断(否则终止按钮无效果)。
		if ctx.Err() != nil {
			return QueryResult{}, fmt.Errorf("查询已取消: %w", ctx.Err())
		}
		// 结果行数上限:防超大结果撑爆内存 / 卡死前端渲染
		if len(data) >= MaxResultRows {
			truncated = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		return QueryResult{}, fmt.Errorf("遍历行失败: %w", err)
	}

	return QueryResult{
		Columns:   cols,
		Rows:      data,
		Count:     len(data),
		Elapsed:   elapsed(start),
		Truncated: truncated,
	}, nil
}

// ListSchemas 列出用户 database。
// MySQL 里 schema ≡ database(CREATE SCHEMA = CREATE DATABASE),过滤系统库。
func (c *mysqlConn) ListSchemas(ctx context.Context) ([]Schema, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT schema_name FROM information_schema.schemata
		WHERE schema_name NOT IN ('mysql', 'sys', 'information_schema', 'performance_schema')
		ORDER BY schema_name`)
	if err != nil {
		return nil, fmt.Errorf("查询 schema 失败: %w", err)
	}
	defer rows.Close()
	var out []Schema
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("读取 schema 失败: %w", err)
		}
		out = append(out, Schema{Name: name})
	}
	return out, rows.Err()
}

// ListTables 列出某 database 下的表和视图(table_type: BASE TABLE / VIEW)。
// MySQL 占位符用 ?,不是 PG 的 $1。
func (c *mysqlConn) ListTables(ctx context.Context, schema string) ([]Table, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT table_name, table_type FROM information_schema.tables
		WHERE table_schema = ?
		ORDER BY table_name`, schema)
	if err != nil {
		return nil, fmt.Errorf("查询表失败: %w", err)
	}
	defer rows.Close()
	var out []Table
	for rows.Next() {
		var t Table
		if err := rows.Scan(&t.Name, &t.Type); err != nil {
			return nil, fmt.Errorf("读取表失败: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DescribeTable 列出某表的列(名、数据类型、是否可空),按定义顺序(ordinal_position)。
// is_nullable MySQL 返回 'YES'/'NO',与 PG 一致。
func (c *mysqlConn) DescribeTable(ctx context.Context, schema, table string) ([]Column, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT column_name, data_type, is_nullable FROM information_schema.columns
		WHERE table_schema = ? AND table_name = ?
		ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, fmt.Errorf("查询列失败: %w", err)
	}
	defer rows.Close()
	var out []Column
	for rows.Next() {
		var name, dataType, nullable string
		if err := rows.Scan(&name, &dataType, &nullable); err != nil {
			return nil, fmt.Errorf("读取列失败: %w", err)
		}
		out = append(out, Column{Name: name, DataType: dataType, Nullable: nullable == "YES"})
	}
	return out, rows.Err()
}

// DescribeSchema 一次性返回所有用户表及其列名(供 SQL 编辑器补全)。
// 单条 information_schema.columns 查询,按 (schema, table) 聚合(MySQL 的 schema ≡ database)。
func (c *mysqlConn) DescribeSchema(ctx context.Context) ([]TableColumns, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT table_schema, table_name, column_name FROM information_schema.columns
		WHERE table_schema NOT IN ('mysql', 'sys', 'information_schema', 'performance_schema')
		ORDER BY table_schema, table_name, ordinal_position`)
	if err != nil {
		return nil, fmt.Errorf("查询 schema 列失败: %w", err)
	}
	defer rows.Close()
	var out []TableColumns
	idx := map[string]int{} // "schema.table" → out 下标
	for rows.Next() {
		var schema, table, col string
		if err := rows.Scan(&schema, &table, &col); err != nil {
			return nil, fmt.Errorf("读取列失败: %w", err)
		}
		k := schema + "." + table
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, TableColumns{Schema: schema, Table: table})
		}
		out[i].Columns = append(out[i].Columns, col)
	}
	return out, rows.Err()
}

// UseSchema 切换 MySQL 当前 database(USE)。连接须为单连接(SetMaxOpenConns=1)才持久。
func (c *mysqlConn) UseSchema(ctx context.Context, schema string) error {
	if _, err := c.db.ExecContext(ctx, fmt.Sprintf("USE %s", quoteMySQLIdent(schema))); err != nil {
		return fmt.Errorf("切换 database 失败: %w", err)
	}
	return nil
}

// TableData 分页查看表数据(LIMIT/OFFSET)。表/Schema 名做标识符转义防注入。
// MySQL 原生支持跨库查询:SELECT * FROM `db`.`table`。
// LIMIT/OFFSET 是整数,fmt 拼接安全。
func (c *mysqlConn) TableData(ctx context.Context, schema, table string, offset, limit int) (QueryResult, error) {
	q := fmt.Sprintf("SELECT * FROM %s.%s LIMIT %d OFFSET %d",
		quoteMySQLIdent(schema), quoteMySQLIdent(table), limit, offset)
	return c.RunQuery(ctx, q)
}

// quoteMySQLIdent MySQL 标识符转义:反引号包裹,内部反引号转义为两个。
// 标识符必须转义防注入(per-driver:PG 双引号,MySQL 反引号)。
func quoteMySQLIdent(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "``") + "`"
}

// Close 关闭底层连接池。
func (c *mysqlConn) Close(ctx context.Context) error {
	return c.db.Close()
}
