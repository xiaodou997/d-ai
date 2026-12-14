<script setup lang="ts">
import { computed, ref } from "vue";
import { ArrowRight, ArrowUpRight, Layers3, MoveRight } from "lucide-vue-next";
import { DsButton, DsTabs } from "@/shared/ui";
import { PortalPagePanel } from "@/platform";
import samples from "./visual-samples.json";

const props = defineProps<{ busy?: boolean }>();
const emit = defineEmits<{ open: [id: string] }>();
const selected = ref(samples[0].id), page = ref("0");
const current = computed(() => samples.find(s => s.id === selected.value)!);
const pages = ["封面", "内容页", "复杂图示"];
const tabs = pages.map((label,i)=>({key:String(i),label}));
const preview = (id: string, index: number) => `/presentation-samples/${id}-${index+1}.png`;
</script>

<template>
  <PortalPagePanel :icon="Layers3" :breadcrumbs="[{label:'视觉方向'}]" description="同一内容 · 三套设计">
  <section class="sample-gallery" aria-label="演示文稿视觉方向">
    <div class="gallery-intro">
      <div><p class="eyebrow">LANMIAO / DESIGN STUDIES</p><h2 class="gallery-title">同一个想法，<br />三种设计表达。</h2><p class="gallery-lead">先比较完整的视觉方向，再进入画布继续打磨。<br />每套包含封面、内容页和复杂图示，使用同一份蓝喵产品内容。</p></div>
      <div class="intro-note"><Layers3 :size="24" /><strong>3 个方向 · 9 张样页</strong><span>文字与结构图均可继续编辑</span></div>
    </div>
    <div class="sample-directions">
      <button v-for="sample in samples" :key="sample.id" type="button" class="sample-card" :class="{selected:selected===sample.id}" :aria-pressed="selected===sample.id" :aria-label="`比较${sample.name}`" @click="selected=sample.id">
        <div class="card-preview"><img :src="preview(sample.id,0)" :alt="`${sample.name}封面`" width="1280" height="720" /><span class="preview-arrow"><ArrowUpRight :size="20" /></span></div>
        <div class="card-description"><span class="card-number">{{sample.number}}</span><div><h2>{{sample.name}}</h2><p>{{sample.subtitle}}</p></div><span class="card-status">{{selected===sample.id?'正在比较':'查看样页'}}</span></div>
      </button>
    </div>
    <div class="selected-direction">
      <div class="direction-heading"><div><p class="eyebrow">DIRECTION {{current.number}}</p><h2>{{current.name}}</h2></div><DsButton variant="primary" :disabled="props.busy" @click="emit('open',current.id)">用{{current.name}}开始编辑 <ArrowRight :size="16" /></DsButton></div>
      <div class="direction-layout">
        <div class="sample-stage">
          <DsTabs v-model="page" class="sample-pages" :tabs="tabs" aria-label="样页类型" />
          <div class="sample-image" :aria-label="`${current.name} · ${pages[Number(page)]}`"><img :src="preview(current.id,Number(page))" :alt="`${current.name} · ${pages[Number(page)]}`" width="1280" height="720" /></div>
          <p class="stage-caption"><span>{{current.name}} / {{pages[Number(page)]}}</span><span>样页使用产品规划内容</span></p>
        </div>
        <aside class="direction-notes"><h3>这一方向的设计语言</h3><p>{{current.description}}</p><ol><li v-for="rule in current.rules" :key="rule">{{rule}}</li></ol><div class="direction-keywords"><span v-for="keyword in current.keywords" :key="keyword">{{keyword}}</span></div><p class="editing-note"><MoveRight :size="18" />进入编辑器后，可直接改字、调整图形、保存工程并导出 PPTX。</p></aside>
      </div>
    </div>
    <p class="gallery-footnote">三套方向分别保存草稿。参考 PPT Master 的设计组织方法，样页与配图为本次原创；当前展示的是视觉样稿，还未接入云端风格库。</p>
  </section>
  </PortalPagePanel>
</template>

<style scoped>
.sample-gallery{display:grid;gap:32px;padding:24px 28px}.gallery-intro{display:flex;justify-content:space-between;align-items:flex-end;gap:24px;padding:16px 0 8px}.eyebrow{font:12px var(--ds-font-mono);letter-spacing:.14em;color:var(--ds-muted);margin:0 0 16px}.gallery-title{font-size:clamp(32px,3.5vw,54px);line-height:1.2;letter-spacing:-.04em;margin:0;color:var(--ds-ink)}.gallery-lead{font-size:15px;line-height:1.9;color:var(--ds-muted);margin:20px 0 0}.intro-note{display:grid;gap:9px;padding-bottom:8px;color:var(--ds-muted);font-size:12px}.intro-note svg{color:var(--ds-accent);margin-bottom:4px}.intro-note strong{font-size:15px;color:var(--ds-ink)}.sample-directions{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:22px}.sample-card{min-width:0;text-align:left;padding:0;border:1px solid var(--ds-line);border-radius:var(--ds-radius-xl);background:var(--ds-panel);color:var(--ds-ink);overflow:hidden;cursor:pointer;transition:transform .18s,border-color .18s,box-shadow .18s}.sample-card:hover{transform:translateY(-3px);border-color:var(--ds-accent)}.sample-card.selected{border-color:var(--ds-accent);box-shadow:var(--ds-shadow-accent-outline)}.sample-card:focus-visible{outline:2px solid var(--ds-accent);outline-offset:4px}.card-preview{position:relative;aspect-ratio:16/9;overflow:hidden;background:var(--ds-panel-muted)}.card-preview img,.sample-image img{display:block;width:100%;height:auto}.preview-arrow{display:grid;place-items:center;position:absolute;right:12px;bottom:12px;width:32px;height:32px;background:var(--ds-panel);border:1px solid var(--ds-line);border-radius:var(--ds-radius-circle);color:var(--ds-ink)}.card-description{display:flex;align-items:center;gap:12px;padding:20px 18px}.card-number{font:13px var(--ds-font-mono);color:var(--ds-muted);align-self:flex-start;margin-top:3px}.card-description h2{font-size:19px;letter-spacing:-.02em;margin:0 0 5px}.card-description p{font-size:12px;color:var(--ds-muted);margin:0}.card-status{font-size:11px;color:var(--ds-muted);margin-left:auto;white-space:nowrap}.selected .card-status{color:var(--ds-accent)}.selected-direction{padding-top:12px}.direction-heading{display:flex;justify-content:space-between;align-items:flex-end;gap:16px;margin-bottom:22px}.direction-heading .eyebrow{margin-bottom:9px}.direction-heading h2{font-size:29px;margin:0}.direction-layout{display:grid;grid-template-columns:minmax(0,1fr) 250px;gap:30px}.sample-stage{min-width:0}.sample-pages{margin-bottom:16px}.sample-image{border:1px solid var(--ds-line);border-radius:var(--ds-radius-control);overflow:hidden;background:var(--ds-panel);box-shadow:var(--ds-shadow-panel)}.stage-caption{display:flex;justify-content:space-between;gap:12px;font-size:11px;color:var(--ds-muted);margin:12px 0 0}.direction-notes{padding-top:58px;font-size:13px;line-height:1.8;color:var(--ds-muted)}.direction-notes h3{font-size:14px;margin:0 0 14px;color:var(--ds-ink)}.direction-notes p{margin:0 0 20px}.direction-notes ol{padding-left:18px;margin:0 0 24px}.direction-notes li{padding-left:3px;margin:12px 0}.direction-keywords{display:flex;flex-wrap:wrap;gap:8px}.direction-keywords span{padding:3px 8px;border:1px solid var(--ds-line);border-radius:var(--ds-radius-xs);font-size:11px}.direction-notes .editing-note{display:grid;gap:8px;margin-top:28px;padding-top:20px;border-top:1px solid var(--ds-line);font-size:12px}.editing-note svg{color:var(--ds-accent)}.gallery-footnote{font-size:11px;line-height:1.8;color:var(--ds-muted);margin:0;padding-top:16px;border-top:1px solid var(--ds-line)}@media(max-width:1000px){.sample-directions{gap:12px}.card-description{padding:15px 10px;gap:8px}.card-status{display:none}.direction-layout{grid-template-columns:minmax(0,1fr)}.direction-notes{padding-top:0;display:grid;grid-template-columns:1fr 1fr;gap:8px 24px}.direction-notes h3{grid-column:1/-1}.direction-notes .editing-note{margin-top:0}.intro-note{display:none}}@media(max-width:650px){.sample-directions{grid-template-columns:1fr}.gallery-intro{padding:0}.gallery-lead br{display:none}.direction-heading{align-items:flex-start;flex-direction:column}.direction-notes{display:block}.stage-caption{flex-direction:column;gap:4px}.sample-gallery{gap:24px}}
</style>
