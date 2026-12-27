import { effectScope } from "vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import { formatUnitPriceUSD } from "@/shared/currency";
import { usePriceBookEntries } from "./usePriceBookEntries";
import type { PriceBookEntryRecord, PriceBookRecord } from "./pricingTypes";

const confirm = vi.hoisted(() => vi.fn());
vi.mock("element-plus", () => ({
  ElMessage: { success: vi.fn(), error: vi.fn(), warning: vi.fn() },
  ElMessageBox: { confirm }
}));

function pending<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((ok, fail) => { resolve = ok; reject = fail; });
  return { promise, resolve, reject };
}

const books: PriceBookRecord[] = ["a", "b", "readonly"].map(id => ({
  id, name: "book-" + id, description: "", status: "active"
}));
function row(model: string, capability = "image"): PriceBookEntryRecord {
  return {
    model_code: model, capability_type: capability, token_price_tiers: [],
    image_default_price_usd: 0.002, video_default_price_usd: 0,
    audio_tts_per_1m_chars_usd: 0, audio_stt_per_minute_usd: 0
  };
}
type Page = { items: PriceBookEntryRecord[] };

const scopes: ReturnType<typeof effectScope>[] = [];
afterEach(() => {
  for (const scope of scopes.splice(0)) scope.stop();
  confirm.mockReset();
});

function setup() {
  const scope = effectScope();
  scopes.push(scope);
  const api = {
    listPriceBooks: vi.fn(async () => ({ items: books })),
    listPriceBookEntries: vi.fn(async (id: string, _signal?: AbortSignal): Promise<Page> => ({ items: [row(id)] })),
    previewPriceBookEntry: vi.fn(async () => ({
      current_status: "missing_entry" as const, bound_groups: 0, bound_accounts: 0, bound_pools: 0,
      proposed: { cost_micro: 2000 }
    })),
    upsertPriceBookEntry: vi.fn(async () => ({})),
    deletePriceBookEntry: vi.fn(async () => ({}))
  };
  const sync = vi.fn(async () => ({ synced: 1 }));
  const state = scope.run(() => usePriceBookEntries(api, {
    writable: book => book.id !== "readonly", search: async () => ({ items: [] }), sync
  }))!;
  return { api, state, scope, sync };
}

describe("price book ownership", () => {
  it("rejects stale successes and failures in A → B → A, even without transport cancellation", async () => {
    const { api, state } = setup();
    const a = pending<Page>(), b = pending<Page>(), latest = pending<Page>();
    api.listPriceBookEntries.mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise).mockReturnValueOnce(latest.promise);
    const first = state.loadBooks();
    await Promise.resolve();
    const second = state.selectBook("b");
    const third = state.selectBook("a");
    expect(api.listPriceBookEntries.mock.calls[0][1]?.aborted).toBe(true);
    b.reject(new Error("obsolete"));
    await second;
    expect(state.entriesLoading.value).toBe(true);
    expect(state.entriesError.value).toBe("");
    latest.resolve({ items: [row("new")] });
    await third;
    a.resolve({ items: [row("old")] });
    await first;
    expect(state.entries.value.map(r => r.model_code)).toEqual(["new"]);
    expect(state.ready.value).toBe(true);
  });

  it("never carries entries or a pending editor across failed loads and readonly tables", async () => {
    const { api, state } = setup();
    await state.loadBooks();
    const old = state.entries.value[0];
    state.openEditEntry(old);
    expect(state.entryDialog.value).toBe(true);
    api.listPriceBookEntries.mockRejectedValueOnce(new Error("unavailable"));
    await state.selectBook("b");
    expect(state.entries.value).toEqual([]);
    expect(state.entriesError.value).toBe("unavailable");
    expect(state.entryDialog.value).toBe(false);
    await state.loadEntries();
    state.openEditEntry(old);
    expect(state.entryDialog.value).toBe(false);
    await state.selectBook("readonly");
    state.openCreateEntry();
    state.openEditEntry(state.entries.value[0]);
    await state.submitEntry();
    expect(api.upsertPriceBookEntry).not.toHaveBeenCalled();
    expect(state.ready.value).toBe(false);
  });

  it("binds simulations to the open editor and never saves a price", async () => {
    const { api, state } = setup();
    await state.loadBooks();
    state.openEditEntry(state.entries.value[0]);
    const sample = { image_count: 2, resolution: "auto" };
    const signal = new AbortController().signal;
    await state.previewEntry(sample, signal);
    expect(api.previewPriceBookEntry).toHaveBeenCalledWith("a", {
      model_code: "a", entry: expect.objectContaining({ capability_type: "image", image_default_price_usd: 0.002 }),
      sample
    }, expect.any(AbortSignal));
    const late = pending<Awaited<ReturnType<typeof api.previewPriceBookEntry>>>();
    api.previewPriceBookEntry.mockReturnValueOnce(late.promise);
    const reply = state.previewEntry(sample, signal);
    await state.selectBook("b");
    late.resolve({current_status:"missing_entry", bound_groups:0, bound_accounts:0, bound_pools:0, proposed:{cost_micro:4000}});
    await expect(reply).rejects.toMatchObject({name:"AbortError"});
    await expect(state.previewEntry(sample, signal)).rejects.toThrow("价格表已切换");
    expect(api.previewPriceBookEntry).toHaveBeenCalledTimes(2);
    expect(api.upsertPriceBookEntry).not.toHaveBeenCalled();
  });

  it("keeps same-name capabilities distinct and binds deletion to its confirmation", async () => {
    const { api, state } = setup();
    api.listPriceBookEntries.mockResolvedValueOnce({ items: [row("shared"), row("shared", "chat")] });
    await state.loadBooks();
    expect(new Set(state.entries.value.map(r => r.entryKey)).size).toBe(2);
    const decision = pending<void>();
    confirm.mockReturnValueOnce(decision.promise);
    const removal = state.removeEntry(state.entries.value[0]);
    await state.selectBook("b");
    decision.resolve();
    await removal;
    expect(api.deletePriceBookEntry).not.toHaveBeenCalled();
    await state.removeEntry(state.entries.value[0]);
    expect(api.deletePriceBookEntry).toHaveBeenCalledWith("b", "b", "image");
  });

  it("does not overwrite a later selection when saving and rejects duplicate submits", async () => {
    const { api, state } = setup();
    await state.loadBooks();
    state.openEditEntry(state.entries.value[0]);
    state.entryForm.value.capability_type = "chat";
    await state.submitEntry();
    expect(api.upsertPriceBookEntry).not.toHaveBeenCalled();
    state.entryForm.value.capability_type = "image";
    const saved = pending<object>();
    api.upsertPriceBookEntry.mockReturnValueOnce(saved.promise);
    const save = state.submitEntry();
    await state.submitEntry();
    await state.selectBook("b");
    saved.resolve({});
    await save;
    expect(api.upsertPriceBookEntry).toHaveBeenCalledTimes(1);
    expect(api.upsertPriceBookEntry).toHaveBeenCalledWith("a", "a", expect.objectContaining({ capability_type: "image" }));
    expect(state.entries.value[0].model_code).toBe("b");
    expect(api.listPriceBookEntries).toHaveBeenCalledTimes(2);
  });
});

it("distinguishes small positive tariffs from zero", () => {
  expect(formatUnitPriceUSD(0)).toBe("$0.00");
  expect(formatUnitPriceUSD(0.002)).toBe("$0.002");
  expect(formatUnitPriceUSD(0.000001)).toBe("$0.000001");
  expect(formatUnitPriceUSD(0.0000002)).toBe("<$0.000001");
  expect(formatUnitPriceUSD(undefined)).toBe("—");
});
