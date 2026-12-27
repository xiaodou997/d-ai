import { computed, onScopeDispose, ref, shallowRef } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  isTokenPricedCapability, validateTokenPriceTiers,
  type PreviewBody, type PreviewEntry, type PricePreview, type LiteLLMPriceModel, type PriceBookEntryForm, type PriceBookEntryRecord, type PriceBookRecord
} from "./pricingTypes";

type PriceRow = PriceBookEntryRecord & { entryKey: string };
interface PriceBookApi<B extends PriceBookRecord> {
  listPriceBooks(signal?: AbortSignal): Promise<{ items: B[] }>;
  listPriceBookEntries(id: string, signal?: AbortSignal): Promise<{ items: PriceBookEntryRecord[] }>;
  previewPriceBookEntry(id: string, body: PreviewBody, signal: AbortSignal): Promise<PricePreview>;
  upsertPriceBookEntry(id: string, model: string, entry: Omit<PriceBookEntryForm, "model_code">): Promise<unknown>;
  deletePriceBookEntry(id: string, model: string, capability: string): Promise<unknown>;
}

interface PriceBookActions<B> {
  writable(book: B): boolean;
  search(query: string): Promise<{ items: LiteLLMPriceModel[] | null }>;
  sync(id: string): Promise<{ synced: number; missing?: string[] | null }>;
}

function formFor(row?: PriceBookEntryRecord): PriceBookEntryForm {
  return {
    model_code: row?.model_code ?? "",
    capability_type: row?.capability_type || "chat",
    token_price_tiers: row?.token_price_tiers?.length ? structuredClone(row.token_price_tiers) : [{
      up_to_input_tokens: null, input_per_1m_usd: 0, output_per_1m_usd: 0,
      cache_write_per_1m_usd: 0, cache_read_per_1m_usd: 0
    }],
    audio_tts_per_1m_chars_usd: row?.audio_tts_per_1m_chars_usd ?? 0,
    audio_stt_per_minute_usd: row?.audio_stt_per_minute_usd ?? 0,
    image_default_price_usd: row?.image_default_price_usd ?? 0,
    video_default_price_usd: row?.video_default_price_usd ?? 0,
    image_prices: row?.image_prices?.map(price => ({ ...price })) ?? [],
    video_prices: row?.video_prices?.map(price => ({ ...price })) ?? []
  };
}

function validationError(form: PriceBookEntryForm) {
  if (!form.model_code.trim()) return "请填写模型名（model_code）";
  if (form.capability_type === "image" && !(form.image_default_price_usd > 0)) return "请填写每张图片的默认价格";
  if (form.capability_type === "video" && !(form.video_default_price_usd > 0)) return "请填写每秒视频的默认价格";
  return isTokenPricedCapability(form.capability_type) ? validateTokenPriceTiers(form.token_price_tiers) : "";
}

function message(error: unknown, fallback: string) {
  return error instanceof Error && error.message ? error.message : fallback;
}

export function usePriceBookEntries<B extends PriceBookRecord>(api: PriceBookApi<B>, actions: PriceBookActions<B>) {
  const books = shallowRef<B[]>([]);
  const booksLoading = shallowRef(false);
  const booksError = shallowRef("");
  const selectedBookId = shallowRef("");
  const selectedBook = computed(() => books.value.find(b => b.id === selectedBookId.value));
  const isWritable = computed(() => !!selectedBook.value && actions.writable(selectedBook.value));
  const entries = shallowRef<PriceRow[]>([]);
  const entriesLoading = shallowRef(false);
  const entriesError = shallowRef("");
  const entrySaving = shallowRef(false);
  const syncing = shallowRef(false);
  const entryDialog = shallowRef(false);
  const entryForm = ref(formFor());
  const llmSearching = shallowRef(false);
  const llmOptions = shallowRef<LiteLLMPriceModel[]>([]);
  const ready = computed(() => isWritable.value && !booksLoading.value && !booksError.value &&
    !entriesLoading.value && !entriesError.value && !entrySaving.value && !syncing.value);

  let bookRead: AbortController | undefined;
  let entryRead: AbortController | undefined;
  let searchVersion = 0;
  // The controller identifies one load, even across A → B → A. A stale row
  // or dialog cannot authorize a write after a new load of the same book.
  const editor = shallowRef<{ book: B; read: AbortController; row?: PriceRow }>();
  const entryEditing = computed(() => !!editor.value?.row);
  const editorBookName = computed(() => editor.value?.book.name ?? "");

  function clearEntries() {
    entryRead?.abort();
    entryRead = undefined;
    entries.value = [];
    entriesError.value = "";
    entriesLoading.value = false;
    entryDialog.value = false;
    editor.value = undefined;
    searchVersion++;
  }

  onScopeDispose(() => {
    bookRead?.abort();
    clearEntries();
  });

  async function loadEntries() {
    clearEntries();
    const id = selectedBook.value?.id;
    if (!id) return;
    const controller = entryRead = new AbortController();
    entriesLoading.value = true;
    try {
      const page = await api.listPriceBookEntries(id, controller.signal);
      if (controller.signal.aborted) return;
      entries.value = page.items.map(row => ({
        ...row, entryKey: JSON.stringify([id, row.model_code, row.capability_type])
      }));
    } catch (error) {
      if (!controller.signal.aborted) entriesError.value = message(error, "加载条目失败");
    } finally {
      if (!controller.signal.aborted) entriesLoading.value = false;
    }
  }

  async function loadBooks(preferred = selectedBookId.value) {
    bookRead?.abort();
    clearEntries();
    const controller = bookRead = new AbortController();
    booksLoading.value = true;
    booksError.value = "";
    try {
      const page = await api.listPriceBooks(controller.signal);
      if (controller.signal.aborted) return;
      books.value = page.items;
      selectedBookId.value = books.value.find(book => book.id === preferred)?.id ?? books.value[0]?.id ?? "";
    } catch (error) {
      if (controller.signal.aborted) return;
      books.value = [];
      selectedBookId.value = "";
      booksError.value = message(error, "加载价格表失败");
      return;
    } finally {
      if (!controller.signal.aborted) booksLoading.value = false;
    }
    await loadEntries();
  }

  function selectBook(id: string) {
    if (booksLoading.value || !books.value.some(book => book.id === id)) return;
    selectedBookId.value = id;
    return loadEntries();
  }

  function openEditor(row?: PriceRow) {
    const book = selectedBook.value;
    if (!book || !ready.value || !entryRead || (row && !entries.value.includes(row))) return;
    editor.value = { book, row, read: entryRead };
    entryForm.value = formFor(row);
    llmOptions.value = [];
    llmSearching.value = false;
    searchVersion++;
    entryDialog.value = true;
  }

  async function searchLiteLLM(query: string) {
    const version = ++searchVersion;
    llmSearching.value = true;
    try {
      const response = await actions.search(query || "");
      if (version === searchVersion) llmOptions.value = response.items ?? [];
    } catch {
      if (version === searchVersion) llmOptions.value = [];
    } finally {
      if (version === searchVersion) llmSearching.value = false;
    }
  }

  function applyLiteLLM(modelCode: string) {
    const model = llmOptions.value.find(option => option.model_code === modelCode);
    if (!model || entryEditing.value) return;
    entryForm.value.model_code = model.model_code;
    entryForm.value.capability_type = model.capability_type || "chat";
    entryForm.value.token_price_tiers = structuredClone(model.token_price_tiers);
  }

  function checkedEditor() {
    const target = editor.value;
    if (!entryDialog.value || !ready.value || !target || target.read.signal.aborted || target.book !== selectedBook.value) {
      throw new Error("价格表已切换，请重新打开条目");
    }
    const form = entryForm.value;
    const error = validationError(form);
    if (error) throw new Error(error);
    const model = form.model_code.trim();
    if (target.row && (target.row.model_code !== model || target.row.capability_type !== form.capability_type)) {
      throw new Error("模型或能力类型已改变，请重新打开条目");
    }
    const { model_code: _code, ...payload } = form;
    const entry = {
      ...payload,
      token_price_tiers: isTokenPricedCapability(form.capability_type) ? form.token_price_tiers : [],
      image_prices: form.image_prices.filter(price => price.resolution),
      video_prices: form.video_prices.filter(price => price.resolution)
    };
    return { target, model, entry };
  }

  const previewEntry: PreviewEntry = async (sample, signal) => {
    const { target, model, entry } = checkedEditor();
    const request = AbortSignal.any([signal, target.read.signal]);
    request.throwIfAborted();
    const result = await api.previewPriceBookEntry(target.book.id, { model_code: model, entry, sample }, request);
    request.throwIfAborted();
    if (target !== editor.value || !entryDialog.value) throw new Error("价格条目已改变，请重新试算");
    return result;
  };

  async function submitEntry() {
    let checked: ReturnType<typeof checkedEditor>;
    try { checked = checkedEditor(); }
    catch (err) { return ElMessage.warning(message(err,"请检查价格条目")); }
    const { target, model, entry } = checked;
    entrySaving.value = true;
    try {
      await api.upsertPriceBookEntry(target.book.id, model, entry);
      if (target.read.signal.aborted) return;
      ElMessage.success("已保存");
      await loadEntries();
    } catch (error) {
      if (!target.read.signal.aborted) ElMessage.error(message(error, "保存失败"));
    } finally {
      entrySaving.value = false;
    }
  }

  async function removeEntry(row: PriceRow) {
    const book = selectedBook.value, read = entryRead;
    if (!ready.value || !book || !read || !entries.value.includes(row)) return;
    try {
      await ElMessageBox.confirm(`删除「${book.name}」里的 ${row.model_code}（${row.capability_type}）？`, "确认删除", { type: "warning" });
    } catch { return; }
    if (read.signal.aborted || !ready.value) return;
    entrySaving.value = true;
    try {
      await api.deletePriceBookEntry(book.id, row.model_code, row.capability_type);
      if (read.signal.aborted) return;
      ElMessage.success("已删除");
      await loadEntries();
    } catch (error) {
      if (!read.signal.aborted) ElMessage.error(message(error, "删除失败"));
    } finally {
      entrySaving.value = false;
    }
  }

  async function syncCommon() {
    const book = selectedBook.value, read = entryRead;
    if (!ready.value || !book || !read) return;
    try {
      await ElMessageBox.confirm(`同步常用模型价格到「${book.name}」？已手动编辑的条目会保留。`, "同步常用模型", { type: "info" });
    } catch { return; }
    if (read.signal.aborted || !ready.value) return;
    syncing.value = true;
    try {
      const result = await actions.sync(book.id);
      if (read.signal.aborted) return;
      const missing = result.missing?.length ? `，未找到 ${result.missing.length} 个` : "";
      ElMessage.success(`已同步 ${result.synced} 个常用模型${missing}`);
      await loadEntries();
    } catch (error) {
      if (!read.signal.aborted) ElMessage.error(message(error, "同步失败"));
    } finally {
      syncing.value = false;
    }
  }

  return {
    books, booksLoading, booksError, selectedBookId, selectedBook, isWritable, loadBooks, selectBook,
    entries, entriesLoading, entriesError, loadEntries, ready, syncing, syncCommon, entrySaving,
    entryDialog, entryForm, entryEditing, editorBookName, openEditEntry: openEditor,
    openCreateEntry: () => openEditor(), submitEntry, previewEntry, removeEntry,
    llmOptions, llmSearching, searchLiteLLM, applyLiteLLM
  };
}
