import { clone, newID, parsePage, type PageDocument, type PageKind } from "./model";

const history: PageDocument = {
  format: "dai.content-page", version: 1, id: "sample-song", kind: "lesson", theme: "archive",
  title: "宋代，城市如何生长", subtitle: "从田野到市井，观察经济发展如何改变普通人的生活。", eyebrow: "中国古代史 · 经济与社会", audience: "高中历史学习者",
  hero: { assetId: "river-scroll", caption: "清代冯宁《仿杨大章画宋院本金陵图》局部，引自用户提供课件。后世图像用于观察与讨论，不等同于宋代现场记录。" },
  sources: [
    { id: "source-lesson", label: "用户提供的历史课件", detail: "《第11课 辽宋夏金元的经济、社会与文化》，第4—9、13页。本页为依据课件整理的教学示例，未调用项目模型。" },
    { id: "source-reading", label: "张帆《中国古代简史》", detail: "农业发展材料由上述课件第4页转引；教学使用前可核对所用版本与原文。" },
    { id: "source-picture", label: "图像来源与使用范围", detail: "清代冯宁《仿杨大章画宋院本金陵图》局部，来自参考课件。当前用于本地设计验证；对外使用时请确认所用数字图像的授权。" }
  ],
  sections: [
    { id: "observe", eyebrow: "01 · 观察", title: "画中有哪些谋生方式？", intro: "先看画面，再提出问题。街市、舟船、作坊与行人，为理解城市生活提供了不同的观察入口。", layout: "split", sourceIds: ["source-lesson", "source-picture"], blocks: [
      { id: "observe-text", type: "text", title: "从细节开始", text: "寻找画中的交易、运输和服务活动。试着区分：哪些细节可以直接观察，哪些判断还需要文字史料来支持？\n图像能提出问题，也有创作年代和表现方式的限制。把图像与文字资料放在一起阅读，才能形成更稳妥的解释。" },
      { id: "observe-question", type: "reveal", title: "课堂思考", items: [{ id: "observe-answer", label: "先想一想", title: "一幅繁华的城市图，能证明整个社会都富裕吗？", text: "不能直接证明。画面呈现的是选择过的场景，也受到作者、年代与创作目的的影响。需要结合生产、贸易、人口和社会差异等其他材料判断。" }] }
    ] },
    { id: "economy", eyebrow: "02 · 关联", title: "繁荣背后的生产与交换", intro: "农业、手工业和商业之间存在联系。阅读表格时，尝试说明一种变化如何为另一种变化提供条件。", layout: "stack", sourceIds: ["source-lesson"], blocks: [
      { id: "economy-table", type: "table", title: "把发展放在同一张表中", columns: ["领域", "课件中的变化", "可以怎样理解它们的联系"], rows: [
        ["农业", "稻麦复种推广，粮食生产发展", "生产发展为人口生活和其他行业提供条件。"],
        ["手工业", "制瓷、矿冶、印刷等行业发展", "技术、原料与燃料的变化影响产品生产，商品进入更广的市场。"],
        ["商业", "基层市场、榷场贸易、货币使用与海外贸易发展", "更频繁的交换连接生产者、商人和消费者。"]
      ] }
    ] },
    { id: "timeline", eyebrow: "03 · 过程", title: "经济重心南移，是长期过程", intro: "把不同阶段放在一起观察，理解发展如何积累。点击下一阶段，再补充你的解释。", layout: "stack", sourceIds: ["source-lesson"], blocks: [
      { id: "south-timeline", type: "timeline", title: "三个观察节点", items: [
        { id: "south-1", label: "魏晋南北朝", title: "江南得到开发", text: "人口流动、生产技术传播等因素推动江南开发，为后续发展奠定基础。" },
        { id: "south-2", label: "唐中叶以后", title: "南方经济地位上升", text: "北方战乱与人口南迁等变化，进一步影响南北经济格局。" },
        { id: "south-3", label: "南宋时期", title: "经济重心南移完成", text: "从农业、人口、财政与文化等角度，可以继续寻找南方经济地位上升的证据。" }
      ] }
    ] },
    { id: "evidence", eyebrow: "04 · 史料", title: "从一句材料走向一个判断", intro: "识别材料中直接出现的信息，再区分可以作出的推断与仍需补充的证据。", layout: "split", sourceIds: ["source-reading"], blocks: [
      { id: "evidence-quote", type: "quote", title: "阅读材料", text: "宋朝江南稻麦复种已相当普及，在闽、广还出现了双季稻。", attribution: "张帆《中国古代简史》，引自参考课件第4页" },
      { id: "evidence-text", type: "text", title: "阅读提示", text: "圈出地区和生产方式。材料直接说明种植方式的变化，可以用于讨论农业发展。\n进一步判断粮食供给、城市人口或市场规模时，需要其他材料支持，避免把推断写成材料已经证明的事实。" }
    ] },
    { id: "discussion", eyebrow: "05 · 讨论", title: "商业繁荣需要哪些条件？", intro: "先给出自己的解释，再逐项查看参考思路。它们是可以互相联系的条件，不是彼此孤立的答案。", layout: "stack", sourceIds: ["source-lesson"], blocks: [
      { id: "discussion-reveal", type: "reveal", title: "逐项展开你的论证", items: [
        { id: "answer-production", label: "生产", title: "为什么要先看农业和手工业？", text: "商品交换需要物质基础。农业和手工业的发展为市场提供产品，也支持更多专业化活动。" },
        { id: "answer-market", label: "交换", title: "交通、货币和市场怎样联系？", text: "交通连接不同地区，货币便利交换，市场让交易更经常地发生。三者可以相互促进。" },
        { id: "answer-society", label: "社会", title: "经济变化会怎样影响日常生活？", text: "可以从谋生方式、人口流动、消费和文化需求提出解释，再回到史料寻找支持。不同群体的体验可能不同。" }
      ] }
    ] }
  ]
};
const feature: PageDocument = {
  format: "dai.content-page", version: 1, id: "sample-feature", kind: "feature", theme: "editorial",
  title: "把散落的资料，整理成一份可读的专题", subtitle: "一个关于个人资料整理的虚构项目示例。用清楚的结构，让读者找到信息，也理解信息之间的关系。", eyebrow: "专题设计 · 虚构示例", audience: "需要整理与分享资料的人",
  hero: { assetId: "", caption: "" }, sources: [{ id: "feature-source", label: "示例说明", detail: "本页内容由当前对话编写，用于展示专题页面结构，不代表已发布产品或真实运营数据。" }],
  sections: [
    { id: "feature-context", eyebrow: "01 · 背景", title: "资料保存之后，还需要被理解", intro: "链接、截图和零散笔记很容易越积越多。一次整理，应当帮助读者回答一个明确的问题。", layout: "split", sourceIds: ["feature-source"], blocks: [
      { id: "feature-text", type: "text", title: "明确阅读任务", text: "先写下读者需要知道什么，再决定保留哪些资料。事实、原文与个人判断分别呈现，读者才能理解结论是如何形成的。" },
      { id: "feature-quote", type: "quote", title: "编辑原则", text: "每个章节都回答一个问题，每项判断都能找到它的依据。", attribution: "本专题的示例编辑原则" }
    ] },
    { id: "feature-process", eyebrow: "02 · 方法", title: "从收集到分享", intro: "用三个步骤把资料变成可继续修改的内容。", layout: "stack", sourceIds: [], blocks: [
      { id: "feature-steps", type: "timeline", title: "整理步骤", items: [
        { id: "feature-step1", label: "收集", title: "选取必要资料", text: "记录出处、日期与材料用途，保留关键上下文。" },
        { id: "feature-step2", label: "组织", title: "建立阅读顺序", text: "先解释背景，再展示证据与比较，最后说明结论。" },
        { id: "feature-step3", label: "复核", title: "让内容可检查", text: "核对来源、文字和图片，再决定是否对外分享。" }
      ] }
    ] }
  ]
};
const report: PageDocument = {
  format: "dai.content-page", version: 1, id: "sample-report", kind: "report", theme: "report",
  title: "项目复盘：进展、问题与下一步", subtitle: "用于整理真实项目资料的报告框架。所有经营数字和成果都应由实际记录补充。", eyebrow: "工作报告 · 待填写框架", audience: "项目成员与协作团队",
  hero: { assetId: "", caption: "" }, sources: [{ id: "report-source", label: "使用说明", detail: "此页为本地功能示例，未使用真实经营数据。请用可核对的项目记录替换占位内容。" }],
  sections: [
    { id: "report-summary", eyebrow: "01 · 概览", title: "先确认事实，再讨论判断", intro: "说明本次复盘覆盖的时间、目标与实际交付。", layout: "stack", sourceIds: ["report-source"], blocks: [
      { id: "report-summary-text", type: "text", title: "本阶段情况", text: "项目名称：待填写。\n时间范围：待填写。\n主要交付：待根据任务与验收记录填写。\n仍有争议的结论：列出需要进一步核实的问题。" }
    ] },
    { id: "report-comparison", eyebrow: "02 · 对照", title: "计划与实际之间的差异", intro: "把事实和解释放在一起，但保持可以区分。", layout: "stack", sourceIds: [], blocks: [
      { id: "report-table", type: "table", title: "项目复盘表", columns: ["事项", "实际情况", "下一步"], rows: [
        ["目标与范围", "待补充验收记录", "确认是否调整目标"],
        ["交付质量", "待补充反馈与缺陷", "明确修复负责人"],
        ["协作方式", "待补充具体案例", "保留有效做法"]
      ] }
    ] }
  ]
};
export const samples = [history, feature, report].map(parsePage);
export function sampleDocument(kind: PageKind): PageDocument {
  const d = clone(samples.find(s => s.kind === kind)!); d.id = newID(); return d;
}
export function blankDocument(title: string, kind: PageKind, notes: string): PageDocument {
  return parsePage({ format: "dai.content-page", version: 1, id: newID(), kind, theme: kind === "lesson" ? "archive" : kind === "report" ? "report" : "editorial",
    title, subtitle: "", eyebrow: "我的内容页", audience: "", hero: { assetId: "", caption: "" }, sources: [],
    sections: [{ id: newID(), eyebrow: "01", title: "内容概览", intro: "", layout: "stack", sourceIds: [], blocks: [{ id: newID(), type: "text", title: "", text: notes || "从这里开始整理你的内容。" }] }] });
}
