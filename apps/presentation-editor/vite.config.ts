import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import Icons from "unplugin-icons/vite";
import { FileSystemIconLoader } from "unplugin-icons/loaders";
import IconsResolver from "unplugin-icons/resolver";
import Components from "unplugin-vue-components/vite";
import { readFile } from "node:fs/promises";
import { realpathSync } from "node:fs";
import { resolve } from "node:path";

const root = import.meta.dirname;
const upstream = realpathSync(resolve(root, "../../node_modules/@dai/pptist"));
const output = resolve(root, "../portal/public/presentation-editor");

// Keep the pinned dependency intact. Explicit adapters replace its demo
// services/history and make export completion observable by the host.
export default defineConfig({
  root,
  base: "./",
  publicDir: false,
  plugins: [
    {
      name: "dai-pptist-adapters",
      async load(id) {
        if (id === resolve(upstream, "src/store/snapshot.ts")) {
          const source = await readFile(resolve(root, "snapshot.ts"), "utf8");
          return source.replace('"./metadata"', JSON.stringify(resolve(root, "metadata.ts")))
            .replace('"../portal/src/features/ai/presentations/document"', JSON.stringify(resolve(root, "../portal/src/features/ai/presentations/document.ts")));
        }
        if (id === resolve(upstream, "src/views/Editor/CanvasTool/index.vue")) {
          let source = await readFile(id, "utf8");
          // Only expose element families that survive project validation/save.
          for (const name of ["linePoolVisible", "chartPoolVisible", "tableGeneratorVisible", "mediaInputVisible"]) {
            const marker = `<Popover trigger="click" v-model:value="${name}"`;
            if (!source.includes(marker)) throw new Error("Pinned PPTist toolbar adapter no longer matches.");
            source = source.replace(marker, `<Popover v-if="false" trigger="click" v-model:value="${name}"`);
          }
          source = source.replace('<div class="insert-handler-item" v-tooltip="\'插入公式\'"', '<div v-if="false" class="insert-handler-item" v-tooltip="\'插入公式\'"')
            .replaceAll('<FileInput ', '<FileInput accept="image/png,image/jpeg,image/webp" ')
            .replaceAll('center @click="toggleNotesPanel();', 'v-if="false" center @click="toggleNotesPanel();')
            .replace('<span class="handler-item" :class="{ \'active\': showNotesPanel }"', '<span v-if="false" class="handler-item" :class="{ \'active\': showNotesPanel }"')
            .replace('center @click="openImageLibPanel();', 'v-if="false" center @click="openImageLibPanel();');
          return source;
        }
        if (id === resolve(upstream, "src/views/Editor/Toolbar/index.vue")) {
          const source = await readFile(id, "utf8");
          return source.replaceAll("  { label: '动画', key: ToolbarStates.EL_ANIMATION },", "")
            .replace("  { label: '切换', key: ToolbarStates.SLIDE_ANIMATION },", "");
        }
        if (id === resolve(upstream, "src/services/index.ts")) return readFile(resolve(root, "services.ts"), "utf8");
        if (id === resolve(upstream, "src/hooks/useExport.ts")) {
          const source = await readFile(id, "utf8");
          const before = "setTimeout(() => {\n      pptx.writeFile({ fileName: " + String.fromCharCode(96) + "$" + "{title.value}.pptx" + String.fromCharCode(96) + " }).then(() => exporting.value = false).catch(() => {\n        exporting.value = false\n        message.error('导出失败')\n      })\n    }, 200)";
          if (!source.includes(before)) throw new Error("Pinned PPTist export adapter no longer matches.");
          return source.replace("const exportPPTX = (", "const exportPPTX = async (")
            .replace(before, "try { await pptx.writeFile({ fileName: title.value + '.pptx' }) } finally { exporting.value = false }");
        }
      },
      async generateBundle() {
        this.emitFile({ type: "asset", fileName: "LICENSE.txt", source: await readFile(resolve(upstream, "LICENSE"), "utf8") });
      }
    },
    vue(),
    // PPTist sources live under node_modules; the plugin's default exclusion
    // would leave every toolbar icon as an unresolved Vue component.
    Components({ dirs: [], dts: false, exclude: [], resolvers: [IconsResolver({ prefix: "i", customCollections: ["custom"] })] }),
    Icons({
      compiler: "vue3", autoInstall: false, scale: 1, defaultClass: "i-icon",
      customCollections: { custom: FileSystemIconLoader(resolve(upstream, "src/assets/icons")) }
    })
  ],
  resolve: { alias: { "@": resolve(upstream, "src") }, dedupe: ["vue", "pinia"] },
  css: {
    preprocessorOptions: {
      scss: {
        quietDeps: true,
        silenceDeprecations: ["import", "global-builtin", "color-functions"],
        additionalData: "@import '@/assets/styles/variable.scss'; @import '@/assets/styles/mixin.scss';"
      }
    }
  },
  build: { outDir: output, emptyOutDir: true, chunkSizeWarningLimit: 3500 }
});
