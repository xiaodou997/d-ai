import { defineStore } from "pinia";
import type { DesignMetadata } from "../portal/src/features/ai/presentations/design";
export const useDocumentMetadata = defineStore("documentMetadata", {
 state: () => ({ version: 1 as 1 | 2, design: undefined as DesignMetadata | undefined })
});
