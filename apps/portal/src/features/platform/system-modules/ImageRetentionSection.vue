<script setup lang="ts">
import { onMounted, ref } from "vue";
import { ElMessage } from "element-plus";
import { PortalContentCard } from "@/platform";
import { DsButton, DsInput } from "@/shared/ui";
import { systemModulesApi } from "@/api/systemModules";

const hours = ref("24");
const loading = ref(true);
const saving = ref(false);
const error = ref("");
async function load() {
  loading.value = true; error.value = "";
  try { hours.value = String((await systemModulesApi.getImageRetention()).hours); }
  catch (e) { error.value = e instanceof Error ? e.message : "加载图片保留策略失败"; }
  finally { loading.value = false; }
}
async function save() {
  const value = Number(hours.value);
  if (!Number.isInteger(value) || value < 1 || value > 720) { ElMessage.warning("请输入 1 到 720 之间的整数小时"); return; }
  saving.value = true;
  try { hours.value = String((await systemModulesApi.updateImageRetention({ hours: value })).hours); ElMessage.success("已保存，对新生图任务生效"); }
  catch (e) { ElMessage.error(e instanceof Error ? e.message : "保存图片保留策略失败"); }
  finally { saving.value = false; }
}
onMounted(load);
</script>

<template>
  <PortalContentCard title="生成图片保留时间" description="所有生成图片统一限时保留，包括保存到项目的图片成果。">
    <div class="image-retention">
      <p v-if="error" role="alert">{{ error }} <DsButton size="sm" @click="load">重新加载</DsButton></p>
      <form v-else @submit.prevent="save">
        <label for="image-retention-hours">保留时长（小时）</label>
        <DsInput id="image-retention-hours" v-model="hours" type="number" :min="1" :max="720" :step="1" :disabled="loading || saving" />
        <DsButton type="submit" variant="primary" :disabled="loading || saving">{{ saving ? "保存中…" : "保存图片策略" }}</DsButton>
      </form>
      <p>默认 24 小时，可设置 1–720 小时。从任务创建时计时，到期后无法预览或下载，后台自动清除原图、缩略图及已保存副本。</p>
      <p>修改只影响新任务，已有任务保持原到期时间。保存到项目不会延长期限，请提示用户及时下载。文字成果和用户上传文件使用独立保留规则。</p>
    </div>
  </PortalContentCard>
</template>
<style scoped>
.image-retention { display: grid; gap: 12px; }
.image-retention form { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
.image-retention :deep(.ds-input) { max-width: 180px; }
.image-retention p { margin: 0; color: var(--ds-muted); line-height: 1.6; font-size: 13px; }
.image-retention label { color: var(--ds-ink-soft); font-size: 13px; }
</style>
