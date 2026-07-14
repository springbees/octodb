<script lang="ts">
  import { Connect, RunQuery } from '../wailsjs/go/main/App.js'

  // 连接参数:中性占位符,真实信息(尤其密码)运行时输入,不入源码
  let host = 'localhost'
  let port = '5432'
  let database = 'postgres'
  let user = 'postgres'
  let password = ''
  let sslMode = 'disable'

  // 默认只读元数据查询——只验证读取链路,不碰写操作
  let sql = 'SELECT version();'

  let connected = false
  let connecting = false
  let running = false
  let result: any = null // QueryResult
  let errorMsg = ''
  let statusMsg = ''

  // 建立连接:成功后置 connected,后续 RunQuery 复用同一条连接(后端 App.active)
  async function connect(): Promise<void> {
    connecting = true
    errorMsg = ''
    statusMsg = ''
    try {
      await Connect({ host, port: Number(port), database, user, password, sslMode })
      connected = true
      statusMsg = `已连接 ${user}@${host}:${port}/${database}`
    } catch (e: any) {
      connected = false
      errorMsg = String(e?.message ?? e)
    } finally {
      connecting = false
    }
  }

  // 执行查询:错误经 Wails 转成 reject,这里 catch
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

  <section class="conn">
    <label class="field">Host<input bind:value={host} /></label>
    <label class="field">Port<input bind:value={port} /></label>
    <label class="field">Database<input bind:value={database} /></label>
    <label class="field">User<input bind:value={user} /></label>
    <label class="field">Password
      <input type="password" bind:value={password} placeholder="运行时粘贴,不入源码" />
    </label>
    <label class="field">SSLMode<input bind:value={sslMode} /></label>
    <div class="conn-action">
      <button class="btn" on:click={connect} disabled={connecting}>
        {connecting ? '连接中…' : connected ? '重连' : 'Connect'}
      </button>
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
  .conn-action { display: flex; align-items: flex-end; }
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
