// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Run by TestMathCalibrationJS (math_calibration_node_test.go).
const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const text=fs.readFileSync('app_draw.js','utf8');
const code=text.slice(text.indexOf('function mathParse('),text.indexOf('function drawRefTrace'));
const c={frame:{c1:[103,153],c2:[103,128],vpc1:.04,vpc2:.08,off1_v:-1,off2_v:-2},st:{},mathMemo:{},fftCh:{},mathFn:''};
c.frameLen = require('./decode.js').frameLen; vm.createContext(c);vm.runInContext(fs.readFileSync('caps.js','utf8'),c); vm.runInContext(fs.readFileSync('binframe.js', 'utf8'), c);vm.runInContext('var frozen=false;'+/function chanDisp[^]*?function chanInv[^\n]*\n/.exec(fs.readFileSync('app_draw.js','utf8'))[0]+code,c);
for(const [mode,want] of [['c1+c2',[128,228]],['c1-c2',[128,128]],['c2-c1',[128,128]],['c1*c2',[128,140.5]]]){
 c.mathFn=mode;assert.deepEqual(Array.from(c.computeMath()),want,mode);
}
c.mathFn='c1-c2';c.frame={c1:[153],c2:[153],vpc1:.08,vpc2:.08};c.st={zoom1:2};
assert.deepEqual(Array.from(c.computeMath()),[128],'equal tip volts despite zoom/probe');
c.frame={...c.frame,off1_v:1};assert.deepEqual(Array.from(c.computeMath()),[103],'scale/offset change invalidates cached result');
c.st.zoom1=1;assert.deepEqual(Array.from(c.computeMath()),[115.5],'stopped zoom change invalidates cached result');
c.frame={c1:[128,140],c2:[128],vpc1:.04,vpc2:.04};
assert.deepEqual(Array.from(c.computeMath()),[128,-1],'missing samples remain gaps');
// four channels of 12-bit codes in the display domain (Float32, fractional
// units): any pair, C3's V/div the scale of C3 − C4
c.st={};
c.frame={c1:[128,128],c2:[128,128],c3:Float32Array.from([128.5,153.25]),c4:Float32Array.from([128,128]),vpc1:.04,vpc2:.04,vpc3:.02,vpc4:.04,off3_v:0,off4_v:0.5};
c.mathFn='c3-c4';assert.deepEqual(Array.from(c.computeMath()).map((v)=>+v.toFixed(4)),[153.5,178.25],'C3 − C4 in volts at C3\'s scale');
c.mathFn='c4-c3';assert.deepEqual(Array.from(c.computeMath()).map((v)=>+v.toFixed(4)),[102.5,77.75],'C4 − C3 at C3\'s scale');
c.mathFn='c3*c4';assert.equal(c.computeMath().length,2,'a product of C3 and C4');
c.mathFn='c4-c5';assert.equal(c.computeMath(),null,'a channel the frame does not carry: no trace');
c.mathFn='res3';c.fftCh={3:{sel:[]}};assert.equal(c.computeMath(),null,'C3 less no picked peaks: no trace');
assert.equal(JSON.stringify(c.mathParse('c2-c11')),'{"op":"-","a":2,"b":11}');assert.equal(c.mathParse('off'),null);
// math is of the volts shown: C1 inverted, the sum is C2 - C1 of the record, also
// on a held one; a residual and a picked tone are drawn over their channel's
// trace, turned over with it
c.frame={c1:[103,153,140],c2:[103,128,150],vpc1:.04,vpc2:.04,off1_v:.2,off2_v:0};
// TRLC-LINKS: REQ-DSO-203
const at=(fn,inv)=>{c.st={inv1:inv};c.mathFn=fn;return Array.from(c.computeMath()).map((v)=>+v.toFixed(6));};
const sum=at('c1+c2',false);assert.notDeepEqual(at('c1+c2',true),sum,'the invert changes the sum');
assert.deepEqual(at('c1+c2',true),at('c2-c1',false),'C1 inverted: C1 + C2 is C2 - C1');
assert.deepEqual(at('c1*c2',true),at('c1*c2',false).map((v)=>+(256-v).toFixed(6)),'C1 inverted: the product is negated');
const drawn=[];
Object.assign(c,{MATHCOL:'math',
 // TRLC-LINKS: REQ-DSO-203
 $:()=>null,
 // TRLC-LINKS: REQ-DSO-203
 drawTrace:(g,v,col,zoom,inv)=>drawn.push([col,!!inv]),
});
c.mathMemo={};c.fftCh={1:{sel:[1],selIdx:new Set([0]),peaks:[{freq:1}]}};
// TRLC-LINKS: REQ-DSO-203
c.componentMemo=()=>[128,128,128];
// TRLC-LINKS: REQ-DSO-203
c.frameSpanS=()=>1;
const fft=fs.readFileSync('app_fft.js','utf8');
Object.assign(c,{view:{mode:'YT'},dpr:1,CW:1,COMPCOLS:{1:['tone']},chanName:String,eng:String,
 // TRLC-LINKS: REQ-DSO-203
 chanNums:()=>[1],
 // TRLC-LINKS: REQ-DSO-203
 computePeaksCh(){},
 // TRLC-LINKS: REQ-DSO-203
 updateFFTListCh(){},
 // TRLC-LINKS: REQ-DSO-203
 peakSrcCh:()=>c.frame.c1,
 // TRLC-LINKS: REQ-DSO-203
 peakSpanS:()=>1,
});
vm.runInContext(fft.slice(fft.indexOf('function drawYTPeaks('),fft.indexOf('// peakVolts:')),c);
const pen={
 // TRLC-LINKS: REQ-DSO-203
 save(){},
 // TRLC-LINKS: REQ-DSO-203
 restore(){},
 // TRLC-LINKS: REQ-DSO-203
 fillText(){},
};
for(const inv of [false,true]){
 c.st={inv1:inv};c.mathFn='res1';drawn.length=0;c.drawMath({});c.drawYTPeaks(pen);
 assert.deepEqual(drawn,[['math',inv],['tone',inv]],'residual and tone, inverted: '+inv);
}
// a live picture's extremes that do not follow the signals (the scope says which
// do) give no trace, and the label says why; ones that follow them do
c.st={};c.mathFn='c1-c2';c.mathMemo={};
c.frame={c1:[48,208,48,208],c2:[48,208,48,208],vpc1:.04,vpc2:.04,peak_detect:true,m1:{pairs_follow:true},m2:{}};
assert.equal(c.computeMath(),null,'extremes of C2 that do not follow it: no trace');
c.frame={...c.frame,m2:{pairs_follow:true}};assert.equal(c.computeMath().length,4,'both follow: a trace');
c.frame={...c.frame,m2:{},peak_detect:false};assert.equal(c.computeMath().length,4,'samples: a trace');
console.log('ALL PASS');
