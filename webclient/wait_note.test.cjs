// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// NORMAL with an old picture says so in the ticker's note, and why where the
// scope drops its edge triggers as noise: the level only touches the signal.
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const nodes={};
// TRLC-LINKS: REQ-DSO-304
const el=(id)=>nodes[id]??={textContent:'',className:'',hidden:false};
// TRLC-LINKS: REQ-DSO-304
const line=(file,name)=>fs.readFileSync(file,'utf8').split('\n').find((l)=>l.startsWith('function '+name+'('))||'';
// TRLC-LINKS: REQ-DSO-304
const whole=(file,name)=>{const src=fs.readFileSync(file,'utf8'),at=src.indexOf('function '+name+'('),end=src.indexOf('\n}\n',at);assert(at>=0,name);return src.slice(at,end+3);};
const c={st:null,view:{mode:'YT'},VIEW_NAMES:{},shell:{},frozen:false,frame:null,autosetBusy:false,performance,$:el,
 // TRLC-LINKS: REQ-DSO-304
 shellText(n,t){n.textContent=t;},
 // TRLC-LINKS: REQ-DSO-304
 shellHold(){},
 // TRLC-LINKS: REQ-DSO-304
 shellRate:()=>'',
 // TRLC-LINKS: REQ-DSO-304
 shellSpan:()=>'',
 // TRLC-LINKS: REQ-DSO-304
 shellZoom:()=>1,
 // TRLC-LINKS: REQ-DSO-304
 shellFrameNo(){},
 // TRLC-LINKS: REQ-DSO-304
 shellWarn:()=>''};
vm.createContext(c);
vm.runInContext(whole('app_shell.js','shellTicker'),c);
// TRLC-LINKS: REQ-DSO-304
const note=(st)=>{c.st=st;c.shellTicker({prev:true});return el('tkNote').textContent;};
const waits='Waiting · previous frame',edge="Trigger level at the signal's edge: move it";
assert.equal(note({norm:true,noise_triggers:1}),waits,'dropped a moment ago, or none come any more');
assert.equal(note({running:true,norm:true,trig_rejected:true}),edge,'every trigger dropped');
assert.equal(note({norm:true,running:true,single:true,trig_rejected:true}),edge,'a single shot armed says it too');
c.shellTicker({prev:false});
assert.equal(el('tkNote').textContent,edge,'also while pictures come in between');
assert.equal(note({norm:true,trig_rejected:true}),waits,'stopped: nothing is dropped any more');
assert.equal(note({single:true}),'Armed · previous frame');
// captures that do not come: neither the state nor the note reads as live
// TRLC-LINKS: REQ-DSO-304
c.trigWaits=()=>false;
vm.runInContext(whole('app_shell.js','acqState')+whole('app_shell.js','shellWarn'),c);
c.st={running:true,norm:true,notice:'No new captures',capture_fault:true};c.frame={trigd:true};
assert.equal(c.acqState().t,'No captures');
c.scopeText=String;
assert.equal(c.shellWarn(),'No new captures');
c.st={running:true,notice:'The scope restarted'};
assert.equal(c.acqState().t,'Running · triggered');
assert.equal(c.shellWarn(),'The scope restarted');
console.log('ALL PASS');
