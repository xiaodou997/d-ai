import { defineStore } from "pinia";
import { useSlidesStore, useMainStore } from "@/store";
import type { Slide, SlideTheme } from "@/types/slides";

import { useDocumentMetadata } from "./metadata";
import { reconcileDesign } from "../portal/src/features/ai/presentations/document";
import type { DesignMetadata } from "../portal/src/features/ai/presentations/design";

interface Snapshot {
  version: 1 | 2;
  design?: DesignMetadata;
  slides: Slide[];
  theme: SlideTheme;
  title: string;
  viewportSize: number;
  viewportRatio: number;
  index: number;
}
const capture = (): Snapshot => {
  const s = useSlidesStore(), metadata = useDocumentMetadata();
  return JSON.parse(JSON.stringify({
    slides: s.slides, theme: s.theme, title: s.title,
    version: metadata.version, design: metadata.design ? reconcileDesign(metadata.design, s.slides) : undefined,
    viewportSize: s.viewportSize, viewportRatio: s.viewportRatio, index: s.slideIndex
  }));
};

// History lives only in this editor instance. Persisted drafts belong to the
// authenticated parent. Theme and size participate in the same undo transaction.
export const useSnapshotStore = defineStore("snapshot", {
  state: () => ({ snapshots: [] as Snapshot[], snapshotCursor: -1, snapshotLength: 0 }),
  getters: {
    canUndo: s => s.snapshotCursor > 0,
    canRedo: s => s.snapshotCursor < s.snapshotLength - 1
  },
  actions: {
    setSnapshotCursor(value: number) { this.snapshotCursor = value; },
    setSnapshotLength(value: number) { this.snapshotLength = value; },
    async initSnapshotDatabase() {
      this.snapshots = [capture()]; this.snapshotCursor = 0; this.snapshotLength = 1;
    },
    async addSnapshot() {
      const next = capture(), current = this.snapshots[this.snapshotCursor];
      if (current && JSON.stringify({ ...current, index: 0 }) === JSON.stringify({ ...next, index: 0 })) return;
      this.snapshots = this.snapshots.slice(0, this.snapshotCursor + 1);
      this.snapshots.push(next);
      if (this.snapshots.length > 30) this.snapshots.shift();
      this.snapshotLength = this.snapshots.length;
      this.snapshotCursor = this.snapshotLength - 1;
    },
    restore(index: number) {
      const value = this.snapshots[index];
      if (!value) return;
      const s = useSlidesStore(), copy = JSON.parse(JSON.stringify(value)) as Snapshot;
      const metadata = useDocumentMetadata(); metadata.version = copy.version; metadata.design = copy.design;
      s.setSlides(copy.slides); s.setTheme(copy.theme); s.setTitle(copy.title);
      s.setViewportSize(copy.viewportSize); s.setViewportRatio(copy.viewportRatio);
      s.updateSlideIndex(Math.min(copy.index, copy.slides.length - 1));
      useMainStore().setActiveElementIdList([]);
      this.snapshotCursor = index;
    },
    async unDo() { await this.addSnapshot(); if (this.canUndo) this.restore(this.snapshotCursor - 1); },
    async reDo() { await this.addSnapshot(); if (this.canRedo) this.restore(this.snapshotCursor + 1); }
  }
});
