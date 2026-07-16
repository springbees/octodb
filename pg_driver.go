package main

import (
	"context"
	"fmt"
	"strings"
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

// RunQuery 执行一条 SQL,返回列与行。供前端"查看数据"和 SQL 编辑器复用。
// 注意:[]byte(bytea) 会被 JSON 编码成 base64,是已知简化。
func (c *pgConn) RunQuery(ctx context.Context, sql string) (QueryResult, error) {
	start := time.Now()

	rows, err := c.conn.Query(ctx, sql)
	if err != nil {
		return QueryResult{}, fmt.Errorf("查询失败: %w", err)
	}
	defer rows.Close()

	fields := rows.FieldDescriptions()
	cols := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = f.Name
	}

	data := [][]interface{}{}
	truncated := false
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return QueryResult{}, fmt.Errorf("读取行失败: %w", err)
		}
		data = append(data, vals)
		// 主动检查取消:大数据量快速返回时 pgx 不保证每行间检查 ctx,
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
		return QueryResult{}, err
	}

	return QueryResult{
		Columns:   cols,
		Rows:      data,
		Count:     len(data),
		Elapsed:   elapsed(start),
		Truncated: truncated,
	}, nil
}

// ListSchemas 列出用户 schema,过滤系统 schema(pg_catalog / information_schema / pg_toast*)。
func (c *pgConn) ListSchemas(ctx context.Context) ([]Schema, error) {
	rows, err := c.conn.Query(ctx, `
		SELECT schema_name FROM information_schema.schemata
		WHERE schema_name NOT IN ('pg_catalog', 'information_schema')
		  AND schema_name NOT LIKE 'pg_toast%'
		ORDER BY schema_name`)
	if err != nil {
		return nil, fmt.Errorf("查询 schema 失败: %w", err)
	}
	defer rows.Close()
	var out []Schema
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, Schema{Name: name})
	}
	return out, rows.Err()
}

// ListTables 列出某 schema 下的表和视图(table_type: BASE TABLE / VIEW)。
func (c *pgConn) ListTables(ctx context.Context, schema string) ([]Table, error) {
	rows, err := c.conn.Query(ctx, `
		SELECT table_name, table_type FROM information_schema.tables
		WHERE table_schema = $1
		ORDER BY table_name`, schema)
	if err != nil {
		return nil, fmt.Errorf("查询表失败: %w", err)
	}
	defer rows.Close()
	var out []Table
	for rows.Next() {
		var t Table
		if err := rows.Scan(&t.Name, &t.Type); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DescribeTable 列出某表的列(名、数据类型、是否可空),按定义顺序(ordinal_position)。
func (c *pgConn) DescribeTable(ctx context.Context, schema, table string) ([]Column, error) {
	rows, err := c.conn.Query(ctx, `
		SELECT column_name, data_type, is_nullable FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, fmt.Errorf("查询列失败: %w", err)
	}
	defer rows.Close()
	var out []Column
	for rows.Next() {
		var name, dataType, nullable string
		if err := rows.Scan(&name, &dataType, &nullable); err != nil {
			return nil, err
		}
		out = append(out, Column{Name: name, DataType: dataType, Nullable: nullable == "YES"})
	}
	return out, rows.Err()
}

// DescribeSchema 一次性返回所有用户表及其列名(供 SQL 编辑器补全)。
// 单条 information_schema.columns 查询,按 (schema, table) 聚合;结果按 schema/table/ordinal
// 排序,顺序聚合即可,避免逐表 DescribeTable 的 N×M 调用。
func (c *pgConn) DescribeSchema(ctx context.Context) ([]TableColumns, error) {
	rows, err := c.conn.Query(ctx, `
		SELECT table_schema, table_name, column_name FROM information_schema.columns
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
		  AND table_schema NOT LIKE 'pg_toast%'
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

// UseSchema 设置 PG 的 search_path,使后续无限定名的表名解析到该 schema(按库隔离)。
func (c *pgConn) UseSchema(ctx context.Context, schema string) error {
	if _, err := c.conn.Exec(ctx, fmt.Sprintf("SET search_path TO %s", quotePGIdent(schema))); err != nil {
		return fmt.Errorf("切换 schema 失败: %w", err)
	}
	return nil
}

// TableData 分页查看表数据(LIMIT/OFFSET)。表/Schema 名做标识符转义防注入。
func (c *pgConn) TableData(ctx context.Context, schema, table string, offset, limit int) (QueryResult, error) {
	q := fmt.Sprintf("SELECT * FROM %s.%s LIMIT %d OFFSET %d",
		quotePGIdent(schema), quotePGIdent(table), limit, offset)
	return c.RunQuery(ctx, q)
}

// quotePGIdent PG 标识符转义:双引号包裹,内部双引号转义为两个。
// 标识符必须转义防注入(per-driver:PG 双引号,MySQL 反引号)。
func quotePGIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// Close 关闭底层连接。
func (c *pgConn) Close(ctx context.Context) error {
	return c.conn.Close(ctx)
}

// elapsed 返回毫秒级耗时字符串。
func elapsed(start time.Time) string {
	return fmt.Sprintf("%dms", time.Since(start).Milliseconds())
}
