<!-- Unified identity login workspace. -->
<script setup lang="ts">
import { defaultBrand } from "@/shared/brand";
import LanmiaoMark from "@/shared/brand/LanmiaoMark.vue";
import { computed, ref } from "vue";
import { Eye, EyeOff } from "lucide-vue-next";
import { useRoute, useRouter } from "vue-router";

import { useAuthStore } from "@/stores/auth";
import { MFARequiredError } from "@/platform/auth/api";

const route = useRoute();
const router = useRouter();
const authStore = useAuthStore();
const username = ref("");
const password = ref("");
const showPassword = ref(false);
const pending = ref(false);
const errorMessage = ref("");
const mfaCode = ref("");
const mfaRequired = ref(false);

const redirectPath = computed(() => {
  const value = typeof route.query.redirect === "string" ? route.query.redirect : "/overview";
  return value.startsWith("/") && !value.startsWith("//") ? value : "/overview";
});

async function startLogin() {
  pending.value = true;
  errorMessage.value = "";
  try {
    await authStore.login(username.value, password.value);
    await router.replace(redirectPath.value);
  } catch (error) {
    if (error instanceof MFARequiredError) {
      mfaRequired.value = true;
      errorMessage.value = "请输入管理员 MFA 验证码。";
      return;
    }
    errorMessage.value = error instanceof Error ? error.message : "登录失败，请重试";
  } finally {
    pending.value = false;
  }
}

async function verifyMFA() {
  pending.value = true;
  errorMessage.value = "";
  try {
    await authStore.verifyMFA(mfaCode.value);
    await router.replace(redirectPath.value);
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : "MFA 验证失败，请重试";
  } finally {
    pending.value = false;
  }
}
</script>

<template>
  <main class="login-page">
    <section class="login-card" aria-label="账号密码表单">
      <div class="login-brand"><LanmiaoMark /><strong>{{ defaultBrand.name }}</strong><p>{{ defaultBrand.tagline }}</p></div>

      <form v-if="!mfaRequired" class="login-form" @submit.prevent="startLogin">
        <label class="login-field">
          <span>用户名或邮箱</span>
          <input
            v-model.trim="username"
            name="username"
            type="text"
            autocomplete="username"
            placeholder="请输入用户名或邮箱"
            required
            autofocus
          />
        </label>

        <label class="login-field">
          <span>密码</span>
          <span class="login-password">
            <input
              v-model="password"
              name="password"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="current-password"
              placeholder="请输入密码"
              required
            />
            <button
              type="button"
              class="password-toggle"
              :aria-label="showPassword ? '隐藏密码' : '显示密码'"
              :title="showPassword ? '隐藏密码' : '显示密码'"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" :size="18" />
              <Eye v-else :size="18" />
            </button>
          </span>
        </label>

        <button type="submit" class="login-button" :disabled="pending">
          {{ pending ? "登录中…" : "登录" }}
        </button>
      </form>

      <form v-else class="login-form" @submit.prevent="verifyMFA">
        <label class="login-field">
          <span>管理员 MFA 验证码</span>
          <input v-model="mfaCode" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" placeholder="请输入 6 位验证码" required autofocus />
        </label>
        <button type="submit" class="login-button" :disabled="pending || mfaCode.length !== 6">
          {{ pending ? "验证中…" : "验证并登录" }}
        </button>
      </form>

      <p v-if="errorMessage" class="login-error" role="alert">{{ errorMessage }}</p>
    </section>
  </main>
</template>

<style scoped>
.login-brand { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; margin-bottom: 24px; }
.login-brand strong { font-size: 26px; color: var(--ds-brand-blue); }
.login-brand p { flex-basis: 100%; margin: 0; color: var(--ds-muted); font-size: 14px; }
.login-page {
  min-height: 100dvh;
  display: grid;
  place-items: center;
  padding: 32px 20px;
  background: var(--ds-paper);
}

.login-card {
  width: min(100%, 520px);
  padding: 40px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-shell);
  background: var(--ds-panel);
  box-shadow: var(--ds-shadow-pop);
}

.login-logo {
  display: block;
  width: min(100%, 420px);
  height: auto;
  margin: 0 auto;
}

.login-form {
  margin-top: 28px;
  display: grid;
  gap: 18px;
}

.login-field {
  display: grid;
  gap: 8px;
  color: var(--ds-ink);
  font-size: 14px;
  font-weight: 650;
}

.login-field input {
  width: 100%;
  min-height: 46px;
  padding: 10px 12px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-control);
  outline: none;
  background: var(--ds-panel);
  color: var(--ds-ink);
  font: inherit;
  font-weight: 500;
  transition: border-color 160ms ease, box-shadow 160ms ease;
}

.login-field input:focus {
  border-color: var(--ds-accent);
  box-shadow: var(--ds-shadow-focus-strong);
}

.login-field input::placeholder {
  color: var(--ds-muted);
  font-weight: 400;
}

.login-password {
  position: relative;
  display: block;
}

.login-password input {
  padding-right: 44px;
}

.password-toggle {
  position: absolute;
  top: 50%;
  right: 8px;
  display: grid;
  width: 32px;
  height: 32px;
  padding: 0;
  place-items: center;
  transform: translateY(-50%);
  border: 0;
  background: transparent;
  color: var(--ds-muted);
  cursor: pointer;
}

.password-toggle:hover {
  color: var(--ds-ink);
}

.login-button {
  width: 100%;
  min-height: 48px;
  padding: 12px 16px;
  border: 0;
  border-radius: var(--ds-radius-panel);
  background: var(--ds-accent);
  color: var(--ds-accent-contrast);
  font-weight: 700;
  cursor: pointer;
  transition: background 160ms ease;
}

.login-button:hover:not(:disabled) {
  background: var(--ds-accent-hover);
}

.login-button:disabled {
  cursor: wait;
  opacity: 0.65;
}

.login-error {
  margin: 18px 0 0;
  color: var(--ds-danger);
  line-height: 1.5;
}

@media (max-width: 520px) {
  .login-card {
    padding: 28px 22px;
  }
}
</style>
