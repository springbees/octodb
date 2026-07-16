<script lang="ts">
  import { onMount } from 'svelte'
  import {
    CancelQuery,
    ConnectByName,
    DeleteConnection,
    Disconnect,
    DescribeSchema,
    DescribeTable,
    ListConnections,
    ListSchemas,
    ListTables,
    RunQuery,
    TableData,
    UseSchema,
  } from '../wailsjs/go/main/App.js'
  import type { main } from '../wailsjs/go/models'
  import ConnectionDialog from './ConnectionDialog.svelte'
  import QueryEditor from './QueryEditor.svelte'
  import { WindowFullscreen, WindowUnfullscreen, WindowIsFullscreen } from '../wailsjs/runtime/runtime'

  // ===== 全局状态(Svelte 5 runes:用 $state 声明,数组/对象改后整体替换)=====
  // 已保存连接列表(onMount 加载);保存/删除后刷新
  let savedConnections = $state<main.SavedConnection[]>([])
  // 当前后端实际活跃连接(单连接语义:后端 App.active 一次持有一个)
  let activeConnName = $state('')
  let connecting = $state(false)

  // 顶部 / 全局提示
  let errorMsg = $state('')
  let statusMsg = $state('')

  // ===== 树(始终反映 activeConnName;两层:database/schema → 表,表懒加载)=====
  let schemas = $state<main.Schema[]>([]) // 第一层:database/schema,连接后立即加载(一条查询)
  let schemasLoaded = $state(false)
  let tablesBySchema = $state<Record<string, main.Table[]>>({}) // 第二层:表,展开 schema 时懒加载
  let expandedSchemas = $state<Set<string>>(new Set()) // 已展开的 schema(database)
  let schemaLoading = $state<Set<string>>(new Set()) // 正在加载表的 schema(转圈用)
  let expandedConns = $state<Set<string>>(new Set()) // 树展开的连接(活跃连接可收起而不断开)
  let sqlSchema = $state<Record<string, Record<string, string[]>>>({}) // SQL 编辑器补全:schema→(表名→列名),按库隔离补全

  // ===== 工作区标签(数据模型见 PRD)=====
  // console=SQL+结果;data=数据/结构切换。connName 决定执行/重连目标。
  // console 的一次查询结果(每次执行新增一个,多条用底部子标签切换,不覆盖)。
  type ResultEntry = { id: string; result: main.QueryResult }

  type Tab =
    | {
        id: string
        type: 'console'
        connName: string
        schema: string
        title: string
        sql: string
        results: ResultEntry[]
        activeResultId: string
        running?: boolean
      }
    | {
        id: string
        type: 'data'
        connName: string
        title: string
        schema: string
        table: string
        offset: number
        result: main.QueryResult | null
        view: 'data' | 'structure' | 'ddl'
        structureCols: main.Column[]
        loading?: boolean
      }

  let tabs = $state<Tab[]>([])
  let activeTabId = $state('')

  // 当前激活标签对象(派生,只读)
  let activeTab = $derived(tabs.find((t) => t.id === activeTabId))

  // 活跃连接的驱动标签(PostgreSQL / MySQL),用于顶栏连接指示。
  // 从 savedConnections 查 activeConnName 对应的 driver;无活跃连接为空。
  const DRIVER_LABELS: Record<string, string> = {
    postgresql: 'PostgreSQL',
    mysql: 'MySQL',
  }
  let activeDriverLabel = $derived(
    activeConnName
      ? DRIVER_LABELS[
          savedConnections.find((c) => c.name === activeConnName)?.driver ?? 'postgresql'
        ] ?? ''
      : '',
  )

  // 按连接名查其驱动(找不到兜底 postgresql)。供 data 标签 DDL 等 per-driver 展示用。
  function connDriver(name: string): string {
    return savedConnections.find((c) => c.name === name)?.driver ?? 'postgresql'
  }

  // ===== 连接弹窗状态(父组件条件渲染控制显隐)=====
  let dialogOpen = $state(false)
  let dialogMode = $state<'new' | 'edit'>('new')
  let editingConn = $state<main.SavedConnection | null>(null)

  // 全屏切换(true fullscreen,无标题栏;启动默认是最大化)
  let isFullscreen = $state(false)
  async function toggleFullscreen() {
    try {
      const fs = await WindowIsFullscreen()
      if (fs) {
        WindowUnfullscreen()
        isFullscreen = false
      } else {
        WindowFullscreen()
        isFullscreen = true
      }
    } catch {
      // 运行时不支持窗口控制时静默忽略(不影响其它功能)
    }
  }

  const PAGE = 50

  onMount(loadConnections)

  // ===== 列表 / 树加载 =====
  async function loadConnections() {
    try {
      savedConnections = await ListConnections()
    } catch (e: any) {
      errorMsg = '加载连接列表失败: ' + String(e?.message ?? e)
    }
  }

  function resetTree() {
    schemas = []
    schemasLoaded = false
    tablesBySchema = {}
    expandedSchemas = new Set()
    schemaLoading = new Set()
    expandedConns = new Set()
    sqlSchema = {}
  }

  async function loadSchemas() {
    try {
      schemas = await ListSchemas()
      schemasLoaded = true
    } catch (e: any) {
      errorMsg = '加载 schema 失败: ' + String(e?.message ?? e)
    }
  }

  // 后台拉取该连接所有表+列,供 SQL 编辑器补全(单条 DescribeSchema 查询;不阻塞连接流程)。
  // 失败仅降级为关键字补全,不影响核心功能。
  async function loadSqlSchema() {
    try {
      const list = await DescribeSchema()
      // 按 schema 分组:console 绑定到某库时,只补全该库的表(按库隔离补全)。
      const bySchema: Record<string, Record<string, string[]>> = {}
      for (const tc of list) {
        if (!bySchema[tc.schema]) bySchema[tc.schema] = {}
        bySchema[tc.schema][tc.table] = tc.columns
      }
      sqlSchema = bySchema
    } catch {
      // 补全 schema 属非关键后台功能:失败则静默降级(仅关键字补全可用,不影响查询/树)。
    }
  }

  // 后端单活跃连接:切到别的连接前必须重连。
  // 统一封装:确保后端 active == targetName,并刷新树。
  // connecting 仅反映"重连中"状态(影响按钮 disabled)。
  async function ensureConnected(targetName: string) {
    errorMsg = ''
    statusMsg = ''
    if (activeConnName === targetName) return
    connecting = true
    try {
      await ConnectByName(targetName)
      activeConnName = targetName
      statusMsg = `已连接 [${targetName}]`
      resetTree()
      await loadSchemas()
      expandedConns = new Set([targetName]) // 切换连接:展开新连接树(旧连接失活不再显示)
      void loadSqlSchema() // 后台加载补全 schema(表名/列名),不阻塞连接
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  // 展开/收起某 schema(database):展开时懒加载该 schema 的表(后端单连接,串行避免并发)。
  // 已加载过的 schema 不重复请求;收起后再展开沿用缓存。
  async function toggleSchema(schemaName: string) {
    if (expandedSchemas.has(schemaName)) {
      expandedSchemas = new Set([...expandedSchemas].filter((s) => s !== schemaName))
      return
    }
    expandedSchemas = new Set([...expandedSchemas, schemaName])
    if (tablesBySchema[schemaName]) return // 已缓存(含空数组)
    schemaLoading = new Set([...schemaLoading, schemaName])
    try {
      const list = await ListTables(schemaName)
      tablesBySchema = { ...tablesBySchema, [schemaName]: list }
    } catch (e: any) {
      errorMsg = '加载表失败: ' + String(e?.message ?? e)
    } finally {
      schemaLoading = new Set([...schemaLoading].filter((s) => s !== schemaName))
    }
  }

  // ===== 连接弹窗 =====
  function openDialogNew() {
    dialogMode = 'new'
    editingConn = null
    dialogOpen = true
  }

  function openDialogEdit(c: main.SavedConnection) {
    dialogMode = 'edit'
    editingConn = c
    dialogOpen = true
  }

  function closeDialog() {
    dialogOpen = false
    editingConn = null
  }

  // 弹窗保存成功回调:刷新列表 + 关弹窗。
  // 注意:ConnectionDialog 内部已调 SaveConnection,这里只做善后。
  function onConnectionSaved() {
    statusMsg = '连接已保存'
    closeDialog()
    loadConnections()
  }

  async function remove(name: string) {
    errorMsg = ''
    statusMsg = ''
    try {
      await DeleteConnection(name)
      statusMsg = `已删除连接 [${name}]`
      // 删除的是活跃连接:清空活跃态 + 关掉该连接的所有 tab
      if (activeConnName === name) {
        activeConnName = ''
        schemasLoaded = false
        resetTree()
        tabs = tabs.filter((t) => t.connName !== name)
        // 回退到相邻 tab;若该 tab 属于别的连接,通过 activateTab 触发重连,
        // 使树重新反映 activeConnName(满足"树始终反映 activeConnName")。
        if (tabs.length) {
          const fallback = tabs[tabs.length - 1]
          // activeConnName 已置空,activateTab 内 ensureConnected 必然走重连分支
          await activateTab(fallback.id)
        } else {
          activeTabId = ''
        }
      }
      await loadConnections()
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    }
  }

  // 断开当前活跃连接(不删除配置):关后端连接 + 清前端状态 + 关该连接的标签
  async function disconnect() {
    const name = activeConnName
    try {
      await Disconnect()
    } catch (e: any) {
      errorMsg = '断开失败: ' + String(e?.message ?? e)
      return
    }
    activeConnName = ''
    schemasLoaded = false
    resetTree()
    tabs = tabs.filter((t) => t.connName !== name)
    activeTabId = tabs.length ? tabs[tabs.length - 1].id : ''
    statusMsg = name ? `已断开 [${name}]` : ''
  }

  // ===== 交互函数(见 PRD)=====

  // 点已保存连接名 → 连上 + 展开树(查询改由右键库创建,这里不再自动开 console)
  async function openConnection(name: string) {
    // 已是活跃连接:点击仅切换树展开/收起(不重连)
    if (activeConnName === name) {
      expandedConns = expandedConns.has(name)
        ? new Set([...expandedConns].filter((n) => n !== name))
        : new Set([...expandedConns, name])
      return
    }
    await ensureConnected(name) // 连接 + 展开树
  }

  // 给指定连接+库建 console(按库隔离)。标题 conn·schema·Qn。
  function newConsole(connName: string, schema: string) {
    // console 必须绑定 (连接, 库):两者缺一不可,否则 UseSchema 会执行空切库报错。
    if (!connName || !schema) return
    const n = tabs.filter((t) => t.connName === connName && t.type === 'console').length + 1
    const tab: Tab = {
      id: `c${Date.now()}-${n}`,
      type: 'console',
      connName,
      schema,
      title: `${connName}·${schema}·Q${n}`,
      sql: '',
      results: [],
      activeResultId: '',
    }
    tabs = [...tabs, tab]
    activeTabId = tab.id
  }

  // ===== database 右键菜单(右键库 → 新建查询)=====
  let contextMenu = $state<{ x: number; y: number; connName: string; schema: string } | null>(null)

  function openSchemaMenu(e: MouseEvent, connName: string, schema: string) {
    e.preventDefault()
    contextMenu = { x: e.clientX, y: e.clientY, connName, schema }
  }
  function closeContextMenu() {
    contextMenu = null
  }
  // 从右键菜单创建该库的查询 console
  function newQueryFromMenu() {
    if (!contextMenu) return
    const { connName, schema } = contextMenu
    contextMenu = null
    newConsole(connName, schema)
  }

  // 激活标签:设 activeTabId;若标签绑定别的连接则先重连后端 + 刷新树
  async function activateTab(id: string) {
    const tab = tabs.find((t) => t.id === id)
    if (!tab) return
    activeTabId = id
    await ensureConnected(tab.connName)
  }

  // 关闭标签:关的是 active 则回退相邻(取最后一个;全关完空串)
  function closeTab(id: string) {
    tabs = tabs.filter((t) => t.id !== id)
    if (activeTabId === id) {
      activeTabId = tabs.length ? tabs[tabs.length - 1].id : ''
    }
  }

  // 运行当前激活 console:先确保后端 active 与该 console 的 connName 一致(不同则重连),
  // 再 RunQuery。每次执行新增一个结果子标签(不覆盖历史),并聚焦它。
  async function runActiveConsole() {
    const idx = tabs.findIndex((t) => t.id === activeTabId)
    if (idx < 0) return
    const t = tabs[idx]
    if (t.type !== 'console') return
    await ensureConnected(t.connName)
    if (activeConnName !== t.connName) return // 重连失败
    // 标记 running(整体替换)
    tabs = tabs.map((x, i) => (i === idx ? { ...x, running: true } : x))
    errorMsg = ''
    try {
      // 切到该 console 绑定的库(按库隔离)
      await UseSchema(t.schema)
      const result = await RunQuery(t.sql)
      // 新增结果子标签并聚焦
      const rid = `r${Date.now()}`
      tabs = tabs.map((x, i) =>
        i === idx
          ? {
              ...(x as typeof t),
              results: [...(x as typeof t).results, { id: rid, result }],
              activeResultId: rid,
              running: false,
            }
          : x,
      )
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
      tabs = tabs.map((x, i) => (i === idx ? { ...(x as typeof t), running: false } : x))
    }
  }

  // 切换 console 内的结果子标签
  function switchResult(tabId: string, resultId: string) {
    tabs = tabs.map((x) =>
      x.id === tabId && x.type === 'console' ? { ...x, activeResultId: resultId } : x,
    )
  }

  // 关闭一个结果子标签;关的是当前激活的则回退到最后一个
  function closeResult(tabId: string, resultId: string) {
    tabs = tabs.map((x) => {
      if (x.id !== tabId || x.type !== 'console') return x
      const results = x.results.filter((r) => r.id !== resultId)
      const activeResultId =
        x.activeResultId === resultId
          ? results.length
            ? results[results.length - 1].id
            : ''
          : x.activeResultId
      return { ...x, results, activeResultId }
    })
  }

  // 终止当前正在跑的查询:后端 CancelQuery 取消 RunQuery 的派生 ctx,
  // RunQuery 随即返回 "查询已取消",runActiveConsole 的 catch 会复位 running。
  async function cancelActiveConsole() {
    try {
      await CancelQuery()
    } catch (e: any) {
      errorMsg = '终止失败: ' + String(e?.message ?? e)
    }
  }

  // 点表名 → 开/复用 data tab(同 schema.table 已有则聚焦)
  // 加载首页 TableData + DescribeTable(存 structureCols)。
  async function openDataTab(schema: string, table: string) {
    // 复用:同连接 + 同 schema.table 的 data tab
    const existing = tabs.find(
      (t) =>
        t.type === 'data' &&
        t.connName === activeConnName &&
        t.schema === schema &&
        t.table === table,
    )
    if (existing) {
      activeTabId = existing.id
      return
    }
    const id = `d${Date.now()}`
    const tab: Tab = {
      id,
      type: 'data',
      connName: activeConnName,
      title: table,
      schema,
      table,
      offset: 0,
      result: null,
      view: 'data',
      structureCols: [],
    }
    tabs = [...tabs, tab]
    activeTabId = id
    await loadDataTab(id)
  }

  // 加载某 data tab 的数据页 + 结构(DescribeTable)
  async function loadDataTab(id: string) {
    const idx = tabs.findIndex((t) => t.id === id)
    if (idx < 0) return
    const t = tabs[idx]
    if (t.type !== 'data') return
    await ensureConnected(t.connName)
    if (activeConnName !== t.connName) return
    // loading 标记
    tabs = tabs.map((x, i) => (i === idx && x.type === 'data' ? { ...x, loading: true } : x))
    errorMsg = ''
    try {
      // 后端为单条连接,不能并发查询:先取数据页,再(首次)取结构,串行执行
      const result = await TableData(t.schema, t.table, t.offset, PAGE)
      const cols =
        t.structureCols.length === 0 ? await DescribeTable(t.schema, t.table) : t.structureCols
      tabs = tabs.map((x, i) =>
        i === idx && x.type === 'data'
          ? { ...x, result, structureCols: cols as main.Column[], loading: false }
          : x,
      )
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
      tabs = tabs.map((x, i) =>
        i === idx && x.type === 'data' ? { ...x, result: null, loading: false } : x,
      )
    }
  }

  // 切换 data 标签的视图:数据 / 结构 / DDL
  function setDataView(id: string, view: 'data' | 'structure' | 'ddl') {
    tabs = tabs.map((x) => (x.id === id && x.type === 'data' ? { ...x, view } : x))
  }

  // 标识符转义(拼 DDL 展示用,按驱动:PG 双引号 / MySQL 反引号)—— 与后端 per-driver 转义一致
  function quoteIdent(s: string, driver: string): string {
    const str = String(s)
    return driver === 'mysql' ? '`' + str.replace(/`/g, '``') + '`' : '"' + str.replace(/"/g, '""') + '"'
  }

  // 用列元数据(列名 / 类型 / 可空)重建 CREATE TABLE,紧凑左对齐(不补空格)
  // 注:当前 DescribeTable 只返回这三项,故 DDL 不含 默认值 / 主键 / 约束 / 索引
  // 标识符按该连接的驱动转义(PG 双引号 / MySQL 反引号)
  function buildDDL(schema: string, table: string, cols: main.Column[], driver: string): string {
    if (cols.length === 0) {
      return `CREATE TABLE ${quoteIdent(schema, driver)}.${quoteIdent(table, driver)} (\n);`
    }
    const lines = cols.map((col) => {
      const line = `  ${quoteIdent(col.name, driver)} ${col.dataType}`
      return col.nullable ? line : `${line} NOT NULL`
    })
    return `CREATE TABLE ${quoteIdent(schema, driver)}.${quoteIdent(table, driver)} (\n${lines.join(',\n')}\n);`
  }

  function escapeHtml(s: string): string {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
  }

  // 轻量 SQL 高亮:sticky 逐 token 匹配,未命中字符原样转义,可安全用于 {@html}
  const SQL_TOKENS: { re: RegExp; cls: string }[] = [
    { re: /"[^"]*"/y, cls: 'tok-id' },
    { re: /'(?:[^']|'')*'/y, cls: 'tok-str' },
    { re: /--[^\n]*/y, cls: 'tok-cmt' },
    {
      re: /\b(?:CREATE|TABLE|NOT|NULL|DEFAULT|PRIMARY|KEY|UNIQUE|REFERENCES|FOREIGN|CONSTRAINT|INDEX|CHECK|ON|AS|ALTER|ADD|COLUMN)\b/iy,
      cls: 'tok-kw',
    },
    {
      re: /\b(?:bigint|int8|integer|int4|int|smallint|int2|boolean|bool|text|varchar|character varying|character|char|timestamp with time zone|timestamp without time zone|timestamp|timestamptz|date|time|numeric|decimal|real|double precision|serial|bigserial|json|jsonb|uuid|bytea|interval|money)\b/iy,
      cls: 'tok-type',
    },
    { re: /[(),;.]/y, cls: 'tok-punc' },
    { re: /\d+/y, cls: 'tok-num' },
  ]

  function highlightSQL(sql: string): string {
    let out = ''
    let i = 0
    while (i < sql.length) {
      let matched = false
      for (const { re, cls } of SQL_TOKENS) {
        re.lastIndex = i
        const m = re.exec(sql)
        if (m) {
          out += `<span class="${cls}">${escapeHtml(m[0])}</span>`
          i += m[0].length
          matched = true
          break
        }
      }
      if (!matched) {
        out += escapeHtml(sql[i])
        i += 1
      }
    }
    return out
  }

  // data 标签内分页:基于该 tab 的 offset 调 TableData
  async function prevDataPage(id: string) {
    const idx = tabs.findIndex((t) => t.id === id)
    if (idx < 0) return
    const t = tabs[idx]
    if (t.type !== 'data' || t.offset === 0) return
    tabs = tabs.map((x, i) =>
      i === idx && x.type === 'data' ? { ...x, offset: x.offset - PAGE } : x,
    )
    await loadDataTab(id)
  }

  async function nextDataPage(id: string) {
    const idx = tabs.findIndex((t) => t.id === id)
    if (idx < 0) return
    const t = tabs[idx]
    if (t.type !== 'data') return
    tabs = tabs.map((x, i) =>
      i === idx && x.type === 'data' ? { ...x, offset: x.offset + PAGE } : x,
    )
    await loadDataTab(id)
  }

  // 绑定 console 的 sql 到数组(Svelte 5 整体替换)
  function setConsoleSql(id: string, sql: string) {
    tabs = tabs.map((x) =>
      x.id === id && x.type === 'console' ? { ...x, sql } : x,
    )
  }
</script>

<div class="layout">
  <!-- 顶栏:品牌 + 当前连接指示(查询改由右键库创建) -->
  <header class="topbar">
    <span class="brand">octodb</span>
    <span class="conn-indicator">{activeConnName ? `${activeDriverLabel} · ${activeConnName}` : '未连接'}</span>
    <button class="fs-toggle" onclick={toggleFullscreen} title="切换全屏">
      {isFullscreen ? '退出全屏' : '全屏'}
    </button>
  </header>

  <div class="body">
    <!-- 侧栏:连接列表 + 表树(扁平,不显示 schema 层;将来抽 ConnectionTree.svelte) -->
    <aside class="sidebar">
      <button class="btn-newconn" onclick={openDialogNew}>+ 新建连接</button>

      <div class="side-title">连接</div>
      {#if savedConnections.length}
        <ul class="conns">
          {#each savedConnections as c (c.name)}
            <li class:active={activeConnName === c.name}>
              <div class="conn-row">
                <button class="node name" onclick={() => openConnection(c.name)} disabled={connecting} title="连接 / 展开 / 收起">
                  <span class="caret">{expandedConns.has(c.name) ? '▼' : '▸'}</span>
                  {c.name}
                </button>
                {#if activeConnName === c.name}
                  <button class="del" title="断开连接" onclick={disconnect}>⏻</button>
                {/if}
                <button class="del" title="编辑" onclick={() => openDialogEdit(c)}>✎</button>
                <button class="del" title="删除" onclick={() => remove(c.name)}>✕</button>
              </div>
              {#if activeConnName === c.name && expandedConns.has(c.name) && schemasLoaded}
                <ul class="schemas">
                  {#each schemas as s (s.name)}
                    <li>
                      <button
                        class="node sname"
                        onclick={() => toggleSchema(s.name)}
                        oncontextmenu={(e) => openSchemaMenu(e, c.name, s.name)}
                        title="展开/收起(右键 → 新建查询)"
                      >
                        <span class="caret">{expandedSchemas.has(s.name) ? '▼' : '▸'}</span>
                        {s.name}
                      </button>
                      {#if expandedSchemas.has(s.name)}
                        <ul class="tables">
                          {#if schemaLoading.has(s.name)}
                            <li class="hint">加载中…</li>
                          {:else if (tablesBySchema[s.name]?.length ?? 0) === 0}
                            <li class="hint">无表</li>
                          {:else}
                            {#each tablesBySchema[s.name] ?? [] as t (s.name + '.' + t.name)}
                              <li>
                                <button class="node tname" onclick={() => openDataTab(s.name, t.name)} title="查看数据/结构">
                                  {t.name}
                                  {#if t.type === 'VIEW'}<span class="muted">view</span>{/if}
                                </button>
                              </li>
                            {/each}
                          {/if}
                        </ul>
                      {/if}
                    </li>
                  {/each}
                  {#if schemas.length === 0}
                    <li class="hint">无 database</li>
                  {/if}
                </ul>
              {/if}
            </li>
          {/each}
        </ul>
      {:else}
        <div class="hint">无已保存连接</div>
      {/if}
    </aside>

    <main class="content">
      <!-- 标签栏(将来抽 TabBar.svelte):真正生效,点标签 activate、× 关闭 -->
      {#if tabs.length}
        <div class="tabbar">
          {#each tabs as t (t.id)}
            <button class="tab" class:active={activeTabId === t.id} onclick={() => activateTab(t.id)}>
              {t.title}
              <span
                class="tab-close"
                role="button"
                tabindex="0"
                onclick={(e) => { e.stopPropagation(); closeTab(t.id) }}
                onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); closeTab(t.id) } }}>×</span
              >
            </button>
          {/each}
        </div>
      {/if}

      <!-- 工作区:按 activeTab 渲染 -->
      {#if !activeTab}
        <!-- 空态提示 -->
        <div class="empty">展开连接 → 右键库 → 新建查询</div>
      {:else if activeTab.type === 'console'}
        <!-- console 标签:SQL 编辑器 + Run + 结果(将来抽 QueryEditor.svelte) -->
        {@const ct = activeTab}
        <section class="console-pane">
          <!-- 工具栏:执行按钮在顶部,贴近语句 -->
          <div class="editor-toolbar">
            <button class="btn" onclick={runActiveConsole} disabled={connecting || ct.running}>
              {ct.running ? '执行中…' : '执行 ▶'}
            </button>
            {#if ct.running}
              <button class="btn btn-danger" onclick={cancelActiveConsole} title="终止当前查询">
                终止 ⏹
              </button>
            {/if}
            <span class="toolbar-hint">{ct.connName}</span>
          </div>

          <!-- SQL 编辑器:CodeMirror 6,按连接驱动类型补全关键字/表名/列名;Ctrl/Cmd+Enter 运行 -->
          <div class="sql-input">
            <QueryEditor
              sql={ct.sql}
              driver={connDriver(ct.connName)}
              tables={sqlSchema[ct.schema] ?? {}}
              oninput={(v) => setConsoleSql(ct.id, v)}
              onrun={runActiveConsole}
            />
          </div>

          <!-- 结果区:每次查询新增一个结果子标签,可切换、× 关闭,不覆盖历史 -->
          {#if ct.results.length}
            {@const active = ct.results.find((r) => r.id === ct.activeResultId) ?? ct.results[ct.results.length - 1]}
            <div class="result-area">
              <div class="result-tabs">
                {#each ct.results as r, i (r.id)}
                  <button
                    class="result-tab"
                    class:active={ct.activeResultId === r.id}
                    onclick={() => switchResult(ct.id, r.id)}
                    title={r.result.truncated ? '结果已截断(仅前 1000 行)' : `${r.result.count} 行`}
                  >
                    R{i + 1}<span class="muted"> · {r.result.count}</span>
                    <span
                      class="rtab-close"
                      role="button"
                      tabindex="0"
                      onclick={(e) => {
                        e.stopPropagation()
                        closeResult(ct.id, r.id)
                      }}
                      onkeydown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          e.stopPropagation()
                          closeResult(ct.id, r.id)
                        }
                      }}>×</span>
                  </button>
                {/each}
              </div>
              {#if active}
                <div class="meta">{active.result.count} 行 · 耗时 {active.result.elapsed}{#if active.result.truncated} · <span class="warn">结果已截断(仅前 1000 行,更多用 LIMIT/OFFSET)</span>{/if}</div>
                <table>
                  <thead>
                    <tr>{#each active.result.columns as c}<th>{c}</th>{/each}</tr>
                  </thead>
                  <tbody>
                    {#each active.result.rows as row}
                      <tr>{#each row as cell}<td>{cell ?? 'NULL'}</td>{/each}</tr>
                    {/each}
                  </tbody>
                </table>
              {/if}
            </div>
          {/if}
        </section>
      {:else if activeTab.type === 'data'}
        <!-- data 标签:数据/结构切换 + 表格 + 分页(将来抽 DataGrid/StructureView) -->
        {@const dt = activeTab}
        <section class="data-pane">
          <div class="meta">
            {dt.schema}.{dt.table}
            <span class="view-switch">
              <button class="btn-sm" class:active={dt.view === 'data'} onclick={() => setDataView(dt.id, 'data')}>数据</button>
              <button class="btn-sm" class:active={dt.view === 'structure'} onclick={() => setDataView(dt.id, 'structure')}>结构</button>
              <button class="btn-sm" class:active={dt.view === 'ddl'} onclick={() => setDataView(dt.id, 'ddl')}>DDL</button>
            </span>
          </div>

          {#if dt.view === 'data'}
            {#if dt.result}
              <table>
                <thead>
                  <tr>{#each dt.result.columns as c}<th>{c}</th>{/each}</tr>
                </thead>
                <tbody>
                  {#each dt.result.rows as row}
                    <tr>{#each row as cell}<td>{cell ?? 'NULL'}</td>{/each}</tr>
                  {/each}
                </tbody>
              </table>
              <div class="pager">
                <button class="btn-sm" onclick={() => prevDataPage(dt.id)} disabled={dt.offset === 0 || dt.loading}>上一页</button>
                第 {(dt.offset / PAGE) + 1} 页
                <button class="btn-sm" onclick={() => nextDataPage(dt.id)} disabled={(dt.result.count < PAGE) || dt.loading}>下一页</button>
              </div>
            {:else if dt.loading}
              <div class="empty">加载中…</div>
            {/if}
          {:else if dt.view === 'structure'}
            <!-- 结构表:列名 / 类型 / 可空 -->
            <table class="structure">
              <thead>
                <tr><th>列名</th><th>类型</th><th>可空</th></tr>
              </thead>
              <tbody>
                {#each dt.structureCols as col}
                  <tr>
                    <td class="col-name">{col.name}</td>
                    <td class="dtype">{col.dataType}</td>
                    <td>{col.nullable ? '是' : '否'}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {:else if dt.view === 'ddl'}
            <!-- DDL:用 structureCols 重建 CREATE TABLE(列 / 类型 / NOT NULL) -->
            <pre class="ddl">{@html highlightSQL(buildDDL(dt.schema, dt.table, dt.structureCols, connDriver(dt.connName)))}</pre>
          {/if}
        </section>
      {/if}

      {#if statusMsg}<div class="status">✅ {statusMsg}</div>{/if}
      {#if errorMsg}<div class="error">❌ {errorMsg}</div>{/if}
    </main>
  </div><!-- /.body -->
</div>

<!-- 连接弹窗:父组件条件渲染控制显隐(Svelte 5,不用 new) -->
{#if dialogOpen}
  <ConnectionDialog
    mode={dialogMode}
    initial={editingConn}
    onSaved={onConnectionSaved}
    onCancel={closeDialog}
  />
{/if}

<!-- database 右键菜单:右键库 → 新建查询 -->
{#if contextMenu}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="ctx-backdrop"
    onclick={closeContextMenu}
    oncontextmenu={(e) => {
      e.preventDefault()
      closeContextMenu()
    }}
  ></div>
  <div class="ctx-menu" style="left:{contextMenu.x}px; top:{contextMenu.y}px">
    <button class="ctx-item" onclick={newQueryFromMenu}>
      📝 新建查询（{contextMenu.schema}）
    </button>
  </div>
{/if}

<style>
  :global(body) {
    margin: 0;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
    background: #fafafa;
    color: #222;
  }
  .layout {
    display: grid;
    grid-template-rows: 44px 1fr;
    height: 100vh;
  }
  .body {
    display: grid;
    grid-template-columns: 240px 1fr;
    min-height: 0;
  }
  .topbar {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 16px;
    background: #1f2937;
    color: #f9fafb;
    border-bottom: 1px solid #111827;
  }
  .brand {
    font-weight: 700;
    font-size: 15px;
    letter-spacing: 0.3px;
  }
  .conn-indicator {
    font-size: 12px;
    color: #d1d5db;
  }
  .fs-toggle {
    margin-left: auto;
    background: none;
    border: 1px solid transparent;
    color: #f9fafb;
    font-size: 12px;
    cursor: pointer;
    padding: 3px 10px;
    border-radius: 4px;
  }
  .fs-toggle:hover {
    background: rgba(255, 255, 255, 0.12);
  }
  /* 侧栏 */
  .sidebar {
    border-right: 1px solid #e5e7eb;
    background: #fff;
    overflow-y: auto;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .btn-newconn {
    padding: 6px 10px;
    border: 1px dashed #2563eb;
    border-radius: 4px;
    background: #eff6ff;
    color: #2563eb;
    font-size: 12px;
    cursor: pointer;
  }
  .btn-newconn:hover {
    background: #dbeafe;
  }
  .side-title {
    font-size: 11px;
    color: #6b7280;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    margin: 8px 0 4px;
  }
  ul {
    list-style: none;
    padding: 0;
    margin: 0;
  }
  .conns li {
    padding: 2px 4px;
    border-radius: 3px;
  }
  .conns li.active {
    background: #eff6ff;
  }
  .conn-row {
    display: flex;
    align-items: center;
    gap: 2px;
  }
  .conns .schemas {
    padding-left: 12px;
    padding-top: 2px;
  }
  .conns .tables {
    padding-left: 16px;
    padding-top: 2px;
  }
  .node.sname {
    font-weight: 600;
  }
  .conns .name {
    flex: 1;
  }
  .node {
    width: 100%;
    text-align: left;
    background: none;
    border: none;
    cursor: pointer;
    font-size: 13px;
    color: #374151;
    padding: 3px 6px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .node:hover {
    background: #f3f4f6;
  }
  .node:disabled {
    color: #9ca3af;
    cursor: default;
  }
  .node.tname:hover {
    color: #2563eb;
  }
  .caret {
    width: 12px;
    flex: 0 0 auto;
    text-align: center;
    color: #9ca3af;
    font-size: 10px;
  }
  .muted {
    color: #9ca3af;
    font-size: 10px;
  }
  .del {
    background: none;
    border: none;
    cursor: pointer;
    color: #9ca3af;
    font-size: 12px;
    padding: 2px 4px;
    border-radius: 3px;
  }
  .del:hover {
    color: #b91c1c;
    background: #fef2f2;
  }
  .hint {
    font-size: 12px;
    color: #9ca3af;
    padding: 4px;
  }

  /* 内容区 + 标签栏 */
  .content {
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .tabbar {
    display: flex;
    align-items: stretch;
    gap: 2px;
    padding: 6px 12px 0;
    background: #f3f4f6;
    border-bottom: 1px solid #e5e7eb;
  }
  .tab {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 10px;
    border: 1px solid #e5e7eb;
    border-bottom: none;
    border-radius: 4px 4px 0 0;
    background: #fff;
    cursor: pointer;
    font-size: 12px;
    color: #374151;
    max-width: 220px;
  }
  .tab.active {
    background: #2563eb;
    color: #fff;
    border-color: #2563eb;
  }
  .tab-close {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    border-radius: 3px;
    font-size: 13px;
    line-height: 1;
    color: #9ca3af;
  }
  .tab.active .tab-close {
    color: #e5e7eb;
  }
  .tab-close:hover {
    background: rgba(0, 0, 0, 0.08);
    color: #b91c1c;
  }

  /* 工作区内部块 */
  .console-pane,
  .data-pane {
    padding: 16px 20px;
  }
  .empty {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    color: #9ca3af;
    font-size: 13px;
  }
  /* console 区:纵向 flex 撑满工作区 = 顶部工具栏 + 大输入框 + 结果区 */
  .console-pane {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .editor-toolbar {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .editor-toolbar .btn {
    margin-top: 0;
  }
  .toolbar-hint {
    font-size: 12px;
    color: #6b7280;
  }
  .sql-input {
    flex: 1 1 auto;
    min-height: 220px;
    width: 100%;
    box-sizing: border-box;
  }
  .result-area {
    flex: 0 1 45%;
    min-height: 80px;
    overflow: auto;
  }
  .result-tabs {
    display: flex;
    flex: 0 0 auto;
    gap: 2px;
    margin-bottom: 8px;
    border-bottom: 1px solid #e5e7eb;
  }
  .result-tab {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 4px 10px;
    border: 1px solid #e5e7eb;
    border-bottom: none;
    border-radius: 4px 4px 0 0;
    background: #f9fafb;
    cursor: pointer;
    font-size: 12px;
    color: #374151;
    max-width: 200px;
  }
  .result-tab.active {
    background: #2563eb;
    color: #fff;
    border-color: #2563eb;
  }
  .result-tab.active .muted {
    color: #dbeafe;
  }
  .rtab-close {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 14px;
    height: 14px;
    border-radius: 3px;
    font-size: 13px;
    line-height: 1;
    color: #9ca3af;
  }
  .result-tab.active .rtab-close {
    color: #e5e7eb;
  }
  .rtab-close:hover {
    background: rgba(0, 0, 0, 0.08);
    color: #b91c1c;
  }
  .btn {
    margin-top: 8px;
    padding: 6px 18px;
    border: none;
    border-radius: 4px;
    background: #2563eb;
    color: #fff;
    font-size: 13px;
    cursor: pointer;
  }
  .btn:disabled {
    background: #9ca3af;
    cursor: default;
  }
  .btn-danger {
    background: #dc2626;
  }
  .btn-danger:hover {
    background: #b91c1c;
  }
  .view-switch {
    margin-left: 12px;
    display: inline-flex;
    gap: 4px;
  }
  .btn-sm {
    padding: 2px 10px;
    border: 1px solid #d1d5db;
    border-radius: 3px;
    background: #fff;
    color: #374151;
    font-size: 11px;
    cursor: pointer;
  }
  .btn-sm.active {
    background: #2563eb;
    color: #fff;
    border-color: #2563eb;
  }
  .ddl {
    margin: 0;
    padding: 12px 14px;
    background: #1f2937;
    color: #e5e7eb;
    border-radius: 4px;
    font-family: monospace;
    font-size: 13px;
    line-height: 1.6;
    text-align: left;
    white-space: pre;
    overflow-x: auto;
  }
  .ddl :global(.tok-kw) {
    color: #ff7b72;
  }
  .ddl :global(.tok-type) {
    color: #79c0ff;
  }
  .ddl :global(.tok-id) {
    color: #d2a8ff;
  }
  .ddl :global(.tok-str) {
    color: #7ee787;
  }
  .ddl :global(.tok-num) {
    color: #f0883e;
  }
  .ddl :global(.tok-punc) {
    color: #9ca3af;
  }
  .ddl :global(.tok-cmt) {
    color: #6b7280;
    font-style: italic;
  }
  .btn-sm:disabled {
    color: #9ca3af;
    cursor: default;
  }
  .pager {
    margin-top: 8px;
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: #6b7280;
  }
  .meta {
    font-size: 12px;
    color: #6b7280;
    margin-bottom: 8px;
    display: flex;
    align-items: center;
  }
  .warn {
    color: #b45309;
    font-weight: 600;
  }
  .status {
    margin: 0 20px 12px;
    padding: 8px 12px;
    background: #ecfdf5;
    color: #065f46;
    border: 1px solid #a7f3d0;
    border-radius: 4px;
    font-size: 12px;
  }
  .error {
    margin: 0 20px 12px;
    padding: 8px 12px;
    background: #fef2f2;
    color: #b91c1c;
    border: 1px solid #fecaca;
    border-radius: 4px;
    font-family: monospace;
    font-size: 12px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    background: #fff;
  }
  th,
  td {
    border: 1px solid #e5e7eb;
    padding: 6px 8px;
    text-align: left;
    font-size: 12px;
  }
  th {
    background: #f3f4f6;
    font-weight: 600;
  }
  td {
    font-family: monospace;
  }
  /* 结构表:列名 / 类型 对齐 */
  .structure .col-name {
    color: #374151;
    font-family: inherit;
  }
  .structure .dtype {
    color: #6b7280;
    font-family: monospace;
  }
  /* database 右键菜单 */
  .ctx-backdrop {
    position: fixed;
    inset: 0;
    z-index: 1100;
  }
  .ctx-menu {
    position: fixed;
    z-index: 1101;
    min-width: 160px;
    background: #fff;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.16);
    padding: 4px;
  }
  .ctx-item {
    display: block;
    width: 100%;
    text-align: left;
    background: none;
    border: none;
    border-radius: 4px;
    padding: 7px 10px;
    font-size: 13px;
    color: #374151;
    cursor: pointer;
  }
  .ctx-item:hover {
    background: #eff6ff;
    color: #2563eb;
  }
</style>
