import { ref, shallowRef, watch, type Ref } from "vue";

// The three sections resolve and retry independently, including when the
// account changes before a request has had time to settle.
export function useWorkbenchSection<T>(
  identity: Readonly<Ref<string>>,
  read: (signal: AbortSignal) => Promise<{ items?: T[] | null }>,
) {
  const items = shallowRef<T[]>([]);
  const pending = ref(false);
  const failed = ref(false);
  const attempt = ref(0);
  watch(
    [identity, attempt],
    async (_, __, cleanup) => {
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const { signal } = controller;
      items.value = [];
      failed.value = false;
      pending.value = true;
      try {
        const page = await read(signal);
        if (!signal.aborted) items.value = page.items ?? [];
      } catch {
        if (!signal.aborted) failed.value = true;
      } finally {
        if (!signal.aborted) pending.value = false;
      }
    },
    { immediate: true },
  );
  return {
    items,
    pending,
    failed,
    retry: () => {
      attempt.value++;
    },
  };
}
