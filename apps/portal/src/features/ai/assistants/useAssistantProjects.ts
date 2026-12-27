import { computed, ref } from "vue";
import { workspaceProjectsApi, type WorkspaceProject } from "@/api/workspaceProjects";
import type { workspaceRuntimeApi } from "@/api/workspaceRuntime";
import { useWorkspaceMutation } from "../workbench/useWorkspaceContext";

type SessionDetail = Awaited<ReturnType<typeof workspaceRuntimeApi.session>>;
type Project = Pick<WorkspaceProject, "id" | "title">;

export function useAssistantProjects() {
  const projects = ref<Project[]>([]);
  const projectID = ref("");
  const unavailable = ref(false);
  const listing = ref(false);
  const listFailed = ref(false);
  let generation = 0;
  const selected = computed(() => projects.value.find((p) => p.id === projectID.value));
  const initialLink = useWorkspaceMutation();
  let pendingLink = "";

  function reset() {
    generation++;
    listing.value = false;
    listFailed.value = false;
    projects.value = [];
    projectID.value = "";
    unavailable.value = false;
    pendingLink = "";
    initialLink.reset();
  }

  function choose(choices: Project[], id: string) {
    projects.value = choices;
    projectID.value = choices.some((p) => p.id === id) ? id : "";
    unavailable.value = !!id && !projectID.value;
  }

  async function loadForNewSession(id: string, signal: AbortSignal) {
    const request = ++generation;
    listing.value = true;
    listFailed.value = false;
    try {
      const page = await workspaceProjectsApi.list("active", undefined, signal);
      if (signal.aborted || generation !== request) return;
      const choices: Project[] = [...(page.items ?? [])];
      // An explicit project can be older than the first page.
      if (id && page.next_cursor && !choices.some((p) => p.id === id)) {
        const project = await workspaceProjectsApi.get(id, signal);
        if (signal.aborted || generation !== request) return;
        if (project.state === "active") choices.unshift(project);
      }
      choose(choices, id);
    } catch (error) {
      if (signal.aborted || generation !== request) return;
      // Never drop an explicit launch context silently.
      if (id) throw error;
      listFailed.value = true;
    } finally {
      if (generation === request) listing.value = false;
    }
  }

  function resume(detail: SessionDetail, fromRoute: string) {
    // Existing sessions may only choose a live association. A stale URL
    // must never recreate a removed link or fall back to another project.
    const info = detail.resume;
    choose(info?.projects ?? [], info?.active_project_id || fromRoute);
  }

  function created() {
    generation++;
    listing.value = false;
    listFailed.value = false;
    pendingLink = projectID.value;
    projects.value = selected.value ? [selected.value] : [];
  }

  async function linkOnce(identity: string, sessionID: string, signal: AbortSignal) {
    const id = pendingLink;
    if (!id) return true;
    const project = await initialLink.run([identity, "read", id], () => workspaceProjectsApi.get(id, signal));
    if (signal.aborted || !project) return false;
    if (project.state !== "active") {
      unavailable.value = true;
      return false;
    }
    const linked = await initialLink.run([identity, "thread", id, project.revision, sessionID], (key) =>
      workspaceProjectsApi.link(project, { kind: "thread", resource_id: sessionID }, false, key),
    );
    if (signal.aborted || !linked) return false;
    pendingLink = "";
    return true;
  }

  function detach() {
    if (pendingLink) projects.value = [];
    projectID.value = "";
    unavailable.value = false;
    pendingLink = "";
    initialLink.reset();
  }

  return {
    projects,
    projectID,
    selected,
    unavailable,
    listing,
    listFailed,
    reset,
    resume,
    loadForNewSession,
    created,
    linkOnce,
    linkError: initialLink.error,
    linking: initialLink.busy,
    detach,
  };
}
