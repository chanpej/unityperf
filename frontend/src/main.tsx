import React from 'react'
import ReactDOM from 'react-dom/client'
import { watchTheme } from './lib/theme'
import { api } from './api'
import { isWeb } from './lib/platform'
import App from './App'
import './desktop.css'
import './workspaces.css'
import { MemoryWindow } from './components/MemoryWindow'

// 窗口底色在页面加载前就会显示，由程序记住，下次启动直接使用。
if (!isWeb) watchTheme((theme) => { api.setDarkWindow(theme === 'dark').catch(() => {}) })

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    {new URLSearchParams(location.search).get('window') === 'memory' ? <MemoryWindow /> : <App />}
  </React.StrictMode>,
)
