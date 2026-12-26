<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { apiPost } from '@/utils/http'

const router = useRouter()
const username = ref('')
const password = ref('')
const errorMsg = ref('')
const submitting = ref(false)

const handleLogin = async () => {
  if (submitting.value) return
  errorMsg.value = ''

  if (!username.value.trim() || !password.value) {
    errorMsg.value = '请输入账号和密码'
    return
  }

  submitting.value = true
  try {
    const data = await apiPost('/api/auth', {
      username: username.value.trim(),
      password: password.value,
    })

    localStorage.setItem('token', data.token)
    router.push('/home')
  } catch (e: any) {
    errorMsg.value = e?.message?.includes('401')
      ? '账号或密码错误，请检查 ServerSetting.ini 的 [dashboard] 配置'
      : e?.message || '网络连接失败，请检查后端服务'
  } finally {
    submitting.value = false
  }
}

const handleForgetPassword = () => {
  router.push('/forgot-password-not-found')
}

const handleSignup = () => {
  router.push('/signup-not-found')
}
</script>

<template>
  <div class="login-container">
    <div class="ring">
      <i style="--clr: #38bdf8;"></i>
      <i style="--clr: #6366f1;"></i>
      <i style="--clr: #34d399;"></i>
      <form class="login" @submit.prevent="handleLogin">
        <h2>FlowCollect</h2>
        <p class="subtitle">代理与审计一体化仪表盘</p>
        <div class="inputBx">
          <input
            type="text"
            placeholder="账号 (Username)"
            autocomplete="username"
            v-model="username"
          />
        </div>
        <div class="inputBx">
          <input
            type="password"
            placeholder="密码 (Password)"
            autocomplete="current-password"
            v-model="password"
          />
        </div>
        <div v-if="errorMsg" class="error-text">{{ errorMsg }}</div>
        <div class="inputBx">
          <input
            type="submit"
            :value="submitting ? '登录中…' : '登 录'"
            :disabled="submitting"
          />
        </div>
        <div class="links">
          <a href="#" @click.prevent="handleForgetPassword">忘记密码</a>
          <a href="#" @click.prevent="handleSignup">注册</a>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.login-container {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 100vh;
  background: radial-gradient(circle at 20% 20%, #0f2152 0%, #060d24 55%, #020617 100%);
  width: 100%;
  overflow: hidden;
  padding: 20px;
}

.ring {
  position: relative;
  width: min(500px, 92vw);
  height: min(500px, 92vw);
  display: flex;
  justify-content: center;
  align-items: center;
}

.ring i {
  position: absolute;
  inset: 0;
  border: 2px solid rgba(255, 255, 255, 0.25);
  transition: 0.4s ease;
}

.ring i:nth-child(1) {
  border-radius: 38% 62% 63% 37% / 41% 44% 56% 59%;
  animation: animate 7s linear infinite;
}

.ring i:nth-child(2) {
  border-radius: 41% 44% 56% 59% / 38% 62% 63% 37%;
  animation: animate 5s linear infinite;
}

.ring i:nth-child(3) {
  border-radius: 41% 44% 56% 59% / 38% 62% 63% 37%;
  animation: animate2 10s linear infinite;
}

.ring:hover i {
  border: 4px solid var(--clr);
  filter: drop-shadow(0 0 18px var(--clr));
}

@keyframes animate {
  0% { transform: rotate(0deg); }
  100% { transform: rotate(360deg); }
}

@keyframes animate2 {
  0% { transform: rotate(360deg); }
  100% { transform: rotate(0deg); }
}

.login {
  position: relative;
  z-index: 2;
  width: min(300px, 76vw);
  display: flex;
  justify-content: center;
  align-items: center;
  flex-direction: column;
  gap: 14px;
}

.login h2 {
  font-size: 2rem;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: #f8fafc;
  margin: 0;
}

.subtitle {
  margin: -8px 0 6px;
  font-size: 0.85rem;
  color: #94a3b8;
}

.login .inputBx {
  position: relative;
  width: 100%;
}

.login .inputBx input {
  width: 100%;
  padding: 11px 18px;
  background: rgba(15, 23, 42, 0.55);
  border: 1px solid rgba(148, 163, 184, 0.4);
  border-radius: 999px;
  font-size: 0.95rem;
  color: #f8fafc;
  outline: none;
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
}

.login .inputBx input:focus {
  border-color: #38bdf8;
  box-shadow: 0 0 0 3px rgba(56, 189, 248, 0.2);
}

.login .inputBx input[type='submit'] {
  background: linear-gradient(135deg, #38bdf8, #6366f1);
  border: none;
  font-weight: 600;
  cursor: pointer;
  margin-top: 4px;
}

.login .inputBx input[type='submit']:disabled {
  opacity: 0.65;
  cursor: not-allowed;
}

.login .inputBx input::placeholder {
  color: rgba(203, 213, 225, 0.65);
}

.login .links {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 12px;
  font-size: 0.82rem;
}

.login .links a {
  color: #94a3b8;
  text-decoration: none;
  transition: color 0.15s ease;
}

.login .links a:hover {
  color: #f8fafc;
}

.error-text {
  color: #fb7185;
  font-size: 0.82rem;
  text-align: center;
  line-height: 1.4;
}
</style>
