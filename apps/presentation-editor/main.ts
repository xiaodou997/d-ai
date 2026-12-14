import { createApp } from "vue";
import { createPinia } from "pinia";
import Directive from "@/directive";
import "prosemirror-view/style/prosemirror.css";
import "animate.css";
import "@/assets/styles/prosemirror.scss";
import "@/assets/styles/global.scss";
import App from "./App.vue";

// Use installed system fonts. No upstream font bundles or remote resources.
createApp(App).use(createPinia()).use(Directive).mount("#app");
