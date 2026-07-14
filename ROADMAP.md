# octodb 路线图

> 定位:开源、原生、比 DBeaver 简单易用的数据库 GUI。
> 技术栈:Go + Wails + Svelte 5 + pgx。
> 节奏:单人兼职,预期日历 12–24 个月落到 v1.0。

## 总体原则

- **路线甲**:简单为主轴,功能让步。不做 DBeaver 的全部功能,把核心 20% 做到极致。
- **驱动抽象优先**:从第一天起,所有 DB 访问走 `Driver` 接口,PG 是第一个实现。避免"加新数据库 = 重写"。
- **薄片迭代**:每个迭代端到端可用,不堆半成品。每个迭代都能 dogfood。

## 架构基线

- `Driver` interface:`Connect / ListSchemas / ListTables / DescribeTable / RunQuery / ...`
- 每个 DB 一个实现(`pg_driver.go`、`mysql_driver.go`、`sqlite_driver.go`)。
- 连接凭证走 OS keyring(`zalehman/keyring`),连接配置走本地 SQLite 或文件。
- 前端:Svelte + CodeMirror 6(SQL 编辑器)+ 虚拟滚动表格(大数据量)。

## v1.0 迭代计划(兼职粗估)

| 迭代 | 内容 | 粗估 |
|---|---|---|
| 0 ✅ | PoC:连 PG 跑 `SELECT version()`,验证全链路 | 已完成(commit 12c7b45) |
| 1 | 连接管理 + 浏览结构 + 查看数据(PG only) | 1–2 月 |
| 2 | SQL 编辑器(CodeMirror、多标签、结果网格、查询历史) | ~1 月 |
| 3 | 导出(CSV / JSON / SQL) | 2–3 周 |
| 4 | 数据编辑(内联编辑、增删行、PK 识别、事务) | 1–1.5 月 |
| 5 | 自动补全(表/列名,复用 introspection) | 2–3 周 |
| 6 | SSH 隧道(`golang.org/x/crypto/ssh`) | 2–3 周 |
| 7 | 多数据库(MySQL/MariaDB + SQLite) | 1–1.5 月 |

合计约 7–10 月兼职,留 buffer 后落在 12–24 月窗口(与交付策略 B + 月 3–4 内部 dogfood 检查点一致)。

## 迭代 1(下一个要做):"连接 + 浏览 + 查看",PG only

目标:把 PoC 变成一个**真能日常用的 PostgreSQL 浏览器**。

1. 定义 `Driver` interface,把现有 `RunQuery` 重构成 PG 实现
2. 连接管理:连接的增删改查,存本地配置;密码走 keyring
3. PG introspection:查 `information_schema`,列出 schema / table / view / column
4. 前端:左侧树状浏览器(连接 → schema → 表 → 列)
5. 查看表数据:点表 → 分页 / 懒加载的数据网格
6. 收尾:窗口标题、favicon、空状态、错误提示

**完成标志**:能保存一个 PG 连接 → 点开看到所有表 → 点表看到数据。

## v1.0 之后(远期,不在 v1 范围)

ER 图、数据迁移 / 导入、mock 数据生成、查询计划可视化、会话 / 锁管理、图表报表、插件系统、更多数据库(SQL Server / Oracle / NoSQL)。
