import { createApp } from "vue";
import { createPinia } from "pinia";
import { createRouter, createMemoryHistory } from "vue-router";
import Validation from "./features/ai/presentations/StandaloneValidation.vue";
import "./shared/ui/styles/base.css";

// An explicit local-only build entry. No auth bypass is added to Portal routes,
// no account is impersonated, and this entry never requests backend data.
const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/:pathMatch(.*)*", component: { template: "<div />" } }] });
createApp(Validation).use(createPinia()).use(router).mount("#app");
