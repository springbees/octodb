package main

import (
	"context"
	"os"
	"strconv"
	"testing"
)

// TestPGDriverSmoke 集成测试:连真实 PostgreSQL,验证 Driver/Connection 重构后
// Connect → RunQuery 这条链路能跑通。
// 凭证从环境变量读,绝不硬编码;未设 OCTODB_PG_HOST 则跳过(避免 CI/无库环境失败)。
func TestPGDriverSmoke(t *testing.T) {
	host := os.Getenv("OCTODB_PG_HOST")
	if host == "" {
		t.Skip("OCTODB_PG_HOST 未设置,跳过集成测试")
	}

	cfg := ConnConfig{
		Host:     host,
		Port:     envInt("OCTODB_PG_PORT", 5432),
		Database: envStr("OCTODB_PG_DB", "postgres"),
		User:     envStr("OCTODB_PG_USER", "postgres"),
		Password: os.Getenv("OCTODB_PG_PASSWORD"),
		SSLMode:  envStr("OCTODB_PG_SSL", "disable"),
	}

	d := pgDriver{}
	ctx := context.Background()

	conn, err := d.Connect(ctx, cfg)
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
