<script lang="ts">
  import { onMount } from 'svelte'
  import {
    ConnectByName,
    DeleteConnection,
    Disconnect,
    DescribeTable,
    ListConnections,
    ListSchemas,
    ListTables,
    RunQuery,
    TableData,
  } from '../wailsjs/go/main/App.js'
  import type { main } from '../wailsjs/go/models'
  import ConnectionDialog from './ConnectionDialog.svelte'

  // ===== 全局状态(Svelte 5 runes:用 $state 声明,数组/对象改后整体替换)=====
  // 已保存连接列表(onMount 加载);保存/删除后刷新
  let savedConnections = $state<main.SavedConnection[]>([])
  // 当前后端实际活跃连接(单连接语义:后端 App.active 一次持有一个)
  let activeConnName = $state('')
  let connecting = $state(false)

  // 顶部 / 全局提示
  let errorMsg = $state('')
  let statusMsg = $state('')

  // ===== 树(始终反映 activeConnName;不显示 schema 层,表扁平列出)=====
  let schemas = $state<main.Schema[]>([]) // 内部用:遍历各 schema 取表
  let schemasLoaded = $state(false)
  let tables = $state<{ schema: string; name: string; type: string }[]>([])

  // ===== 工作区标签(数据模型见 PRD)=====
  // console=SQL+结果;data=数据/结构切换。connName 决定执行/重连目标。
  type Tab =
    | {
        id: string
        type: 'console'
        connName: string
        title: string
        sql: string
        result: main.QueryResult | null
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

  // ===== 连接弹窗状态(父组件条件渲染控制显隐)=====
  let dialogOpen = $state(false)
  let dialogMode = $state<'new' | 'edit'>('new')
  let editingConn = $state<main.SavedConnection | null>(null)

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
    tables = []
  }

  async function loadSchemas() {
    try {
      schemas = await ListSchemas()
      schemasLoaded = true
    } catch (e: any) {
      errorMsg = '加载 schema 失败: ' + String(e?.message ?? e)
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
      await loadAllTables()
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  // 连接后把所有用户 schema 的表扁平加载进 tables(不再按 schema 分层展示)。
  // 串行 await,避免单连接并发;每个表记住自己的 schema,点开照样能查。
  async function loadAllTables() {
    let out: { schema: string; name: string; type: string }[] = []
    for (const s of schemas) {
      try {
        const list = await ListTables(s.name)
        out = [...out, ...list.map((t) => ({ schema: s.name, name: t.name, type: t.type }))]
      } catch (e: any) {
        errorMsg = '加载表失败: ' + String(e?.message ?? e)
      }
    }
    tables = out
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

  // 点已保存连接名 → 连上 + 开/聚焦该连接第一个 console
  async function openConnection(name: string) {
    await ensureConnected(name)
    if (activeConnName !== name) return // 连接失败
    const connTabs = tabs.filter((t) => t.connName === name && t.type === 'console')
    if (connTabs.length === 0) {
      newConsole(name)
    } else {
      activeTabId = connTabs[0].id
    }
  }

  // 给指定连接建 console(Qn,n 为该连接已有 console 数 +1)
  // 不传 name 时用 activeConnName;无活跃连接不响应(按钮 disabled 已挡)
  function newConsole(name?: string) {
    const connName = name ?? activeConnName
    if (!connName) return
    const n = tabs.filter((t) => t.connName === connName && t.type === 'console').length + 1
    const tab: Tab = {
      id: `c${Date.now()}-${n}`,
      type: 'console',
      connName,
      title: `${connName}·Q${n}`,
      sql: 'SELECT version();',
      result: null,
    }
    tabs = [...tabs, tab]
    activeTabId = tab.id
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
  // 再 RunQuery,结果写回该 tab.result(Svelte 5 整体替换数组元素触发更新)。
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
      const result = await RunQuery(t.sql)
      tabs = tabs.map((x, i) =>
        i === idx ? { ...(x as typeof t), result, running: false } : x,
      )
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
      tabs = tabs.map((x, i) =>
        i === idx ? { ...(x as typeof t), result: null, running: false } : x,
      )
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

  // 标识符转义(双引号包裹,内部双引号转义)—— 拼接 DDL 用
  function quoteIdent(s: string): string {
    return '"' + String(s).replace(/"/g, '""') + '"'
  }

  // 用列元数据(列名 / 类型 / 可空)重建 CREATE TABLE,紧凑左对齐(不补空格)
  // 注:当前 DescribeTable 只返回这三项,故 DDL 不含 默认值 / 主键 / 约束 / 索引
  function buildDDL(schema: string, table: string, cols: main.Column[]): string {
    if (cols.length === 0) {
      return `CREATE TABLE ${quoteIdent(schema)}.${quoteIdent(table)} (\n);`
    }
    const lines = cols.map((col) => {
      const line = `  ${quoteIdent(col.name)} ${col.dataType}`
      return col.nullable ? line : `${line} NOT NULL`
    })
    return `CREATE TABLE ${quoteIdent(schema)}.${quoteIdent(table)} (\n${lines.join(',\n')}\n);`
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
  <!-- 顶栏:品牌 + 当前连接指示 + [+ 查询] -->
  <header class="topbar">
    <span class="brand">octodb</span>
    <span class="conn-indicator">{activeConnName || '未连接'}</span>
    <button
      class="btn-newquery"
      onclick={() => newConsole()}
      disabled={!activeConnName || connecting}>+ 查询</button
    >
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
                <span class="caret">{activeConnName === c.name ? '▼' : '▸'}</span>
                <button class="node name" onclick={() => openConnection(c.name)} disabled={connecting}>
                  {c.name}
                </button>
                {#if activeConnName === c.name}
                  <button class="del" title="断开连接" onclick={disconnect}>⏻</button>
                {/if}
                <button class="del" title="编辑" onclick={() => openDialogEdit(c)}>✎</button>
                <button class="del" title="删除" onclick={() => remove(c.name)}>✕</button>
              </div>
              {#if activeConnName === c.name && schemasLoaded}
                <ul class="tables">
                  {#each tables as t (t.schema + '.' + t.name)}
                    <li>
                      <button class="node tname" onclick={() => openDataTab(t.schema, t.name)} title="查看数据/结构">
                        {t.name}
                        {#if t.type === 'VIEW'}<span class="muted">view</span>{/if}
                      </button>
                    </li>
                  {/each}
                  {#if tables.length === 0}
                    <li class="hint">无表</li>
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
        <div class="empty">选择连接或新建查询</div>
      {:else if activeTab.type === 'console'}
        <!-- console 标签:SQL 编辑器 + Run + 结果(将来抽 QueryEditor.svelte) -->
        {@const ct = activeTab}
        <section class="console-pane">
          <!-- 工具栏:执行按钮在顶部,贴近语句 -->
          <div class="editor-toolbar">
            <button class="btn" onclick={runActiveConsole} disabled={connecting || ct.running}>
              {ct.running ? '执行中…' : '执行 ▶'}
            </button>
            <span class="toolbar-hint">{ct.connName}</span>
          </div>

          <!-- SQL 输入框:纵向加大,撑满上半区 -->
          <textarea
            class="sql-input"
            placeholder="输入 SQL,点「执行 ▶」或 Ctrl/Cmd+Enter 运行"
            value={ct.sql}
            oninput={(e) => setConsoleSql(ct.id, e.currentTarget.value)}
            onkeydown={(e) => {
              if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                e.preventDefault()
                runActiveConsole()
              }
            }}
          ></textarea>

          <!-- 结果区:独立滚动,不挤压输入框 -->
          {#if ct.result}
            <div class="result-area">
              <div class="meta">{ct.result.count} 行 · 耗时 {ct.result.elapsed}</div>
              <table>
                <thead>
                  <tr>{#each ct.result.columns as c}<th>{c}</th>{/each}</tr>
                </thead>
                <tbody>
                  {#each ct.result.rows as row}
                    <tr>{#each row as cell}<td>{cell ?? 'NULL'}</td>{/each}</tr>
                  {/each}
                </tbody>
              </table>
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
            <pre class="ddl">{@html highlightSQL(buildDDL(dt.schema, dt.table, dt.structureCols))}</pre>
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
  .btn-newquery {
    margin-left: auto;
    padding: 4px 12px;
    border: none;
    border-radius: 4px;
    background: #2563eb;
    color: #fff;
    font-size: 12px;
    cursor: pointer;
  }
  .btn-newquery:hover {
    background: #1d4ed8;
  }
  .btn-newquery:disabled {
    background: #374151;
    color: #9ca3af;
    cursor: default;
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
  .conns .tables {
    padding-left: 16px;
    padding-top: 2px;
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
    padding: 10px;
    border: 1px solid #d1d5db;
    border-radius: 4px;
    font-family: monospace;
    font-size: 13px;
    line-height: 1.5;
    resize: vertical;
  }
  .result-area {
    flex: 0 1 45%;
    min-height: 80px;
    overflow: auto;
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
</style>
