export interface StudioRecord<T> { revision:number; value:T }
function open():Promise<IDBDatabase>{
 return new Promise((resolve,reject)=>{const r=indexedDB.open("dai-presentation-studio",1);r.onupgradeneeded=()=>r.result.createObjectStore("records");r.onsuccess=()=>resolve(r.result);r.onerror=()=>reject(new Error("浏览器存储不可用，请导出创作规划备份。"));});
}
const key=(identity:string,name:string)=>JSON.stringify([identity,name]);
export async function readStudioRecord<T>(identity:string,name:string):Promise<StudioRecord<T>|undefined>{
 const db=await open();
 return new Promise((resolve,reject)=>{const tx=db.transaction("records"),r=tx.objectStore("records").get(key(identity,name));tx.oncomplete=()=>{db.close();resolve(r.result);};tx.onerror=()=>{db.close();reject(new Error("读取创作记录失败。"));};});
}
export async function updateStudioRecord<T>(identity:string,name:string,change:(previous:T|undefined)=>T,expected?:number):Promise<StudioRecord<T>>{
 const db=await open();
 return new Promise((resolve,reject)=>{
  const tx=db.transaction("records","readwrite"),s=tx.objectStore("records"),r=s.get(key(identity,name));
  let next:StudioRecord<T>,failure:unknown;
  r.onsuccess=()=>{try{
   const previous=r.result as StudioRecord<T>|undefined;
   if(expected!==undefined&&(previous?.revision||0)!==expected)throw new Error("另一个窗口已更新此规划。请先导出当前规划，再载入已保存版本。");
   next={revision:(previous?.revision||0)+1,value:change(previous?.value)};
   if(JSON.stringify(next).length>1000000)throw new Error("创作记录过大，请导出备份。");
   s.put(next,key(identity,name));
  }catch(e){failure=e;tx.abort();}};
  tx.oncomplete=()=>{db.close();resolve(next);};
  tx.onabort=()=>{db.close();reject(failure||new Error("保存失败，请导出创作规划备份。"));};
  tx.onerror=()=>{};
 });
}
