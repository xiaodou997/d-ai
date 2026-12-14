import product from "./demo-plan.json";
import type { ContentPlan, StyleID } from "./design";
export const demoCases:{id:string;name:string;description:string;style:StyleID;plan:ContentPlan}[]=[
 {id:"product",name:"产品介绍",description:"介绍产品价值、创作流程与人与 AI 的分工。",style:"editorial",plan:product as ContentPlan},
 {id:"brand",name:"品牌故事",description:"虚构咖啡品牌的日常、理念与体验设计。",style:"editorial",plan:{
  title:"慢日咖啡：品牌故事（虚构示例）",
  pages:[
   {kind:"cover",title:"把日常\n留给一杯好咖啡",body:"慢日咖啡是虚构品牌，用于演示内容规划与风格设计。以下内容为创作设定。",points:[]},
   {kind:"statement",title:"为忙碌的日常留一点空白",body:"品牌设定从一个具体场景开始：通勤与工作之间，人们需要一段属于自己的时间。",points:[{title:"面对的人",body:"希望在工作日获得短暂休息的城市生活者。"},{title:"提供的感受",body:"轻松、安静、可以按照自己的节奏停留。"},{title:"表达的方式",body:"用简洁文字、温暖材质和真实的制作细节讲故事。"}]},
   {kind:"columns",title:"让理念落在看得见的细节里",body:"用三个体验细节承接品牌的日常感。",points:[{title:"一杯饮品",body:"描述口感与制作过程，避免没有依据的品质承诺。"},{title:"一处空间",body:"保留自然光、舒适座位与清晰动线。"},{title:"一次交流",body:"提供友好、不过度打扰的服务体验。"}]},
   {kind:"process",title:"一次到店体验",body:"按真实使用顺序组织品牌触点。",points:[{title:"看见门店",body:"用清楚的招牌和入口传达空间气质。"},{title:"选择饮品",body:"让菜单帮助用户理解口味与价格。"},{title:"等待制作",body:"让制作过程成为可以观看的细节。"},{title:"带走日常",body:"以包装、服务与记忆延续品牌感受。"}]},
   {kind:"section",title:"把品牌做进每一次体验",body:"故事需要持续的体验支撑，而不是只停留在一句口号。",points:[]},
   {kind:"comparison",title:"统一的气质，灵活的表达",body:"明确哪些内容应保持一致，哪些内容可以随场景变化。",points:[{title:"保持一致",body:"品牌名称、基本配色、文字语气和服务态度保持统一。"},{title:"按场景变化",body:"海报、活动与季节内容可使用不同构图，但需要保留相同的品牌气质。"}]},
   {kind:"columns",title:"三类值得持续积累的内容",body:"围绕日常场景建立素材库，让内容有具体来源。",points:[{title:"制作细节",body:"记录手部动作、器具和饮品完成的过程。"},{title:"空间片段",body:"记录自然光、桌面、窗边与人与空间的关系。"},{title:"日常故事",body:"经当事人同意后，记录真实的顾客与团队故事。"}]},
   {kind:"process",title:"让一次内容创作可以复用",body:"以小规模实践检验设计，保留可复用的方法。",points:[{title:"选定场景",body:"明确本次内容服务的用户与时刻。"},{title:"整理素材",body:"核对图片来源、授权与文字事实。"},{title:"制作样页",body:"用同一套风格组织不同信息。"},{title:"记录反馈",body:"根据实际反馈更新内容与版式。"}]},
   {kind:"statement",title:"品牌是否成立，要回到体验",body:"这些是后续验证方向，不代表已有经营结果。",points:[{title:"是否容易理解",body:"用户能否说清品牌提供怎样的体验。"},{title:"是否前后一致",body:"传播内容与实际到店体验是否一致。"},{title:"是否愿意再来",body:"通过访谈和真实业务数据验证，而不是预设结论。"}]},
   {kind:"closing",title:"把一段日常，做得更细致",body:"先完成一次真实体验，再积累属于品牌的内容、图片和设计方法。",points:[]}
  ]
 }},
 {id:"report",name:"业务汇报",description:"包含待补充指标、原因分析与行动安排的复盘示例。",style:"business",plan:{
  title:"季度业务复盘：事实、判断与行动",
  pages:[
   {kind:"cover",title:"季度业务复盘",body:"汇报结构示例。经营指标、实际结果与业务事实均待补充，不代表真实业绩。",points:[]},
   {kind:"statement",title:"先核对事实，再讨论下一步",body:"用同一套口径对齐目标、结果和差距，避免基于不完整信息形成结论。",points:[{title:"目标",body:"补充本季度目标、时间范围与责任人。"},{title:"结果",body:"补充实际数据、统计口径与数据来源。"},{title:"差距",body:"列出目标与结果之间需要解释的部分。"}]},
   {kind:"columns",title:"需要补齐的三组指标",body:"暂不填入假设数字，先确认每组指标的定义。",points:[{title:"增长情况",body:"补充新增用户、渠道贡献和同期比较。"},{title:"使用质量",body:"补充活跃、留存和关键行为完成情况。"},{title:"经营效率",body:"补充成本、收入及投入产出计算口径。"}]},
   {kind:"process",title:"从异常现象找到可检验的解释",body:"分析过程需要区分已经确认的事实与仍待验证的假设。",points:[{title:"识别变化",body:"定位波动明显的指标与时间段。"},{title:"拆分人群",body:"按渠道、客群或产品版本查看差异。"},{title:"提出假设",body:"记录可能原因及支持、反对证据。"},{title:"验证解释",body:"用补充数据、访谈或实验验证。"}]},
   {kind:"section",title:"把判断落实到行动",body:"每项行动都需要明确负责人、时间和评价标准。",points:[]},
   {kind:"comparison",title:"区分持续投入与调整事项",body:"以下为讨论框架，具体事项需要依据真实数据填写。",points:[{title:"持续投入",body:"列出已有证据支持的有效举措，并补充适用条件与资源需求。"},{title:"需要调整",body:"列出效果未达预期的举措，说明待验证原因和下一步调整方案。"}]},
   {kind:"columns",title:"下一阶段的工作安排",body:"先确定优先级，再匹配人力与时间。",points:[{title:"优先解决",body:"填写最影响目标实现的问题与负责人。"},{title:"持续观察",body:"填写需要补充数据后再决定的事项。"},{title:"暂缓推进",body:"填写当前证据或资源不足的事项及复议条件。"}]},
   {kind:"process",title:"建立可追踪的执行节奏",body:"用固定复盘节奏检查行动是否产生预期变化。",points:[{title:"确定基线",body:"记录行动开始前的指标和口径。"},{title:"落实责任",body:"明确负责人、交付物与截止时间。"},{title:"检查进展",body:"持续记录执行情况和新出现的问题。"},{title:"复盘调整",body:"对照结果保留、调整或停止行动。"}]},
   {kind:"statement",title:"汇报结束前需要形成的共识",body:"让讨论留下明确的决定和待办。",points:[{title:"事实口径",body:"确认采用哪些指标、数据来源与时间范围。"},{title:"优先事项",body:"确认下一阶段最先推进的工作。"},{title:"复盘时间",body:"确认何时、由谁检查行动结果。"}]},
   {kind:"closing",title:"让每一次复盘推动具体行动",body:"补齐真实数据，确认责任与时间，再用下一次复盘检验本次判断。",points:[]}
  ]
 }}
];
