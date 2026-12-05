<script setup lang="ts">
import { reactive, ref, computed, onMounted } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import axios from 'axios'

interface LoginForm {
  username: string
  password: string
  remember: boolean
}

interface LoginPayload {
  token: string
  user: Record<string, unknown> | null
}

const router = useRouter()
const route = useRoute()

const form = reactive<LoginForm>({
  username: '',
  password: '',
  remember: true
})

const loading = ref(false)
const errorMsg = ref('')
const showPassword = ref(false)
const usernameError = ref('')
const passwordError = ref('')

const canSubmit = computed(() => {
  return (
    form.username.trim().length > 0 &&
    form.password.length > 0 &&
    !loading.value
  )
})

function validate(): boolean {
  usernameError.value = ''
  passwordError.value = ''

  const name = form.username.trim()
  if (!name) {
    usernameError.value = '请输入用户名'
  } else if (name.length < 3) {
    usernameError.value = '用户名至少 3 个字符'
  }

  if (!form.password) {
    passwordError.value = '请输入密码'
  } else if (form.password.length < 6) {
    passwordError.value = '密码至少 6 位'
  }

  return !usernameError.value && !passwordError.value
}

function parseLoginData(raw: any): LoginPayload {
  const body = raw && raw.data ? raw.data : raw
  const token =
    (body && (body.token || body.access_token)) || ''
  const user = (body && (body.user || body.profile)) || null
  return { token: String(token), user: user }
}

async function handleLogin(): Promise<void> {
  errorMsg.value = ''
  if (!validate()) return

  loading.value = true
  try {
    const res = await axios.post('/api/auth/login', {
      username: form.username.trim(),
      password: form.password
    })

    const payload = parseLoginData(res.data)
    if (!payload.token) {
      throw new Error('登录失败：服务端未返回 token')
    }

    localStorage.setItem('token', payload.token)
    if (payload.user) {
      localStorage.setItem('user', JSON.stringify(payload.user))
    }

    if (form.remember) {
      localStorage.setItem('remember_username', form.username.trim())
    } else {
      localStorage.removeItem('remember_username')
    }

    const redirect = (route.query.redirect as string) || '/'
    router.replace(redirect)
  } catch (err: any) {
    const serverMsg =
      err && err.response && err.response.data
        ? err.response.data.message || err.response.data.error
        : ''
    errorMsg.value =
      serverMsg ||
      (err && err.message) ||
      '登录失败，请检查用户名或密码'
  } finally {
    loading.value = false
  }
}

function fillDemo(): void {
  form.username = 'admin'
  form.password = 'admin123'
  errorMsg.value = ''
  usernameError.value = ''
  passwordError.value = ''
}

onMounted(() => {
  const remembered = localStorage.getItem('remember_username')
  if (remembered) {
    form.username = remembered
    form.remember = true
  }
})
</script>

<template>
  <div class="login-page">
    <div class="login-bg">
      <span class="blob blob-1"></span>
      <span class="blob blob-2"></span>
      <span class="blob blob-3"></span>
    </div>

    <div class="login-card">
      <header class="login-header">
        <div class="logo">AI</div>
        <h1 class="title">AI Blog</h1>
        <p class="subtitle">登录后开始撰写你的 Markdown 博客</p>
      </header>

      <form class="login-form" @submit.prevent="handleLogin" novalidate>
        <div class="field">
          <label class="label" for="username">用户名</label>
          <input
            id="username"
            v-model.trim="form.username"
            class="input"
            :class="{ 'input-error': usernameError }"
            type="text"
            autocomplete="username"
            placeholder="请输入用户名"
            @blur="validate"
          />
          <p v-if="usernameError" class="error-text">{{ usernameError }}</p>
        </div>

        <div class="field">
          <label class="label" for="password">密码</label>
          <div class="password-wrap">
            <input
              id="password"
              v-model="form.password"
              class="input"
              :class="{ 'input-error': passwordError }"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="current-password"
              placeholder="请输入密码"
              @blur="validate"
            />
            <button
              type="button"
              class="toggle-btn"
              @click="showPassword = !showPassword"
            >
              {{ showPassword ? '隐藏' : '显示' }}
            </button>
          </div>
          <p v-if="passwordError" class="error-text">{{ passwordError }}</p>
        </div>

        <div class="row">
          <label class="checkbox">
            <input v-model="form.remember" type="checkbox" />
            <span>记住用户名</span>
          </label>
          <button type="button" class="link-btn" @click="fillDemo">
            填入演示账号
          </button>
        </div>

        <transition name="fade">
          <p v-if="errorMsg" class="alert">{{ errorMsg }}</p>
        </transition>

        <button class="submit-btn" type="submit" :disabled="!canSubmit">
          <span v-if="loading" class="spinner"></span>
          <span>{{ loading ? '登录中...' : '登 录' }}</span>
        </button>
      </form>

      <footer class="login-footer">
        <span>还没有账号？</span>
        <router-link class="link" to="/register">立即注册</router-link>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.login-page {
  position: relative;
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  box-sizing: border-box;
  background: linear-gradient(135deg, #0f172a 0%, #1e293b 55%, #312e81 100%);
  overflow: hidden;
  font-family: 'Helvetica Neue', Helvetica, 'PingFang SC', 'Microsoft YaHei',
    Arial, sans-serif;
}

.login-bg {
  position: absolute;
  inset: 0;
  pointer-events: none;
}

.blob {
  position: absolute;
  border-radius: 50%;
  filter: blur(80px);
  opacity: 0.55;
}

.blob-1 {
  width: 380px;
  height: 380px;
  top: -80px;
  left: -60px;
  background: #6366f1;
}

.blob-2 {
  width: 320px;
  height: 320px;
  bottom: -70px;
  right: -40px;
  background: #0ea5e9;
}

.blob-3 {
  width: 260px;
  height: 260px;
  top: 40%;
  right: 20%;
  background: #a855f7;
}

.login-card {
  position: relative;
  z-index: 1;
  width: 100%;
  max-width: 420px;
  padding: 36px 32px 28px;
  box-sizing: border-box;
  border-radius: 18px;
  background: rgba(255, 255, 255, 0.96);
  box-shadow: 0 24px 60px rgba(2, 6, 23, 0.45);
}

.login-header {
  text-align: center;
  margin-bottom: 26px;
}

.logo {
  width: 56px;
  height: 56px;
  margin: 0 auto 14px;
  border-radius: 16px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 1px;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #0ea5e9);
  box-shadow: 0 10px 24px rgba(99, 102, 241, 0.4);
}

.title {
  margin: 0;
  font-size: 24px;
  font-weight: 700;
  color: #0f172a;
}

.subtitle {
  margin: 8px 0 0;
  font-size: 13px;
  color: #64748b;
}

.login-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.label {
  font-size: 13px;
  font-weight: 600;
  color: #334155;
}

.input {
  width: 100%;
  height: 44px;
  padding: 0 14px;
  box-sizing: border-box;
  font-size: 14px;
  color: #0f172a;
  border: 1px solid #cbd5e1;
  border-radius: 10px;
  background: #ffffff;
  outline: none;
  transition: border-color 0.2s, box-shadow 0.2s;
}

.input::placeholder {
  color: #94a3b8;
}

.input:focus {
  border-color: #6366f1;
  box-shadow: 0 0 0 3px rgba(99, 102, 241, 0.18);
}

.input-error {
  border-color: #ef4444;
}

.input-error:focus {
  border-color: #ef4444;
  box-shadow: 0 0 0 3px rgba(239, 68, 68, 0.18);
}

.password-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.toggle-btn {
  position: absolute;
  right: 10px;
  height: 28px;
  padding: 0 10px;
  font-size: 12px;
  color: #475569;
  background: #f1f5f9;
  border: none;
  border-radius: 8px;
  cursor: pointer;
}

.toggle-btn:hover {
  background: #e2e8f0;
}

.error-text {
  margin: 0;
  font-size: 12px;
  color: #ef4444;
}

.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  color: #475569;
}

.checkbox {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  user-select: none;
}

.checkbox input {
  width: 15px;
  height: 15px;
  accent-color: #6366f1;
  cursor: pointer;
}

.link-btn {
  padding: 0;
  font-size: 13px;
  color: #6366f1;
  background: none;
  border: none;
  cursor: pointer;
}

.link-btn:hover {
  text-decoration: underline;
}

.alert {
  margin: 0;
  padding: 10px 12px;
  font-size: 13px;
  color: #b91c1c;
  background: #fef2f2;
  border: 1px solid #fecaca;
  border-radius: 10px;
}

.submit-btn {
  margin-top: 4px;
  height: 46px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 2px;
  color: #ffffff;
  border: none;
  border-radius: 12px;
  cursor: pointer;
  background: linear-gradient(135deg, #6366f1, #0ea5e9);
  box-shadow: 0 12px 26px rgba(99, 102, 241, 0.35);
  transition: transform 0.15s, box-shadow 0.15s, opacity 0.15s;
}

.submit-btn:hover:not(:disabled) {
  transform: translateY(-1px);
  box-shadow: 0 16px 32px rgba(99, 102, 241, 0.42);
}

.submit-btn:active:not(:disabled) {
  transform: translateY(0);
}

.submit-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
  box-shadow: none;
}

.spinner {
  width: 15px;
  height: 15px;
  border: 2px solid rgba(255, 255, 255, 0.45);
  border-top-color: #ffffff;
  border-radius: 50%;
  animation: spin 0.7s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.login-footer {
  margin-top: 22px;
  text-align: center;
  font-size: 13px;
  color: #64748b;
}

.link {
  margin-left: 6px;
  color: #6366f1;
  font-weight: 600;
  text-decoration: none;
}

.link:hover {
  text-decoration: underline;
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.25s;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}

@media (max-width: 480px) {
  .login-card {
    padding: 28px 20px 22px;
    border-radius: 14px;
  }

  .title {
    font-size: 20px;
  }
}
</style>
