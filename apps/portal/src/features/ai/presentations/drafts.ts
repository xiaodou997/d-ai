import { parseDocument, type PresentationDocument } from "./document";
interface Draft { version: number; document: PresentationDocument; cloudRevision?: number }
function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const r = indexedDB.open("dai-presentation-drafts", 1);
    r.onupgradeneeded = () => r.result.createObjectStore("drafts");
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(new Error("浏览器草稿存储不可用，请下载工程备份。"));
  });
}
export async function readDraft(identity: string): Promise<Draft | undefined> {
  const db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("drafts"), req = tx.objectStore("drafts").get(identity);
    let result: Draft | undefined;
    req.onsuccess = () => { result = req.result; };
    tx.oncomplete = () => {
      db.close();
      try { resolve(result ? { version: result.version, document: parseDocument(result.document), cloudRevision: result.cloudRevision } : undefined); }
      catch (error) { reject(error); }
    };
    tx.onerror = () => { db.close(); reject(new Error("读取草稿失败。")); };
  });
}
export async function saveDraft(identity: string, document: PresentationDocument, expected: number, cloudRevision?: number): Promise<number> {
  const validated = parseDocument(document), db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("drafts", "readwrite"), store = tx.objectStore("drafts");
    let conflict = false;
    const get = store.get(identity);
    get.onsuccess = () => {
      if ((get.result?.version || 0) !== expected) { conflict = true; tx.abort(); return; }
      store.put({ version: expected + 1, document: validated, cloudRevision }, identity);
    };
    tx.oncomplete = () => { db.close(); resolve(expected + 1); };
    tx.onabort = () => { db.close(); reject(new Error(conflict ? "另一个窗口已保存新版本。请先下载当前工程，再重新载入。" : "草稿保存失败，请下载工程备份。")); };
    tx.onerror = () => { /* onabort owns the error outcome. */ };
  });
}
