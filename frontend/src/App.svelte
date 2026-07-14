<script lang="ts">
  import { onMount } from 'svelte'
  import {
    Connect,
    ConnectByName,
    DeleteConnection,
    ListConnections,
    RunQuery,
    SaveConnection,
  } from '../wailsjs/go/main/App.js'

  // 连接参数:中性占位符,真实信息(尤其密码)运行时输入,不入源码
  let connName = ''
  let host = 'localhost'
  let port = '5432'
  let database = 'postgres'
  let user = 'postgres'
  let password = ''
  let sslMode = 'disable'

  // 默认只读元数据查询
  let sql = 'SELECT version();'

  let connected = false
  let connecting = false
  let running = false
  let result: any = null // QueryResult
  let errorMsg = ''
  let statusMsg = ''
  let savedConnections: any[] = [] // SavedConnection[](无密码)

  onMount(loadConnections)

  async function loadConnections(): Promise<void> {
    try {
      savedConnections = await ListConnections()
    } catch (e: any) {
      errorMsg = '加载连接列表失败: ' + String(e?.message ?? e)
    }
  }

  function currentCfg() {
    return { host, port: Number(port), database, user, password, sslMode }
  }

  async function connect(): Promise<void> {
    connecting = true
    errorMsg = ''
    statusMsg = ''
    try {
      await Connect(currentCfg())
      connected = true
      statusMsg = `已连接 ${user}@${host}:${port}/${database}`
    } catch (e: any) {
      connected = false
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  async function connectByName(name: string): Promise<void> {
    connecting = true
    errorMsg = ''
    statusMsg = ''
    try {
      await ConnectByName(name)
      connected = true
      statusMsg = `已连接 [${name}]`
    } catch (e: any) {
      connected = false
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  async function save(): Promise<void> {
    errorMsg = ''
    statusMsg = ''
    if (!connName) {
      errorMsg = '请填写连接名'
      return
    }
    try {
      await SaveConnection(connName, currentCfg())
      statusMsg = `已保存连接 [${connName}]`
      await loadConnections()
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    }
  }

  async function remove(name: string): Promise<void> {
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

  async function run(): Promise<void> {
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
</script>

<main>
  <h1>octodb · PostgreSQL <span class="tag">只读</span></h1>

  {#if savedConnections.length}
    <section class="list">
      <div class="list-title">已保存连接</div>
      <ul>
        {#each savedConnections as c}
          <li>
            <button class="link" on:click={() => connectByName(c.name)} disabled={connecting}>
              {c.name} <span class="muted">{c.user}@{c.host}:{c.port}/{c.database}</span>
            </button>
            <button class="del" on:click={() => remove(c.name)} title="删除">✕</button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  <section class="conn">
    <label class="field">名称<input bind:value={connName} placeholder="my-pg" /></label>
    <label class="field">Host<input bind:value={host} /></label>
    <label class="field">Port<input bind:value={port} /></label>
    <label class="field">Database<input bind:value={database} /></label>
    <label class="field">User<input bind:value={user} /></label>
    <label class="field">Password
      <input type="password" bind:value={password} placeholder="运行时粘贴,不入源码" />
    </label>
    <label class="field">SSLMode<input bind:value={sslMode} /></label>
    <div class="conn-actions">
      <button class="btn" on:click={connect} disabled={connecting}>
        {connecting ? '连接中…' : connected ? '重连' : 'Connect'}
      </button>
      <button class="btn btn-sec" on:click={save}>Save</button>
    </div>
  </section>

  {#if statusMsg}
    <div class="status">✅ {statusMsg}</div>
  {/if}
  {#if errorMsg}
    <div class="error">❌ {errorMsg}</div>
  {/if}

  <section class="sql">
    <textarea bind:value={sql} rows="3"></textarea>
    <button class="btn" on:click={run} disabled={!connected || running}>
      {running ? '执行中…' : 'Run'}
    </button>
  </section>

  {#if result}
    <div class="meta">{result.count} 行 · 耗时 {result.elapsed}</div>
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

<style>
  :global(body) {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
    background: #fafafa;
    color: #222;
  }
  main { max-width: 760px; margin: 0 auto; padding: 20px; }
  h1 { font-size: 18px; font-weight: 600; }
  .tag {
    font-size: 11px; color: #fff; background: #3b82f6;
    padding: 2px 6px; border-radius: 3px; vertical-align: middle;
  }
  .list {
    margin: 12px 0; padding: 10px 12px; background: #fff;
    border: 1px solid #e5e7eb; border-radius: 6px;
  }
  .list-title { font-size: 11px; color: #6b7280; margin-bottom: 6px; }
  .list ul { list-style: none; padding: 0; margin: 0; }
  .list li {
    display: flex; align-items: center; justify-content: space-between;
    padding: 4px 0; border-bottom: 1px solid #f3f4f6;
  }
  .list li:last-child { border-bottom: none; }
  .link {
    flex: 1; text-align: left; background: none; border: none; cursor: pointer;
    font-size: 13px; color: #2563eb; padding: 4px 0;
  }
  .link:hover { text-decoration: underline; }
  .link:disabled { color: #9ca3af; cursor: default; }
  .muted { color: #9ca3af; font-size: 11px; margin-left: 6px; }
  .del {
    background: none; border: none; cursor: pointer; color: #9ca3af;
    font-size: 13px; padding: 4px 6px; border-radius: 3px;
  }
  .del:hover { color: #b91c1c; background: #fef2f2; }
  .conn {
    display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 8px;
    margin: 16px 0; padding: 12px; background: #fff;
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
