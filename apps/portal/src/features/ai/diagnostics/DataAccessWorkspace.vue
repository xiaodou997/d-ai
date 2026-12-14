<script setup lang="ts">
import { ShieldCheck } from 'lucide-vue-next';
import { PortalPagePanel } from '@/platform';
import DiagnosticConsentPanel from './DiagnosticConsentPanel.vue';
import { useWorkspaceContext } from '../workbench/useWorkspaceContext';
const {role,identity}=useWorkspaceContext();
</script>
<template><PortalPagePanel :icon="ShieldCheck" :breadcrumbs="[{label:role==='admin'?'平台管理':role==='tenant'?'空间管理':'工作台'},{label:'数据访问'}]" description="授权范围、有效时间和访问记录都可查看"><div class="data-access-page"><p>{{role==='admin'?'管理员可管理平台配置与运行元数据；读取私人正文需要内容拥有者明确授权。':role==='tenant'?'空间管理权不包含成员的私人对话、文件和成果。这里只管理你自己内容的诊断授权。':'私人对话、文件和成果默认仅自己可见。可以针对具体内容限时授权诊断，并随时撤回。'}}</p><DiagnosticConsentPanel :role="role==='user'?'customer':role" :identity="identity"/></div></PortalPagePanel></template>
<style scoped>.data-access-page{padding:24px}.data-access-page>p{font-size:13px;line-height:1.8;color:var(--ds-muted);margin:0 0 24px}@media(max-width:640px){.data-access-page{padding:16px}}</style>
