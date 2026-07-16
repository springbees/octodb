package main

import (
	"context"
	"os"
	"strconv"
	"testing"
)

// testCfg 从 OCTODB_PG_* 构建连接配置(集成测试共用)。
func testCfg(t *testing.T) ConnConfig {
	t.Helper()
	return ConnConfig{
		Host:     os.Getenv("OCTODB_PG_HOST"),
		Port:     envInt("OCTODB_PG_PORT", 5432),
		Database: envStr("OCTODB_PG_DB", "postgres"),
		User:     os.Getenv("OCTODB_PG_USER"),
		Password: os.Getenv("OCTODB_PG_PASSWORD"),
		SSLMode:  envStr("OCTODB_PG_SSL", "disable"),
	}
}

// skipIfNoPG 无 OCTODB_PG_HOST 则跳过(避免无库环境失败)。
func skipIfNoPG(t *testing.T) {
	t.Helper()
	if os.Getenv("OCTODB_PG_HOST") == "" {
		t.Skip("OCTODB_PG_HOST 未设置,跳过集成测试")
	}
}

// TestPGDriverSmoke 连真 PG 跑 SELECT version(),验证 Connect → RunQuery 链路。
func TestPGDriverSmoke(t *testing.T) {
	skipIfNoPG(t)
	ctx := context.Background()
	conn, err := pgDriver{}.Connect(ctx, testCfg(t))
	if err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}
	defer conn.Close(ctx)

	res, err := conn.RunQuery(ctx, "SELECT version();")
	if err != nil {
		t.Fatalf("RunQuery 失败: %v", err)
	}
	if res.Count < 1 {
		t.Fatalf("期望至少 1 行,实际 %d", res.Count)
	}
	t.Logf("version=%v (耗时 %s)", res.Rows[0], res.Elapsed)
}

// TestPGIntrospection 连真 PG 验证 ListSchemas/ListTables/DescribeTable。
func TestPGIntrospection(t *testing.T) {
	skipIfNoPG(t)
	ctx := context.Background()
	conn, err := pgDriver{}.Connect(ctx, testCfg(t))
	if err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}
	defer conn.Close(ctx)

	// ListSchemas 非空,且不含系统 schema
	schemas, err := conn.ListSchemas(ctx)
	if err != nil {
		t.Fatalf("ListSchemas: %v", err)
	}
	if len(schemas) == 0 {
		t.Fatal("ListSchemas 应返回至少一个 schema")
	}
	t.Logf("schemas=%d 首个=%s", len(schemas), schemas[0].Name)
	for _, s := range schemas {
		if s.Name == "pg_catalog" || s.Name == "information_schema" {
			t.Errorf("ListSchemas 不应含系统 schema %s", s.Name)
		}
	}

	// ListTables 取首个 schema
	schema := schemas[0].Name
	tables, err := conn.ListTables(ctx, schema)
	if err != nil {
		t.Fatalf("ListTables(%s): %v", schema, err)
	}
	t.Logf("%s: %d 张表", schema, len(tables))

	// 若有表,DescribeTable 首张应返回列
	if len(tables) > 0 {
		cols, err := conn.DescribeTable(ctx, schema, tables[0].Name)
		if err != nil {
			t.Fatalf("DescribeTable(%s.%s): %v", schema, tables[0].Name, err)
		}
		if len(cols) == 0 {
			t.Errorf("DescribeTable(%s.%s) 应有列", schema, tables[0].Name)
		}
		t.Logf("%s.%s: %d 列 首列=%s(%s)", schema, tables[0].Name, len(cols), cols[0].Name, cols[0].DataType)
	}

	// DescribeSchema 批量返回所有用户表+列(供 SQL 编辑器补全),不含系统 schema。
	allCols, err := conn.DescribeSchema(ctx)
	if err != nil {
		t.Fatalf("DescribeSchema: %v", err)
	}
	for _, tc := range allCols {
		if tc.Schema == "pg_catalog" || tc.Schema == "information_schema" {
			t.Errorf("DescribeSchema 不应含系统 schema %s", tc.Schema)
		}
	}
	if len(tables) > 0 && len(allCols) == 0 {
		t.Errorf("有表但 DescribeSchema 返回空")
	}
	// UseSchema 切作用域应无错误(PG: SET search_path)
	if err := conn.UseSchema(ctx, schema); err != nil {
		t.Errorf("UseSchema(%s): %v", schema, err)
	}
	t.Logf("DescribeSchema: %d 张表", len(allCols))
}

// TestPGTableData 验证分页查看表数据(LIMIT 5 应至多 5 行)。
func TestPGTableData(t *testing.T) {
	skipIfNoPG(t)
	ctx := context.Background()
	conn, err := pgDriver{}.Connect(ctx, testCfg(t))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer conn.Close(ctx)

	schemas, err := conn.ListSchemas(ctx)
	if err != nil || len(schemas) == 0 {
		t.Skip("无 schema,跳过")
	}
	tables, err := conn.ListTables(ctx, schemas[0].Name)
	if err != nil || len(tables) == 0 {
		t.Skip("无表,跳过")
	}

	res, err := conn.TableData(ctx, schemas[0].Name, tables[0].Name, 0, 5)
	if err != nil {
		t.Fatalf("TableData(%s.%s): %v", schemas[0].Name, tables[0].Name, err)
	}
	if res.Count > 5 {
		t.Errorf("LIMIT 5 应至多 5 行, got %d", res.Count)
	}
	t.Logf("%s.%s: %d 行 %d 列 (limit 5)", schemas[0].Name, tables[0].Name, res.Count, len(res.Columns))
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
