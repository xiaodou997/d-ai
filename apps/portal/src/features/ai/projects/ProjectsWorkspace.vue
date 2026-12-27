<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { FolderOpen, Plus, ArrowUpRight } from "lucide-vue-next";
import { PortalPagePanel } from "@/platform";
import { DsButton, DsEmpty, DsInput, DsModal, DsSelect, DsSkeleton, DsTabs, DsTag } from "@/shared/ui";
import { workspaceProjectsApi as api, type WorkspaceProject, type ProjectItem } from "@/api/workspaceProjects";
import { assetsApi, type WorkspaceArtifact } from "@/api/workspaceAssets";
import { workspaceRuntimeApi } from "@/api/workspaceRuntime";
import { useWorkspaceContext, useWorkspaceMutation } from "../workbench/useWorkspaceContext";
import ArtifactShareDialog from "./ArtifactShareDialog.vue";
const { identity, root } = useWorkspaceContext(),
  route = useRoute(),
  router = useRouter();
const projects = ref<WorkspaceProject[]>([]),
  project = ref<WorkspaceProject>(),
  items = ref<ProjectItem[]>([]),
  tab = ref("active"),
  cursor = ref(""),
  loading = ref(false),
  loadError = ref("");
const modal = ref<"create" | "rename" | "state" | "link" | "unlink">(),
  title = ref(""),
  state = ref<"active" | "archived" | "deleted">("archived"),
  selected = ref<ProjectItem>(),
  resource = ref(""),
  resources = ref<{ value: string; label: string; kind: "thread" | "artifact" | "file"; id: string }[]>([]),
  artifacts = ref<WorkspaceArtifact[]>([]),
  share = ref(false);
const mutation = useWorkspaceMutation(),
  { busy, error } = mutation;
let epoch = 0,
  controller: AbortController | undefined;
const projectID = computed(() => (typeof route.params.projectId === "string" ? route.params.projectId : ""));
const localDrafts = ref(new Map<string, string>());
watch(
  [identity, items],
  async ([owner, entries], _, cleanup) => {
    let active = true;
    cleanup(() => {
      active = false;
    });
    localDrafts.value = new Map();
    const ids = entries.filter((item) => item.kind === "artifact").map((item) => item.resource_id);
    if (!ids.length) return;
    try {
      const { artifactDrafts } = await import("../content-pages/storage");
      const drafts = await artifactDrafts(owner, ids);
      if (active) localDrafts.value = drafts;
    } catch {
      // Local storage may be disabled. Server projects are still usable.
    }
  },
  { immediate: true },
);
const shares = computed(() =>
  artifacts.value
    .filter((a) => items.value.some((i) => i.kind === "artifact" && i.resource_id === a.id))
    .map((a) => ({ id: a.id, label: a.file.name || "成果", expiresAt: a.file.expires_at })),
);
async function load(more = false) {
  const current = ++epoch;
  controller?.abort();
  controller = new AbortController();
  const signal = controller.signal;
  loading.value = true;
  loadError.value = "";
  try {
    if (projectID.value) {
      const [p, i] = await Promise.all([
        api.get(projectID.value, signal),
        api.items(projectID.value, more ? cursor.value : undefined, signal),
      ]);
      if (current !== epoch) return;
      project.value = p;
      items.value = more ? [...items.value, ...(i.items || [])] : i.items || [];
      cursor.value = i.next_cursor || "";
    } else {
      const p = await api.list(
        tab.value === "archived" ? "archived" : "active",
        more ? cursor.value : undefined,
        signal,
      );
      if (current !== epoch) return;
      projects.value = more ? [...projects.value, ...(p.items || [])] : p.items || [];
      cursor.value = p.next_cursor || "";
    }
  } catch (e) {
    if (current === epoch && !signal.aborted) loadError.value = e instanceof Error ? e.message : "项目加载失败";
  } finally {
    if (current === epoch) loading.value = false;
  }
}
watch(
  [identity, projectID, tab],
  () => {
    projects.value = [];
    project.value = undefined;
    items.value = [];
    cursor.value = "";
    modal.value = undefined;
    share.value = false;
    resources.value = [];
    artifacts.value = [];
    mutation.reset();
    void load();
  },
  { immediate: true },
);
async function openResources(forShare = false) {
  const current = epoch;
  resource.value = "";
  resources.value = [];
  error.value = "";
  try {
    const [a, f, s] = await Promise.all([
      assetsApi.artifacts("user"),
      assetsApi.files("user"),
      workspaceRuntimeApi.sessions("user"),
    ]);
    if (current !== epoch) return;
    artifacts.value = a.items || [];
    resources.value = [
      ...(a.items || []).map((a) => ({
        value: `artifact:${a.id}`,
        label: `成果 · ${a.file.name}`,
        kind: "artifact" as const,
        id: a.id,
      })),
      ...(f.items || [])
        .filter((f) => f.state === "ready")
        .map((f) => ({ value: `file:${f.id}`, label: `文件 · ${f.name}`, kind: "file" as const, id: f.id })),
      ...(s.items || []).map((s) => ({
        value: `thread:${s.id}`,
        label: `对话 · ${s.title}`,
        kind: "thread" as const,
        id: s.id,
      })),
    ];
    if (forShare) share.value = true;
    else modal.value = "link";
  } catch (e) {
    if (current === epoch) error.value = e instanceof Error ? e.message : "读取本人资源失败";
  }
}
async function commit() {
  const action = modal.value,
    p = project.value,
    current = epoch;
  const result = await mutation.run(
    [identity.value, action, p?.id, p?.revision, title.value, state.value, resource.value, selected.value],
    async (key) => {
      if (action === "create") return api.create(title.value.trim(), key);
      if (!p) throw new Error("项目不可用");
      if (action === "rename") return api.rename(p, title.value.trim(), key);
      if (action === "state") return api.state(p, state.value, key);
      const r =
        action === "unlink"
          ? selected.value && { kind: selected.value.kind, resource_id: selected.value.resource_id }
          : resources.value.find((r) => r.value === resource.value);
      if (!r) throw new Error("请选择资源");
      return api.link(
        p,
        { kind: r.kind, resource_id: "resource_id" in r ? r.resource_id : r.id },
        action === "unlink",
        key,
      );
    },
  );
  if (!result || current !== epoch) return;
  modal.value = undefined;
  if (action === "state" && state.value === "deleted") await router.push(`${root.value}/projects`);
  else if (action === "create") await router.push(`${root.value}/projects/${result.id}`);
  else await load();
}
function open(item: ProjectItem) {
  if (item.kind !== "thread") {
    void router.push({ path: `${root.value}/library`, query: { [item.kind]: item.resource_id } });
    return;
  }
  if (item.assistant_bound) {
    void router.push({
      path: `${root.value}/sessions/${item.resource_id}`,
      query: { project: projectID.value },
    });
  } else {
    void router.push({ path: `${root.value}/chat`, query: { session: item.resource_id } });
  }
}
onBeforeUnmount(() => {
  epoch++;
  controller?.abort();
  mutation.reset();
});
</script>
<template>
  <PortalPagePanel
    :icon="FolderOpen"
    :breadcrumbs="[
      { label: '工作台', to: root },
      { label: '项目', to: projectID ? `${root}/projects` : undefined },
      ...(project ? [{ label: project.title }] : []),
    ]"
    description="将同一件事情的对话、资料和成果放在一起"
  >
    <template #actions
      ><DsButton
        v-if="!projectID"
        variant="primary"
        @click="
          title = '';
          modal = 'create';
        "
        ><Plus :size="16" />新建项目</DsButton
      ><template v-else-if="project"
        ><DsButton
          @click="
            title = project.title;
            modal = 'rename';
          "
          >重命名</DsButton
        ><DsButton
          @click="
            state = project.state === 'active' ? 'archived' : 'active';
            modal = 'state';
          "
          >{{ project.state === "active" ? "归档" : "恢复使用" }}</DsButton
        ><DsButton
          @click="
            state = 'deleted';
            modal = 'state';
          "
          >移入回收站</DsButton
        ></template
      ></template
    >
    <div class="projects-workspace">
      <DsTabs
        v-if="!projectID"
        v-model="tab"
        :tabs="[
          { key: 'active', label: '正在进行' },
          { key: 'archived', label: '已归档' },
        ]"
      />
      <p v-if="loadError" role="alert">{{ loadError }}<DsButton @click="load()">重试</DsButton></p>
      <p v-if="error && !modal" role="alert">{{ error }}</p>
      <DsSkeleton v-if="loading" />
      <template v-else-if="projectID && project"
        ><div class="project-heading">
          <DsTag>{{ project.state === "active" ? "正在进行" : "已归档" }}</DsTag
          ><DsButton
            v-if="project.state === 'active'"
            variant="primary"
            @click="router.push({ path: root + '/assistants', query: { project: project.id } })"
            >使用助手</DsButton
          >
          <DsButton :disabled="project.state !== 'active'" @click="openResources()">添加已有内容</DsButton
          ><DsButton @click="openResources(true)">分享一份成果</DsButton>
        </div>
        <p class="muted">
          项目只组织你自己的资源。分享时仅开放选定成果，不开放整个项目；生成图片仍按原期限清理。
        </p>
        <div v-if="items.length" class="project-list">
          <article v-for="item in items" :key="item.id">
            <div>
              <DsTag>{{ { thread: "对话", artifact: "成果", file: "文件" }[item.kind] }}</DsTag>
              <h2>{{ item.title || "未命名内容" }}</h2>
            </div>
            <div>
              <DsButton
                v-if="item.kind === 'artifact' && localDrafts.has(item.resource_id)"
                variant="link"
                @click="
                  router.push({
                    path: root + '/content-pages',
                    query: { draft: localDrafts.get(item.resource_id) },
                  })
                "
                >继续编辑本机内容页</DsButton
              >
              <DsButton @click="open(item)">打开<ArrowUpRight :size="14" /></DsButton
              ><DsButton
                :disabled="busy || project.state !== 'active'"
                @click="
                  selected = item;
                  modal = 'unlink';
                "
                >移出项目</DsButton
              >
            </div>
          </article>
        </div>
        <DsEmpty
          v-else
          title="这个项目还是空的"
          description="添加已有对话和资料，或在助手任务中选择关联此项目。"
      /></template>
      <template v-else-if="!projectID"
        ><div v-if="projects.length" class="project-grid">
          <button v-for="p in projects" :key="p.id" @click="router.push(`${root}/projects/${p.id}`)">
            <FolderOpen :size="24" />
            <h2>{{ p.title }}</h2>
            <p>{{ tab === "active" ? "继续整理这个项目" : "查看归档内容" }}<ArrowUpRight :size="16" /></p>
          </button>
        </div>
        <DsEmpty v-else title="还没有项目" description="为一次旅行、一门课程或一项创作建个项目。" /></template
      ><DsButton v-if="cursor" :disabled="loading" @click="load(true)">加载更多</DsButton>
    </div>
    <DsModal
      :open="!!modal"
      :title="
        {
          create: '新建项目',
          rename: '重命名项目',
          state: state === 'deleted' ? '移入回收站' : '更改项目状态',
          link: '添加自己的内容',
          unlink: '移出项目',
        }[modal || 'create']
      "
      @close="!busy && (modal = undefined)"
      ><div class="project-form">
        <label v-if="modal === 'create' || modal === 'rename'"
          >项目名称<DsInput v-model="title" maxlength="120" /></label
        ><template v-if="modal === 'link'"
          ><DsSelect v-model="resource" aria-label="添加内容" :options="resources" />
          <p>列出最近的本人对话和前 100 份文件、成果。已过期或未处理完成的文件不可加入。</p></template
        >
        <p v-if="modal === 'unlink'">仅移除关联，原始内容仍保留在自己的资料或会话中。</p>
        <p v-if="modal === 'state'">
          {{
            state === "deleted"
              ? "项目将移入回收站，与项目关联的分享会失效。原始资源按各自的保留规则处理。"
              : state === "archived"
                ? "归档后暂停添加内容，已有内容仍可查看。"
                : "恢复后可以继续添加内容。"
          }}
        </p>
        <p v-if="error" role="alert">{{ error }}。如有版本冲突，请关闭对话框并刷新项目。</p>
      </div>
      <template #footer
        ><DsButton :disabled="busy" @click="modal = undefined">取消</DsButton
        ><DsButton
          variant="primary"
          :disabled="
            busy ||
            ((modal === 'create' || modal === 'rename') && !title.trim()) ||
            (modal === 'link' && !resource)
          "
          @click="commit"
          >{{ busy ? "保存中…" : "确认" }}</DsButton
        ></template
      ></DsModal
    >
    <ArtifactShareDialog
      :open="share"
      :identity="identity"
      :project-id="projectID"
      :artifacts="shares"
      @close="share = false"
    />
  </PortalPagePanel>
</template>
<style scoped>
.projects-workspace {
  padding: 28px;
  display: grid;
  gap: 22px;
}
.project-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px;
}
.project-grid > button {
  padding: 24px;
  background: var(--ds-panel);
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
  text-align: left;
  color: var(--ds-ink);
  cursor: pointer;
}
.project-grid svg {
  color: var(--ds-accent);
}
.project-grid h2,
.project-list h2 {
  font-size: 16px;
  overflow-wrap: anywhere;
}
.project-grid p {
  display: flex;
  justify-content: space-between;
  color: var(--ds-muted);
  font-size: 12px;
}
.project-list {
  display: grid;
  gap: 12px;
}
.project-list article {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 18px;
  border: 1px solid var(--ds-line);
  border-radius: var(--ds-radius-panel);
}
.project-list article > div:last-child,
.project-heading {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}
.project-form {
  padding: 22px;
  display: grid;
  gap: 14px;
}
.project-form label {
  display: grid;
  gap: 8px;
}
.project-form p,
.muted {
  font-size: 13px;
  line-height: 1.7;
  color: var(--ds-muted);
  margin: 0;
}
@media (max-width: 800px) {
  .project-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 640px) {
  .projects-workspace {
    padding: 16px;
  }
  .project-grid {
    grid-template-columns: 1fr;
  }
  .project-list article {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
