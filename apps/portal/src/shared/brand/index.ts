import type { InjectionKey, Ref } from "vue";

export const defaultBrand = Object.freeze({ name: "蓝喵", tagline: "你的日常 AI 工作台", mascot: "/brand/lanmiao-cat.webp", icon: "/brand/lanmiao-cat.webp" });

export const portalBrandKey: InjectionKey<Readonly<Ref<{ name: string; icon: string }>>> = Symbol("portalBrand");
