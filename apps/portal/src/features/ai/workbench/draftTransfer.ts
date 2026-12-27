// In-memory, single-use handoff. An intentional empty draft still means
// "start a new chat", while no handoff allows restoring a recent session.
type DraftKind = "assistant" | "image" | "chat" | "catalog";
let pending: { identity: string; kind: DraftKind; text: string } | undefined;

export function transferDraft(identity: string, kind: DraftKind, text: string) {
  const item = { identity, kind, text };
  pending = item;
  return () => {
    if (pending === item) pending = undefined;
  };
}

export function takeDraftIntent(identity: string, kind: DraftKind) {
  const item = pending;
  pending = undefined;
  return item?.identity === identity && item.kind === kind ? item.text : undefined;
}

export function takeDraft(identity: string, kind: DraftKind) {
  return takeDraftIntent(identity, kind) ?? "";
}
