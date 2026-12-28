import { computed, nextTick, onBeforeUnmount, onMounted, ref, type Ref } from "vue";
import { ElMessage } from "element-plus";
import { useAuthStore } from "@/stores/auth";
import {
  buildWorkbenchRangeWindow,
  getWorkbenchRangeOption,
  type WorkbenchRangeId,
} from "@/components/workbench/workbenchRanges";
import type { RecordFilterValues } from "../components/RecordFilters.vue";
import {
  recordsApi,
  type RecordQuery,
  type RequestRecord,
  type RecordSummary,
  type SettlementFilter,
} from "../recordsApi";
import { recordMetrics, refundMetrics, type RecordRole } from "../recordPresentation";
export type RecordView = "all" | "requests" | "errors" | "not_attempted" | SettlementFilter;
export const adminViews = [
  { key: "review", label: "结算待复核" },
  { key: "not_attempted", label: "未发往上游" },
  { key: "charged_interrupted", label: "已扣款且交付中断" },
  { key: "refunded", label: "退回对账" },
] as const;
function viewFor(role: RecordRole, key: string): RecordView {
  if (role !== "customer" && (key === "all" || key === "refunded")) return key;
  if (role === "admin") {
    const view = adminViews.find((item) => item.key === key);
    if (view) return view.key;
  }
  return key === "errors" ? "errors" : "requests";
}
const emptyFilters = (): RecordFilterValues => ({
  model: "",
  tenant_name: "",
  user_name: "",
  group: "",
  api_key_name: "",
  request_id: "",
  source: "",
  error_code: "",
  error_stage: "",
  upstream_attempt: "",
  upstream_account_id: "",
});
export function useRecordList(
  role: Ref<RecordRole>,
  stateKey: string,
  fixedUser: string | undefined,
  container: Ref<HTMLElement | null>,
  upstreamAccountID?: string,
  initialWindow?: { from: string; to: string; source: string; visit?: string; refunds?: boolean },
  lookup?: { visit?: string },
) {
  let reportVisit = initialWindow?.visit ?? lookup?.visit;
  const filters = ref(emptyFilters());
  const range = ref<WorkbenchRangeId>(lookup ? "7d" : "today");
  const customRange = ref<[Date, Date] | null>(null);
  const appliedRange = ref<WorkbenchRangeId>("today");
  const applied = ref<RecordQuery>({});
  const tab = ref<RecordView>(lookup ? "all" : "requests");
  const byRefundTime = ref(true);
  const attention = computed(() => adminViews.find((item) => item.key === tab.value));
  // A diagnostic view includes the durable decisions for both successful
  // and failed requests, even after their execution logs have expired.
  function viewQuery(): RecordQuery {
    const query = { ...applied.value };
    if (tab.value === "refunded" && (byRefundTime.value || role.value === "tenant")) {
      query.time_basis = "refunded_at";
    }
    if (role.value !== "admin") return query;
    const view = tab.value;
    if (view === "not_attempted") query.upstream_attempt = "not_attempted";
    else if (view !== "requests" && view !== "errors" && view !== "all") query.settlement_filter = view;
    return query;
  }
  const refundWindowIssue = computed(() => {
    if (tab.value !== "refunded") return "";
    if (range.value === "custom" && !validCustomRange()) return "请选择有效的开始和结束时间。";
    if (byRefundTime.value && Date.parse(applied.value.to || "") - Date.parse(applied.value.from || "") > 93 * 86_400_000)
      return "退回对账一次可查 93 天，请缩短时间范围。";
    return "";
  });
  const pageSize = ref(20);
  const cursor = ref<string | undefined>();
  const history = ref<Array<string | undefined>>([]);
  const nextCursor = ref<string>();
  const rows = ref<RequestRecord[]>([]);
  const summary = ref<RecordSummary | null>(null);
  const busy = ref(false);
  const failure = ref("");
  const auth = useAuthStore();
  let controller: AbortController | undefined;
  let pendingSummary:
    | {
        key: string;
        token: typeof auth.accessToken;
        controller: AbortController;
        result: Promise<RecordSummary>;
      }
    | undefined;

  // Tab and page changes can overlap a summary for the same applied filters.
  // Share only the in-flight read. Every later navigation revalidates totals.
  function loadSummary(query: RecordQuery, force: boolean) {
    const key = JSON.stringify([role.value, auth.userInfo?.sub, auth.userInfo?.tenantId, query]);
    if (!force && pendingSummary?.key === key && pendingSummary.token === auth.accessToken)
      return pendingSummary.result;
    pendingSummary?.controller.abort();
    const active = new AbortController();
    const result = recordsApi.summary(query, active.signal);
    pendingSummary = { key, token: auth.accessToken, controller: active, result };
    const clear = () => {
      if (pendingSummary?.controller === active) pendingSummary = undefined;
    };
    void result.then(clear, clear);
    return result;
  }
  let savedScroll: number[] = [];
  let savedTableScroll = 0;
  const rangeLabel = computed(() => getWorkbenchRangeOption(appliedRange.value).label);
  const metrics = computed(() =>
    tab.value === "refunded"
      ? refundMetrics(summary.value)
      : recordMetrics(summary.value, role.value, rangeLabel.value, attention.value?.label),
  );
  function ancestors() {
    const result: HTMLElement[] = [];
    let el = container.value;
    while (el) {
      result.push(el);
      el = el.parentElement;
    }
    return result;
  }
  function save() {
    try {
      sessionStorage.setItem(
        stateKey,
        JSON.stringify({
          initialWindow: initialWindow && { ...initialWindow, visit: reportVisit },
          lookupVisit: lookup && reportVisit,
          filters: filters.value,
          range: range.value,
          customRange: customRange.value,
          applied: applied.value,
          appliedRange: appliedRange.value,
          tab: tab.value,
          byRefundTime: byRefundTime.value,
          pageSize: pageSize.value,
          cursor: cursor.value,
          history: history.value,
          tableScroll: container.value?.querySelector(".record-table")?.scrollLeft || 0,
          scroll: ancestors().map((el) => el.scrollTop),
        }),
      );
    } catch {
      /* Storage is optional. */
    }
  }
  function restore() {
    try {
      const raw = sessionStorage.getItem(stateKey);
      if (!raw) return;
      const state = JSON.parse(raw);
      if (lookup) {
        if (reportVisit && state.lookupVisit !== reportVisit) return;
        reportVisit ??= state.lookupVisit;
      }
      if (initialWindow) {
        // An explicit drilldown always starts from the report, even if a
        // previous visit to that window added filters or reached another page.
        // A detail return has no new visit and resumes the saved query instead.
        const prior = state.initialWindow;
        if (
          !prior ||
          prior.from !== initialWindow.from ||
          prior.to !== initialWindow.to ||
          prior.source !== initialWindow.source ||
          prior.refunds !== initialWindow.refunds ||
          (reportVisit && prior.visit !== reportVisit)
        )
          return;
        reportVisit ??= prior.visit;
      }
      filters.value = { ...emptyFilters(), ...state.filters };
      range.value = getWorkbenchRangeOption(state.range).id;
      appliedRange.value = getWorkbenchRangeOption(state.appliedRange).id;
      customRange.value = state.customRange ? state.customRange.map((date: string) => new Date(date)) : null;
      applied.value = state.applied || {};
      // Scope is always supplied by the current embedding context and enforced by the server.
      applied.value.user_id = fixedUser;
      tab.value = viewFor(role.value, state.tab);
      byRefundTime.value = role.value !== "admin" || state.byRefundTime !== false;
      pageSize.value = [20, 50, 100].includes(state.pageSize) ? state.pageSize : 20;
      cursor.value = state.cursor;
      history.value = (state.history || []).map((item: string | null) => item || undefined);
      if (tab.value === "refunded" && state.byRefundTime === undefined) firstPage();
      if (range.value === "90d" || appliedRange.value === "90d") {
        range.value = "30d";
        applyDraft();
        firstPage();
      }
      savedScroll = state.scroll || [];
      savedTableScroll = Number(state.tableScroll) || 0;
    } catch {
      /* Invalid stored state falls back to defaults. */
    }
  }
  function applyDraft() {
    if (
      range.value === "custom" &&
      (!customRange.value ||
        !customRange.value.every((date) => Number.isFinite(date.getTime())) ||
        customRange.value[0] >= customRange.value[1])
    ) {
      ElMessage.warning("请选择有效的起止时间");
      return false;
    }
    const window = buildWorkbenchRangeWindow(getWorkbenchRangeOption(range.value));
    const f = filters.value;
    applied.value = {
      user_id: fixedUser,
      model: f.model.trim() || undefined,
      tenant_name: role.value === "admin" ? f.tenant_name.trim() || undefined : undefined,
      user_name: role.value !== "customer" && !fixedUser ? f.user_name.trim() || undefined : undefined,
      group: f.group.trim() || undefined,
      api_key_name: f.api_key_name.trim() || undefined,
      request_id: f.request_id.trim() || undefined,
      source: f.source || undefined,
      from: range.value === "custom" ? customRange.value![0].toISOString() : window.date_from,
      to: range.value === "custom" ? customRange.value![1].toISOString() : window.date_to,
    };
    if (role.value === "admin") {
      applied.value.error_code = f.error_code.trim() || undefined;
      applied.value.error_stage = f.error_stage.trim() || undefined;
      applied.value.upstream_attempt = f.upstream_attempt || undefined;
      applied.value.upstream_account_id = f.upstream_account_id.trim() || undefined;
    }
    appliedRange.value = range.value;
    return true;
  }
  function firstPage() {
    cursor.value = undefined;
    nextCursor.value = undefined;
    history.value = [];
  }
  async function load(forceSummary = false) {
    controller?.abort();
    const active = new AbortController();
    controller = active;
    busy.value = true;
    failure.value = "";
    if (tab.value === "refunded") {
      rows.value = [];
      summary.value = null;
      nextCursor.value = undefined;
    }
    try {
      const query = viewQuery();
      if (refundWindowIssue.value) {
        pendingSummary?.controller.abort();
        pendingSummary = undefined;
        return;
      }
      const kind = tab.value === "requests" || tab.value === "errors" ? tab.value : "settlements";
      if (tab.value === "all") {
        pendingSummary?.controller.abort();
        pendingSummary = undefined;
        summary.value = null;
      }
      const [page, totals] = await Promise.all([
        recordsApi.list(kind, { ...query, cursor: cursor.value, limit: pageSize.value }, active.signal),
        tab.value === "all" ? Promise.resolve(null) : loadSummary(query, forceSummary),
      ]);
      if (active.signal.aborted) return;
      rows.value = page.records || [];
      nextCursor.value = page.next_cursor;
      summary.value = totals;
    } catch (error) {
      if (!active.signal.aborted) {
        failure.value =
          tab.value === "all" || tab.value === "refunded"
            ? "使用记录暂时无法加载，请稍后重试。"
            : error instanceof Error
              ? error.message
              : "读取记录失败";
        rows.value = [];
        summary.value = null;
        nextCursor.value = undefined;
      }
    } finally {
      if (!active.signal.aborted) busy.value = false;
    }
  }
  async function search() {
    if (!applyDraft()) return;
    if (tab.value === "requests" && (applied.value.error_code || applied.value.error_stage))
      tab.value = "errors";
    firstPage();
    await load();
  }
  async function changeRange(value: WorkbenchRangeId) {
    range.value = value;
    if (value === "custom" && !validCustomRange()) {
      if (tab.value === "refunded") await load();
      return;
    }
    await search();
  }
  function validCustomRange() {
    return (
      customRange.value?.length === 2 &&
      customRange.value.every((date) => Number.isFinite(date.getTime())) &&
      customRange.value[0] < customRange.value[1]
    );
  }
  async function changeCustomRange(value: [Date, Date] | null) {
    customRange.value = value;
    if (range.value === "custom" && validCustomRange()) await search();
    else if (tab.value === "refunded") await load();
  }
  async function refresh() {
    if (appliedRange.value !== "custom") {
      const window = buildWorkbenchRangeWindow(getWorkbenchRangeOption(appliedRange.value));
      applied.value = { ...applied.value, from: window.date_from, to: window.date_to };
    }
    firstPage();
    await load(true);
  }
  async function reset() {
    if (attention.value && tab.value !== "refunded") tab.value = "requests";
    byRefundTime.value = true;
    filters.value = emptyFilters();
    range.value = "today";
    customRange.value = null;
    await search();
  }
  async function changeRefundTime(value: boolean) {
    if (tab.value !== "refunded" || role.value !== "admin" || byRefundTime.value === value) return;
    byRefundTime.value = value;
    firstPage();
    await load();
  }
  async function changeTab(key: string) {
    const current = tab.value;
    tab.value = viewFor(role.value, key);
    if (current !== tab.value) {
      if (tab.value === "refunded") byRefundTime.value = true;
      rows.value = [];
      if (attention.value || adminViews.some((item) => item.key === current)) summary.value = null;
    }
    if (tab.value === "all") {
      const { tenant_name, user_name, model } = filters.value;
      filters.value = { ...emptyFilters(), tenant_name, user_name, model };
      const { tenant_name: tenant, user_name: user, model: chosen, from, to } = applied.value;
      applied.value = { tenant_name: tenant, user_name: user, model: chosen, from, to, user_id: fixedUser };
    }
    if (tab.value === "requests" || (attention.value && current === "errors")) {
      filters.value.error_code = "";
      filters.value.error_stage = "";
      applied.value = { ...applied.value, error_code: undefined, error_stage: undefined };
    }
    firstPage();
    await load();
  }
  async function changePageSize(size: number) {
    pageSize.value = size;
    firstPage();
    await load();
  }
  async function next() {
    if (!nextCursor.value || busy.value) return;
    history.value.push(cursor.value);
    cursor.value = nextCursor.value;
    await load();
  }
  async function previous() {
    if (!history.value.length || busy.value) return;
    cursor.value = history.value.pop();
    await load();
  }
  onMounted(async () => {
    restore();
    if (initialWindow && (role.value !== "admin" || initialWindow.refunds) && !applied.value.from) {
      const from = new Date(initialWindow.from),
        to = new Date(initialWindow.to);
      if (from < to && to.getTime() - from.getTime() <= 93 * 86_400_000) {
        filters.value = { ...emptyFilters(), source: initialWindow.source };
        range.value = "custom";
        customRange.value = [from, to];
        tab.value = initialWindow.refunds && role.value !== "customer" ? "refunded" : "requests";
        applyDraft();
        firstPage();
      }
    }
    if (
      role.value === "admin" &&
      upstreamAccountID &&
      applied.value.upstream_account_id !== upstreamAccountID
    ) {
      filters.value = { ...emptyFilters(), upstream_account_id: upstreamAccountID };
      range.value = "7d";
      tab.value = "requests";
      applyDraft();
      firstPage();
    }
    if (!applied.value.from && !applyDraft()) return;
    await load();
    await nextTick();
    const table = container.value?.querySelector(".record-table");
    if (table) table.scrollLeft = savedTableScroll;
    ancestors().forEach((el, index) => {
      el.scrollTop = savedScroll[index] || 0;
    });
  });
  onBeforeUnmount(() => {
    save();
    controller?.abort();
    pendingSummary?.controller.abort();
  });
  return {
    filters,
    range,
    customRange,
    tab,
    byRefundTime,
    refundWindowIssue,
    changeRefundTime,
    attention,
    pageSize,
    rows,
    summary,
    busy,
    failure,
    metrics,
    rangeLabel,
    applied,
    history,
    nextCursor,
    search,
    changeRange,
    changeCustomRange,
    refresh,
    reset,
    changeTab,
    changePageSize,
    next,
    previous,
    save,
  };
}
