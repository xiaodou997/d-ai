<script setup lang="ts">
import type { PortalShellLayoutProps } from "./portal-shell";
import { DsAppShell } from "@/shared/ui";
import { RouterView } from "vue-router";

defineProps<PortalShellLayoutProps>();

const emit = defineEmits<{ logout: [] }>();
defineSlots<{ "topbar-actions"(): unknown }>();
</script>

<template>
  <DsAppShell
    :theme="theme"
    :version="appVersion"
    :brand="brand"
    :brand-icon-url="brandIconUrl"
    :nav="nav"
    :user="user"
    :user-menu="userMenu"
    :logout-label="logoutLabel"
    @logout="emit('logout')"
  >
    <template v-if="$slots['topbar-actions']" #topbar-actions>
      <slot name="topbar-actions" />
    </template>
    <RouterView v-slot="{ Component, route }">
      <component :is="Component" :key="route.path" />
    </RouterView>
  </DsAppShell>
</template>
