import { computed, onMounted, onUnmounted, shallowRef, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import type {
  PortalChatApi,
  PortalChatMessageRecord,
  PortalChatModelRecord,
  PortalChatSessionRecord,
  PortalChatUiMessage
} from "./types";

interface PortalChatMessageListHandle {
  scrollToBottom: () => Promise<void>;
  forceScrollToBottom: () => Promise<void>;
}

export interface PortalChatExperienceOptions {
  api: PortalChatApi;
  initialPrompt?: string;
  notifySuccess?: (message: string) => void;
  notifyWarning?: (message: string) => void;
  notifyError?: (message: string) => void;
  confirmDelete?: (name: string) => Promise<boolean>;
}

export function usePortalChatExperience(options: PortalChatExperienceOptions) {
  const route = useRoute();
  const router = useRouter();
  const loadingModels = shallowRef(false);
  const loadingSessions = shallowRef(false);
  const sending = shallowRef(false);
  const models = shallowRef<PortalChatModelRecord[]>([]);
  const sessions = shallowRef<PortalChatSessionRecord[]>([]);
  const selectedSessionId = shallowRef("");
  const selectedModel = shallowRef("");
  const fresh = options.initialPrompt !== undefined && !routeSessionId();
  const input = shallowRef(fresh ? options.initialPrompt ?? "" : "");
  const drafts = new Map<string, string>();
  const loadingConversation = shallowRef(!fresh);
  const failedSession = shallowRef("");
  let generation = 0;
  let listGeneration = 0;
  let disposed = false;
  const messages = shallowRef<PortalChatUiMessage[]>([]);
  const messageListRef = shallowRef<PortalChatMessageListHandle | null>(null);
  let abortController: AbortController | null = null;
  let incompleteSessionRefreshTimer: number | undefined;

  const selectedModelInfo = computed(() =>
    models.value.find((model) => modelOptionKey(model) === selectedModel.value) || null
  );
  const requestMessages = computed(() =>
    messages.value
      .filter((message) => message.role === "user" || message.role === "assistant")
      .filter((message) => message.content.trim())
      .map((message) => ({ role: message.role, content: message.content }))
  );
  const canSend = computed(() =>
    !sending.value && !loadingConversation.value && !failedSession.value &&
    messages.value.at(-1)?.streamStatus !== "streaming" &&
    Boolean(input.value.trim()) && Boolean(selectedModelInfo.value)
  );

  function routeSessionId() {
    return typeof route.query.session === "string" ? route.query.session : "";
  }

  async function fetchModels() {
    loadingModels.value = true;
    try {
      models.value = await options.api.listModels();
      if (!selectedModel.value && models.value.length > 0) {
        selectedModel.value = modelOptionKey(models.value[0]);
      }
    } catch {
      if (!disposed) options.notifyError?.("模型列表暂不可用，请重试");
    } finally {
      loadingModels.value = false;
    }
  }

  async function fetchSessions() {
    const current = ++listGeneration;
    loadingSessions.value = true;
    try {
      const result = await options.api.listSessions();
      if (current === listGeneration) sessions.value = result;
    } catch {
      if (current === listGeneration && !disposed) options.notifyWarning?.("历史对话暂不可用，请稍后刷新");
    } finally {
      if (current === listGeneration) loadingSessions.value = false;
    }
  }

  async function createSession(): Promise<PortalChatSessionRecord | null> {
    const model = selectedModelInfo.value;
    if (!model) {
      options.notifyWarning?.("请先选择模型");
      return null;
    }
    return options.api.createSession({
      model_code: model.model_code,
      group_id: model.group_id,
      title: "新对话"
    });
  }

  function switchDraft(id: string) {
    const previous = selectedSessionId.value;
    if (previous === id) return;
    if (input.value) drafts.set(previous, input.value);
    else drafts.delete(previous);
    input.value = drafts.get(id) ?? "";
    drafts.delete(id);
    selectedSessionId.value = id;
  }

  async function loadSession(sessionId: string) {
    if (disposed || !sessionId || sending.value) return;
    const current = ++generation;
    clearIncompleteSessionRefresh();
    loadingConversation.value = true;
    failedSession.value = "";
    try {
      const detail = await options.api.getSession(sessionId);
      if (current !== generation) return;
      if (detail.session.id !== sessionId || detail.session.assistant_bound) {
        throw new Error("请选择普通对话");
      }
      switchDraft(detail.session.id);
      selectedModel.value = sessionModelKey(detail.session) || selectedModel.value;
      messages.value = (detail.messages || []).map(normalizeMessage);
      scheduleIncompleteSessionRefresh(sessionId);
      await forceScrollToBottom();
      if (current === generation && routeSessionId() !== sessionId) {
        void router.replace({ path: route.path, query: { session: sessionId } });
      }
    } catch {
      if (current === generation) failedSession.value = sessionId;
    } finally {
      if (current === generation) loadingConversation.value = false;
    }
  }

  function newConversation() {
    generation++;
    clearIncompleteSessionRefresh();
    abortController?.abort();
    abortController = null;
    sending.value = false;
    loadingConversation.value = false;
    failedSession.value = "";
    if (selectedSessionId.value) switchDraft("");
    else input.value = "";
    messages.value = [];
    if (!selectedModelInfo.value && models.value.length) selectedModel.value = modelOptionKey(models.value[0]);
    if (route.query.session) void router.replace({ path: route.path });
  }

  async function removeSession(session: PortalChatSessionRecord) {
    const confirmed = options.confirmDelete
      ? await options.confirmDelete(session.title || "新对话")
      : window.confirm(`确定删除「${session.title || "新对话"}」吗？`);
    if (!confirmed || disposed || (sending.value && selectedSessionId.value === session.id)) return;
    await options.api.deleteSession(session.id);
    listGeneration++;
    loadingSessions.value = false;
    sessions.value = sessions.value.filter((item) => item.id !== session.id);
    if (selectedSessionId.value === session.id) newConversation();
    drafts.delete(session.id);
  }

  function stopGeneration() {
    abortController?.abort();
  }

  function clearConversation() {
    if (sending.value || loadingConversation.value) return;
    clearIncompleteSessionRefresh();
    messages.value = [];
  }

  async function copyMessage(message: PortalChatUiMessage) {
    if (!message.content.trim()) {
      options.notifyWarning?.("没有可复制的消息内容");
      return;
    }
    try {
      await navigator.clipboard.writeText(message.content);
      options.notifySuccess?.(message.role === "assistant" ? "AI 回复已复制到剪贴板" : "消息已复制到剪贴板");
    } catch {
      options.notifyWarning?.("复制失败，请手动复制");
    }
  }

  async function sendMessage() {
    if (disposed || !canSend.value) return;
    const current = ++generation;
    const controller = new AbortController();
    abortController = controller;
    // Reserve the send slot before the first await, including session creation.
    sending.value = true;
    const draft = input.value;
    const content = draft.trim();
    const model = selectedModelInfo.value!.model_code;
    let sessionId = selectedSessionId.value;
    let appended = false;
    let failure = "";
    try {
      if (!sessionId) {
        const session = await createSession();
        if (!session || current !== generation || controller.signal.aborted) return;
        sessionId = session.id;
        listGeneration++;
        loadingSessions.value = false;
        sessions.value = [session, ...sessions.value.filter((item) => item.id !== session.id)];
        selectedSessionId.value = sessionId;
        void router.replace({ path: route.path, query: { session: sessionId } });
      }
      if (input.value === draft) input.value = "";
      appendMessage({ id: newMessageId(), role: "user", content });
      appendMessage({ id: newMessageId(), role: "assistant", content: "", streamStatus: "streaming" });
      appended = true;
      await forceScrollToBottom();
      if (current !== generation || controller.signal.aborted) return;
      await options.api.streamMessage({
        sessionId, model,
        messages: requestMessages.value,
        signal: controller.signal,
        onDelta: (delta) => {
          if (current !== generation || controller.signal.aborted) return;
          updateLastAssistant(delta);
          void scrollToBottom();
        }
      });
      if (current === generation) void fetchSessions();
    } catch (error) {
      if (current !== generation || controller.signal.aborted) return;
      const message = error instanceof Error ? error.message : "AI 对话请求失败";
      options.notifyError?.(message);
      failure = "请求失败，请检查当前模型和网络后重试。";
    } finally {
      if (current === generation) {
        if (appended) {
          const last = messages.value.at(-1);
          if (last?.role === "assistant") {
            const note = controller.signal.aborted ? "已停止生成" : failure;
            messages.value = [...messages.value.slice(0, -1), { ...last, streamStatus: "", note }];
          }
        }
        sending.value = false;
        abortController = null;
        await forceScrollToBottom();
      }
    }
  }

  function scheduleIncompleteSessionRefresh(sessionId: string) {
    clearIncompleteSessionRefresh();
    const lastMessage = messages.value[messages.value.length - 1];
    if (
      selectedSessionId.value !== sessionId ||
      !lastMessage ||
      lastMessage.role !== "assistant" ||
      lastMessage.streamStatus !== "streaming"
    ) return;

    const current = generation;
    incompleteSessionRefreshTimer = window.setTimeout(async () => {
      incompleteSessionRefreshTimer = undefined;
      if (current !== generation || selectedSessionId.value !== sessionId || sending.value) return;
      try {
        const detail = await options.api.getSession(sessionId);
        if (current !== generation || selectedSessionId.value !== sessionId || sending.value) return;
        messages.value = (detail.messages || []).map(normalizeMessage);
        await forceScrollToBottom();
      } catch {
        // Retry until the persisted stream state is no longer incomplete.
      }
      if (current === generation) scheduleIncompleteSessionRefresh(sessionId);
    }, 750);
  }

  function clearIncompleteSessionRefresh() {
    if (incompleteSessionRefreshTimer === undefined) return;
    window.clearTimeout(incompleteSessionRefreshTimer);
    incompleteSessionRefreshTimer = undefined;
  }

  function appendMessage(message: PortalChatUiMessage) {
    messages.value = [...messages.value, message];
  }

  function updateLastAssistant(delta: string) {
    const next = [...messages.value];
    const last = next[next.length - 1];
    if (!last || last.role !== "assistant") return;
    next[next.length - 1] = { ...last, content: last.content + delta };
    messages.value = next;
  }

  async function scrollToBottom() {
    await messageListRef.value?.scrollToBottom();
  }

  async function forceScrollToBottom() {
    await messageListRef.value?.forceScrollToBottom();
  }

  watch(
    () => route.query.session,
    async (sessionId) => {
      if (typeof sessionId !== "string" || !sessionId) return;
      if (sessionId === selectedSessionId.value) return;
      await loadSession(sessionId);
    }
  );

  onMounted(async () => {
    const current = generation;
    await Promise.all([fetchModels(), fetchSessions()]);
    if (current !== generation) return;
    const initialSessionId = routeSessionId();
    if (initialSessionId) {
      await loadSession(initialSessionId);
    } else if (!fresh && !input.value && sessions.value.length > 0) {
      await loadSession(sessions.value[0].id);
    } else loadingConversation.value = false;
  });

  onUnmounted(() => {
    disposed = true;
    generation++;
    listGeneration++;
    drafts.clear();
    clearIncompleteSessionRefresh();
    abortController?.abort();
  });

  return {
    canSend,
    copyMessage,
    clearConversation,
    fetchModels,
    loadingConversation,
    failedSession,
    input,
    loadSession,
    loadingModels,
    loadingSessions,
    messageListRef,
    messages,
    models,
    newConversation,
    removeSession,
    selectedModel,
    selectedModelInfo,
    selectedSessionId,
    sendMessage,
    sending,
    sessions,
    stopGeneration
  };
}

function newMessageId() {
  if (typeof crypto !== "undefined" && crypto.randomUUID) return crypto.randomUUID();
  return `message-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function normalizeMessage(message: Partial<PortalChatMessageRecord>): PortalChatUiMessage {
  const streamStatus = message.error?.stream_status;
  return {
    id: message.id || newMessageId(),
    role: message.role || "",
    content: message.content || "",
    protocol: message.protocol || "",
    streamStatus: typeof streamStatus === "string" ? streamStatus : ""
  };
}

function modelOptionKey(model: Pick<PortalChatModelRecord, "group_id" | "model_code">) {
  return `${model.group_id || ""}::${model.model_code}`;
}

function sessionModelKey(session: Pick<PortalChatSessionRecord, "group_id" | "model_code">) {
  if (!session.group_id || !session.model_code) return "";
  return `${session.group_id}::${session.model_code}`;
}
