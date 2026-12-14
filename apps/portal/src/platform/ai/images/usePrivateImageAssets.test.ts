import { effectScope, shallowRef } from "vue";
import { flushPromises } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { usePrivateImageAssets } from "./usePrivateImageAssets";
import type { PortalImageApi } from "./types";

afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers(); });
function api(readAsset: NonNullable<PortalImageApi["readAsset"]>, identity: () => string): PortalImageApi {
  return { readAsset, assetIdentity: identity, listModels: vi.fn(), listJobs: vi.fn(), createTask: vi.fn(), getTask: vi.fn(), cancelTask: vi.fn(), deleteTask: vi.fn() };
}
describe("private image blobs", () => {
  it("revokes blobs on identity change, permission failure and unmount", async () => {
    vi.useFakeTimers();
    let count = 0;
    vi.spyOn(URL, "createObjectURL").mockImplementation(() => `blob:${++count}`);
    const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const identity = shallowRef("user-a");
    const read = vi.fn().mockResolvedValue(new Blob(["image"]));
    const scope = effectScope();
    const assets = scope.run(() => usePrivateImageAssets(() => ["/image"], api(read, () => identity.value)))!;
    await flushPromises();
    expect(assets.preview("/image")).toBe("blob:1");
    identity.value = "user-b";
    await flushPromises();
    expect(revoke).toHaveBeenCalledWith("blob:1");
    expect(assets.preview("/image")).toBe("blob:2");
    await vi.advanceTimersByTimeAsync(30_000);
    expect(assets.preview("/image")).toBe("blob:2");
    expect(revoke).not.toHaveBeenCalledWith("blob:2");
    read.mockRejectedValue(new Error("forbidden"));
    await vi.advanceTimersByTimeAsync(30_000);
    expect(revoke).toHaveBeenCalledWith("blob:2");
    expect(assets.preview("/image")).toBe("");
    scope.stop();
    expect(vi.getTimerCount()).toBe(0);
  });
  it("checks 20 cached previews in one call and drops only revoked versions", async () => {
    vi.useFakeTimers();
    const sources = Array.from({ length: 20 }, (_, i) => "/preview/" + i);
    let count = 0;
    vi.spyOn(URL, "createObjectURL").mockImplementation(() => `blob:${++count}`);
    const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const read = vi.fn<NonNullable<PortalImageApi["readAsset"]>>(async (source, _signal, version) => {
      version?.(source);
      return new Blob(["image"]);
    });
    const previewVersions = vi.fn().mockResolvedValue(sources.map((source, i) => i === 1 ? "" : source));
    const scope = effectScope();
    const assets = scope.run(() => usePrivateImageAssets(() => sources, { ...api(read, () => "user"), previewVersions }))!;
    await flushPromises();
    const first = assets.preview(sources[0]);
    const removed = assets.preview(sources[1]);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(previewVersions).toHaveBeenCalledTimes(1);
    expect(previewVersions.mock.calls[0][0]).toEqual(sources);
    expect(read).toHaveBeenCalledTimes(20);
    expect(assets.preview(sources[0])).toBe(first);
    expect(assets.preview(sources[1])).toBe("");
    expect(revoke).toHaveBeenCalledWith(removed);
    scope.stop();
  });
  it("does not create a blob from a response arriving after logout", async () => {
    const create = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:late");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    let finish!: (blob: Blob) => void;
    const read = vi.fn((_source: string, _signal?: AbortSignal) => new Promise<Blob>((resolve) => { finish = resolve; }));
    const scope = effectScope();
    scope.run(() => usePrivateImageAssets(() => ["/image"], api(read, () => "user")));
    const signal = read.mock.calls[0][1];
    scope.stop(); finish(new Blob(["late"])); await flushPromises();
    expect(signal?.aborted).toBe(true);
    expect(create).not.toHaveBeenCalled();
  });
});
