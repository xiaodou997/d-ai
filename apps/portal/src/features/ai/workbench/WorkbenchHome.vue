<script setup lang="ts">
import { computed, inject, ref, watch } from "vue";
import { useRouter } from "vue-router";
import {
  ArrowUpRight,
  Sparkles,
  FolderOpen,
  Image,
  MessageSquare,
  Clock3,
  LayoutDashboard,
  FileText,
  Library,
} from "lucide-vue-next";
import { PortalPagePanel, notifyError } from "@/platform";
import { DsButton, DsSelect, DsSkeleton, DsTag } from "@/shared/ui";
import { defaultBrand, portalBrandKey } from "@/shared/brand";
import { assistantsApi, type CatalogAssistant } from "@/api/workspaceAssistants";
import { workspaceRuntimeApi, type WorkspaceSession } from "@/api/workspaceRuntime";
import { workspaceProjectsApi, type WorkspaceProject } from "@/api/workspaceProjects";
import { useWorkspaceContext } from "./useWorkspaceContext";
import { useWorkbenchSection } from "./useWorkbenchSection";
import { transferDraft } from "./draftTransfer";

const { auth, identity, root } = useWorkspaceContext();
const router = useRouter();
const brand = inject(portalBrandKey, ref(defaultBrand));
const prompt = ref("");
const destination = ref("chat");
const navigating = ref(false);
const {
  items: assistants,
  pending: loadingAssistants,
  failed: assistantsFailed,
  retry: retryAssistants,
} = useWorkbenchSection<CatalogAssistant>(identity, (signal) =>
  assistantsApi.catalog("user", undefined, signal, 6),
);
const {
  items: projects,
  pending: loadingProjects,
  failed: projectsFailed,
  retry: retryProjects,
} = useWorkbenchSection<WorkspaceProject>(identity, (signal) =>
  workspaceProjectsApi.list("active", undefined, signal, 4),
);
const {
  items: sessions,
  pending: loadingSessions,
  failed: sessionsFailed,
  retry: retrySessions,
} = useWorkbenchSection<WorkspaceSession>(identity, (signal) =>
  workspaceRuntimeApi.sessions("user", signal, 4),
);

const options = computed(() => [
  { value: "chat", label: "自由对话" },
  { value: "image", label: "生成图片" },
  ...assistants.value.map((a) => ({ value: a.id, label: a.name })),
]);

watch(identity, () => {
  prompt.value = "";
  destination.value = "chat";
});

async function start(id = destination.value) {
  if (navigating.value) return;
  const kind = id === "chat" || id === "image" || id === "catalog" ? id : "assistant";
  const path =
    kind === "assistant"
      ? "assistants/" + encodeURIComponent(id) + "/run"
      : kind === "image"
        ? "images"
        : kind === "catalog"
          ? "assistants"
          : "chat";
  navigating.value = true;
  const clear = transferDraft(identity.value, kind, prompt.value);
  try {
    if (await router.push(root.value + "/" + path)) clear();
  } catch {
    clear();
    notifyError("打开失败，请重试。草稿仍在当前页面。");
  } finally {
    navigating.value = false;
  }
}

function startFromKeyboard(event: KeyboardEvent) {
  if (!event.isComposing && event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
    event.preventDefault();
    void start();
  }
}

function openSession(session: WorkspaceSession) {
  void router.push(
    session.assistant_bound
      ? root.value + "/sessions/" + session.id
      : { path: root.value + "/chat", query: { session: session.id } },
  );
}
const recentDate = new Intl.DateTimeFormat("zh-CN", { month: "short", day: "numeric" });
</script>

<template>
  <PortalPagePanel
    :icon="LayoutDashboard"
    :breadcrumbs="[{ label: '我的工作台' }]"
    description="让日常的小事，轻松一点"
  >
    <template #actions>
      <DsButton @click="router.push('/customer/usage/overview')"
        >用量与费用<ArrowUpRight :size="14"
      /></DsButton>
    </template>
    <div class="workbench-home">
      <section class="workbench-hero">
        <div class="hero-copy">
          <h1>{{ auth.username || "你好" }}，今天想做点什么？</h1>
          <p>先写下想法，下一步可以编辑，确认后再发送或生成。</p>
        </div>
        <img
          class="hero-mascot"
          :class="{ custom: brand.icon !== defaultBrand.icon }"
          :src="brand.icon === defaultBrand.icon ? defaultBrand.mascot : brand.icon"
          alt=""
        />
        <form class="hero-composer" @submit.prevent="start()">
          <textarea
            v-model="prompt"
            rows="3"
            aria-label="任务描述"
            maxlength="12000"
            placeholder="写一段文案，整理一份资料，或描述脑海里的画面…"
            @keydown="startFromKeyboard"
          />
          <div class="composer-controls">
            <DsSelect v-model="destination" aria-label="选择任务方式" :options="options" />
            <DsButton type="submit" variant="primary" :loading="navigating"
              >开始任务<ArrowUpRight :size="16"
            /></DsButton>
          </div>
        </form>
        <nav class="workbench-shortcuts" aria-label="快捷开始">
          <DsButton variant="ghost" size="sm" @click="start('image')"><Image :size="16" />生成图片</DsButton>
          <DsButton variant="ghost" size="sm" @click="router.push(root + '/library')"
            ><Library :size="16" />资料与成果</DsButton
          >
          <DsButton variant="ghost" size="sm" @click="router.push(root + '/content-pages')"
            ><FileText :size="16" />内容页</DsButton
          >
        </nav>
      </section>

      <div class="home-recent">
        <section aria-labelledby="recent-sessions">
          <div class="section-heading">
            <h2 id="recent-sessions"><Clock3 :size="18" />最近对话</h2>
            <DsButton variant="link" size="sm" @click="router.push(root + '/tasks')"
              >任务记录<ArrowUpRight :size="14"
            /></DsButton>
          </div>
          <DsSkeleton v-if="loadingSessions" :rows="2" />
          <div v-else-if="sessionsFailed" class="home-notice" role="status">
            暂时无法读取最近对话<DsButton size="sm" @click="retrySessions">重试对话</DsButton>
          </div>
          <div v-else-if="sessions.length" class="home-list">
            <button v-for="s in sessions.slice(0, 4)" :key="s.id" @click="openSession(s)">
              <component :is="s.assistant_bound ? Sparkles : MessageSquare" :size="17" />
              <span>{{ s.title || "未命名对话" }}</span>
              <small>{{ s.assistant_bound ? "助手" : "对话" }} · {{ recentDate.format(s.updated_at) }}</small>
              <ArrowUpRight :size="15" />
            </button>
          </div>
          <div v-else class="home-notice">
            开始对话后，可以从这里继续。<DsButton size="sm" @click="start('chat')">新对话</DsButton>
          </div>
        </section>

        <section aria-labelledby="recent-projects">
          <div class="section-heading">
            <h2 id="recent-projects"><FolderOpen :size="18" />最近创建的项目</h2>
            <DsButton variant="link" size="sm" @click="router.push(root + '/projects')"
              >全部项目<ArrowUpRight :size="14"
            /></DsButton>
          </div>
          <DsSkeleton v-if="loadingProjects" :rows="2" />
          <div v-else-if="projectsFailed" class="home-notice" role="status">
            暂时无法读取项目<DsButton size="sm" @click="retryProjects">重试项目</DsButton>
          </div>
          <div v-else-if="projects.length" class="home-list">
            <button
              v-for="p in projects.slice(0, 4)"
              :key="p.id"
              @click="router.push(root + '/projects/' + p.id)"
            >
              <FolderOpen :size="17" /><span>{{ p.title }}</span
              ><ArrowUpRight :size="15" />
            </button>
          </div>
          <div v-else class="home-notice">
            把相关对话、资料和成果放在一起。<DsButton size="sm" @click="router.push(root + '/projects')"
              >创建项目</DsButton
            >
          </div>
        </section>
      </div>

      <section aria-labelledby="home-assistants">
        <div class="section-heading">
          <h2 id="home-assistants"><Sparkles :size="18" />随手可用的小帮手</h2>
          <DsButton variant="link" size="sm" @click="start('catalog')"
            >全部助手<ArrowUpRight :size="14"
          /></DsButton>
        </div>
        <DsSkeleton v-if="loadingAssistants" :rows="3" />
        <div v-else-if="assistantsFailed" class="home-notice" role="status">
          助手暂不可用，仍可对话或生图。<DsButton size="sm" @click="retryAssistants">重试助手</DsButton>
        </div>
        <div v-else-if="assistants.length" class="home-assistants">
          <button v-for="a in assistants.slice(0, 6)" :key="a.id" @click="start(a.id)">
            <span
              ><strong>{{ a.name }}</strong>
              <DsTag>{{ a.source === "platform" ? "官方" : a.source === "tenant" ? "空间" : "我的" }}</DsTag>
            </span>
            <span class="assistant-description">{{ a.description || "点击开始一项任务" }}</span>
          </button>
        </div>
        <div v-else class="home-notice">
          从写作、翻译或学习模板开始，创建自己的助手。
          <DsButton size="sm" @click="start('catalog')">创建助手</DsButton>
        </div>
      </section>
      <p class="home-retention">
        生成图片按后台设置的期限自动清理，保存到成果或项目也不会延长保留时间。重要图片请及时下载。
      </p>
    </div>
  </PortalPagePanel>
</template>

<style scoped>
.workbench-home {
  margin: 0 auto;
  max-width: 1180px;
  min-width: 0;
  padding: 24px 30px;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 28px;
}
.workbench-hero {
  position: relative;
  padding: 26px 30px 14px;
  background: var(--ds-accent-soft);
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-xl);
  overflow: hidden;
}
.hero-copy {
  position: relative;
  z-index: 1;
  padding-right: 130px;
}
.hero-copy h1 {
  margin: 0;
  font-size: clamp(22px, 2.1vw, 30px);
  letter-spacing: -0.6px;
  line-height: 1.38;
  color: var(--ds-ink);
  overflow-wrap: anywhere;
}
.hero-copy p {
  margin: 8px 0 20px;
  font-size: 13px;
  line-height: 1.65;
  color: var(--ds-ink-soft);
}
.hero-mascot {
  position: absolute;
  right: 36px;
  top: 5px;
  width: 132px;
  height: 132px;
  object-fit: contain;
  transform: rotate(-7deg);
}
.hero-mascot.custom {
  transform: none;
  top: 18px;
  width: 76px;
  height: 76px;
}
.hero-composer {
  position: relative;
  display: grid;
  gap: 8px;
  padding: 16px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
  box-shadow: var(--ds-shadow-sm);
}
.hero-composer:focus-within {
  border-color: var(--ds-accent);
  box-shadow: var(--ds-shadow-focus);
}
.hero-composer textarea {
  width: 100%;
  min-width: 0;
  resize: vertical;
  padding: 0;
  margin: 0;
  box-sizing: border-box;
  background: var(--ds-panel);
  color: var(--ds-ink);
  border: 0;
  font: inherit;
  font-size: 15px;
  line-height: 1.7;
  min-height: 68px;
  outline: none;
}
.hero-composer textarea::placeholder {
  color: var(--ds-muted);
}
.composer-controls,
.section-heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
}
.composer-controls > :first-child {
  max-width: 220px;
  flex: 1;
  min-width: 0;
}
.workbench-shortcuts {
  display: flex;
  flex-wrap: wrap;
  margin-top: 10px;
  align-items: center;
  gap: 6px;
}
.workbench-shortcuts .ds-btn {
  color: var(--ds-ink-soft);
}
.workbench-shortcuts svg,
.section-heading h2 svg,
.home-list button > svg:first-child {
  color: var(--ds-accent);
}
.section-heading {
  margin-bottom: 12px;
}
.section-heading h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 16px;
  color: var(--ds-ink);
  margin: 0;
}
.home-recent {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 24px;
}
.home-list,
.home-assistants > button,
.home-notice {
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  background: var(--ds-panel);
}
.home-list {
  overflow: hidden;
}
.home-list button,
.home-assistants > button {
  padding: 16px;
  width: 100%;
  text-align: left;
  min-width: 0;
  background: var(--ds-panel);
  color: var(--ds-ink);
  cursor: pointer;
}
.home-list button {
  display: flex;
  align-items: center;
  gap: 10px;
  border: 0;
  border-bottom: 1px solid var(--ds-line);
}
.home-list button:last-child {
  border-bottom: 0;
}
.home-list button:hover {
  background: var(--ds-panel-muted);
}
.home-list button:focus-visible,
.home-assistants button:focus-visible {
  outline: 2px solid var(--ds-accent);
  outline-offset: -3px;
}
.home-list span,
.home-assistants strong {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 14px;
}
.home-list small,
.home-list button > svg:last-child {
  font-size: 12px;
  color: var(--ds-muted);
}
.home-assistants {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}
.home-assistants > button {
  display: flex;
  flex-direction: column;
  gap: 10px;
  transition: border-color 0.15s;
}
.home-assistants > button:hover {
  border-color: var(--ds-accent);
}
.home-assistants > button > span:first-child {
  display: flex;
  gap: 12px;
  width: 100%;
  align-items: center;
}
.assistant-description {
  color: var(--ds-ink-soft);
  font-size: 13px;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
.home-retention {
  color: var(--ds-muted);
  margin: 0;
  font-size: 12px;
  line-height: 1.7;
}
.home-notice {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px;
  gap: 8px;
  line-height: 1.6;
  font-size: 13px;
  color: var(--ds-ink-soft);
}
@media (max-width: 940px) {
  .workbench-home {
    padding: 20px;
  }
  .home-recent {
    gap: 16px;
  }
  .home-assistants {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 740px) {
  .workbench-home {
    padding: 14px;
    gap: 22px;
  }
  .home-recent {
    grid-template-columns: minmax(0, 1fr);
    gap: 20px;
  }
  .workbench-hero {
    padding: 18px 14px 10px;
  }
  .hero-copy {
    padding-right: 58px;
  }
  .hero-copy h1 {
    font-size: 20px;
  }
  .hero-copy p {
    font-size: 12px;
    margin: 6px 0 12px;
  }
  .hero-mascot,
  .hero-mascot.custom {
    width: 66px;
    height: 66px;
    top: 16px;
    right: 6px;
  }
  .hero-composer {
    padding: 10px;
  }
  .hero-composer textarea {
    font-size: 16px;
  }
  .workbench-shortcuts {
    gap: 0;
    justify-content: space-between;
  }
  .workbench-shortcuts .ds-btn {
    padding-inline: 4px;
  }
  .home-assistants {
    gap: 10px;
  }
  .home-assistants > button {
    padding: 12px;
  }
  .home-assistants > button > span:first-child {
    gap: 4px;
  }
  .assistant-description {
    font-size: 12px;
  }
  .section-heading {
    margin-bottom: 8px;
  }
}
@media (max-width: 400px) {
  .home-assistants {
    grid-template-columns: minmax(0, 1fr);
  }
  .composer-controls .ds-btn {
    padding-inline: 10px;
  }
  .workbench-shortcuts .ds-btn {
    gap: 4px;
    padding-inline: 2px;
  }
}
</style>
