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
 shellSpan:()=>'',
 // TRLC-LINKS: REQ-DSO-304
 shellZoom:()=>1,
 // TRLC-LINKS: REQ-DSO-304
 shellFrameNo(){},
 // TRLC-LINKS: REQ-DSO-304
 shellWarn:()=>''};
vm.createContext(c);
vm.runInContext(line('app_core.js','trigNoisy')+whole('app_shell.js','shellTicker'),c);
// TRLC-LINKS: REQ-DSO-304
const note=(st)=>{c.st=st;c.shellTicker({prev:true});return el('tkNote').textContent;};
const waits='Waiting · previous frame',edge="Trigger level at the signal's edge: move it";
assert.equal(note({norm:true,noise_triggers:0}),waits);
assert.equal(note({norm:true,noise_triggers:1}),edge,'every trigger dropped');
assert.equal(note({norm:true,noise_triggers:1,trig_type:1}),waits,'a pulse trigger is not checked');
assert.equal(note({norm:true,noise_triggers:1,serial_mode:1}),waits,'nor a serial one');
assert.equal(note({single:true,noise_triggers:0}),'Armed · previous frame');
// captures that do not come: neither the state nor the note reads as live
// TRLC-LINKS: REQ-DSO-304
c.trigWaits=()=>false;
vm.runInContext(whole('app_shell.js','acqState')+whole('app_shell.js','shellWarn'),c);
c.st={running:true,norm:true,notice:'No new captures',capture_fault:true};c.frame={trigd:true};
assert.equal(c.acqState().t,'No captures');
assert.equal(c.shellWarn(),'No new captures');
c.st={running:true,notice:'The scope restarted'};
assert.equal(c.acqState().t,'Running · triggered');
assert.equal(c.shellWarn(),'The scope restarted');
console.log('ALL PASS');
