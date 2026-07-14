import './style.css'
import { mount } from 'svelte'
import App from './App.svelte'

// Svelte 5 用 mount() 实例化。new App() 是 Svelte 4 旧 API,已废弃,
// 在某些 Svelte 5 版本组合下会运行时抛错导致白屏。
const app = mount(App, {
  target: document.getElementById('app')!,
})

export default app
