// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const els={precisionFit:{},precisionFitResult:{},precisionChannel:{value:'0'},precisionModel:{value:'sine'},precisionFitCanvas:{
  // TRLC-LINKS: REQ-DSO-205
  getContext:()=>({
    // TRLC-LINKS: REQ-DSO-205
    fillRect(){},
    // TRLC-LINKS: REQ-DSO-205
    beginPath(){},
    // TRLC-LINKS: REQ-DSO-205
    lineTo(){},
    // TRLC-LINKS: REQ-DSO-205
    moveTo(){},
    // TRLC-LINKS: REQ-DSO-205
    stroke(){},
    // TRLC-LINKS: REQ-DSO-205
    fillText(){}}),
  width:700,height:200}};
const c={document:{
  // TRLC-LINKS: REQ-DSO-205
  getElementById:id=>els[id]},frame:{seq:1,c1:Array.from({length:200},(_,i)=>128+30*Math.sin(i*2*Math.PI/20)),m1:{freq:50},sample_s:.001,cols:200,col_span_s:.2,vpc1:.04},view:{c1:true,win:{a:0,b:1}},st:{vdiv1:1,probe1:1,running:true},
  // TRLC-LINKS: REQ-DSO-205
  eng:(v,u)=>v.toFixed(4)+u,
  // the page's colours (app_skin.js)
  // TRLC-LINKS: REQ-DSO-323
  ink:(t,night)=>night||'#000000'};
c.frameLen = require('./decode.js').frameLen; vm.createContext(c);vm.runInContext(fs.readFileSync('ask.js', 'utf8'), c);vm.runInContext(fs.readFileSync('caps.js','utf8'),c);vm.runInContext(fs.readFileSync('app_precision.js','utf8'),c);
(async()=>{
await els.precisionFit.onclick();const before=els.precisionFitResult.textContent;assert.match(before,/2\.4000V pp/);
c.st.vdiv1=.5;await els.precisionFit.onclick();assert.equal(els.precisionFitResult.textContent,before,'stopped display settings cannot rescale capture volts');

// A display of min/max pairs (a screen of more samples than the page's columns, live or stopped): the fit
// takes a capture of samples through the raw feed and fits the whole visible window, averaged to at most
// 4096 points (a stopped record arrives as min/max pairs too).
const raw={seq:7,c1:Array.from({length:100000},(_,i)=>128+30*Math.sin(2*Math.PI*i*2e-9*50000)),sample_s:2e-9,vpc1:.04};
let asked=0;
// TRLC-LINKS: REQ-DSO-205
c.fetch=async(url)=>{asked++;assert.match(url,/raw=1&lease=raw/);return {ok:true,
  // TRLC-LINKS: REQ-DSO-205
  arrayBuffer:async()=>null};};
// TRLC-LINKS: REQ-DSO-205
c.decodeFrameReply=()=>raw;
c.frame.m1.freq=50000;
for(const flag of ['peak_detect','is_env']){
  c.frame[flag]=true;await els.precisionFit.onclick();
  assert.match(els.precisionFitResult.textContent,/sine fit, CH1, capture 7: 50000\.\d+Hz, 2\.4000V pp/,'a capture of samples, fitted: '+els.precisionFitResult.textContent.slice(0,90));
  assert.match(els.precisionFitResult.textContent,/The visible 100000 samples, averaged to 4000 points/);
  delete c.frame[flag];
}
assert.equal(asked,2,'one raw capture asked each time');
// the capture taken has another V/div than the frame shown: its own volts; and
// the last Fit pressed answers, whichever capture comes first
{
  c.frame.peak_detect=true;raw.vpc1=.08;
  await els.precisionFit.onclick();
  assert.match(els.precisionFitResult.textContent,/, 4\.8000V pp/,'the capture\'s volts per code: '+els.precisionFitResult.textContent.slice(0,90));
  const late=[],now=c.precisionSampledFrame;
  // TRLC-LINKS: REQ-DSO-205
  c.precisionSampledFrame=()=>new Promise((ok)=>late.push(ok));
  const a=els.precisionFit.onclick(),b=els.precisionFit.onclick();
  late[1]({...raw,seq:9});await b;late[0]({...raw,seq:8});await a;
  assert.match(els.precisionFitResult.textContent,/capture 9/,'the last pressed: '+els.precisionFitResult.textContent.slice(0,90));
  c.precisionSampledFrame=now;raw.vpc1=.04;delete c.frame.peak_detect;
  const was=c.frame.c1;c.frame.c1=was.map(()=>128);
  await els.precisionFit.onclick();
  assert.match(els.precisionFitResult.textContent,/CH1 is flat/);
  c.frame.c1=was;
}
// stopped, no capture of samples comes: the advice names what works
// TRLC-LINKS: REQ-DSO-205
c.frame.peak_detect=true;c.st.running=false;c.decodeFrameReply=()=>({unchanged:true});
await els.precisionFit.onclick();
assert.match(els.precisionFitResult.textContent,/min\/max envelopes cannot be fitted and no capture of samples came. Run, or a faster time\/div/);
delete c.frame.peak_detect;c.st.running=true;

// the window: [a, b] of the record, block-averaged, clipping judged on the samples
const w=c.precisionWindow(Array.from({length:100000},()=>100),.25,.75,2e-9,4096);
assert.equal(w.samples,50000);assert.equal(w.y.length,3846);assert.ok(Math.abs(w.dt-26e-9)<1e-15);
assert.throws(()=>c.precisionWindow([100,255,100],0,1,1,4096),/unclipped/);
// cut where the converter ends: 6 and 253 of an 8-bit one, a frame's rail else
for(const at of [6,253])assert.throws(()=>c.precisionWindow([100,at,100],0,1,1,4096),/unclipped/,'a record cut at '+at);
assert.throws(()=>c.precisionWindow([100,248,100],0,1,1,4096,[8,248]),/unclipped/);
// 20 MHz of 2 V peak to peak, 25000 samples at 500 MS/s, seven to a point: 2 V,
// not the 1.75 V left of their means; a triangle and the periodic model too
{
  const x=20e6*2e-9, sig=Array.from({length:25000},(_,i)=>128+25*Math.sin(2*Math.PI*x*i));
  const w=c.precisionWindow(sig,0,1,2e-9,4096);
  assert.equal(w.k,7);
  // TRLC-LINKS: REQ-DSO-205
  const pp=f=>2*Math.abs(f.amplitude)*.04;
  assert.ok(Math.abs(pp(c.precisionFitSignal(w.y,w.dt,20e6,"sine",w.k))-2)<.002);
  assert.ok(Math.abs(pp(c.precisionPeriodicFit(w.y,w.dt,20e6,w.k))-2)<.002);
  assert.ok(Math.abs(pp(c.precisionFitSignal(w.y,w.dt,20e6,"sine"))-1.75)<.01,'what the means alone give');
  const tri=Array.from({length:25000},(_,i)=>{const u=x*i-Math.floor(x*i);return 128+25*(1-4*Math.abs(u-.5));});
  const v=c.precisionWindow(tri,0,1,2e-9,4096);
  assert.ok(Math.abs(pp(c.precisionFitSignal(v.y,v.dt,20e6,"triangle",v.k))-2)<.01);
}
console.log('ALL PASS');
})().catch((e)=>{console.error(e);process.exit(1);});
