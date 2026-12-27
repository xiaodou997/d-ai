<script setup lang="ts">
import { ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ArrowUpRight, Search } from "lucide-vue-next";
import { DsButton, DsInput } from "@/shared/ui";
import { parseSupportNumber } from "../supportLookup";

const props = defineProps<{ role: "admin" | "tenant" }>();
const route = useRoute();
const router = useRouter();
const lookupTarget={path:"/"+props.role+"/ai/usage",query:{lookup:"1"},state:{reportVisit:crypto.randomUUID?.() ?? String(Date.now())}};
const number = ref("");
const error = ref("");
const opening = ref(false);
async function lookup() {
  if (opening.value) return;
  const parsed = parseSupportNumber(number.value);
  if (parsed.error !== undefined) {
    error.value = parsed.error;
    return;
  }
  opening.value = true;
  error.value = "";
  try {
    const failure = await router.push({
      path: "/" + props.role + "/ai/usage/" + encodeURIComponent(parsed.id),
      query: { returnTo: route.path },
    });
    if (failure) error.value = "没有打开记录，请重试。";
  } catch {
    error.value = "记录暂时无法打开，请稍后重试。";
  } finally {
    opening.value = false;
  }
}
</script>

<template>
  <section class="support-lookup" aria-label="客户查单">
    <header>
      <h2>查一笔 AI 使用费</h2>
      <p>可跨日期查询。客户可在「使用记录」里复制请求编号。</p>
    </header>
    <form @submit.prevent="lookup">
      <DsInput
        v-model="number"
        aria-label="客户提供的请求编号"
        placeholder="粘贴请求编号"
        :disabled="opening"
        autocomplete="off"
        spellcheck="false"
        autocapitalize="off"
        @update:model-value="error = ''"
      >
        <template #prefix><Search :size="16" aria-hidden="true" /></template>
      </DsInput>
      <DsButton type="submit" variant="primary" :loading="opening">查询费用</DsButton>
    </form>
    <div v-if="error" role="alert">{{ error }}</div>
    <nav aria-label="其他查询方式">
      <RouterLink :to="lookupTarget"
        >没有编号，按时间或用户查<ArrowUpRight :size="14"
      /></RouterLink>
      <RouterLink v-if="role === 'admin'" to="/admin/settlement/recharges"
        >查充值订单<ArrowUpRight :size="14"
      /></RouterLink>
      <RouterLink v-else to="/tenant/users/directory">查用户账户<ArrowUpRight :size="14" /></RouterLink>
    </nav>
  </section>
</template>

<style scoped>
.support-lookup {
  min-width: 0;
  display: grid;
  grid-template-columns: minmax(230px, 1fr) minmax(320px, 1.3fr);
  column-gap: 24px;
  row-gap: 8px;
  padding: 18px 20px;
  align-items: center;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
}
h2 {
  font-weight: 600;
  font-size: 16px;
  margin: 0;
  color: var(--ds-ink);
}
p {
  margin: 5px 0 0;
  color: var(--ds-ink-soft);
  font-size: 12px;
  line-height: 1.65;
}
form {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 8px;
}
form > :first-child {
  flex: 1;
  min-width: 0;
}
nav,
div[role="alert"] {
  grid-column: 2;
}
nav {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 18px;
}
a {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  color: var(--ds-accent);
  font-size: 12px;
  font-weight: 500;
}
a:hover {
  text-decoration: underline;
}
div[role="alert"] {
  color: var(--ds-danger);
  font-size: 13px;
  line-height: 1.6;
}
@media (max-width: 980px) {
  .support-lookup {
    grid-template-columns: minmax(0, 1fr);
    padding: 14px;
    row-gap: 12px;
  }
  nav,
  div[role="alert"] {
    grid-column: 1;
  }
}
@media (max-width: 360px) {
  form {
    flex-wrap: wrap;
  }
  form > :first-child {
    flex-basis: 100%;
  }
}
</style>
