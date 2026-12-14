import { describe,it,expect,vi } from 'vitest';
import { useWorkspaceMutation } from './useWorkspaceContext';
import { takeDraft,transferDraft } from './draftTransfer';
describe('workspace mutation boundaries',()=>{
 it('reuses the same key for an uncertain result and changes it for changed input',async()=>{const m=useWorkspaceMutation(),keys:string[]=[];const fail=async(key:string)=>{keys.push(key);throw new Error('connection lost');};await m.run(['owner','body'],fail);await m.run(['owner','body'],fail);await m.run(['owner','new body'],fail);expect(keys[0]).toBe(keys[1]);expect(keys[2]).not.toBe(keys[0]);});
 it('does not expose a previous identity’s late result or error',async()=>{const m=useWorkspaceMutation();let complete!:(value:string)=>void;const request=m.run('owner A',()=>new Promise<string>(resolve=>complete=resolve));m.reset();complete('private A');expect(await request).toBeUndefined();expect(m.error.value).toBe('');const good=vi.fn().mockResolvedValue('B');expect(await m.run('owner B',good)).toBe('B');});
 it('does not allow overlapping writes',async()=>{const m=useWorkspaceMutation();let done!:()=>void;const request=m.run('one',()=>new Promise<void>(r=>done=r));const second=vi.fn();await m.run('two',second);expect(second).not.toHaveBeenCalled();done();await request;});
 it('hands off a prompt once only to the intended identity and destination',()=>{transferDraft('A','image','private prompt');expect(takeDraft('B','image')).toBe('');expect(takeDraft('A','image')).toBe('');transferDraft('A','assistant','another prompt');expect(takeDraft('A','assistant')).toBe('another prompt');expect(takeDraft('A','assistant')).toBe('');});
});
