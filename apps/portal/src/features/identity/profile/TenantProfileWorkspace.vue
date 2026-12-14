<!-- 租户个人中心适配层；资料/密码表单由共享 PortalProfileWorkspace 负责。 -->
<script setup lang="ts">
import DiagnosticConsentPanel from "@/features/ai/diagnostics/DiagnosticConsentPanel.vue";
import { ref as privacyRef } from "vue";
const privacyOpen = privacyRef(false);
import { computed } from "vue";

import { platformTenantApi } from "@/api/platformTenant";
import { PortalProfileWorkspace } from "@/platform";
import { useAuthStore } from "@/stores/auth";

const authStore = useAuthStore();

const profileFields = computed(() => [
  { label: "用户名", value: authStore.username || "", tone: "strong" as const },
  { label: "用户 ID", value: authStore.userInfo?.sub || "", tone: "mono" as const },
  { label: "所属租户", value: authStore.tenantName || "" }
]);

const handlePasswordChanged = async () => {
  const redirected = await authStore.logout();
  if (!redirected) {
    window.location.reload();
  }
};
</script>

<template>
  <PortalProfileWorkspace
    :fields="profileFields"
    :change-password="platformTenantApi.changePassword"
    :after-password-changed="handlePasswordChanged"
    :update-profile="platformTenantApi.updateProfile"
    :initial-username="authStore.username || ''"
    :after-profile-changed="handlePasswordChanged"
  >
<template #privacy><details @toggle="privacyOpen = ($event.target as HTMLDetailsElement).open"><summary>隐私与调试授权</summary><DiagnosticConsentPanel v-if="privacyOpen" role="tenant" :identity="`${authStore.userInfo?.sub || ''}:${authStore.userInfo?.tenantId || ''}`" /></details></template>
</PortalProfileWorkspace>
</template>
