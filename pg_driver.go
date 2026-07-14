package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// pgDriver PostgreSQL 驱动。无状态,每次 Connect 新建底层连接。
type pgDriver struct{}

func (pgDriver) Name() string { return "postgresql" }

// Connect 按 ConnConfig 拼 DSN 建连。成功返回持有 *pgx.Conn 的会话。
func (pgDriver) Connect(ctx context.Context, cfg ConnConfig) (Connection, error) {
	ssl := cfg.SSLMode
	if ssl == "" {
		ssl = "disable" // 内网默认无 SSL
	}
	dsn := fmt.Sprintf("host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password, ssl)

	// 连接给个上限,避免内网不通时前端一直转圈
	connCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(connCtx, dsn)
	if err != nil {
		return nil, fmt.Errorf("连接失败: %w", err)
	}
	return &pgConn{conn: conn}, nil
}

// pgConn 一条 PostgreSQL 会话,持有底层连接,后续查询/introspection 复用。
type pgConn struct {
	conn *pgx.Conn
}

// RunQuery 执行一条 SQL,返回列与行。供前端"查看数据"和后续 SQL 编辑器复用。
// 注意:[]byte(bytea) 会被 JSON 编码成 base64,是已知简化。
func (c *pgConn) RunQuery(ctx context.Context, sql string) (QueryResult, error) {
	start := time.Now()

	rows, err := c.conn.Query(ctx, sql)
	if err != nil {
		return QueryResult{}, fmt.Errorf("查询失败: %w", err)
	}
	defer rows.Close()

	// 取列名
	fields := rows.FieldDescriptions()
	cols := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = f.Name
	}

	// 取所有行
	data := [][]interface{}{}
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return QueryResult{}, fmt.Errorf("读取行失败: %w", err)
		}
		data = append(data, vals)
	}
	if err := rows.Err(); err != nil {
		return QueryResult{}, err
	}

	return QueryResult{
		Columns: cols,
		Rows:    data,
		Count:   len(data),
		Elapsed: elapsed(start),
	}, nil
}

// introspection 方法:迭代1-1 留桩,迭代1-3(Task #7)查 information_schema 实现。
func (c *pgConn) ListSchemas(ctx context.Context) ([]Schema, error)               { return nil, ErrNotImplemented }
func (c *pgConn) ListTables(ctx context.Context, schema string) ([]Table, error)  { return nil, ErrNotImplemented }
func (c *pgConn) DescribeTable(ctx context.Context, schema, table string) ([]Column, error) {
	return nil, ErrNotImplemented
}

// Close 关闭底层连接。
func (c *pgConn) Close(ctx context.Context) error {
	return c.conn.Close(ctx)
}

// elapsed 返回毫秒级耗时字符串。
func elapsed(start time.Time) string {
	return fmt.Sprintf("%dms", time.Since(start).Milliseconds())
}
