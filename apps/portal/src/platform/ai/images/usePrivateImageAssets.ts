import { onScopeDispose, shallowRef, watch } from "vue";
import type { PortalImageApi } from "./types";

export function usePrivateImageAssets(sources: () => string[], api: PortalImageApi) {
  const urls = shallowRef<Record<string, string>>({});
  const error = shallowRef("");
  const downloads = new Set<string>();
  const downloadRequests = new Set<AbortController>();
  const pending = new Map<string, AbortController>();
  const versions = new Map<string, string>();
  const checks = new Set<AbortController>();
  const checking = new Set<string>(); // Blob URLs distinguish successive loads of the same source.
  let disposed = false;
  let generation = 0;

  function revokeAll() {
    generation++;
    for (const controller of pending.values()) controller.abort();
    for (const controller of downloadRequests) controller.abort();
    downloadRequests.clear();
    pending.clear();
    for (const controller of checks) controller.abort();
    checks.clear();
    checking.clear();
    versions.clear();
    for (const url of [...Object.values(urls.value), ...downloads]) URL.revokeObjectURL(url);
    downloads.clear();
    urls.value = {};
  }
  function remove(source: string) {
    const url = urls.value[source];
    if (url) URL.revokeObjectURL(url);
    versions.delete(source);
    const next = { ...urls.value };
    delete next[source];
    urls.value = next;
  }

  function load(source: string) {
    if (!api.readAsset || pending.has(source)) return;
    const controller = new AbortController();
    const epoch = generation;
    let version = "";
    pending.set(source, controller);
    api.readAsset(source, controller.signal, value => { version = value; }).then(blob => {
      if (disposed || controller.signal.aborted || generation !== epoch || !sources().includes(source)) return;
      if (version && urls.value[source] && versions.get(source) !== version) remove(source);
      if (version) versions.set(source, version);
      if (!urls.value[source]) urls.value = { ...urls.value, [source]: URL.createObjectURL(blob) };
      error.value = "";
    }).catch(() => {
      if (disposed || controller.signal.aborted || generation !== epoch) return;
      remove(source);
      error.value = "图片无法读取，请刷新重试。";
    }).finally(() => { if (pending.get(source) === controller) pending.delete(source); });
  }

  async function check(batch: string[]) {
    if (!api.previewVersions) return;
    const controller = new AbortController();
    const current = batch.map(source => urls.value[source]);
    checks.add(controller);
    current.forEach(url => checking.add(url));
    // A stalled check must not leave a revoked preview visible indefinitely.
    const remote = versions.get(batch[0])?.startsWith("remote-");
    const timeout = window.setTimeout(() => controller.abort(), remote ? 65_000 : 15_000);
    let result: string[] = [];
    try {
      result = await api.previewVersions(batch, controller.signal);
    } catch {
      // Discard these previews on transport or authorization failure.
    } finally {
      window.clearTimeout(timeout);
      checks.delete(controller);
      current.forEach(url => checking.delete(url));
    }
    batch.forEach((source, i) => {
      if (disposed || urls.value[source] !== current[i]) return;
      if (result[i] && result[i] === versions.get(source)) return;
      remove(source);
      if (result[i]) load(source);
      else error.value = "图片无法读取，请刷新重试。";
    });
  }

  function sync(force = false) {
    if (disposed || !api.readAsset) return;
    const wanted = new Set(sources());
    for (const source of Object.keys(urls.value)) if (!wanted.has(source)) remove(source);
    for (const [source, controller] of pending) if (!wanted.has(source)) { controller.abort(); pending.delete(source); }
    const batch: string[] = [];
    for (const source of wanted) {
      const url = urls.value[source];
      if (pending.has(source) || (url && (!force || checking.has(url)))) continue;
      const version = versions.get(source);
      if (!url || !version || !api.previewVersions) load(source);
      else if (version.startsWith("remote-")) void check([source]);
      else batch.push(source);
    }
    for (let i = 0; i < batch.length; i += 32) void check(batch.slice(i, i + 32));
  }
  watch(sources, () => sync(), { immediate: true });
  watch(() => api.assetIdentity?.(), () => { revokeAll(); error.value = ""; sync(); });
  const timer = window.setInterval(() => sync(true), 30_000);
  onScopeDispose(() => { disposed = true; window.clearInterval(timer); revokeAll(); });

  async function download(source: string) {
    if (!api.readAsset) { window.open(source, "_blank", "noopener,noreferrer"); return; }
    const epoch = generation;
    const controller = new AbortController(); downloadRequests.add(controller);
    let blob: Blob;
    try { blob = await api.readAsset(source, controller.signal); }
    catch (error) { if (!disposed && epoch === generation) revokeAll(); throw error; }
    finally { downloadRequests.delete(controller); }
    if (disposed || epoch !== generation) return;
    const url = URL.createObjectURL(blob); downloads.add(url);
    const anchor = document.createElement("a"); anchor.href = url; anchor.download = "image"; anchor.click();
    window.setTimeout(() => { URL.revokeObjectURL(url); downloads.delete(url); }, 1000);
  }
  return { urls, error, download, preview: (source: string) => api.readAsset ? urls.value[source] || "" : source };
}
