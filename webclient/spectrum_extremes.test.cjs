// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A record of peak detect holds each interval's extremes and no samples: the page
// draws no spectrum of it and says why, and draws one of the same record's samples.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_fft.js', 'utf8');
// TRLC-LINKS: REQ-DSO-070
const pick = (name) => { const i = src.indexOf('function ' + name + '('); assert.ok(i >= 0, name); return src.slice(i, src.indexOf('\n}\n', i) + 3); };
// TRLC-LINKS: REQ-DSO-070
const line = (name) => src.split('\n').find((l) => l.startsWith('function ' + name + '('));
const N = 4096, codes = Array.from({ length: N }, (_, i) => 128 + 50 * Math.sin(i / 7));
// TRLC-LINKS: REQ-DSO-070
const c = Object.assign({ specMemo: { 1: {} }, frozen: false, fftRaw: null, frame: null, st: null, fftWin: 0, FFT_MAX: 8192, view: { mode: "FFT" },
  // TRLC-LINKS: REQ-DSO-070
  chanNums: () => [1],
  // TRLC-LINKS: REQ-DSO-070
  capturedPart: (f, ch) => f['c' + ch],
  // TRLC-LINKS: REQ-DSO-070
  frameDtS: (f) => f.sample_s }, require('./peaks.js'));
vm.createContext(c);
vm.runInContext(fs.readFileSync('binframe.js', 'utf8'), c);
vm.runInContext(['fftUseRaw', 'fftNoSamples', 'fftBandHz', 'fftDroopHz'].map(line).join('\n') + '\n' +
  ['peakSrcCh', 'peakNyq', 'gapFill', 'fftNoneWhy', 'spectrumFor'].map(pick).join(''), c);
// TRLC-LINKS: REQ-DSO-070
const rec = (over) => Object.assign({ c1: codes.slice(), sample_s: 1e-6 }, over);
c.st = { running: true, acq_mode: 0 };
c.fftRaw = rec();
assert.ok(c.spectrumFor(1), 'samples have a spectrum');
assert.equal(c.fftNoneWhy(), "");
c.fftRaw = null; c.frame = rec(); // the picture's own samples, before a record of its own came
assert.ok(c.spectrumFor(1), 'the picture has one too');
assert.ok(Math.abs(c.peakNyq() - 5e5) < 1, 'its axis ends at half the sample rate');
c.frame = rec({ peak_detect: true });
assert.equal(c.spectrumFor(1), null, 'its extremes have none');
c.frame = null;
c.fftRaw = rec({ peak_detect: true });
assert.equal(c.spectrumFor(1), null, 'extremes have none');
assert.equal(c.fftNoneWhy(), "", 'the live picture before the first samples is no reason');
c.st = { running: true, acq_mode: 3 };
assert.match(c.fftNoneWhy(), /peak detect records extremes/);
c.st = { running: true, acq_mode: 3, peak_why: "not here" };
assert.equal(c.fftNoneWhy(), "", 'peak detect not in effect');
c.st = { running: false, acq_mode: 0 };
assert.match(c.fftNoneWhy(), /holds extremes/);
console.log('ALL PASS');
