import type { EditorState } from "./document";

export class EditorBridge {
  private pending = new Map<string, { resolve: (s: EditorState) => void; reject: (e: Error) => void; timer: ReturnType<typeof setTimeout> }>();
  private disposed = false;
  constructor(private target: Window, private channel: string, private update: (s: EditorState) => void) {
    window.addEventListener("message", this.receive);
  }
  private receive = (event: MessageEvent) => {
    const m = event.data;
    if (event.source !== this.target || event.origin !== location.origin || !m ||
        m.protocol !== "dai.pptist.v1" || m.channel !== this.channel) return;
    if (m.kind === "state" && m.state) this.update(m.state);
    if (m.kind !== "reply") return;
    const job = this.pending.get(m.id);
    if (!job) return;
    clearTimeout(job.timer); this.pending.delete(m.id);
    if (m.error) job.reject(new Error(String(m.error)));
    else if (m.state) { this.update(m.state); job.resolve(m.state); }
    else job.reject(new Error("编辑器返回了无效状态。"));
  };
  request(command: string, payload: unknown = {}): Promise<EditorState> {
    if (this.disposed) return Promise.reject(new Error("编辑器已关闭。"));
    const id = crypto.randomUUID();
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id); reject(new Error("编辑器响应超时，请下载当前工程备份后重新载入。"));
      }, 20000);
      this.pending.set(id, { resolve, reject, timer });
      try { this.target.postMessage({ protocol: "dai.pptist.v1", channel: this.channel, id, command, payload }, location.origin); }
      catch (error) { clearTimeout(timer); this.pending.delete(id); reject(error instanceof Error ? error : new Error("编辑数据无法传入画布。")); }
    });
  }
  dispose() {
    this.disposed = true; window.removeEventListener("message", this.receive);
    for (const job of this.pending.values()) { clearTimeout(job.timer); job.reject(new Error("编辑器已关闭。")); }
    this.pending.clear();
  }
}
