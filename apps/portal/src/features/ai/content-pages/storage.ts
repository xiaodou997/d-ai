import { clone, newID, parseAsset, parsePage, referencedAssets, type Asset, type Assets, type PageBundle, type PageDocument } from "./model";
export interface SavedVersion { id: string; name: string; createdAt: string; document: PageDocument }
export interface StoredPage { revision: number; document: PageDocument; updatedAt: string; versions: SavedVersion[] }
export class PageConflict extends Error { constructor() { super("另一个窗口已经更新此内容页。当前修改仍然保留，请先导出备份，再载入已保存版本或另存副本。"); } }
function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open("dai-content-pages", 1);
    request.onupgradeneeded = () => { for (const name of ["pages", "assets", "active"]) request.result.createObjectStore(name); };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(new Error("浏览器存储不可用，请下载工程备份。"));
    request.onblocked = () => reject(new Error("存储升级被其他窗口阻止，请关闭旧窗口后重试。"));
  });
}
async function read<T>(store: string, key: IDBValidKey): Promise<T | undefined> {
  const db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(store), request = tx.objectStore(store).get(key);
    tx.oncomplete = () => { db.close(); resolve(request.result); };
    tx.onerror = () => { db.close(); reject(new Error("读取本机内容失败。")); };
  });
}
function checked(saved: StoredPage): StoredPage {
  if (!Number.isSafeInteger(saved.revision) || saved.revision < 1 || !Array.isArray(saved.versions) || saved.versions.length > 12) throw new Error("保存的内容格式不正确，请导入工程备份。");
  return { ...saved, document: parsePage(saved.document), versions: saved.versions.map(v => ({ ...v, document: parsePage(v.document) })) };
}
export async function readPage(owner: string, id: string): Promise<StoredPage | undefined> { const result = await read<StoredPage>("pages", [owner, id]); return result ? checked(result) : undefined; }
export async function readActive(owner: string): Promise<string | undefined> { return read<string>("active", owner); }
export async function setActive(owner: string, id: string): Promise<void> {
  const db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("active", "readwrite");
    tx.objectStore("active").put(id, owner);
    tx.oncomplete = () => { db.close(); resolve(); };
    tx.onabort = () => { db.close(); reject(new Error("无法记录当前草稿，请下载工程备份。")); };
    tx.onerror = () => {};
  });
}
export async function listPages(owner: string): Promise<StoredPage[]> {
  const db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("pages"), request = tx.objectStore("pages").getAll(IDBKeyRange.bound([owner, ""], [owner, "\uffff"]));
    tx.oncomplete = () => { db.close(); try { resolve(request.result.map(checked).sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))); } catch (e) { reject(e); } };
    tx.onerror = () => { db.close(); reject(new Error("读取内容页列表失败。")); };
  });
}
// The active store already maps an account to its last page. A compound
// key records the local page for one owned artifact without loading the
// bodies of every saved page or exposing remote identifiers in exports.
function artifactKey(owner: string, artifact: string) {
  return [owner, "artifact", artifact];
}
export async function artifactDrafts(owner: string, ids: string[]) {
  const result = new Map<string, string>();
  if (!ids.length) return result;
  const db = await open();
  return new Promise<Map<string, string>>((resolve, reject) => {
    const tx = db.transaction("active"), store = tx.objectStore("active");
    for (const id of new Set(ids)) {
      const request = store.get(artifactKey(owner, id));
      request.onsuccess = () => {
        if (typeof request.result === "string") result.set(id, request.result);
      };
    }
    tx.oncomplete = () => { db.close(); resolve(result); };
    tx.onabort = () => { db.close(); reject(new Error("无法读取本机内容页。")); };
  });
}

export async function savePage(owner: string, raw: PageDocument, expected: number, versionName?: string, fromArtifact?: string): Promise<StoredPage> {
  const document = parsePage(raw), db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(["pages", "active"], "readwrite"), store = tx.objectStore("pages");
    const request = store.get([owner, document.id]);
    let result: StoredPage, failure: unknown;
    request.onsuccess = () => {
      try {
        const previous = request.result as StoredPage | undefined;
        if ((previous?.revision || 0) !== expected) throw new PageConflict();
        const versions = previous?.versions || [];
        if (versionName && (!versionName.trim() || versionName.length > 60 || versions.length >= 12)) throw new Error("版本名称最多 60 字，每篇最多保存 12 个命名版本。");
        if (versionName && versions.some(v => v.name === versionName.trim())) throw new Error("版本名称已存在，请使用其他名称。");
        const now = new Date().toISOString();
        result = { revision: expected + 1, document, updatedAt: now, versions: versionName ? [...versions, { id: newID(), name: versionName.trim(), createdAt: now, document: clone(document) }] : versions };
        const active = tx.objectStore("active");
        if (fromArtifact) {
          if (expected !== 0) throw new PageConflict();
          // add() makes concurrent imports across tabs atomic. A duplicate
          // aborts both the new page and its pointer, preserving earlier edits.
          const link = active.add(document.id, artifactKey(owner, fromArtifact));
          link.onerror = () => {
            if (link.error?.name === "ConstraintError") failure = new PageConflict();
          };
        }
        store.put(result, [owner, document.id]); active.put(document.id, owner);
      } catch (e) { failure = e; tx.abort(); }
    };
    tx.oncomplete = () => { db.close(); resolve(result); };
    tx.onabort = () => { db.close(); reject(failure || new Error("保存失败，请下载工程备份。")); };
    tx.onerror = () => {};
  });
}
export async function storeAssets(owner: string, values: Asset[]): Promise<void> {
  const assets = values.map(parseAsset), db = await open();
  return new Promise((resolve, reject) => {
    const tx = db.transaction("assets", "readwrite"), store = tx.objectStore("assets"); let failure: unknown;
    for (const asset of assets) {
      const request = store.get([owner, asset.id]);
      request.onsuccess = () => {
        if (request.result && request.result.data !== asset.data) { failure = new Error("素材标识已被其他图片使用。"); tx.abort(); return; }
        store.put(asset, [owner, asset.id]);
      };
    }
    tx.oncomplete = () => { db.close(); resolve(); };
    tx.onabort = () => { db.close(); reject(failure || new Error("图片保存失败，请检查浏览器空间。")); };
    tx.onerror = () => {};
  });
}
export async function readAssets(owner: string, ...documents: PageDocument[]): Promise<Assets> {
  const result: Assets = {};
  const ids = [...new Set(documents.flatMap(referencedAssets))];
  await Promise.all(ids.map(async id => { const a = await read<Asset>("assets", [owner, id]); if (a) result[id] = parseAsset(a); }));
  return result;
}
export function blobData(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => { const reader = new FileReader(); reader.onload = () => resolve(String(reader.result)); reader.onerror = () => reject(new Error("读取图片失败。")); reader.readAsDataURL(blob); });
}
export async function ensureSampleAsset(owner: string): Promise<Asset> {
  const saved = await read<Asset>("assets", [owner, "river-scroll"]); if (saved) return parseAsset(saved);
  const response = await fetch("/content-pages/river-scroll.jpg", { credentials: "omit" });
  if (!response.ok) throw new Error("示例配图暂时无法载入，可以先编辑正文。");
  const asset = parseAsset({ id: "river-scroll", name: "金陵图局部", data: await blobData(await response.blob()) });
  await storeAssets(owner, [asset]); return asset;
}
export function copyBundle(bundle: PageBundle): PageBundle {
  const result = clone(bundle), mapping = new Map(result.assets.map(a => [a.id, newID()]));
  result.document.id = newID();
  result.assets = result.assets.map(a => ({ ...a, id: mapping.get(a.id)! }));
  if (result.document.hero.assetId) result.document.hero.assetId = mapping.get(result.document.hero.assetId)!;
  result.document.sections.forEach(s => s.blocks.forEach(b => { if (b.type === "image") b.assetId = mapping.get(b.assetId)!; }));
  return result;
}
