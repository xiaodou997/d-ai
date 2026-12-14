<!-- 客户生图工作区适配层；生图状态与交互由共享 PortalImageStudioWorkspace 负责。 -->
<script setup lang="ts">
import { notifyError, notifySuccess } from "@/platform";
import {
  portalImageWorkspaceIconProps,
  PortalImageStudioWorkspace,
  type PortalImageApi
} from "@/platform/ai/images";

import { formatUSD, runtimeImageApi } from "@/api/aiCustomer";
import { apiBaseUrl } from "@/api/request";

import { assetsApi } from "@/api/workspaceAssets";
import { useWorkspaceContext } from "../workbench/useWorkspaceContext";
import { takeDraft } from "../workbench/draftTransfer";
const { identity } = useWorkspaceContext();
const initialPrompt = takeDraft(identity.value, "image");
const saveKeys = new Map<string,string>();
const imageApi: PortalImageApi = {
  async saveArtifact(taskID,outputIndex) {
    const fingerprint = `${identity.value}:${taskID}:${outputIndex}`;
    const key=saveKeys.get(fingerprint)||crypto.randomUUID(); saveKeys.set(fingerprint,key);
    await assetsApi.save("user",{source_kind:"image_task",source_id:taskID,output_index:outputIndex},key);
  },
  readAsset: (...args) => runtimeImageApi.readAsset(...args),
  previewVersions: (...args) => runtimeImageApi.previewVersions(...args),
  assetIdentity: () => runtimeImageApi.assetIdentity(),
  listModels: () => runtimeImageApi.listModels(),
  listJobs: () => runtimeImageApi.listJobs(),
  createTask: (payload) => runtimeImageApi.createTask(payload),
  getTask: (taskId) => runtimeImageApi.getTask(taskId),
  cancelTask: (taskId) => runtimeImageApi.cancelTask(taskId),
  deleteTask: (taskId) => runtimeImageApi.deleteTask(taskId)
};
</script>

<template>
  <PortalImageStudioWorkspace
    :api="imageApi"
    customer-account
    :initial-prompt="initialPrompt"
    :format-u-s-d="formatUSD"
    usage-message="消耗会计入个人用量"
    :asset-base-url="apiBaseUrl"
    v-bind="portalImageWorkspaceIconProps"
    :notify-success="notifySuccess"
    :notify-error="notifyError"
  />
</template>
