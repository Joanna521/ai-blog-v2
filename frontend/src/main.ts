import { createApp } from 'vue'
import { createPinia } from 'pinia'
import axios from 'axios'

import App from './App.vue'
import router from './router'

// 全局 axios 实例配置：统一走后端 /api 前缀，便于 Vite devServer 代理或同源部署
axios.defaults.baseURL = '/api'
axios.defaults.timeout = 15000
axios.defaults.headers.common['Accept'] = 'application/json'

const app = createApp(App)

app.use(createPinia())
app.use(router)

app.config.errorHandler = (err, _instance, info) => {
  // eslint-disable-next-line no-console
  console.error('[ai-blog-v2] unhandled error:', err, info)
}

app.mount('#app')
