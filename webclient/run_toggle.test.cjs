// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync('app_controls.js', 'utf8');
const code = source.slice(source.indexOf('let runAsked'), source.indexOf('$("single").onclick'));
(async () => {
  const button = {};
  let running = false;
  const context = {
    // TRLC-LINKS: REQ-DSO-204
    $: () => button, autosetBusy: false,
    // TRLC-LINKS: REQ-DSO-204
    st: {running:true, single:true}, applyStatus() {},
    // TRLC-LINKS: REQ-DSO-204
    send: async (control, value) => {
      if (control === 'runtoggle') running = !running;
      else if (control === 'run') running = !!value;
      else throw Error(control);
      return {ok:true, applied:Number(running)};
    }
  };
  vm.createContext(context);vm.runInContext(code, context);
  await button.onclick();
  assert.equal(running,true,'stale running status must not stop a completed single');
  assert.equal(context.st.single,false);
  await button.onclick();
  assert.equal(running,false,'a second click stops continuous acquisition');
  // pressed again before the scope answers: still one toggle
  await Promise.all([button.onclick(), button.onclick(), button.onclick()]);
  assert.equal(running,true,'presses while one is pending send nothing more');
  console.log('ALL PASS');
})().catch(e=>{console.error(e);process.exit(1);});
// The button stops the scope's bus stream too, for which the captures are stopped.
{
  const from = source.indexOf('function runStops'), c = {};
  vm.createContext(c); vm.runInContext(source.slice(from, source.indexOf('\n', from)) + ';this.f = runStops;', c);
  for (const [s, want] of [[{running:true}, true], [{running:false}, false], [{running:false, stream:{state:'STREAM'}}, true],
    [{running:false, stream:{state:'START'}}, true], [{running:false, stream:{state:'STOPPED'}}, false]]) assert.equal(c.f(s), want, JSON.stringify(s));
}
