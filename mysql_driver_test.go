package main

import (
	"context"
	"os"
	"testing"
)

// mysqlTestCfg 从 OCTODB_MYSQL_* 构建连接配置(MySQL 集成测试共用)。
// env 命名与 PG 的 OCTODB_PG_* 对齐,便于记忆与 CI 配置。
func mysqlTestCfg(t *testing.T) ConnConfig {
	t.Helper()
	return ConnConfig{
		Driver:   "mysql",
		Host:     os.Getenv("OCTODB_MYSQL_HOST"),
		Port:     envInt("OCTODB_MYSQL_PORT", 3306),
		Database: envStr("OCTODB_MYSQL_DB", "mysql"),
		User:     envStr("OCTODB_MYSQL_USER", "root"),
		Password: os.Getenv("OCTODB_MYSQL_PASSWORD"),
		SSLMode:  envStr("OCTODB_MYSQL_SSL", "disable"),
	}
}

// skipIfNoMySQL 无 OCTODB_MYSQL_HOST 则跳过(避免无库环境失败)。
func skipIfNoMySQL(t *testing.T) {
	t.Helper()
	if os.Getenv("OCTODB_MYSQL_HOST") == "" {
		t.Skip("OCTODB_MYSQL_HOST 未设置,跳过 MySQL 集成测试")
	}
}

// TestMySQLDriverSmoke 连真 MySQL 跑 SELECT VERSION(),验证 Connect → RunQuery 链路。
func TestMySQLDriverSmoke(t *testing.T) {
	skipIfNoMySQL(t)
	ctx := context.Background()
	conn, err := mysqlDriver{}.Connect(ctx, mysqlTestCfg(t))
	if err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}
	defer conn.Close(ctx)

	res, err := conn.RunQuery(ctx, "SELECT VERSION();")
	if err != nil {
		t.Fatalf("RunQuery 失败: %v", err)
	}
	if res.Count < 1 {
		t.Fatalf("期望至少 1 行,实际 %d", res.Count)
	}
	// 验证 []byte 已转成 string(非 base64 乱码):VERSION() 返回文本
	first := res.Rows[0][0]
	if _, ok := first.(string); !ok {
		t.Errorf("期望 VERSION() 结果为 string([]byte 应已转换),实际 %T", first)
	}
	t.Logf("version=%v (耗时 %s)", first, res.Elapsed)
}

// TestMySQLIntrospection 连真 MySQL 验证 ListSchemas/ListTables/DescribeTable。
func TestMySQLIntrospection(t *testing.T) {
	skipIfNoMySQL(t)
	ctx := context.Background()
	conn, err := mysqlDriver{}.Connect(ctx, mysqlTestCfg(t))
	if err != nil {
		t.Fatalf("Connect 失败: %v", err)
	}
	defer conn.Close(ctx)

	// ListSchemas 非空,且不含系统库
	schemas, err := conn.ListSchemas(ctx)
	if err != nil {
		t.Fatalf("ListSchemas: %v", err)
	}
	if len(schemas) == 0 {
		t.Fatal("ListSchemas 应返回至少一个 database")
	}
	t.Logf("schemas=%d 首个=%s", len(schemas), schemas[0].Name)
	for _, s := range schemas {
		switch s.Name {
		case "mysql", "sys", "information_schema", "performance_schema":
			t.Errorf("ListSchemas 不应含系统库 %s", s.Name)
		}
	}

	// ListTables 取首个 database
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

	// DescribeSchema 批量返回所有用户表+列(供 SQL 编辑器补全),不含系统库。
	allCols, err := conn.DescribeSchema(ctx)
	if err != nil {
		t.Fatalf("DescribeSchema: %v", err)
	}
	for _, tc := range allCols {
		switch tc.Schema {
		case "mysql", "sys", "information_schema", "performance_schema":
			t.Errorf("DescribeSchema 不应含系统库 %s", tc.Schema)
		}
	}
	if len(tables) > 0 && len(allCols) == 0 {
		t.Errorf("有表但 DescribeSchema 返回空")
	}
	// UseSchema 切作用域应无错误(MySQL: USE)
	if err := conn.UseSchema(ctx, schema); err != nil {
		t.Errorf("UseSchema(%s): %v", schema, err)
	}
	t.Logf("DescribeSchema: %d 张表", len(allCols))
}

// TestMySQLTableData 验证分页查看表数据(LIMIT 5 应至多 5 行)。
func TestMySQLTableData(t *testing.T) {
	skipIfNoMySQL(t)
	ctx := context.Background()
	conn, err := mysqlDriver{}.Connect(ctx, mysqlTestCfg(t))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer conn.Close(ctx)

	schemas, err := conn.ListSchemas(ctx)
	if err != nil || len(schemas) == 0 {
		t.Skip("无 database,跳过")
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
