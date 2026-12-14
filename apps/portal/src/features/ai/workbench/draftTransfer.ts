// Explicit one-time handoff; prompts never enter URLs or persistent storage.
let pending: {identity:string;kind:"assistant"|"image";text:string}|undefined;
export function transferDraft(identity:string,kind:"assistant"|"image",text:string){pending={identity,kind,text};}
export function takeDraft(identity:string,kind:"assistant"|"image"){const item=pending;pending=undefined;return item?.identity===identity&&item.kind===kind?item.text:"";}
