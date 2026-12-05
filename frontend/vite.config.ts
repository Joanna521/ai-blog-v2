import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

// 后端 Go 服务地址（backend/cmd/main.go 监听 :8080）。
// 前端所有 /api 请求都会被代理到该地址，避免开发期跨域问题。
const GO_BACKEND = 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [vue()],

  resolve: {
    alias: {
      // 使用 @/ 指向 src，例如 import Home from '@/views/Home.vue'
      '@': fileURLToPath(new URL('./src', import.meta.url))
    }
  },

  server: {
    host: '0.0.0.0',
    port: 5173,
    strictPort: false,
    open: false,
    proxy: {
      // 认证、文章、标签、评论等接口统一走 /api 前缀
      '/api': {
        target: GO_BACKEND,
        changeOrigin: true
        // 后端路由本身已带 /api 前缀，因此不需要 rewrite
      }
    }
  },

  preview: {
    host: '0.0.0.0',
    port: 4173
  },

  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    sourcemap: false,
    cssCodeSplit: true,
    chunkSizeWarningLimit: 1024,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['vue', 'vue-router', 'pinia'],
          http: ['axios']
        }
      }
    }
  },

  css: {
    devSourcemap: true
  },

  esbuild: {
    target: 'es2020'
  },

  define: {
    // 便于在代码中判断运行环境
    __APP_VERSION__: JSON.stringify('1.0.0')
  }
})
