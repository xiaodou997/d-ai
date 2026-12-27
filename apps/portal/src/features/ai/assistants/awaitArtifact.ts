import { assetsApi, type WorkspaceArtifact } from "@/api/workspaceAssets";

// A successful save reserves the artifact immediately. Project links require
// the background worker's ready file. Re-read metadata only, never re-save.
export async function awaitArtifact(artifact: WorkspaceArtifact, signal: AbortSignal) {
  const deadline = AbortSignal.any([signal, AbortSignal.timeout(10_000)]);
  let item = artifact;
  for (const delay of [500, 1000, 2000, 3000]) {
    if (!["pending", "processing", "uploading"].includes(item.file.state)) break;
    deadline.throwIfAborted();
    await new Promise<void>((resolve, reject) => {
      const timer = setTimeout(() => {
        deadline.removeEventListener("abort", cancel);
        resolve();
      }, delay);
      function cancel() {
        clearTimeout(timer);
        reject(deadline.reason);
      }
      deadline.addEventListener("abort", cancel, { once: true });
    });
    deadline.throwIfAborted();
    item = await assetsApi.artifact("user", artifact.id, deadline);
  }
  if (item.file.state !== "ready") {
    throw new Error(
      item.file.state === "failed" ? "成果处理失败，请查看资料与成果" : "成果仍在处理中，请稍后重试加入项目",
    );
  }
  return item;
}
