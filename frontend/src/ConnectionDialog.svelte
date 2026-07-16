<script lang="ts">
  import { untrack } from 'svelte'
  import { SaveConnection } from '../wailsjs/go/main/App.js'
  import type { main } from '../wailsjs/go/models'

  // Svelte 5:用 $props() 接收父组件控制(显隐 + 模式 + 预填值)。
  // 不用 new 实例化,由父组件条件渲染控制挂载/卸载。
  let {
    mode,                 // 'new' | 'edit'
    initial,              // 编辑模式时预填的 SavedConnection(新建时 null)
    onSaved,              // 保存成功回调(父组件负责关弹窗 + 刷新列表)
    onCancel,             // 取消回调(父组件关弹窗)
  }: {
    mode: 'new' | 'edit'
    initial: main.SavedConnection | null
    onSaved: () => void
    onCancel: () => void
  } = $props()

  // 数据库类型 → 连接参数默认值表(DBeaver 式:切库类型时按驱动重置连接参数)
  const DRIVER_DEFAULTS: Record<
    string,
    { port: string; database: string; user: string; sslMode: string }
  > = {
    postgresql: { port: '5432', database: 'postgres', user: 'postgres', sslMode: 'disable' },
    mysql: { port: '3306', database: '', user: 'root', sslMode: 'disable' },
  }

  // 弹窗表单本地状态(driver + 原 7 个字段)。
  // 本组件由父组件条件渲染控制挂载,每次打开是全新实例,字段取初值一次即可。
  // untrack 一次性读取 props,避免 state_referenced_locally 警告。
  // edit 模式取 initial 值;new 模式取 postgresql 默认值(向后兼容)。
  const initDriver = untrack(() =>
    mode === 'edit' && initial ? initial.driver ?? 'postgresql' : 'postgresql',
  )
  const initDefaults = DRIVER_DEFAULTS[initDriver]!
  let driver = $state(initDriver)
  let name = $state(untrack(() => (mode === 'edit' && initial ? initial.name : '')))
  let host = $state(untrack(() => (mode === 'edit' && initial ? initial.host : 'localhost')))
  let port = $state(
    untrack(() => (mode === 'edit' && initial ? String(initial.port) : initDefaults.port)),
  )
  let database = $state(
    untrack(() => (mode === 'edit' && initial ? initial.database : initDefaults.database)),
  )
  let user = $state(
    untrack(() => (mode === 'edit' && initial ? initial.user : initDefaults.user)),
  )
  let password = $state('') // 密码永不预填;编辑不改密则留空
  let sslMode = $state(
    untrack(() => (mode === 'edit' && initial ? initial.sslMode : initDefaults.sslMode)),
  )

  let saving = $state(false)
  let errorMsg = $state('')

  // 切换数据库类型:DBeaver 式常见行为——重置连接参数为新驱动的默认值,
  // 保留 host / name / password(用户手填的不动)。
  function onDriverChange(e: Event) {
    driver = (e.currentTarget as HTMLSelectElement).value
    const d = DRIVER_DEFAULTS[driver]
    if (!d) return
    port = d.port
    database = d.database
    user = d.user
    sslMode = d.sslMode
  }

  // 组装 ConnConfig。注意 Port 是数字。
  function cfg(): main.ConnConfig {
    return {
      driver,
      host,
      port: Number(port),
      database,
      user,
      password,
      sslMode,
    }
  }

  // 保存连接(新建/编辑统一走 SaveConnection,按 name 去重)。
  // 编辑模式下用户改了 name 视为"另存为新名";name 空则报错。
  async function submit() {
    errorMsg = ''
    if (!name.trim()) {
      errorMsg = '请填写连接名'
      return
    }
    saving = true
    try {
      await SaveConnection(name.trim(), cfg())
      onSaved()
    } catch (e: any) {
      errorMsg = String(e?.message ?? e)
    } finally {
      saving = false
    }
  }
</script>

<!-- 连接弹窗:固定遮罩 + 居中卡片。样式沿用现有配色。 -->
<div
  class="overlay"
  role="presentation"
  onclick={(e) => e.target === e.currentTarget && onCancel()}
>
  <div class="dialog" role="dialog" aria-modal="true">
    <div class="dialog-title">{mode === 'edit' ? '编辑连接' : '新建连接'}</div>

    <div class="grid">
      <label class="field field-full">数据库类型
        <select value={driver} onchange={onDriverChange}>
          <option value="postgresql">PostgreSQL</option>
          <option value="mysql">MySQL</option>
        </select>
      </label>
      <label class="field">名称
        <input bind:value={name} placeholder="my-pg" />
      </label>
      <label class="field">Host
        <input bind:value={host} />
      </label>
      <label class="field">Port
        <input bind:value={port} />
      </label>
      <label class="field">Database
        <input bind:value={database} />
      </label>
      <label class="field">User
        <input bind:value={user} />
      </label>
      <label class="field">Password
        <input
          type="password"
          bind:value={password}
          placeholder={mode === 'edit' ? '不变则留空' : '运行时粘贴'}
        />
      </label>
      <label class="field">SSLMode
        <input bind:value={sslMode} />
      </label>
    </div>

    {#if errorMsg}<div class="error">❌ {errorMsg}</div>{/if}

    <div class="actions">
      <button class="btn btn-sec" onclick={onCancel} disabled={saving}>取消</button>
      <button class="btn" onclick={submit} disabled={saving}>
        {saving ? '保存中…' : '保存'}
      </button>
    </div>
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.45);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 1000;
  }
  .dialog {
    width: 460px;
    max-width: calc(100vw - 32px);
    background: #fff;
    border-radius: 8px;
    border: 1px solid #e5e7eb;
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.18);
    padding: 16px 18px;
  }
  .dialog-title {
    font-size: 15px;
    font-weight: 600;
    margin-bottom: 12px;
    color: #111827;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 11px;
    color: #6b7280;
  }
  .field-full {
    grid-column: 1 / -1;
  }
  .field select {
    width: 100%;
    box-sizing: border-box;
    padding: 5px 8px;
    border: 1px solid #d1d5db;
    border-radius: 4px;
    font-size: 13px;
    color: #222;
    background: #fff;
  }
  .field input {
    width: 100%;
    box-sizing: border-box;
    padding: 5px 8px;
    border: 1px solid #d1d5db;
    border-radius: 4px;
    font-size: 13px;
    color: #222;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 14px;
  }
  .btn {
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
  .btn-sec {
    background: #6b7280;
  }
  .error {
    margin-top: 10px;
    padding: 8px 12px;
    background: #fef2f2;
    color: #b91c1c;
    border: 1px solid #fecaca;
    border-radius: 4px;
    font-family: monospace;
    font-size: 12px;
  }
</style>
