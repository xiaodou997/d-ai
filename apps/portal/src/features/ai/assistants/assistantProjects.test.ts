import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { WorkspaceArtifact } from "@/api/workspaceAssets";
import { useAssistantProjects } from "./useAssistantProjects";
import { awaitArtifact } from "./awaitArtifact";

const api = vi.hoisted(() => ({ list: vi.fn(), get: vi.fn(), link: vi.fn(), artifact: vi.fn() }));
vi.mock("@/api/workspaceProjects", () => ({ workspaceProjectsApi: api }));
vi.mock("@/api/workspaceAssets", () => ({ assetsApi: api }));

const project = { id: "first", title: "季度复盘", revision: 2, state: "active" };
const signal = new AbortController().signal;
beforeEach(() => vi.resetAllMocks());
afterEach(() => vi.useRealTimers());

describe("assistant project selection", () => {
  it("continues after an optional list failure, but requires the requested context", async () => {
    const state = useAssistantProjects();
    api.list.mockRejectedValue(new Error("offline"));
    await state.loadForNewSession("", signal);
    expect(state.listFailed.value).toBe(true);
    await expect(state.loadForNewSession(project.id, signal)).rejects.toThrow("offline");
    expect(state.listing.value).toBe(false);
  });

  it("ignores a late list after a standalone session is already created", async () => {
    const state = useAssistantProjects();
    api.list.mockResolvedValue({ items: [project] });
    const load = state.loadForNewSession("", signal);
    state.created();
    await load;
    expect(state.projects.value).toEqual([]);
    expect(state.listing.value).toBe(false);
  });

  it("allows launching from an older project and only links once", async () => {
    const state = useAssistantProjects();
    api.list.mockResolvedValue({ items: [], next_cursor: "older" });
    api.get.mockResolvedValue(project);
    api.link.mockResolvedValue({ ...project, revision: 3 });
    await state.loadForNewSession(project.id, signal);
    expect(state.selected.value).toMatchObject(project);
    state.created();
    expect(await state.linkOnce("me", "session", signal)).toBe(true);
    expect(await state.linkOnce("me", "session", signal)).toBe(true);
    expect(api.link).toHaveBeenCalledTimes(1);
    state.detach();
    expect(state.projects.value).toHaveLength(1);
  });

  it("does not offer an unconfirmed project after abandoning the initial link", async () => {
    const state = useAssistantProjects();
    api.list.mockResolvedValue({ items: [project] });
    api.get.mockResolvedValue(project);
    api.link.mockRejectedValue(new Error("timeout"));
    await state.loadForNewSession(project.id, signal);
    state.created();
    expect(await state.linkOnce("me", "session", signal)).toBe(false);
    state.detach();
    expect(state.projects.value).toEqual([]);
    expect(state.projectID.value).toBe("");
    expect(await state.linkOnce("me", "session", signal)).toBe(true);
    expect(api.link).toHaveBeenCalledTimes(1);
  });
});

const artifact = (state: string) => ({ id: "result", file: { state } }) as WorkspaceArtifact;
describe("saved artifact availability", () => {
  it("stops immediately on a terminal state", async () => {
    await expect(awaitArtifact(artifact("failed"), signal)).rejects.toThrow("处理失败");
    expect(api.artifact).not.toHaveBeenCalled();
  });
  it("stops polling when the workspace changes", async () => {
    vi.useFakeTimers();
    const controller = new AbortController();
    const waiting = awaitArtifact(artifact("pending"), controller.signal);
    controller.abort();
    await expect(waiting).rejects.toMatchObject({ name: "AbortError" });
    await vi.advanceTimersByTimeAsync(10000);
    expect(api.artifact).not.toHaveBeenCalled();
  });
  it("uses bounded metadata reads while the worker is processing", async () => {
    vi.useFakeTimers();
    api.artifact.mockResolvedValue(artifact("processing"));
    const checked = expect(awaitArtifact(artifact("pending"), signal)).rejects.toThrow("稍后重试");
    await vi.advanceTimersByTimeAsync(6500);
    await checked;
    expect(api.artifact).toHaveBeenCalledTimes(4);
  });
});
