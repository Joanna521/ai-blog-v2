<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'

interface RegisterForm {
  username: string
  email: string
  password: string
  confirmPassword: string
  agree: boolean
}

const router = useRouter()

const form = reactive<RegisterForm>({
  username: '',
  email: '',
  password: '',
  confirmPassword: '',
  agree: false
})

const errors = reactive<Record<string, string>>({
  username: '',
  email: '',
  password: '',
  confirmPassword: '',
  agree: ''
})

const loading = ref(false)
const serverError = ref('')
const successMsg = ref('')
const showPassword = ref(false)
const showConfirmPassword = ref(false)

const emailReg = /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/
const usernameReg = /^[A-Za-z0-9_\u4e00-\u9fa5]{3,20}$/

const strengthScore = computed<number>(() => {
  const pwd = form.password
  if (!pwd) return 0
  let score = 0
  if (pwd.length >= 8) score += 1
  if (pwd.length >= 12) score += 1
  if (/[a-z]/.test(pwd) && /[A-Z]/.test(pwd)) score += 1
  if (/\d/.test(pwd)) score += 1
  if (/[^A-Za-z0-9]/.test(pwd)) score += 1
  if (score > 4) score = 4
  return score
})

const strengthPercent = computed<number>(() => (strengthScore.value / 4) * 100)

const strengthLabel = computed<string>(() => {
  switch (strengthScore.value) {
    case 0:
      return ''
    case 1:
      return '弱'
    case 2:
      return '一般'
    case 3:
      return '强'
    default:
      return '很强'
  }
})

const strengthClass = computed<string>(() => {
  switch (strengthScore.value) {
    case 1:
      return 'is-weak'
    case 2:
      return 'is-fair'
    case 3:
      return 'is-strong'
    default:
      return 'is-perfect'
  }
})

function clearError(key: string) {
  errors[key] = ''
  serverError.value = ''
}

function validate(): boolean {
  errors.username = ''
  errors.email = ''
  errors.password = ''
  errors.confirmPassword = ''
  errors.agree = ''

  let ok = true

  if (!form.username.trim()) {
    errors.username = '请输入用户名'
    ok = false
  } else if (!usernameReg.test(form.username.trim())) {
    errors.username = '用户名需为 3-20 位字母、数字、下划线或中文'
    ok = false
  }

  if (!form.email.trim()) {
    errors.email = '请输入邮箱'
    ok = false
  } else if (!emailReg.test(form.email.trim())) {
    errors.email = '邮箱格式不正确'
    ok = false
  }

  if (!form.password) {
    errors.password = '请输入密码'
    ok = false
  } else if (form.password.length < 8) {
    errors.password = '密码至少 8 位'
    ok = false
  }

  if (!form.confirmPassword) {
    errors.confirmPassword = '请再次输入密码'
    ok = false
  } else if (form.confirmPassword !== form.password) {
    errors.confirmPassword = '两次输入的密码不一致'
    ok = false
  }

  if (!form.agree) {
    errors.agree = '请先阅读并同意用户协议'
    ok = false
  }

  return ok
}

async function onSubmit() {
  if (loading.value) return
  serverError.value = ''
  successMsg.value = ''

  if (!validate()) return

  loading.value = true
  try {
    await axios.post(
      '/api/auth/register',
      {
        username: form.username.trim(),
        email: form.email.trim(),
        password: form.password
      },
      {
        headers: { 'Content-Type': 'application/json' },
        timeout: 10000
      }
    )
    successMsg.value = '注册成功，正在跳转登录页...'
    window.setTimeout(() => {
      router.push('/login')
    }, 1200)
  } catch (err: any) {
    const data = err && err.response ? err.response.data : null
    const msg =
      (data && (data.message || data.error || data.msg)) ||
      (err && err.message) ||
      '注册失败，请稍后重试'
    serverError.value = msg
  } finally {
    loading.value = false
  }
}

function goLogin() {
  router.push('/login')
}
</script>

<template>
  <div class="register-page">
    <div class="register-card">
      <header class="register-header">
        <h1 class="title">创建账号</h1>
        <p class="subtitle">加入 AI Blog，开始用 Markdown 记录你的想法</p>
      </header>

      <div v-if="serverError" class="alert alert-error">{{ serverError }}</div>
      <div v-if="successMsg" class="alert alert-success">{{ successMsg }}</div>

      <form class="register-form" novalidate @submit.prevent="onSubmit">
        <div class="form-item">
          <label class="form-label" for="username">用户名</label>
          <input
            id="username"
            v-model.trim="form.username"
            class="form-input"
            :class="{ 'is-error': errors.username }"
            type="text"
            autocomplete="username"
            placeholder="3-20 位字符"
            @input="clearError('username')"
          />
          <span v-if="errors.username" class="form-error">{{ errors.username }}</span>
        </div>

        <div class="form-item">
          <label class="form-label" for="email">邮箱</label>
          <input
            id="email"
            v-model.trim="form.email"
            class="form-input"
            :class="{ 'is-error': errors.email }"
            type="email"
            autocomplete="email"
            placeholder="you@example.com"
            @input="clearError('email')"
          />
          <span v-if="errors.email" class="form-error">{{ errors.email }}</span>
        </div>

        <div class="form-item">
          <label class="form-label" for="password">密码</label>
          <div class="input-wrapper">
            <input
              id="password"
              v-model="form.password"
              class="form-input"
              :class="{ 'is-error': errors.password }"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="new-password"
              placeholder="至少 8 位"
              @input="clearError('password')"
            />
            <button
              type="button"
              class="toggle-btn"
              @click="showPassword = !showPassword"
            >
              {{ showPassword ? '隐藏' : '显示' }}
            </button>
          </div>
          <div v-if="form.password" class="strength">
            <div class="strength-bar">
              <div
                class="strength-fill"
                :class="strengthClass"
                :style="{ width: strengthPercent + '%' }"
              ></div>
            </div>
            <span class="strength-text" :class="strengthClass">{{ strengthLabel }}</span>
          </div>
          <span v-if="errors.password" class="form-error">{{ errors.password }}</span>
        </div>

        <div class="form-item">
          <label class="form-label" for="confirmPassword">确认密码</label>
          <div class="input-wrapper">
            <input
              id="confirmPassword"
              v-model="form.confirmPassword"
              class="form-input"
              :class="{ 'is-error': errors.confirmPassword }"
              :type="showConfirmPassword ? 'text' : 'password'"
              autocomplete="new-password"
              placeholder="再次输入密码"
              @input="clearError('confirmPassword')"
            />
            <button
              type="button"
              class="toggle-btn"
              @click="showConfirmPassword = !showConfirmPassword"
            >
              {{ showConfirmPassword ? '隐藏' : '显示' }}
            </button>
          </div>
          <span v-if="errors.confirmPassword" class="form-error">{{ errors.confirmPassword }}</span>
        </div>

        <div class="form-item form-item-checkbox">
          <label class="checkbox-label">
            <input
              v-model="form.agree"
              type="checkbox"
              @change="clearError('agree')"
            />
            <span>我已阅读并同意《用户协议》与《隐私政策》</span>
          </label>
          <span v-if="errors.agree" class="form-error">{{ errors.agree }}</span>
        </div>

        <button class="submit-btn" type="submit" :disabled="loading">
          {{ loading ? '注册中...' : '注册' }}
        </button>
      </form>

      <footer class="register-footer">
        <span class="footer-text">已有账号？</span>
        <button class="link-btn" type="button" @click="goLogin">直接登录</button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.register-page {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 40px 16px;
  background: linear-gradient(135deg, #eef2ff 0%, #f8fafc 50%, #ecfeff 100%);
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial,
    'PingFang SC', 'Microsoft YaHei', sans-serif;
}

.register-card {
  width: 100%;
  max-width: 440px;
  background: #ffffff;
  border-radius: 16px;
  padding: 36px 32px 28px;
  box-shadow: 0 12px 40px rgba(15, 23, 42, 0.08);
}

.register-header {
  text-align: center;
  margin-bottom: 24px;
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

.alert {
  padding: 10px 14px;
  border-radius: 8px;
  font-size: 13px;
  margin-bottom: 16px;
  line-height: 1.5;
}

.alert-error {
  background: #fef2f2;
  color: #b91c1c;
  border: 1px solid #fecaca;
}

.alert-success {
  background: #f0fdf4;
  color: #15803d;
  border: 1px solid #bbf7d0;
}

.register-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.form-item {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.form-label {
  font-size: 13px;
  font-weight: 600;
  color: #334155;
}

.input-wrapper {
  position: relative;
  display: flex;
  align-items: center;
}

.form-input {
  width: 100%;
  height: 42px;
  padding: 0 14px;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  font-size: 14px;
  color: #0f172a;
  background: #f8fafc;
  outline: none;
  transition: border-color 0.2s, box-shadow 0.2s, background 0.2s;
  box-sizing: border-box;
}

.input-wrapper .form-input {
  padding-right: 62px;
}

.form-input:focus {
  border-color: #6366f1;
  background: #ffffff;
  box-shadow: 0 0 0 3px rgba(99, 102, 241, 0.15);
}

.form-input.is-error {
  border-color: #ef4444;
  background: #fff7f7;
}

.toggle-btn {
  position: absolute;
  right: 8px;
  border: none;
  background: transparent;
  color: #6366f1;
  font-size: 12px;
  cursor: pointer;
  padding: 4px 6px;
  border-radius: 6px;
}

.toggle-btn:hover {
  background: #eef2ff;
}

.form-error {
  font-size: 12px;
  color: #ef4444;
}

.strength {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 2px;
}

.strength-bar {
  flex: 1;
  height: 6px;
  border-radius: 999px;
  background: #e2e8f0;
  overflow: hidden;
}

.strength-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.25s ease, background 0.25s ease;
}

.strength-fill.is-weak {
  background: #ef4444;
}

.strength-fill.is-fair {
  background: #f59e0b;
}

.strength-fill.is-strong {
  background: #22c55e;
}

.strength-fill.is-perfect {
  background: #16a34a;
}

.strength-text {
  font-size: 12px;
  color: #64748b;
  min-width: 32px;
  text-align: right;
}

.strength-text.is-weak {
  color: #ef4444;
}

.strength-text.is-fair {
  color: #f59e0b;
}

.strength-text.is-strong {
  color: #22c55e;
}

.strength-text.is-perfect {
  color: #16a34a;
}

.form-item-checkbox {
  gap: 4px;
}

.checkbox-label {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  font-size: 13px;
  color: #475569;
  cursor: pointer;
  line-height: 1.5;
}

.checkbox-label input {
  margin-top: 3px;
  accent-color: #6366f1;
  cursor: pointer;
}

.submit-btn {
  margin-top: 4px;
  height: 44px;
  border: none;
  border-radius: 10px;
  background: linear-gradient(135deg, #6366f1 0%, #4f46e5 100%);
  color: #ffffff;
  font-size: 15px;
  font-weight: 600;
  cursor: pointer;
  transition: transform 0.15s ease, opacity 0.15s ease;
}

.submit-btn:hover:not(:disabled) {
  transform: translateY(-1px);
}

.submit-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.register-footer {
  margin-top: 20px;
  text-align: center;
  font-size: 13px;
  color: #64748b;
}

.link-btn {
  border: none;
  background: transparent;
  color: #4f46e5;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  padding: 0 4px;
}

.link-btn:hover {
  text-decoration: underline;
}

@media (max-width: 480px) {
  .register-card {
    padding: 28px 20px 22px;
    border-radius: 12px;
  }
}
</style>
