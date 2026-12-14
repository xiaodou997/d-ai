import type { Slide, PPTElement, PPTTextElement } from "@dai/pptist/src/types/slides";
import { parseDocument, ENGINE_REVISION, type PresentationDocument } from "./document";
import { parsePlan, stylePacks, layoutOptions, type ContentPlan, type StyleID, type SlotBinding, type LayoutIssue, type LayoutID, type DesignVersion } from "./design";
import type { DesignImage, VisualAssets } from "./visual-assets";
import { validateDefinition, type StyleDefinition, type CreationMetadata, type VisualMode } from "./creation";

const escape = (s:string) => s.replaceAll("&","&amp;").replaceAll("<","&lt;").replaceAll(">","&gt;").replaceAll('"',"&quot;");
type Measure = (text:string,size:number,family:string,bold:boolean)=>number;
interface Options { measure?:Measure; taskId?:string; requestId?:string; assets?:VisualAssets; layouts?:Partial<Record<number,LayoutID>>; visuals?:VisualMode[]; style?:StyleDefinition; creation?:CreationMetadata }
function browserMeasure():Measure {
 const ctx=typeof document!=="undefined"?document.createElement("canvas").getContext("2d"):null;
 return (value,size,font,bold)=>{
  if(ctx){ctx.font=(bold?700:400)+" "+size+'px "'+font+'"';return ctx.measureText(value).width;}
  return Array.from(value).reduce((n,c)=>n+(/[\u0000-\u00ff]/.test(c)?.57:1),0)*size;
 };
}
function lineCount(value:string,size:number,font:string,bold:boolean,width:number,measure:Measure){
 let count=0;
 for(const paragraph of value.split("\n")){let line="";count++;for(const char of Array.from(paragraph)){if(line&&measure(line+char,size,font,bold)>width){count++;line=char;}else line+=char;}}
 return count;
}

/** Native scene compilation. Each recipe has a distinct reading order and capacity.
 * Images are separate replaceable objects; the main copy is never rasterized.
 * Only a new candidate is compiled. Stored/manual scenes are not reconstructed.
 */
export function compilePlan(input:ContentPlan,styleId:StyleID,options:Options={}):{document:PresentationDocument;issues:LayoutIssue[]} {
 const plan=parsePlan(input,true),base=stylePacks.find(p=>p.id===styleId),definition=options.style?validateDefinition(options.style):undefined;
 if(!base||definition&&definition.baseStyleId!==styleId)throw new Error("找不到风格版本。");
 const pack=definition?{...base,colors:definition.colors,fonts:definition.fonts,version:definition.baseVersion}:base;
 let art:VisualAssets|undefined;
 const p=pack.colors,fonts=pack.fonts,measure=options.measure||browserMeasure();
 const bindings:SlotBinding[]=[],issues:LayoutIssue[]=[],layouts:LayoutID[]=[];
 const measuring=!options.measure&&typeof document!=="undefined"&&document.body?document.createElement("div"):undefined;
 if(measuring){
  Object.assign(measuring.style,{position:"absolute",visibility:"hidden",pointerEvents:"none",left:"-10000px",top:"0",fontSize:"16px",lineHeight:"1.25",wordBreak:"normal",overflowWrap:"break-word",whiteSpace:"normal",padding:"0",margin:"0",border:"0"});
  document.body.append(measuring);
 }
 function height(value:string,size:number,font:string,bold:boolean,width:number,leading:number){
  if(!measuring)return lineCount(value,size,font,bold,width,measure)*size*leading;
  measuring.style.width=width+"px";measuring.style.fontFamily=font;measuring.style.lineHeight=String(leading);measuring.replaceChildren();
  for(const valueLine of value.split("\n")){
   const row=document.createElement("p"),span=document.createElement("span");
   row.style.margin="0";span.style.fontSize=size+"px";span.style.fontWeight=bold?"700":"400";span.textContent=valueLine||" ";row.append(span);measuring.append(row);
  }
  return measuring.getBoundingClientRect().height;
 }
 function widow(value:string,size:number,font:string,bold:boolean,width:number,minimum=.25){
  if(value.includes("\n"))return false;
  if(measuring){
   const span=measuring.querySelector("span");if(!span)return false;
   const range=document.createRange();range.selectNodeContents(span);const boxes=Array.from(range.getClientRects());
   return boxes.length>1&&boxes[boxes.length-1].width<width*minimum;
  }
  let last="",rows=1;for(const c of Array.from(value)){if(last&&measure(last+c,size,font,bold)>width){rows++;last=c;}else last+=c;}
  return rows>1&&measure(last,size,font,bold)<width*minimum;
 }
 let pageIndex=0,n=0,slideId="",elements:PPTElement[]=[],magazine=false;
 let ink=p.ink,muted=p.muted,accent=p.accent,bg=p.bg;
 const id=()=>slideId+"-e"+(++n);
 const add=(element:PPTElement)=>{elements.push(element);return element;};
 function rect(x:number,y:number,w:number,h:number,fill:string){
  return add({id:id(),type:"shape",left:x,top:y,width:w,height:h,rotate:0,viewBox:[w,h],path:"M 0 0 L "+w+" 0 L "+w+" "+h+" L 0 "+h+" Z",fill,fixedRatio:false});
 }
 const rule=(x:number,y:number,w:number,color=p.line,thickness=1)=>rect(x,y,w,thickness,color);
 const vertical=(x:number,y:number,h:number,color=p.line)=>rect(x,y,1,h,color);
 function connector(x:number,y:number,w:number){
  const path="M 0 3 L "+(w-8)+" 3 L "+(w-8)+" 0 L "+w+" 4 L "+(w-8)+" 8 L "+(w-8)+" 5 L 0 5 Z";
  add({id:id(),type:"shape",left:x,top:y,width:w,height:8,rotate:0,viewBox:[w,8],path,fill:accent,fixedRatio:false});
 }
 function picture(asset:DesignImage,x:number,y:number,w:number,h:number){
  const ratio=asset.width/asset.height,target=w/h;
  const range:[[number,number],[number,number]]=ratio>target?[[50-50*target/ratio,0],[50+50*target/ratio,100]]:[[0,50-50*ratio/target],[100,50+50*ratio/target]];
  add({id:id(),type:"image",left:x,top:y,width:w,height:h,rotate:0,fixedRatio:true,src:asset.src,clip:{shape:"rect",range},imageType:"pageFigure"});
 }
 interface TextOptions { bold?:boolean; font?:string; slot?:SlotBinding["slot"]; point?:number; min?:number; align?:"left"|"center"|"right"; leading?:number; footer?:boolean }
 function text(value:string,x:number,y:number,w:number,h:number,size:number,color=ink,o:TextOptions={}){
  if(!value&&!o.slot)return;
  const font=o.font||fonts.body,leading=o.leading||1.25,min=o.min??22,clearance=o.footer?2:7;
  let fitted=size,fitWidth=w;
  if(magazine&&o.slot){
   // Keep generous type when possible. Narrow a measure before shrinking the font
   // so a final Chinese character is not stranded on a line by itself.
   let found=false;
   for(let candidate=size;candidate>=min&&!found;candidate--){
    const widths:number[]=[];
    const clause=o.slot==="title"&&value.match(/^.{5,}[，；：]/)?.[0];
    if(clause){
     const clauseWidth=Math.ceil(measure(clause,candidate,font,!!o.bold))+9;
     if(clauseWidth>=w*.78&&clauseWidth<=w)widths.push(clauseWidth);
    }
    for(let factor=1;factor>=.78;factor-=.02)widths.push(Math.round(w*factor));
    for(const width of widths){
     if(height(value,candidate,font,!!o.bold,width,leading)<=h-clearance&&!widow(value,candidate,font,!!o.bold,width,o.slot==="title"?.45:.28)){
      fitted=candidate;fitWidth=width;found=true;break;
     }
    }
   }
   if(!found)fitted=min;
  }else{
   while(fitted>min){
    if(height(value,fitted,font,!!o.bold,w-8,leading)<=h-clearance&&!(o.slot&&widow(value,fitted,font,!!o.bold,w-8)))break;
    fitted--;
   }
  }
  const content=value.split("\n").map(v=>'<p style="text-align:'+(o.align||"left")+'"><span style="font-size:'+fitted+'px;font-weight:'+(o.bold?700:400)+'">'+escape(v||" ")+"</span></p>").join("");
  const element=add({id:id(),type:"text",left:x,top:y,width:fitWidth,height:h,rotate:0,content,defaultFontName:font,defaultColor:color,lineHeight:leading,paragraphSpace:0,inset:[0,0,0,0],fixedHeight:true,textType:o.slot==="title"?"title":o.slot==="body"?"content":o.footer?"footer":"item"} as PPTTextElement);
  if(o.slot)bindings.push({slideId,elementId:element.id,page:pageIndex,slot:o.slot,point:o.point,geometry:[x,y,fitWidth,h]});
  if(height(value,fitted,font,!!o.bold,magazine?fitWidth:fitWidth-8,leading)>h-clearance)issues.push({slideId,elementId:element.id,message:"文字可能超出文本框，请缩短文字或更换版式"});
  return element;
 }
 const title=(value:string,x=72,y=76,w=1136,h=147,size=58)=>text(value,x,y,w,h,size,ink,{font:fonts.title,bold:styleId!=="editorial",slot:"title",min:34,leading:1.18});
 const body=(value:string,x=72,y=240,w=1050,h=88,size=25)=>text(value,x,y,w,h,size,muted,{slot:"body",min:22,leading:1.42});
 function point(index:number,x:number,y:number,w:number,h:number,size=29){
  const item=plan.pages[pageIndex].points[index];
  text(item.title,x,y,w,65,size,ink,{bold:true,slot:"pointTitle",point:index,min:23});
  text(item.body,x,y+76,w,h-76,24,muted,{slot:"pointBody",point:index,min:22,leading:1.38});
 }
 function footer(dark=false){
  const color=dark?p.light:muted;
  text(plan.title,72,672,1035,27,14,color,{footer:true,min:12});
  text(String(pageIndex+1).padStart(2,"0"),1156,664,52,38,20,dark?p.light:accent,{font:fonts.number,align:"right",footer:true,min:16});
 }
 function defaultLayout(index:number):LayoutID{
  const page=plan.pages[index],previous=plan.pages.slice(0,index).filter(p=>p.kind===page.kind).length;
  if(page.kind==="cover")return art?.cover?"image-cover":"type-cover";
  if(styleId==="editorial"){
   if((page.kind==="section"||page.kind==="closing")&&art?.cover&&art?.workshop)return "editorial-chapter";
   if(page.kind==="statement")return previous%2?"editorial-manifesto":art?.workshop&&page.points.length<=3?"editorial-feature":"focus";
   if(page.kind==="columns"){
    if(previous&&art?.gallery?.length)return "editorial-gallery";
    if(!previous&&page.points.length<=3&&art?.archive)return "editorial-atlas";
   }
   if(page.kind==="process")return previous%2?"editorial-index":"editorial-route";
   if(page.kind==="comparison"&&page.points.length===2)return "editorial-dialogue";
  }
  if(page.kind==="section")return "section";
  if(page.kind==="closing")return "closing";
  if(page.kind==="statement")return previous%2?"list":"focus";
  if(page.kind==="columns")return !previous&&page.points.length<=3&&art?.detail?"photo-notes":"columns";
  if(page.kind==="process")return previous%2?"steps":"timeline";
  return styleId==="business"?"matrix":"split";
 }
 try{
  const slides:Slide[]=plan.pages.map((page,index)=>{
   pageIndex=index;n=0;slideId="p"+(index+1);elements=[];ink=p.ink;muted=p.muted;accent=p.accent;bg=p.bg;
   art=options.visuals?.[index]==="text"||(definition?.imagePolicy==="none"&&options.visuals?.[index]!=="artwork")?undefined:options.assets;
   const family=definition?.layouts[page.kind],occurrence=plan.pages.slice(0,index).filter(p=>p.kind===page.kind).length;
   let layout=options.layouts?.[index]||(family?.length?family[occurrence%family.length]:undefined)||defaultLayout(index);
   if(!layoutOptions(page.kind,styleId).includes(layout))throw new Error("版式不适合当前页面内容。");
   if(layout==="image-cover"&&!art?.cover)layout="type-cover";
   if(layout==="photo-notes"&&!art?.detail)layout="columns";
   if(layout==="editorial-feature"&&(!art?.workshop||page.points.length>3))layout="focus";
   if(layout==="editorial-atlas"&&(!art?.archive||page.points.length>3))layout="columns";
   if(layout==="editorial-gallery"&&!art?.gallery?.length)layout="columns";
   if(layout==="editorial-chapter"&&(!art?.cover||!art?.workshop))layout=page.kind==="closing"?"closing":"section";
   if(layout==="editorial-dialogue"&&page.points.length!==2)layout="matrix";
   magazine=layout.startsWith("editorial-");
   layouts.push(layout);
   const count=page.points.length;

   if(layout==="editorial-feature"){
    bg=p.ink;ink=p.light;muted=p.soft;
    picture(art!.workshop!,0,0,632,648);
    // An opaque native paper strip crosses the image edge. No copy is burned into the image.
    rect(520,48,760,214,p.paper);
    text(page.title,554,69,654,171,65,p.ink,{font:fonts.title,slot:"title",min:34,leading:1.18});
    body(page.body,688,291,520,112,24);
    const row=240/Math.max(count,1);
    page.points.forEach((pt,j)=>{
     const y=419+j*row;
     text(pt.title,688,y,162,row-8,25,p.light,{bold:true,slot:"pointTitle",point:j,min:22});
     text(pt.body,874,y,334,row-8,22,p.soft,{slot:"pointBody",point:j,min:22,leading:1.35});
    });
    footer(true);
   }else if(layout==="editorial-atlas"){
    picture(art!.archive!,0,0,1280,648);
    rect(56,56,480,560,p.paper);
    title(page.title,88,132,416,222,63);
    text("创作笔记",88,83,416,30,17,p.accent,{footer:true,min:14});
    body(page.body,88,422,398,136,25);
    rect(592,328,624,288,p.paper);
    const row=252/count;
    page.points.forEach((pt,j)=>{
     const y=351+j*row;
     text(pt.title,624,y,152,row-10,25,ink,{bold:true,slot:"pointTitle",point:j,min:22});
     text(pt.body,796,y,388,row-10,23,muted,{slot:"pointBody",point:j,min:22,leading:1.35});
    });
    footer();
   }else if(layout==="editorial-gallery"){
    title(page.title,64,62,774,148,62);
    body(page.body,902,82,314,154,23);
    const gap=30,width=(1152-gap*(count-1))/count;
    page.points.forEach((pt,j)=>{
     const x=64+j*(width+gap),asset=art!.gallery![j%art!.gallery!.length];
     picture(asset,x,274,width,218);
     text(pt.title,x,512,width,48,31,ink,{font:fonts.title,bold:false,slot:"pointTitle",point:j,min:24});
     text(pt.body,x,571,width,92,22,muted,{slot:"pointBody",point:j,min:22,leading:1.3});
    });
    footer();
   }else if(layout==="editorial-route"){
    bg=p.accent;ink=p.light;muted=p.light;accent=p.light;
    title(page.title,64,70,970,186,78);
    body(page.body,66,277,824,93,26);
    const width=1152/count;
    page.points.forEach((pt,j)=>{
     const x=64+j*width;
     text(String(j+1).padStart(2,"0"),x,367,120,116,84,p.light,{font:fonts.number,min:70,leading:1.1});
     if(j<count-1)connector(x+139,426,width-173);
     text(pt.title,x,503,width-34,47,30,p.light,{bold:true,slot:"pointTitle",point:j,min:23});
     text(pt.body,x,560,width-34,102,23,p.light,{slot:"pointBody",point:j,min:22,leading:1.32});
    });
    footer(true);
   }else if(layout==="editorial-index"){
    bg=p.ink;ink=p.light;muted=p.soft;
    title(page.title,64,76,442,284,66);
    body(page.body,66,440,410,146,25);
    const row=560/count;
    page.points.forEach((pt,j)=>{
     const y=78+j*row;
     text(String(j+1).padStart(2,"0"),586,y-6,118,94,66,p.soft,{font:fonts.number,min:40,leading:1.1});
     text(pt.title,748,y,468,49,31,p.light,{slot:"pointTitle",point:j,min:23});
     text(pt.body,748,y+58,468,row-72,23,p.soft,{slot:"pointBody",point:j,min:22,leading:1.35});
     if(j<count-1)rule(748,y+row-21,468,p.muted);
    });
    footer(true);
   }else if(layout==="editorial-dialogue"){
    bg=p.paper;
    rect(640,278,640,442,p.accent);
    title(page.title,64,62,1152,126,67);
    body(page.body,66,210,1110,60,25);
    page.points.forEach((pt,j)=>{
     const x=j?696:64,color=j?p.light:p.ink;
     text(String(j+1).padStart(2,"0"),x,319,146,135,100,j?p.light:p.accent,{font:fonts.number,min:70,leading:1.1});
     text(pt.title,x+170,336,346,89,31,color,{font:fonts.title,slot:"pointTitle",point:j,min:25});
     text(pt.body,x+170,455,346,164,24,color,{slot:"pointBody",point:j,min:22,leading:1.42});
    });
    text(plan.title,64,674,552,25,14,p.muted,{footer:true,min:12});
    text(String(index+1).padStart(2,"0"),1156,666,60,38,20,p.light,{font:fonts.number,align:"right",footer:true,min:16});
   }else if(layout==="editorial-chapter"){
    const closing=page.kind==="closing";
    bg=closing?p.accent:p.ink;ink=p.light;muted=p.light;
    if(closing){
     picture(art!.workshop!,0,0,610,720);
     title(page.title,674,98,542,287,81);
     body(page.body,676,465,508,170,25);
     text(String(index+1).padStart(2,"0"),1156,666,60,38,20,p.light,{font:fonts.number,align:"right",footer:true,min:16});
    }else{
     picture(art!.cover!,758,0,522,720);
     title(page.title,64,95,630,288,83);
     text(String(index+1).padStart(2,"0"),66,438,228,194,148,p.soft,{font:fonts.number,min:100,leading:1.1});
     body(page.body,338,469,354,163,24);
     text(plan.title,64,674,630,25,14,p.soft,{footer:true,min:12});
    }
   }else if(layout==="editorial-manifesto"){
    title(page.title,64,82,1152,247,88);
    rule(66,357,144,p.accent,5);
    body(page.body,280,349,884,95,26);
    const width=1152/Math.max(count,1);
    page.points.forEach((pt,j)=>{
     const x=64+j*width;
     text(pt.title,x,513,width-38,55,33,ink,{font:fonts.title,slot:"pointTitle",point:j,min:25});
     text(pt.body,x,582,width-38,79,23,muted,{slot:"pointBody",point:j,min:22,leading:1.35});
    });
    footer();
   }else if(layout==="image-cover"){
    const x=styleId==="editorial"?704:724;
    picture(art!.cover!,x,0,1280-x,720);
    // Main title is the first native text object, including during editing.
    title(page.title,72,184,x-126,246,styleId==="editorial"?90:82);
    rule(72,88,56,accent,3);
    body(page.body,72,474,x-154,144,26);
    text(plan.title,72,665,x-134,32,14,muted,{min:12,footer:true});
   }else if(layout==="type-cover"||layout==="section"||layout==="closing"){
    const dark=layout==="section"||layout==="closing";
    if(dark){bg=styleId==="editorial"?p.ink:p.paper;ink=p.light;muted=p.light;accent=styleId==="editorial"?p.soft:p.accent;}
    const x=styleId==="business"?112:88;
    title(page.title,x,190,1040,260,layout==="closing"?88:94);
    rule(x,105,88,accent,3);
    body(page.body,x,480,900,137,28);
    footer(dark);
   }else if(layout==="focus"){
    if(styleId==="business")rect(0,0,660,720,p.soft);
    title(page.title,72,84,530,242,60);
    body(page.body,72,360,510,216,26);
    vertical(652,88,520);
    page.points.forEach((_,j)=>{
     const y=83+j*(528/Math.max(count,1)),h=528/Math.max(count,1);
     text(String(j+1).padStart(2,"0"),710,y,54,43,23,accent,{font:fonts.number});
     text(page.points[j].title,785,y,423,50,31,ink,{slot:"pointTitle",point:j,bold:true,min:24});
     text(page.points[j].body,785,y+57,423,h-63,24,muted,{slot:"pointBody",point:j,leading:1.38});
     if(j<count-1)rule(710,y+h-17,498);
    });
    footer();
   }else if(layout==="photo-notes"){
    title(page.title,72,62,1136,140,55);
    body(page.body,72,207,1110,55,24);
    picture(art!.detail!,72,296,472,326);
    text("纸张与构图习作 · 风格配图",72,631,472,25,14,muted,{footer:true,min:12});
    page.points.forEach((_,j)=>{
     const y=296+j*(348/count),h=348/count;
     text(String(j+1).padStart(2,"0"),602,y,46,38,23,accent,{font:fonts.number});
     text(page.points[j].title,667,y,541,43,27,ink,{bold:true,slot:"pointTitle",point:j,min:23});
     text(page.points[j].body,667,y+48,541,h-48,22,muted,{slot:"pointBody",point:j,leading:1.35});
     if(j<count-1)rule(602,y+h-11,606);
    });
    footer();
   }else if(layout==="columns"||layout==="list"){
    title(page.title,72,68,1136,148,58);
    body(page.body,72,232,1110,102,25);
    const width=(1136-(count-1)*44)/Math.max(count,1);
    page.points.forEach((_,j)=>{
     const x=72+j*(width+44),y=styleId==="blueprint"?350+j*8:360;
     rule(x,y,width,accent,2);
     text(String(j+1).padStart(2,"0"),x,y+24,width,63,40,accent,{font:fonts.number,min:30});
     point(j,x,y+100,width,194,28);
    });
    footer();
   }else if(layout==="timeline"){
    title(page.title,72,70,710,175,60);
    body(page.body,850,94,358,160,24);
    const width=1136/count;
    page.points.forEach((_,j)=>{
     const x=72+j*width;
     text(String(j+1).padStart(2,"0"),x,322,108,91,62,accent,{font:fonts.number,min:46});
     if(j<count-1)connector(x+125,358,width-148);
     rule(x,431,width-32,accent,2);
     point(j,x,455,width-40,207,28);
    });
    footer();
   }else if(layout==="steps"){
    title(page.title,72,76,474,246,63);
    body(page.body,72,378,460,220,25);
    const row=550/count;
    vertical(633,99,Math.max(1,(count-1)*row),accent);
    page.points.forEach((_,j)=>{
     const y=76+j*row;
     rect(608,y,52,54,bg);
     text(String(j+1).padStart(2,"0"),608,y,58,50,31,accent,{font:fonts.number,min:24});
     text(page.points[j].title,705,y,503,48,30,ink,{bold:true,slot:"pointTitle",point:j,min:23});
     text(page.points[j].body,705,y+55,503,row-63,23,muted,{slot:"pointBody",point:j,leading:1.38});
    });
    footer();
   }else if(layout==="split"){
    title(page.title,72,66,1136,145,58);
    body(page.body,72,224,1110,85,25);
    const rows=Math.ceil(count/2),row=300/rows;
    vertical(640,345,288);
    page.points.forEach((_,j)=>{
     const column=j%2,y=348+Math.floor(j/2)*row,x=column?700:72;
     text(String(j+1).padStart(2,"0"),x,y,50,48,26,accent,{font:fonts.number});
     text(page.points[j].title,x+65,y,440,48,30,ink,{bold:true,slot:"pointTitle",point:j,min:24});
     text(page.points[j].body,x+65,y+60,440,row-63,24,muted,{slot:"pointBody",point:j,leading:1.38});
     if(j+2<count)rule(x,y+row-15,508);
    });
    footer();
   }else if(layout==="matrix"){
    title(page.title,72,65,1136,140,58);
    body(page.body,72,218,1110,76,25);
    rule(72,319,1136,accent,3);
    const row=318/count;
    page.points.forEach((pt,j)=>{
     const y=337+j*row;
     text(String(j+1).padStart(2,"0"),72,y,62,row-12,22,accent,{font:fonts.number});
     text(pt.title,168,y,274,row-12,28,ink,{bold:true,slot:"pointTitle",point:j,min:23});
     text(pt.body,484,y,724,row-12,24,muted,{slot:"pointBody",point:j,min:22,leading:1.35});
     if(j<count-1)rule(72,y+row-13,1136);
    });
    footer();
   }
   return {id:slideId,background:{type:"solid",color:bg},elements};
  });
  const result:PresentationDocument={format:"dai.presentation",version:2,engineRevision:ENGINE_REVISION,title:plan.title,viewportSize:1280,viewportRatio:.5625,theme:{fontName:fonts.body,fontColor:p.ink,backgroundColor:p.bg,themeColors:[p.accent,p.secondary,p.muted],outline:{color:p.line,width:1,style:"solid"},shadow:{h:0,v:0,blur:0,color:p.line}},slides,design:{version:1,styleId,styleVersion:pack.version as DesignVersion,compilerVersion:"1.2.0",source:options.taskId?"platform":"conversation",plan,bindings,layouts,taskId:options.taskId,requestId:options.requestId,...(options.creation?{creation:options.creation}:{})}};
  return {document:parseDocument(result),issues};
 }finally{measuring?.remove();}
}
