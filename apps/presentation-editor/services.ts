const unavailable = async (..._args: unknown[]): Promise<never> => {
  throw new Error("请使用蓝喵侧栏的 AI 功能或上传本地图片。");
};
export const SERVER_URL = "";
export default {
  getMockData: async () => [],
  searchImage: unavailable,
  AIPPT_Outline: unavailable,
  AIPPT: unavailable,
  AI_Writing: unavailable
};
