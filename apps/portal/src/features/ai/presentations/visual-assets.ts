import type { StyleID } from "./design";

export interface DesignImage { src:string; width:number; height:number }
export interface VisualAssets { cover?:DesignImage; detail?:DesignImage; workshop?:DesignImage; archive?:DesignImage; gallery?:DesignImage[] }
let pending:Promise<Record<StyleID,VisualAssets>>|undefined;

async function embedded(name:string):Promise<DesignImage>{
 const response=await fetch(`/presentation-design/assets/${name}.jpg`);
 if(!response.ok)throw new Error("风格配图加载失败，请重试。");
 const blob=await response.blob();
 if(blob.size>600000 || blob.type!=="image/jpeg")throw new Error("风格配图格式不正确。");
 const bitmap=await createImageBitmap(blob),width=bitmap.width,height=bitmap.height;bitmap.close();
 const src=await new Promise<string>((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(String(reader.result));reader.onerror=()=>reject(new Error("无法读取风格配图"));reader.readAsDataURL(blob);});
 return {src,width,height};
}

// Same-origin, fixed catalogue assets. Embed once so projects remain portable offline.
export function loadVisualAssets():Promise<Record<StyleID,VisualAssets>>{
 pending??=Promise.all([embedded("blueprint"),embedded("editorial"),embedded("business"),embedded("paper-study"),embedded("editorial-workshop"),embedded("editorial-archive")])
  .then(([blueprint,editorial,business,detail,workshop,archive])=>({blueprint:{cover:blueprint},editorial:{cover:editorial,detail,workshop,archive,gallery:[blueprint,editorial,business]},business:{cover:business}}))
  .catch(error=>{pending=undefined;throw error;});
 return pending;
}
