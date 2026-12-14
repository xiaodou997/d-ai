<template>
  <section class="recording-settings">
    <h3>限时请求调试</h3>
    <p>由内容所有者在「个人中心 → 隐私与调试授权」选择具体会话、任务、文件或成果，授权给协助排查的管理员。默认 30 分钟，最长 1 小时，可随时撤回。</p>
    <p>管理员在个人中心查看授予自己的内容；请求详情仅可读取对应授权期间采集的调试快照。按租户、Key 或模型开启采集的旧入口已停用。</p>
    <small>调试快照最多保留 1 小时，授权失效后不可读取。凭据、系统指令和内嵌媒体不进入调试快照。图片遵循原清理期限，访问记录不保存正文。</small>
  </section>
</template>
<style scoped>
.recording-settings { display: grid; gap: 16px; }
.recording-settings p, .recording-settings small { color: var(--ds-muted); line-height: 1.6; margin: 0; }
.recording-settings h3 { margin: 0; }
</style>
