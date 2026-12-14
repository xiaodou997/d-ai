<script setup lang="ts">
import { computed } from "vue";
import { useWorkspaceContext } from "../workbench/useWorkspaceContext";
import ContentPageStudio from "./ContentPageStudio.vue";
const props = defineProps<{ demo?: boolean }>();
const context = useWorkspaceContext();
const owner = computed(() => props.demo ? "local-content-page-preview" : context.identity.value);
</script>
<template><ContentPageStudio :key="owner" :identity="owner" :demo="demo" /></template>
