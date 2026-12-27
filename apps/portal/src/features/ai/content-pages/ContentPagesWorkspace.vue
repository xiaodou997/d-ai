<script setup lang="ts">
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useWorkspaceContext } from "../workbench/useWorkspaceContext";
import ContentPageStudio from "./ContentPageStudio.vue";

const props = defineProps<{ demo?: boolean }>();
const context = useWorkspaceContext();
const owner = computed(() => (props.demo ? "local-content-page-preview" : context.identity.value));
const route = props.demo ? undefined : useRoute();
const router = props.demo ? undefined : useRouter();
const initialDraft = typeof route?.query.draft === "string" ? route.query.draft : "";
const firstOwner = owner.value;
function consumed() {
  if (route && router && route.query.draft === initialDraft) {
    void router.replace({ path: route.path, query: { ...route.query, draft: undefined } });
  }
}
</script>

<template>
  <ContentPageStudio
    :key="owner"
    :identity="owner"
    :demo="demo"
    :initial-draft="firstOwner === owner ? initialDraft : ''"
    @opened-draft="consumed"
  />
</template>
