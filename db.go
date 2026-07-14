package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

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

// QueryResult 查询结果。Error 非空表示连接或查询失败。
type QueryResult struct {
	Columns []string        `json:"columns"`
	Rows    [][]interface{} `json:"rows"`
	Count   int             `json:"count"`
	Elapsed string          `json:"elapsed"` // 耗时,顺手验证"轻快"这个卖点
	Error   string          `json:"error,omitempty"`
}

// RunQuery 连接 PostgreSQL、执行一条只读 SQL、返回列与行。
// 这是 Task #4 的 PoC:验证 "Go(pgx) → PG → 回传前端" 这条核心技术路径。
func (a *App) RunQuery(cfg ConnConfig, sqlText string) QueryResult {
	start := time.Now()

	ssl := cfg.SSLMode
	if ssl == "" {
		ssl = "disable" // PoC 默认走内网、无 SSL
	}
	dsn := fmt.Sprintf("host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password, ssl)

	// 给连接和查询一个上限,避免内网不通时 UI 一直转圈
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return QueryResult{Error: "连接失败: " + err.Error(), Elapsed: elapsed(start)}
	}
	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, sqlText)
	if err != nil {
		return QueryResult{Error: "查询失败: " + err.Error(), Elapsed: elapsed(start)}
	}
	defer rows.Close()

	// 取列名
	fields := rows.FieldDescriptions()
	cols := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = f.Name
	}

	// 取所有行。注意:[]byte(bytea) 会被 JSON 编码成 base64,这是 PoC 的已知简化。
	data := [][]interface{}{}
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return QueryResult{Error: "读取行失败: " + err.Error(), Elapsed: elapsed(start)}
		}
		data = append(data, vals)
	}
	if err := rows.Err(); err != nil {
		return QueryResult{Error: err.Error(), Elapsed: elapsed(start)}
	}

	return QueryResult{Columns: cols, Rows: data, Count: len(data), Elapsed: elapsed(start)}
}

// elapsed 返回毫秒级耗时字符串
func elapsed(start time.Time) string {
	return fmt.Sprintf("%dms", time.Since(start).Milliseconds())
}
