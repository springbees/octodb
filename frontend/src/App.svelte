<script lang="ts">
  import { onMount } from 'svelte'
  import {
    Connect,
    ConnectByName,
    DeleteConnection,
    DescribeTable,
    ListConnections,
    ListSchemas,
    ListTables,
    RunQuery,
    SaveConnection,
    TableData,
  } from '../wailsjs/go/main/App.js'

  // 连接表单:占位符,真实信息(尤其密码)运行时输入,不入源码
  let connName = ''
  let host = 'localhost'
  let port = '5432'
  let database = 'postgres'
  let user = 'postgres'
  let password = ''
  let sslMode = 'disable'

  let sql = 'SELECT version();'

  let connected = false
  let activeName = ''
  let connecting = false
  let running = false
  let result: any = null
  let errorMsg = ''
  let statusMsg = ''
  let savedConnections: any[] = []

  // 树状态(懒加载 + 展开)
  let schemas: any[] = []
  let schemasLoaded = false
  let expandedSchemas = new Set<string>()
  let tablesBySchema: Record<string, any[]> = {}
  let expandedTables = new Set<string>()
  let columnsByKey: Record<string, any[]> = {}

  // 数据查看(分页):点表名查看数据,OFFSET/LIMIT 翻页
  const PAGE = 50
  let currentTable: { schema: string; table: string; offset: number } | null = null

  onMount(loadConnections)

  function cfg() {
    return { host, port: Number(port), database, user, password, sslMode }
  }

  function resetTree() {
    schemas = []
    schemasLoaded = false
    expandedSchemas = new Set()
    tablesBySchema = {}
    expandedTables = new Set()
    columnsByKey = {}
  }

  async function loadConnections() {
    try {
      savedConnections = await ListConnections()
    } catch (e: any) {
      errorMsg = '加载连接列表失败: ' + String(e?.message ?? e)
    }
  }

  async function loadSchemas() {
    try {
      schemas = await ListSchemas()
      schemasLoaded = true
    } catch (e: any) {
      errorMsg = '加载 schema 失败: ' + String(e?.message ?? e)
    }
  }

  async function connect() {
    connecting = true
    errorMsg = ''
    statusMsg = ''
    try {
      await Connect(cfg())
      connected = true
      activeName = connName || `${user}@${host}`
      statusMsg = `已连接 ${activeName}`
      resetTree()
      await loadSchemas()
    } catch (e: any) {
      connected = false
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  async function connectByName(name: string) {
    connecting = true
    errorMsg = ''
    statusMsg = ''
    try {
      await ConnectByName(name)
      connected = true
      activeName = name
      statusMsg = `已连接 [${name}]`
      resetTree()
      await loadSchemas()
    } catch (e: any) {
      connected = false
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  async function toggleSchema(name: string) {
    if (expandedSchemas.has(name)) {
      expandedSchemas.delete(name)
      expandedSchemas = new Set(expandedSchemas)
      return
    }
    if (!tablesBySchema[name]) {
      try {
        tablesBySchema[name] = await ListTables(name)
      } catch (e: any) {
        errorMsg = '加载表失败: ' + String(e?.message ?? e)
        return
      }
    }
    expandedSchemas.add(name)
    expandedSchemas = new Set(expandedSchemas)
  }

  async function toggleTable(schema: string, table: string) {
    const key = `${schema}.${table}`
    if (expandedTables.has(key)) {
      expandedTables.delete(key)
      expandedTables = new Set(expandedTables)
      return
    }
    if (!columnsByKey[key]) {
      try {
        columnsByKey[key] = await DescribeTable(schema, table)
      } catch (e: any) {
        errorMsg = '加载列失败: ' + String(e?.message ?? e)
        return
      }
    }
    expandedTables.add(key)
    expandedTables = new Set(expandedTables)
  }

  async function save() {
    errorMsg = ''
    statusMsg = ''
    if (!connName) {
      errorMsg = '请填写连接名'
      return
    }
    try {
      await SaveConnection(connName, cfg())
      statusMsg = `已保存连接 [${connName}]`
      await loadConnections()
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    }
  }

  async function remove(name: string) {
    errorMsg = ''
    statusMsg = ''
    try {
      await DeleteConnection(name)
      statusMsg = `已删除连接 [${name}]`
      await loadConnections()
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    }
  }

  async function run() {
    currentTable = null
    running = true
    errorMsg = ''
    result = null
    try {
      result = await RunQuery(sql)
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    } finally {
      running = false
    }
  }

  async function viewTable(schema: string, table: string) {
    currentTable = { schema, table, offset: 0 }
    await loadPage()
  }

  async function loadPage() {
    if (!currentTable) return
    running = true
    errorMsg = ''
    result = null
    try {
      result = await TableData(currentTable.schema, currentTable.table, currentTable.offset, PAGE)
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    } finally {
      running = false
    }
  }

  async function prevPage() {
    if (!currentTable || currentTable.offset === 0) return
    currentTable = { ...currentTable, offset: currentTable.offset - PAGE }
    await loadPage()
  }

  async function nextPage() {
    if (!currentTable) return
    currentTable = { ...currentTable, offset: currentTable.offset + PAGE }
    await loadPage()
  }
</script>

<div class="layout">
  <aside class="sidebar">
    <div class="side-title">连接</div>
    {#if savedConnections.length}
      <ul class="conns">
        {#each savedConnections as c}
          <li class:active={activeName === c.name}>
            <button class="node" on:click={() => connectByName(c.name)} disabled={connecting}>
              {c.name}
            </button>
            <button class="del" on:click={() => remove(c.name)} title="删除">✕</button>
          </li>
        {/each}
      </ul>
    {:else}
      <div class="hint">无已保存连接</div>
    {/if}

    {#if connected && schemasLoaded}
      <div class="side-title">Schema</div>
      <ul class="tree">
        {#each schemas as s}
          <li>
            <button class="node" on:click={() => toggleSchema(s.name)}>
              <span class="caret">{expandedSchemas.has(s.name) ? '▼' : '▶'}</span>{s.name}
            </button>
            {#if expandedSchemas.has(s.name) && tablesBySchema[s.name]}
              <ul>
                {#each tablesBySchema[s.name] as t}
                  {@const tkey = `${s.name}.${t.name}`}
                  <li>
                    <div class="trow">
                      <button class="caret-btn" on:click={() => toggleTable(s.name, t.name)} title="展开列">
                        {expandedTables.has(tkey) ? '▼' : '▶'}
                      </button>
                      <button class="node tname" on:click={() => viewTable(s.name, t.name)} title="查看数据">
                        {t.name}
                        {#if t.type === 'VIEW'}<span class="muted">view</span>{/if}
                      </button>
                    </div>
                    {#if expandedTables.has(tkey) && columnsByKey[tkey]}
                      <ul>
                        {#each columnsByKey[tkey] as col}
                          <li class="col">
                            <span class="col-name">{col.name}</span>
                            <span class="dtype">{col.dataType}</span>
                            {#if !col.nullable}<span class="muted">NN</span>{/if}
                          </li>
                        {/each}
                      </ul>
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </aside>

  <main class="content">
    <h1>octodb · PostgreSQL <span class="tag">只读</span></h1>

    <section class="conn">
      <label class="field">名称<input bind:value={connName} placeholder="my-pg" /></label>
      <label class="field">Host<input bind:value={host} /></label>
      <label class="field">Port<input bind:value={port} /></label>
      <label class="field">Database<input bind:value={database} /></label>
      <label class="field">User<input bind:value={user} /></label>
      <label class="field">Password
        <input type="password" bind:value={password} placeholder="运行时粘贴" />
      </label>
      <label class="field">SSLMode<input bind:value={sslMode} /></label>
      <div class="conn-actions">
        <button class="btn" on:click={connect} disabled={connecting}>
          {connecting ? '连接中…' : connected ? '重连' : 'Connect'}
        </button>
        <button class="btn btn-sec" on:click={save}>Save</button>
      </div>
    </section>

    {#if statusMsg}<div class="status">✅ {statusMsg}</div>{/if}
    {#if errorMsg}<div class="error">❌ {errorMsg}</div>{/if}

    <section class="sql">
      <textarea bind:value={sql} rows="3"></textarea>
      <button class="btn" on:click={run} disabled={!connected || running}>
        {running ? '执行中…' : 'Run'}
      </button>
    </section>

    {#if result}
      <div class="meta">
        {#if currentTable}{currentTable.schema}.{currentTable.table} · {/if}{result.count} 行 · 耗时 {result.elapsed}
        {#if currentTable}
          <span class="pager">
            <button class="btn-sm" on:click={prevPage} disabled={currentTable.offset === 0 || running}>上一页</button>
            第 {currentTable.offset / PAGE + 1} 页
            <button class="btn-sm" on:click={nextPage} disabled={result.count < PAGE || running}>下一页</button>
          </span>
        {/if}
      </div>
      <table>
        <thead>
          <tr>{#each result.columns as c}<th>{c}</th>{/each}</tr>
        </thead>
        <tbody>
          {#each result.rows as row}
            <tr>{#each row as cell}<td>{cell ?? 'NULL'}</td>{/each}</tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </main>
</div>

<style>
  :global(body) {
    margin: 0;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
    background: #fafafa;
    color: #222;
  }
  .layout {
    display: grid;
    grid-template-columns: 240px 1fr;
    height: 100vh;
  }
  .sidebar {
    border-right: 1px solid #e5e7eb;
    background: #fff;
    overflow-y: auto;
    padding: 12px;
  }
  .content {
    overflow-y: auto;
    padding: 20px;
  }
  h1 { font-size: 18px; font-weight: 600; margin: 0 0 12px; }
  .tag {
    font-size: 11px; color: #fff; background: #3b82f6;
    padding: 2px 6px; border-radius: 3px; vertical-align: middle;
  }
  .side-title {
    font-size: 11px; color: #6b7280; text-transform: uppercase;
    letter-spacing: 0.5px; margin: 8px 0 4px;
  }
  ul { list-style: none; padding: 0; margin: 0; }
  .conns li {
    display: flex; align-items: center; justify-content: space-between;
    padding: 3px 4px; border-radius: 3px;
  }
  .conns li.active { background: #eff6ff; }
  .tree ul { padding-left: 14px; }
  .node {
    flex: 1; text-align: left; background: none; border: none; cursor: pointer;
    font-size: 13px; color: #374151; padding: 3px 4px; border-radius: 3px;
    display: flex; align-items: center; gap: 4px;
  }
  .node:hover { background: #f3f4f6; }
  .node:disabled { color: #9ca3af; cursor: default; }
  .tname:hover { color: #2563eb; }
  .caret { width: 10px; color: #9ca3af; font-size: 9px; }
  .caret-btn {
    background: none; border: none; cursor: pointer; color: #9ca3af;
    font-size: 9px; padding: 3px 2px; width: 14px;
  }
  .caret-btn:hover { color: #374151; }
  .trow { display: flex; align-items: center; }
  .col {
    display: flex; gap: 6px; padding: 2px 4px 2px 28px;
    font-size: 12px; color: #6b7280;
  }
  .col-name { color: #374151; }
  .dtype { color: #9ca3af; font-family: monospace; }
  .muted { color: #9ca3af; font-size: 10px; }
  .del {
    background: none; border: none; cursor: pointer; color: #9ca3af;
    font-size: 12px; padding: 2px 4px; border-radius: 3px;
  }
  .del:hover { color: #b91c1c; background: #fef2f2; }
  .hint { font-size: 12px; color: #9ca3af; padding: 4px; }
  .conn {
    display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 8px;
    margin: 12px 0; padding: 12px; background: #fff;
    border: 1px solid #e5e7eb; border-radius: 6px;
  }
  .field {
    display: flex; flex-direction: column; gap: 2px;
    font-size: 11px; color: #6b7280;
  }
  .field input {
    width: 100%; box-sizing: border-box; padding: 5px 8px;
    border: 1px solid #d1d5db; border-radius: 4px; font-size: 13px; color: #222;
  }
  .conn-actions { display: flex; align-items: flex-end; gap: 6px; }
  .sql { margin-bottom: 16px; }
  .sql textarea {
    width: 100%; box-sizing: border-box; padding: 8px;
    border: 1px solid #d1d5db; border-radius: 4px; font-family: monospace; font-size: 13px;
  }
  .btn {
    margin-top: 8px; padding: 6px 18px; border: none; border-radius: 4px;
    background: #2563eb; color: #fff; font-size: 13px; cursor: pointer;
  }
  .btn:disabled { background: #9ca3af; cursor: default; }
  .btn-sec { background: #6b7280; }
  .btn-sm {
    padding: 2px 8px; border: 1px solid #d1d5db; border-radius: 3px;
    background: #fff; color: #374151; font-size: 11px; cursor: pointer; margin: 0 4px;
  }
  .btn-sm:disabled { color: #9ca3af; cursor: default; }
  .pager { margin-left: 8px; }
  .status {
    padding: 8px 12px; background: #ecfdf5; color: #065f46;
    border: 1px solid #a7f3d0; border-radius: 4px; font-size: 12px; margin-bottom: 12px;
  }
  .error {
    padding: 8px 12px; background: #fef2f2; color: #b91c1c;
    border: 1px solid #fecaca; border-radius: 4px; font-family: monospace; font-size: 12px;
  }
  .meta { font-size: 12px; color: #6b7280; margin-bottom: 6px; }
  table { width: 100%; border-collapse: collapse; background: #fff; }
  th, td { border: 1px solid #e5e7eb; padding: 6px 8px; text-align: left; font-size: 12px; }
  th { background: #f3f4f6; font-weight: 600; }
  td { font-family: monospace; }
</style>
