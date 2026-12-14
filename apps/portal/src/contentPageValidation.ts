import { createApp } from "vue";
import { createPinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import Validation from "./features/ai/content-pages/StandaloneContentValidation.vue";
import "./shared/ui/styles/base.css";
const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }] });
createApp(Validation).use(createPinia()).use(router).mount("#app");
