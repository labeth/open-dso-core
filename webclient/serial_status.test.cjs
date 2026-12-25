const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync('app_serialtrig.js', 'utf8');
const status = source.slice(source.indexOf('function stStatus('), source.indexOf('// called by the decode panel'));
const el = {textContent: ''};
const c = {
  // TRLC-LINKS: REQ-DSO-206
  $: () => el,
  // TRLC-LINKS: REQ-DSO-206
  stProtoNum: () => 1,
  // TRLC-LINKS: REQ-DSO-206
  stParams: () => ({}),
  stConfigError: '',
  stStatusHeld: 0,
  // TRLC-LINKS: REQ-DSO-206
  stArmed: () => true,
  // TRLC-LINKS: REQ-DSO-206
  stBandInactive: () => false};
vm.createContext(c); vm.runInContext(status, c);
for (const [backend, label] of [['hardware-uart','hardware UART'],['hardware-i2c','hardware I²C'],['hardware-spi','hardware SPI'],['hardware-can-sequence','hardware CAN sequence'],['hardware-mil1553-sequence','hardware MIL-1553 sequence'],['hardware-usbls','hardware USB'],['','waiting for the scope']]) {
  c.st = {serial_backend: backend, serial_matches: 7}; c.stStatus();
  assert.equal(el.textContent, `armed · ${label} · 7 matches`);
}
// The FPGA decides a serial trigger: one it cannot take yet says why, never "software matching".
c.st = {serial_backend: 'none: measuring the UART bit rate', serial_matches: 0}; c.stStatus();
assert.equal(el.textContent, 'armed · no hardware trigger yet: measuring the UART bit rate');
console.log('ALL PASS');

// TRLC-LINKS: REQ-DSO-206
const paramsContext = {dcfg:{proto:'spi',clk:1,data:2,bits:8,msb:true,auto:false}, $: id=>({value: {stAddr:'',stBytes:'55 AA',stRW:'2',decThr:'128',dsClock:'10.4'}[id]})};
vm.createContext(paramsContext);
vm.runInContext(source.slice(0,source.indexOf('let stLastSig')),paramsContext);
// the clock rate and the data delay are the scope's, never the page's field
assert.equal(paramsContext.stParams().spiClockHz,0);
assert.equal(paramsContext.stParams({spiClockHz:104000000,spiDelayNs:7.5}).spiClockHz,104000000);
assert.equal(paramsContext.stParams({spiClockHz:104000000,spiDelayNs:7.5}).spiDelayNs,7.5);
assert.equal(paramsContext.stParams().chA,0);
assert.equal(paramsContext.stParams().chB,1);
Object.assign(paramsContext.dcfg,{clk:3,data:4});
assert.equal(paramsContext.stParams().chA+','+paramsContext.stParams().chB,'2,3','C3 and C4 of a four-channel scope');

// A pre-arm poll must not erase pending state; Decode Off cancels an in-flight arm.
(async () => {
  const els = {};
  for (const id of ['stArm','stStats','stAddr','stRW','stBytes','dsClock','decThr']) {
    const classes = new Set();
    els[id] = {value:'',textContent:'',classList:{
      // TRLC-LINKS: REQ-DSO-206
      contains:k=>classes.has(k),
      // TRLC-LINKS: REQ-DSO-206
      add:k=>classes.add(k),
      // TRLC-LINKS: REQ-DSO-206
      remove:k=>classes.delete(k),
      // TRLC-LINKS: REQ-DSO-206
      toggle(k,on){if(on)classes.add(k);else classes.delete(k);}}};
  }
  els.stRW.value='2';
  const sent=[];let tick,release;
  // TRLC-LINKS: REQ-DSO-206
  const c={
    // TRLC-LINKS: REQ-DSO-206
    scopeSweeps:()=>false,
    // TRLC-LINKS: REQ-DSO-206
    $:id=>els[id],dcfg:{proto:'uart',bits:8,baud:115200,auto:true},st:{serial_mode:0},statusAsked:0,STATUS_WAIT_MS:1,WRITE_WAIT_MS:1,
    // TRLC-LINKS: REQ-DSO-206
    within:()=>({}),document:{activeElement:null},
    // TRLC-LINKS: REQ-DSO-206
    send:async(control,value)=>{sent.push([control,value]);return {ok:true};},
    // TRLC-LINKS: REQ-DSO-206
    fetch:async()=>({ok:true,
      // TRLC-LINKS: REQ-DSO-206
      json:async()=>({ok:true})}),
    // TRLC-LINKS: REQ-DSO-206
    setInterval:f=>tick=f};
  vm.createContext(c);vm.runInContext(source,c);
  await els.stArm.onclick();tick();
  assert.ok(els.stArm.classList.contains('on'),'old status must not erase pending arm');
  c.dcfg.proto='off';c.stOnDecodeChange();
  assert.deepEqual(sent.at(-1),['serialmode',0],'Decode Off must disarm before status catches up');
  c.st.serial_mode=1;tick();assert.ok(!els.stArm.classList.contains('on'));
  c.st.serial_mode=0;tick();
  c.dcfg.proto='uart';
  // TRLC-LINKS: REQ-DSO-206
  c.fetch=()=>new Promise(r=>{
    // TRLC-LINKS: REQ-DSO-206
    release=()=>r({ok:true,
      // TRLC-LINKS: REQ-DSO-206
      json:async()=>({ok:true})});
  });
  const arming=els.stArm.onclick();for(let i=0;i<50&&!release;i++)await new Promise(r=>setTimeout(r,5));c.dcfg.proto='off';c.stOnDecodeChange();release();await arming;
  assert.deepEqual(sent.at(-1),['serialmode',0],'an in-flight config must not rearm after Decode Off');

  // An arm that gets no answer, cancelled meanwhile: the disarm follows, and the
  // arm that reaches the scope after it is taken back once; a different match
  // armed there is not.
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
  const scope={params:{}};let answer;
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
  const reply=async()=>({ok:true,params:scope.params});
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
  c.fetch=async(url,o)=>{if(o&&o.method==='POST')scope.params=JSON.parse(o.body);return {ok:true,json:reply};};
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
  c.send=(control,value)=>{sent.push([control,value]);return value?new Promise(r=>{answer=r;}):(c.st.serial_mode=0,Promise.resolve({ok:true}));};
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
  const settle=()=>new Promise(r=>setTimeout(r,5));
  for (const other of [false,true]) {
    c.dcfg.proto='uart';c.st.serial_mode=0;sent.length=0;els.stBytes.value='55';els.stBytes.onchange();
    const arm=els.stArm.onclick();
    for(let i=0;i<50&&!sent.length;i++)await settle();
    assert.deepEqual(sent,[['serialmode',1]]);
    els.stArm.onclick();
    answer({ok:false}); // nothing came: the request's time ran out
    await arm;
    assert.deepEqual(sent,[['serialmode',1],['serialmode',0]],'the cancel is sent though the arm got no answer');
    assert.ok(!els.stArm.classList.contains('on'));
    if(other)scope.params={...scope.params,bytes:[0x66]};
    c.st.serial_mode=1;c.statusAsked=Date.now()+5000;tick();await settle();tick();await settle();
    assert.equal(sent.length,other?2:3,other?'a trigger armed elsewhere stays':'the late arm is taken back');
    assert.equal(els.stArm.classList.contains('on'),other,'the page shows what the scope has');
    c.st.serial_mode=0;tick();await settle();c.st.serial_mode=1;tick();await settle();
    assert.equal(sent.length,other?2:3,'once: the cancel is not sent again');
    c.st.serial_mode=0;tick();await settle();
  }
  console.log('serial mode race PASS');
})().catch(e=>{console.error(e);process.exit(1)});
