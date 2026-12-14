import { readFile, writeFile, mkdir } from "node:fs/promises";
import { resolve } from "node:path";

// Slide colors are document data, independent of Portal UI theme tokens.
const output = resolve(import.meta.dirname, "../../portal/public/presentation-samples");
const revision = "04e06cb397b7f146c6e3e4f62ccddc0b72c041d2";
const fonts = { body: "PingFang SC", serif: "Songti SC", mono: "Menlo" };
const palettes = {
  blueprint: { bg: "#091725", ink: "#F1F7FC", accent: "#7CE7D4", secondary: "#72B7F2", soft: "#132B40", line: "#25435A", muted: "#A0B4C4", paper: "#16354D" },
  editorial: { bg: "#F4EFE5", ink: "#252E30", accent: "#B34730", secondary: "#354DAB", soft: "#E8E1D4", line: "#CBC6BA", muted: "#6C736E", paper: "#FFFBF4" },
  business: { bg: "#FAFCFB", ink: "#14363E", accent: "#007F72", secondary: "#337A8A", soft: "#E7F0EC", line: "#CDDDD6", muted: "#5D787D", paper: "#123E43", lime: "#DBED9A", light: "#F6FAF7" }
};
const content = {
  title: "让想法\n成为好演示",
  subtitle: "蓝喵 AI 演示文稿",
  promise: "从内容构思，到视觉表达，\n再到每一次细节打磨。",
  stages: [
    ["明确内容", "整理主题与材料，\n明确演示的核心信息。", "主题 / 原始材料"],
    ["组织叙事", "提炼核心信息，\n安排每页的表达任务。", "大纲 / 页面结构"],
    ["形成设计", "选择风格与版式，\n让图文与图示协同。", "视觉规范 / 样页"],
    ["共同打磨", "人与 AI 接力修改，\n确认细节并保存导出。", "工程 / PPTX"]
  ],
  flowTitle: "从素材到交付的工作流",
  footer: "蓝喵 AI 演示文稿 · 产品构想，非已上线功能清单"
};
const esc = value => value.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
let nextId = 0, prefix = "";
const id = () => `${prefix}-e${++nextId}`;
function text(x, y, w, h, value, size, color, options = {}) {
  const family = options.font || fonts.body;
  return {
    id: id(), name: options.name || value.split("\n")[0], type: "text", left: x, top: y, width: w, height: h, rotate: 0,
    content: value.split("\n").map(line => `<p style="text-align:${options.align || "left"}"><span style="font-size:${size}px;font-weight:${options.bold ? 700 : 400}">${esc(line)}</span></p>`).join(""),
    defaultFontName: family, defaultColor: color, lineHeight: options.leading || 1.28,
    paragraphSpace: 0, inset: [0, 0, 0, 0], fixedHeight: true, vAlign: "top", textType: options.role || "item",
    ...(options.group ? { groupId: options.group } : {})
  };
}
function shape(x, y, w, h, fill, options = {}) {
  return {
    id: id(), name: options.name || "结构图形", type: "shape", left: x, top: y, width: w, height: h, rotate: 0,
    viewBox: [w, h], path: options.path || `M 0 0 L ${w} 0 L ${w} ${h} L 0 ${h} Z`,
    fixedRatio: false, fill, ...(options.stroke ? { outline: { color: options.stroke, width: options.strokeWidth || 1, style: "solid" } } : {}),
    ...(options.opacity !== undefined ? { opacity: options.opacity } : {}), ...(options.group ? { groupId: options.group } : {})
  };
}
function line(x, y, w, color, thickness = 1) { return shape(x, y, w, thickness, color, { name: "分隔线" }); }
function vertical(x, y, h, color, thickness = 1) { return shape(x, y, thickness, h, color, { name: "关系连线" }); }
function arrow(x, y, w, color) {
  return shape(x, y, w, 12, color, { name: "流向", path: `M 0 5 L ${w - 9} 5 L ${w - 9} 0 L ${w} 6 L ${w - 9} 12 L ${w - 9} 7 L 0 7 Z` });
}
function downArrow(x, y, h, color) {
  return shape(x, y, 12, h, color, { name: "流向", path: `M 5 0 L 7 0 L 7 ${h-9} L 12 ${h-9} L 6 ${h} L 0 ${h-9} L 5 ${h-9} Z` });
}
function page(style, index, elements) {
  return { id: `${style}-p${index}`, elements, background: { type: "solid", color: palettes[style].bg } };
}
function start(style, index) { prefix = `${style}-p${index}`; nextId = 0; }
function footer(p, index) {
  return [line(64, 662, 1152, p.line), text(64, 677, 1050, 22, content.footer, 14, p.muted, { role: "footer" }), text(1150, 675, 66, 26, `0${index}`, 18, p.muted, { align: "right", font: fonts.mono, role: "footer" })];
}
function header(p, label, title, options = {}) {
  return [text(64, 39, 1100, 24, label, 15, p.accent, { font: fonts.mono }), text(64, 83, 1152, 79, title, options.size || 48, p.ink, { bold: !options.serif, font: options.serif ? fonts.serif : fonts.body, role: "title", name: "主标题" })];
}
function grid(p) {
  const elements = [];
  for (let x = 64; x <= 1216; x += 144) elements.push(vertical(x, 28, 615, p.line, 0.4));
  for (let y = 48; y < 650; y += 100) elements.push(line(64, y, 1152, p.line, 0.4));
  return elements;
}
function blueprint() {
  const p = palettes.blueprint, slides = [];
  start("blueprint", 1);
  const cover = [...grid(p), text(64, 66, 580, 28, "LANMIAO / PRESENTATION SYSTEM", 17, p.accent, { font: fonts.mono }),
    text(64, 192, 680, 218, content.title, 82, p.ink, { bold: true, leading: 1.18, role: "title", name: "主标题" }),
    line(64, 439, 88, p.accent, 4), text(64, 474, 610, 43, content.subtitle, 28, p.ink),
    text(64, 529, 620, 77, content.promise, 25, p.muted, { role: "content" })];
  for (const [i, label] of ["内容框架", "视觉系统", "可编辑文稿"].entries()) {
    const x = 816 - i * 26, y = 172 + i * 130, w = 370, group = `${prefix}-layer${i}`;
    cover.push(shape(x, y + 45, w, 78, p.soft, { group, stroke: p.line, path: `M 0 0 L 185 45 L 370 0 L 370 32 L 185 78 L 0 32 Z` }),
      shape(x, y, w, 92, i === 2 ? p.paper : p.soft, { group, stroke: i === 1 ? p.accent : p.secondary, path: "M 0 46 L 185 0 L 370 46 L 185 92 Z" }),
      text(x + 88, y + 33, 194, 35, label, 25, i === 1 ? p.accent : p.ink, { group, align: "center", bold: true }));
  }
  cover.push(...footer(p, 1)); slides.push(page("blueprint", 1, cover));
  start("blueprint", 2);
  const steps = [...grid(p), ...header(p, "01 / CO-CREATION", "内容与设计，一起成形"),
    text(64, 164, 1120, 44, "把创作过程留在同一份文稿里，随时接手，也随时回看。", 27, p.muted, { role: "content" }),
    line(85, 310, 1080, p.line, 2)];
  content.stages.forEach(([title, body, result], i) => {
    const x = 64 + i * 296;
    steps.push(text(x, 237, 180, 82, `0${i+1}`, 64, i === 2 ? p.accent : p.secondary, { font: fonts.mono }),
      shape(x, 305, 12, 12, p.accent), text(x, 345, 260, 45, title, 30, p.ink, { bold: true }),
      text(x, 409, 265, 95, body, 24, p.muted), text(x, 537, 266, 29, result, 19, p.accent));
    if (i < 3) steps.push(arrow(x + 240, 260, 38, p.line));
  });
  steps.push(...footer(p, 2)); slides.push(page("blueprint", 2, steps));
  start("blueprint", 3);
  const diagram = [...grid(p), ...header(p, "02 / WORKFLOW ARCHITECTURE", content.flowTitle),
    text(64, 161, 1110, 40, "内容决定表达，风格约束设计；每次打磨，都能沉淀为下一次的起点。", 25, p.muted, { role: "content" })];
  ["主题与材料", "参考与品牌", "历史文稿"].forEach((label, i) => diagram.push(shape(64, 255+i*83, 210, 60, p.soft, { stroke: p.line }), text(87, 269+i*83, 168, 35, label, 25, p.ink)));
  diagram.push(vertical(303, 285, 166, p.secondary, 2), line(274, 285, 29, p.secondary, 2), line(274, 368, 29, p.secondary, 2), line(274, 451, 29, p.secondary, 2), arrow(303, 362, 59, p.secondary));
  [["内容规划", "大纲 · 页面任务"], ["设计编排", "版式 · 图文关系"], ["可编辑文稿", "人工调整 · AI 修改"]].forEach(([title, body], i) => {
    const x = 367 + i*285, group = `${prefix}-node${i}`;
    diagram.push(shape(x, 310, 248, 118, p.soft, { stroke: i === 1 ? p.accent : p.secondary, strokeWidth: 1.5, group }),
      text(x+22, 330, 204, 41, title, 29, p.ink, { bold: true, group }), text(x+22, 382, 218, 31, body, 20, p.muted, { group }));
    if (i < 2) diagram.push(arrow(x+248, 362, 37, p.accent));
  });
  diagram.push(text(651, 244, 248, 31, "人与 AI 共同创作", 21, p.accent, { align: "center" }), downArrow(769, 281, 29, p.accent),
    vertical(773, 428, 74, p.accent, 2), shape(652, 502, 248, 80, p.paper, { stroke: p.accent }),
    text(676, 515, 200, 37, "可复用风格库", 27, p.accent, { bold: true }), text(676, 551, 208, 26, "规范 / 版式 / 素材", 18, p.muted),
    vertical(1061, 428, 112, p.secondary, 2), line(900, 540, 161, p.secondary, 2),
    text(941, 556, 270, 52, "保存工程 · 导出 PPTX", 22, p.ink), ...footer(p, 3));
  slides.push(page("blueprint", 3, diagram)); return slides;
}
async function editorial() {
  const p = palettes.editorial, slides = [];
  const photo = await readFile(resolve(import.meta.dirname, "assets/editorial-still-life.png"));
  const image = "data:image/png;base64," + photo.toString("base64");
  start("editorial", 1);
  const cover = [shape(702, 0, 578, 720, p.soft), { id: id(), type: "image", name: "创作过程 · AI 配图", left: 702, top: 0, width: 578, height: 720, rotate: 0, fixedRatio: false, src: image },
    text(62, 46, 530, 32, "LANMIAO  /  CREATIVE PRACTICE", 16, p.accent, { font: fonts.mono }), line(64, 100, 570, p.ink, 1.3),
    text(60, 183, 630, 224, content.title, 83, p.ink, { font: fonts.serif, leading: 1.12, role: "title", name: "主标题" }),
    text(64, 463, 570, 43, content.subtitle, 28, p.accent), text(64, 523, 570, 86, content.promise, 25, p.muted, { role: "content" }),
    text(64, 655, 570, 43, "产品构想 · 蓝喵 AI 演示文稿", 14, p.muted, { role: "footer" }), text(720, 678, 530, 24, "AI 创意配图", 13, p.ink, { align: "right", role: "footer" })];
  slides.push(page("editorial", 1, cover));
  start("editorial", 2);
  const steps = [...header(p, "THE MAKING / 01", "内容与设计，一起成形", { serif: true, size: 53 }), line(64, 180, 1152, p.ink, 1.4),
    text(64, 236, 370, 201, "把创作过程\n留在同一份\n文稿里。", 50, p.accent, { font: fonts.serif, leading: 1.3, role: "content" }),
    text(64, 486, 350, 83, "随时接手，\n也随时回看。", 28, p.muted), vertical(450, 220, 402, p.line)];
  content.stages.forEach(([title, body, result], i) => {
    const x = 500 + (i % 2)*377, y = 222 + Math.floor(i/2)*215;
    steps.push(text(x, y, 58, 42, `0${i+1}`, 27, p.accent, { font: fonts.serif }), text(x+70, y, 250, 41, title, 29, p.ink, { bold: true }),
      line(x, y+57, 324, p.line), text(x, y+78, 327, 82, body, 24, p.muted), text(x, y+169, 327, 27, result, 17, p.accent));
  });
  steps.push(...footer(p, 2)); slides.push(page("editorial", 2, steps));
  start("editorial", 3);
  const diagram = [...header(p, "THE SYSTEM / 02", content.flowTitle, { serif: true, size: 53 }),
    text(64, 165, 1152, 39, "内容决定表达，风格约束设计。好的经验，留给下一次。", 25, p.muted, { role: "content" }),
    line(64, 220, 1152, p.ink, 1.3), text(64, 260, 205, 55, "内容", 38, p.ink, { font: fonts.serif }),
    text(64, 322, 238, 75, "主题与材料\n历史文稿", 25, p.muted), text(64, 442, 205, 55, "风格", 38, p.accent, { font: fonts.serif }),
    text(64, 504, 245, 78, "参考与品牌\n规范、版式与素材", 25, p.muted),
    line(322, 328, 73, p.ink, 1.5), line(322, 510, 73, p.accent, 1.5), vertical(395, 328, 182, p.line, 1.5), arrow(395, 414, 73, p.ink)];
  [["01", "规划", "大纲\n页面任务"], ["02", "设计", "版式\n图文关系"], ["03", "交付", "工程\nPPTX"]].forEach(([n, title, body], i) => {
    const x = 490 + i*243;
    diagram.push(text(x, 268, 160, 82, n, 62, i===1?p.accent:p.line, { font: fonts.serif }), line(x, 365, 176, p.ink, 1.5),
      text(x, 390, 176, 54, title, 37, p.ink, { font: fonts.serif }), text(x, 462, 185, 83, body, 25, p.muted));
    if (i<2) diagram.push(arrow(x+180, 415, 45, p.accent));
  });
  diagram.push(line(490, 592, 660, p.accent, 1.5), text(490, 605, 680, 32, "人与 AI 共同打磨 → 将成熟设计沉淀为风格", 22, p.accent), ...footer(p, 3));
  slides.push(page("editorial", 3, diagram)); return slides;
}
function business() {
  const p = palettes.business, slides = [];
  start("business", 1);
  const cover = [shape(842, 0, 438, 720, p.paper), text(64, 62, 700, 29, "LANMIAO / PRODUCT BRIEF", 17, p.accent, { font: fonts.mono }),
    text(64, 188, 754, 222, content.title, 84, p.ink, { bold: true, leading: 1.16, role: "title", name: "主标题" }),
    line(64, 442, 718, p.line), text(64, 477, 690, 42, content.subtitle, 29, p.accent),
    text(64, 533, 705, 82, content.promise, 26, p.muted, { role: "content" })];
  [["04", "创作环节", "明确 · 组织 · 设计 · 打磨"], ["02", "共同参与者", "人与 AI 接力创作"], ["02", "交付格式", "工程文件与 PPTX"]].forEach(([n,title,body], i) => {
    const y=100+i*184;
    cover.push(text(890,y,285,85,n,73,p.lime,{font:fonts.mono}), text(890,y+91,300,36,title,26,p.light,{bold:true}),text(890,y+132,312,29,body,18,p.line));
    if(i<2)cover.push(line(890,y+173,324,p.secondary,0.8));
  });
  cover.push(text(64,676,730,24,content.footer,14,p.muted,{role:"footer"}), text(890,676,322,24,"流程结构示意 / 01",14,p.line,{align:"right",role:"footer"}));
  slides.push(page("business",1,cover));
  start("business",2);
  const steps=[...header(p,"01 / CREATION MODEL","内容与设计，一起成形"),text(64,164,1120,41,"同一份文稿，贯穿内容准备、视觉设计与最终交付。",27,p.muted,{role:"content"}),line(64,230,1152,p.line)];
  content.stages.forEach(([title,body,result],i)=>{
    const x=64+i*296;
    steps.push(text(x,266,238,82,`0${i+1}`,60,p.accent,{font:fonts.mono}),text(x,366,260,45,title,30,p.ink,{bold:true}),text(x,431,265,90,body,24,p.muted),
      line(x,547,250,p.accent,3),text(x,570,270,29,result,19,p.accent));
    if(i<3)steps.push(arrow(x+234,295,40,p.line));
  });
  steps.push(...footer(p,2));slides.push(page("business",2,steps));
  start("business",3);
  const diagram=[...header(p,"02 / OPERATING FLOW",content.flowTitle),text(64,164,1130,40,"人与 AI 分工协作，让内容、设计和可编辑成果保持连贯。",26,p.muted,{role:"content"}),
    shape(64,240,1152,70,p.paper),text(83,262,160,37,"创作环节",23,p.light,{bold:true})];
  const cols=["明确内容","组织叙事","形成设计","共同打磨"], startX=278, colW=234;
  cols.forEach((label,i)=>diagram.push(text(startX+i*colW,261,218,38,`${i+1}  ${label}`,24,p.light,{bold:true})));
  const rows=[
    ["人",["确定主题与目标","确认重点与顺序","选择风格与样页","审阅、编辑与交付"]],
    ["AI",["整理输入材料","建议大纲与结构","建议版式与配图","提出局部修改"]],
    ["阶段产出",["内容简报","页面规划","视觉样稿","工程 / PPTX"]]
  ];
  rows.forEach(([label,cells],row)=>{
    const y=310+row*84;
    if(row%2===0)diagram.push(shape(64,y,1152,84,p.soft));
    diagram.push(text(83,y+25,174,38,label,24,p.accent,{bold:true}),line(64,y+83,1152,p.line));
    cells.forEach((cell,i)=>diagram.push(text(startX+i*colW,y+25,222,39,cell,23,p.ink)));
  });
  diagram.push(shape(64,590,1152,46,p.soft),text(83,602,1110,29,"风格库贯穿整个流程：积累视觉规范、版式与素材，让成熟设计可以再次使用。",21,p.accent),...footer(p,3));
  slides.push(page("business",3,diagram));return slides;
}
await mkdir(output,{recursive:true});
for(const [name,factory] of Object.entries({blueprint,editorial,business})){
  const p=palettes[name], titles={blueprint:"科技蓝图",editorial:"杂志图文",business:"商务数据"};
  const document={format:"dai.presentation",version:1,engineRevision:revision,title:`蓝喵 · ${titles[name]}`,viewportSize:1280,viewportRatio:0.5625,
    theme:{fontName:fonts.body,fontColor:p.ink,backgroundColor:p.bg,themeColors:[p.accent,p.secondary,p.muted],outline:{color:p.line,width:1,style:"solid"},shadow:{h:0,v:0,blur:0,color:p.line}},slides:await factory()};
  for(const slide of document.slides)if(slide.elements.length>100)throw new Error(`Too many elements: ${slide.id}`);
  await writeFile(resolve(output,`${name}.json`),JSON.stringify(document,null,2)+"\n");
  console.log(name,document.slides.map(s=>s.elements.length));
}
