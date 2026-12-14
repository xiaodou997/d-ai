import { computed, ref } from "vue";
import { useAuthStore } from "@/stores/auth";
import type { WorkspaceRole } from "@/api/workspaceAssistants";
export function useWorkspaceContext() {
  const auth = useAuthStore();
  const role = computed<WorkspaceRole>(() => auth.userType <= 2 ? "admin" : auth.userType === 3 ? "tenant" : "user");
  const identity = computed(() => `${auth.userType}:${auth.userInfo?.tenantId || ""}:${auth.userInfo?.sub || ""}:${auth.isTenantOperations}`);
  const root = computed(() => role.value === "admin" ? "/admin/ai" : `/${role.value === "user" ? "customer" : "tenant"}/workbench`);
  return { auth, role, identity, root };
}
// Keep an uncertain mutation's key until its result is known; changed inputs
// intentionally get a different key. No content or credentials persist here.
export function useWorkspaceMutation() {
  const busy = ref(false), error = ref("");
  const keys = new Map<string,string>();
  let epoch = 0;
  async function run<T>(fingerprint: unknown, call: (key: string) => Promise<T>): Promise<T | undefined> {
    if (busy.value) return;
    const stamp = JSON.stringify(fingerprint), key = keys.get(stamp) || crypto.randomUUID(); keys.set(stamp, key);
    const current = epoch; busy.value = true; error.value = "";
    try { const result = await call(key); if(current !== epoch) return; keys.delete(stamp); return result; }
    catch (e) { if(current !== epoch) return; error.value = e instanceof Error ? e.message : "操作失败，请重试"; return undefined; }
    finally { if(current === epoch) busy.value = false; }
  }
  return { busy, error, run, reset: () => { epoch++; keys.clear(); busy.value=false; error.value = ""; } };
}
