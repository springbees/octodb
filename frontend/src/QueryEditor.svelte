<script lang="ts">
  import { untrack } from 'svelte'
  import { basicSetup, EditorView } from 'codemirror'
  import { EditorState, Compartment } from '@codemirror/state'
  import { keymap } from '@codemirror/view'
  import { sql, PostgreSQL, MySQL, type SQLDialect } from '@codemirror/lang-sql'

  // Svelte 5:用 $props() 接收父组件传入;CM 持有文档,父组件通过 oninput 拿到变更。
  let {
    sql: sqlProp,
    driver,
    tables = {},
    oninput,
    onrun,
  }: {
    sql: string
    driver: string
    tables?: Record<string, string[]>
    oninput?: (v: string) => void
    onrun?: () => void
  } = $props()

  let host: HTMLElement
  let view: EditorView
  // 语言扩展(方言 + 补全表)用 Compartment 包裹,driver/tables 变化时 reconfigure。
  const langComp = new Compartment()

  // 驱动 → CodeMirror SQL 方言;未知驱动兜底 PostgreSQL。
  function dialectFor(d: string): SQLDialect {
    return d === 'mysql' ? MySQL : PostgreSQL
  }

  // 构造 SQL 语言扩展:方言 + 关键字大写 + schema(表名→列名,供 FROM 与 table.col 补全)。
  function makeLang() {
    return sql({ dialect: dialectFor(driver), schema: tables, upperCaseKeywords: true })
  }

  // 浅色主题,贴合 octodb 现有配色。
  const theme = EditorView.theme({
    '&': { height: '100%', fontSize: '13px', backgroundColor: '#ffffff' },
    '.cm-scroller': { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', overflow: 'auto' },
    // 覆盖全局 #app 的 text-align:center(Wails 模板遗留),SQL 文字左对齐
    '.cm-content': { textAlign: 'left' },
    '.cm-gutters': { backgroundColor: '#fafafa', borderRight: '1px solid #e5e7eb', color: '#9ca3af' },
    '&.cm-focused': { outline: '1px solid #2563eb' },
  })

  // 挂载:建一次编辑器(untrack 取初始 doc,避免本 effect 依赖 sqlProp 而每次输入重建)。
  $effect(() => {
    const initialDoc = untrack(() => sqlProp)
    view = new EditorView({
      state: EditorState.create({
        doc: initialDoc,
        extensions: [
          basicSetup,
          langComp.of(makeLang()),
          // 用户改动 → 通知父组件(父组件据此更新该 tab 的 sql)
          EditorView.updateListener.of((u) => {
            if (u.docChanged) oninput?.(view.state.doc.toString())
          }),
          // Cmd/Ctrl+Enter 触发 Run
          keymap.of([
            {
              key: 'Mod-Enter',
              preventDefault: true,
              run: () => {
                onrun?.()
                return true
              },
            },
          ]),
          theme,
        ],
      }),
      parent: host,
    })
    return () => view.destroy()
  })

  // 外部 sqlProp 变化(切 tab 等):仅当与当前 doc 不同才回填,避免与用户输入打架成环。
  $effect(() => {
    if (view && sqlProp !== view.state.doc.toString()) {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: sqlProp } })
    }
  })

  // driver 或补全表变化:reconfigure 语言扩展(换方言 / 更新表名列名)。
  $effect(() => {
    // 读 driver/tables 以建立依赖;untrack 避免 makeLang 内读取被重复追踪
    if (view) {
      const d = driver
      const t = tables
      view.dispatch({ effects: langComp.reconfigure(sql({ dialect: dialectFor(d), schema: t, upperCaseKeywords: true })) })
    }
  })
</script>

<div class="editor-host" bind:this={host}></div>

<style>
  .editor-host {
    height: 100%;
    min-height: 120px;
    border: 1px solid #d1d5db;
    border-radius: 4px;
    overflow: hidden;
  }
  :global(.editor-host .cm-editor) {
    height: 100%;
  }
</style>
