// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_gl.js — a small 2D renderer built on native WebGL. Every graphics box in
// the UI (the scope, the navigator, the eye/spectrogram/bode cards) is a WebGL
// canvas — no 2D canvas anywhere, so there is exactly ONE viewport and ONE
// coordinate system per box (no 2D↔GL alignment drift). The side panel stays
// HTML. Shares app.js globals.
//
// Design: EVERYTHING is a triangle. Filled rects are 2 tris; lines are quads
// (which also gives real, sub-pixel line widths that gl.LINES can't); text is
// textured quads sampling a glyph atlas; images (eye/waterfall heatmaps) sample
// their own RGBA texture. One shader: solids/text take their colour from the
// vertex and their coverage (alpha) from the atlas; images take their colour
// from the texture. A per-vertex `mode` flag selects between the two, so solids,
// text and images all batch together and flush only when the texture or scissor
// changes — preserving paint order (painter's algorithm) exactly like 2D canvas.
"use strict";

// ---- glyph atlas: baked ONCE into a texture (invisible offscreen raster; not a
// rendering surface, so no alignment concerns). Monospace so layout is trivial.
const GL_GLYPH_W = 8, GL_GLYPH_H = 14, GL_FIRST = 32, GL_LAST = 126;
// The few non-ASCII glyphs the readouts use (µs, ranges, Δ, degrees…), after ASCII.
const GL_EXTRA = "µ–—−Δ°±×÷·≤≥≈²▸◂▼◆…√";
let glAtlas = null; // { canvas-derived pixels, texW, texH, cols }
let glAtlasBig = null; // the same glyphs at GL_BIG times, for large text

// GL_SLOT0 is the first glyph's slot: slot 0 is the solid white block, slot 1
// blank, so text scaled off its 14 px never samples the block into a space
// (a bar where a space is).
const GL_SLOT0 = 2;

// GL_BIG is the big atlas's scale: text taller than twice a glyph (large
// readouts) is drawn from glyphs rasterised this much larger, not magnified.
const GL_BIG = 4;

// glBuildAtlas bakes the glyphs once at scale (1, or GL_BIG for big text).
// TRLC-LINKS: REQ-DSO-071
function glBuildAtlas(scale) {
  scale = scale || 1;
  if (scale === 1 && glAtlas) return glAtlas;
  if (scale !== 1 && glAtlasBig) return glAtlasBig;
  const nAscii = GL_LAST - GL_FIRST + 1, n = nAscii + GL_EXTRA.length;
  const cols = 16, rows = Math.ceil((n + GL_SLOT0) / cols); // the white block and a blank before the glyphs
  const cw = GL_GLYPH_W * scale, ch = GL_GLYPH_H * scale;
  const texW = cols * cw, texH = rows * ch;
  const oc = document.createElement("canvas");
  oc.width = texW; oc.height = texH;
  const g = oc.getContext("2d");
  g.clearRect(0, 0, texW, texH);
  // slot 0 = a solid white block (solids/lines sample its centre)
  g.fillStyle = "#fff"; g.fillRect(0, 0, cw, ch);
  g.font = (ch - 3 * scale) + "px monospace";
  g.textBaseline = "middle"; g.textAlign = "center";
  g.fillStyle = "#fff";
  for (let i = 0; i < n; i++) {
    const s = i + GL_SLOT0; // glyph slots start after the white block and a blank
    const cx = (s % cols) * cw, cy = Math.floor(s / cols) * ch;
    g.fillText(i < nAscii ? String.fromCharCode(GL_FIRST + i) : GL_EXTRA[i - nAscii], cx + cw / 2, cy + ch / 2 + 0.5 * scale);
  }
  const px = g.getImageData(0, 0, texW, texH).data; // RGBA; solids/text use the alpha
  // white-texel UV (centre of slot 0)
  const whiteU = (cw * 0.5) / texW, whiteV = (ch * 0.5) / texH;
  const a = { px, texW, texH, cols, cw, ch, whiteU, whiteV, first: GL_FIRST, nAscii };
  if (scale === 1) glAtlas = a; else glAtlasBig = a;
  return a;
}

// glSlot is a character's atlas slot ('?' for one the atlas lacks).
// TRLC-LINKS: REQ-DSO-071
function glSlot(atlas, cc) {
  if (cc >= atlas.first && cc <= GL_LAST) return cc - atlas.first + GL_SLOT0;
  const k = GL_EXTRA.indexOf(String.fromCharCode(cc));
  return k >= 0 ? atlas.nAscii + GL_SLOT0 + k : 63 - atlas.first + GL_SLOT0;
}

// GL_QUADS is how many quads one indexed draw reaches with 16-bit indices.
const GL_QUADS = 16384;
let glQuadIdx = null;
// glQuadIndex is the index list that draws GL_QUADS quads as two triangles
// each, made once.
// TRLC-LINKS: REQ-DSO-071
function glQuadIndex() {
  if (glQuadIdx) return glQuadIdx;
  const a = glQuadIdx = new Uint16Array(6 * GL_QUADS);
  for (let q = 0, i = 0, v = 0; q < GL_QUADS; q++, i += 6, v += 4) { a[i] = a[i + 3] = v; a[i + 1] = v + 1; a[i + 2] = a[i + 4] = v + 2; a[i + 5] = v + 3; }
  return a;
}

// ---- a renderer bound to one canvas -----------------------------------------
// TRLC-LINKS: REQ-DSO-071
function glRenderer(canvas) {
  let gl;
  try {
    gl = canvas.getContext("webgl", { antialias: true, premultipliedAlpha: false, depth: false, alpha: false });
  } catch (e) { return null; }
  if (!gl) return null;

  const vs =
    "attribute vec2 aPos; attribute vec2 aUV; attribute vec4 aCol; attribute float aMode;" +
    "uniform vec2 uRes;" +
    "varying vec2 vUV; varying vec4 vCol; varying float vMode;" +
    "void main(){ vec2 c=(aPos/uRes)*2.0-1.0; gl_Position=vec4(c.x,-c.y,0.0,1.0); vUV=aUV; vCol=aCol; vMode=aMode; }";
  const fs =
    "precision mediump float; uniform sampler2D uTex;" +
    "varying vec2 vUV; varying vec4 vCol; varying float vMode;" +
    // mode 0 (solids/text): colour = vertex, coverage = texture alpha.
    // mode 1 (images):      colour = texture RGB × vertex, alpha = both.
    "void main(){ vec4 t=texture2D(uTex,vUV); vec3 rgb=vCol.rgb*mix(vec3(1.0),t.rgb,vMode); gl_FragColor=vec4(rgb, vCol.a*t.a); }";

  const atlas = glBuildAtlas(), atlasBig = glBuildAtlas(GL_BIG);
  const FLOATS = 9;                 // x,y,u,v,r,g,b,a,mode
  const QUAD = 4 * FLOATS;          // every shape is quads of four vertices, drawn by index as two triangles
  let verts = new Float32Array(1 << 16);
  // The next quad's corners (and texture places), handed to emit() here: ten
  // thousand quads a frame, and numbers passed as arguments are boxed.
  const Q = new Float64Array(8), T = new Float64Array(8);
  let vN = 0;                       // float count
  let curMode = 0;                  // 0 = solid/text, 1 = image (set inside R.image/R.blit)

  // GL resources — held in closure vars so they can be REBUILT after a context
  // loss (initGL re-runs on webglcontextrestored). Everything downstream reads
  // the current values, so a rebuild is transparent to the draw methods.
  let prog, aPos, aUV, aCol, aMode, uRes, buf, idxBuf, atlasTex, atlasBigTex, curTex, blitTex;
  let persistFB = null, persistTex = null, persistW = 0, persistH = 0; // afterglow FBO

  // TRLC-LINKS: REQ-DSO-071
  function initGL() {
    prog = glCompile(gl, vs, fs);
    if (!prog) return false;
    aPos = gl.getAttribLocation(prog, "aPos");
    aUV = gl.getAttribLocation(prog, "aUV");
    aCol = gl.getAttribLocation(prog, "aCol");
    aMode = gl.getAttribLocation(prog, "aMode");
    uRes = gl.getUniformLocation(prog, "uRes");
    buf = gl.createBuffer();
    idxBuf = gl.createBuffer(); // 0 1 2, 0 2 3 for each quad, the same for every draw
    gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, idxBuf);
    gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, glQuadIndex(), gl.STATIC_DRAW);
    // TRLC-LINKS: REQ-DSO-071
    const upload = (a) => {
      const t = gl.createTexture();
      gl.bindTexture(gl.TEXTURE_2D, t);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, a.texW, a.texH, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(a.px));
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
      return t;
    };
    atlasBigTex = upload(atlasBig);
    atlasTex = upload(atlas);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA);
    curTex = atlasTex;
    blitTex = null;                 // dynamic heatmap texture; lazily (re)created
    persistFB = null; persistTex = null; persistW = 0; persistH = 0; // afterglow FBO, lazily (re)created
    return true;
  }
  if (!initGL()) return null;

  const R = {
    gl, w: 0, h: 0,
    lw: 1,                          // line width (device px)
    xf: [1, 0, 0, 1, 0, 0],         // affine 2x3: [a b c d e f]
    stack: [],
    scissor: null,                  // {x,y,w,h} in device px (top-left origin) or null
  };

  // TRLC-LINKS: REQ-DSO-071
  function ensure(floats) {
    if (vN + floats <= verts.length) return;
    // past 16 MB of vertices, draw what is queued instead of growing further
    if (vN && vN + floats > (1 << 22)) { flush(); if (floats <= verts.length) return; }
    let cap = verts.length; while (vN + floats > cap) cap <<= 1;
    const nv = new Float32Array(cap); nv.set(verts.subarray(0, vN)); verts = nv;
  }
  // TRLC-LINKS: REQ-DSO-071
  function tx(x, y) { const m = R.xf; return [m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]]; }
  // emit appends the quad in Q, coloured c, with the texture places in T
  // (tex), or a solid one.
  // TRLC-LINKS: REQ-DSO-071
  function emit(c, tex) {
    ensure(QUAD);
    const m = R.xf, V = verts, r = c[0], g = c[1], b = c[2], a = c[3], wu = atlas.whiteU, wv = atlas.whiteV;
    let n = vN;
    for (let i = 0; i < 8; i += 2) {
      const x = Q[i], y = Q[i + 1];
      V[n] = m[0] * x + m[2] * y + m[4]; V[n + 1] = m[1] * x + m[3] * y + m[5];
      V[n + 2] = tex ? T[i] : wu; V[n + 3] = tex ? T[i + 1] : wv;
      V[n + 4] = r; V[n + 5] = g; V[n + 6] = b; V[n + 7] = a; V[n + 8] = curMode;
      n += FLOATS;
    }
    vN = n;
  }
  // rectQ puts the rectangle (x, y, w, h) in Q.
  // TRLC-LINKS: REQ-DSO-071
  function rectQ(x, y, w, h) { Q[0] = Q[6] = x; Q[1] = Q[3] = y; Q[2] = Q[4] = x + w; Q[5] = Q[7] = y + h; }
  // rectT puts a texture rectangle's corners in T, in rectQ's order.
  // TRLC-LINKS: REQ-DSO-071
  function rectT(u0, v0, u1, v1) { T[0] = T[6] = u0; T[1] = T[3] = v0; T[2] = T[4] = u1; T[5] = T[7] = v1; }
  // TRLC-LINKS: REQ-DSO-071
  function flush() {
    if (vN === 0 || gl.isContextLost()) { vN = 0; return; }
    gl.useProgram(prog);
    gl.uniform2f(uRes, R.w, R.h);
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, verts.subarray(0, vN), gl.DYNAMIC_DRAW);
    gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, idxBuf);
    gl.enableVertexAttribArray(aPos); gl.enableVertexAttribArray(aUV); gl.enableVertexAttribArray(aCol); gl.enableVertexAttribArray(aMode);
    gl.bindTexture(gl.TEXTURE_2D, curTex);
    const stride = FLOATS * 4, quads = vN / QUAD;
    for (let q = 0; q < quads; q += GL_QUADS) { // a 16-bit index reaches GL_QUADS quads: further ones from an offset
      const at = q * QUAD * 4;
      gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, stride, at);
      gl.vertexAttribPointer(aUV, 2, gl.FLOAT, false, stride, at + 8);
      gl.vertexAttribPointer(aCol, 4, gl.FLOAT, false, stride, at + 16);
      gl.vertexAttribPointer(aMode, 1, gl.FLOAT, false, stride, at + 32);
      gl.drawElements(gl.TRIANGLES, 6 * Math.min(GL_QUADS, quads - q), gl.UNSIGNED_SHORT, 0);
    }
    vN = 0;
  }
  // TRLC-LINKS: REQ-DSO-071
  function useTex(t) { if (t !== curTex) { flush(); curTex = t; } }
  // TRLC-LINKS: REQ-DSO-071
  function setScissor(s) {
    flush();
    if (!s) { gl.disable(gl.SCISSOR_TEST); R.scissor = null; return; }
    gl.enable(gl.SCISSOR_TEST);
    gl.scissor(s.x, R.h - (s.y + s.h), s.w, s.h); // GL scissor origin is bottom-left
    R.scissor = s;
  }

  // ---- public API ----
  // The app owns each canvas's backing-store size (scope/nav sized in resize();
  // cards set their own width/height). resize() just syncs the GL viewport.
  // TRLC-LINKS: REQ-DSO-071
  R.resize = function () {
    R.w = canvas.width; R.h = canvas.height;
    if (!gl.isContextLost()) gl.viewport(0, 0, R.w, R.h);
  };
  // TRLC-LINKS: REQ-DSO-071
  R.lost = function () { return gl.isContextLost(); };
  // TRLC-LINKS: REQ-DSO-071
  R.begin = function (bg) {
    R.w = canvas.width; R.h = canvas.height; gl.viewport(0, 0, R.w, R.h);
    R.xf = [1, 0, 0, 1, 0, 0]; R.stack.length = 0; R.lw = 1; setScissor(null);
    const c = bg ? glCol(bg) : [0, 0, 0, 1];
    gl.clearColor(c[0], c[1], c[2], c[3] == null ? 1 : c[3]);
    gl.clear(gl.COLOR_BUFFER_BIT);
    curTex = atlasTex; curMode = 0; vN = 0;
  };
  // TRLC-LINKS: REQ-DSO-071
  R.end = function () { flush(); };
  // TRLC-LINKS: REQ-DSO-071
  R.save = function () { R.stack.push(R.xf.slice()); R.stack.push(R.lw); };
  // TRLC-LINKS: REQ-DSO-071
  R.restore = function () { R.lw = R.stack.pop(); R.xf = R.stack.pop(); };
  // TRLC-LINKS: REQ-DSO-071
  R.translate = function (x, y) { const m = R.xf; m[4] += m[0] * x + m[2] * y; m[5] += m[1] * x + m[3] * y; };
  // TRLC-LINKS: REQ-DSO-071
  R.scale = function (sx, sy) { const m = R.xf; m[0] *= sx; m[1] *= sx; m[2] *= sy; m[3] *= sy; };
  // TRLC-LINKS: REQ-DSO-071
  R.rotate = function (r) { const m = R.xf, s = Math.sin(r), c = Math.cos(r); const a = m[0], b = m[1], cc = m[2], d = m[3]; m[0] = a * c + cc * s; m[1] = b * c + d * s; m[2] = a * -s + cc * c; m[3] = b * -s + d * c; };
  // TRLC-LINKS: REQ-DSO-071
  R.clip = function (x, y, w, h) { setScissor(w > 0 && h > 0 ? { x, y, w, h } : null); };
  // TRLC-LINKS: REQ-DSO-071
  R.unclip = function () { setScissor(null); };

  // TRLC-LINKS: REQ-DSO-071
  R.fillRect = function (x, y, w, h, col) {
    useTex(atlasTex);
    rectQ(x, y, w, h);
    emit(glCol(col), false);
  };
  // TRLC-LINKS: REQ-DSO-071
  R.triangle = function (x0, y0, x1, y1, x2, y2, col) {
    useTex(atlasTex);
    Q[0] = x0; Q[1] = y0; Q[2] = x1; Q[3] = y1; Q[4] = Q[6] = x2; Q[5] = Q[7] = y2; // the quad's second half is empty
    emit(glCol(col), false);
  };
  // a stroked segment as a quad of width R.lw
  // TRLC-LINKS: REQ-DSO-071
  R.line = function (x0, y0, x1, y1, col, wOpt) {
    SEG[0] = x0; SEG[1] = y0; SEG[2] = x1; SEG[3] = y1;
    R.polyline(SEG, 0, 4, col, wOpt);
  };
  const SEG = new Float64Array(4);
  // polyline strokes the points pts[from..to) (flat x,y,x,y…; NaN x = pen-up),
  // each segment a quad of its own.
  // TRLC-LINKS: REQ-DSO-071
  R.polyline = function (pts, from, to, col, wOpt) {
    useTex(atlasTex);
    const c = glCol(col), half = (wOpt || R.lw) * 0.5;
    for (let i = from + 2; i < to; i += 2) {
      const x0 = pts[i - 2], y0 = pts[i - 1], x1 = pts[i], y1 = pts[i + 1];
      if (x0 !== x0 || x1 !== x1) continue;
      const dx = x1 - x0, dy = y1 - y0, len = Math.sqrt(dx * dx + dy * dy) || 1;
      const nx = -dy / len * half, ny = dx / len * half;
      Q[0] = x0 + nx; Q[1] = y0 + ny; Q[2] = x1 + nx; Q[3] = y1 + ny;
      Q[4] = x1 - nx; Q[5] = y1 - ny; Q[6] = x0 - nx; Q[7] = y0 - ny;
      emit(c, false);
    }
  };
  // Dashes go only where the segment can be seen: it is clipped to the canvas
  // (device space, with a margin) first. A segment reaching far off screen — a
  // reference placed by time under a much faster timebase — would otherwise
  // make millions of dashes and exhaust the vertex buffer.
  // TRLC-LINKS: REQ-DSO-071
  R.dashedLine = function (x0, y0, x1, y1, col, on, off, wOpt) {
    const len = Math.hypot(x1 - x0, y1 - y0) || 1, ux = (x1 - x0) / len, uy = (y1 - y0) / len;
    const p0 = tx(x0, y0), p1 = tx(x1, y1), M = 64, dx = p1[0] - p0[0], dy = p1[1] - p0[1];
    let t0 = 0, t1 = 1; // Liang–Barsky against [-M, w+M] × [-M, h+M]
    for (const [p, q] of [[-dx, p0[0] + M], [dx, R.w + M - p0[0]], [-dy, p0[1] + M], [dy, R.h + M - p0[1]]]) {
      if (p === 0) { if (q < 0) return; continue; }
      const r = q / p;
      if (p < 0) { if (r > t1) return; if (r > t0) t0 = r; } else { if (r < t0) return; if (r < t1) t1 = r; }
    }
    const per = on + off, end = t1 * len;
    if (!(per > 0)) return;
    let d = Math.floor(t0 * len / per) * per; // keep the dash phase of the whole segment
    if ((end - d) / per > 1e5) { R.line(x0 + ux * d, y0 + uy * d, x0 + ux * end, y0 + uy * end, col, wOpt); return; }
    while (d < end) {
      const a = d, b = Math.min(len, d + on);
      R.line(x0 + ux * a, y0 + uy * a, x0 + ux * b, y0 + uy * b, col, wOpt);
      d += per;
    }
  };
  // TRLC-LINKS: REQ-DSO-071
  R.strokeRect = function (x, y, w, h, col, wOpt) {
    R.line(x, y, x + w, y, col, wOpt); R.line(x + w, y, x + w, y + h, col, wOpt);
    R.line(x + w, y + h, x, y + h, col, wOpt); R.line(x, y + h, x, y, col, wOpt);
  };
  // text at (x,y) top-left; px = glyph height (device px). align: 'l' 'c' 'r'.
  // Returns the drawn width (device px).
  // TRLC-LINKS: REQ-DSO-071
  R.text = function (str, x, y, col, px, align) {
    // large text from the big atlas (magnified small glyphs blur, and their
    // neighbours bleed in at the cells' edges: it samples half a texel in)
    const big = (px || 12) > 2 * atlas.ch, A = big ? atlasBig : atlas, inset = big ? 0.5 : 0;
    useTex(big ? atlasBigTex : atlasTex);
    str = String(str);
    const sc = (px || 12) / A.ch, gw = A.cw * sc, gh = A.ch * sc;
    const total = str.length * gw;
    let ox = x; if (align === "c") ox = x - total / 2; else if (align === "r") ox = x - total;
    const c = glCol(col), tw = A.texW, th = A.texH;
    for (let i = 0; i < str.length; i++) {
      const slot = glSlot(A, str.charCodeAt(i));
      const sx = (slot % A.cols) * A.cw, sy = Math.floor(slot / A.cols) * A.ch;
      const u0 = (sx + inset) / tw, v0 = (sy + inset) / th, u1 = (sx + A.cw - inset) / tw, v1 = (sy + A.ch - inset) / th;
      const gx = ox + i * gw;
      rectQ(gx, y, gw, gh); rectT(u0, v0, u1, v1);
      emit(c, true);
    }
    return total;
  };
  // TRLC-LINKS: REQ-DSO-071
  R.textWidth = function (str, px) { return String(str).length * (atlas.cw * ((px || 12) / atlas.ch)); };

  // draw a pre-uploaded RGBA texture (col optionally tints); mode 1 = use tex RGB
  // TRLC-LINKS: REQ-DSO-071
  R.image = function (texObj, dstX, dstY, dstW, dstH, col) {
    useTex(texObj);
    const c = col ? glCol(col) : [1, 1, 1, 1];
    curMode = 1;
    rectQ(dstX, dstY, dstW, dstH); rectT(0, 0, 1, 1);
    emit(c, true);
    curMode = 0;
  };
  // blit a raw RGBA buffer (eye persistence, spectrogram waterfall) scaled into a
  // dst rect. Uploads to a single reusable texture and draws it immediately, so
  // it acts like a scaled putImageData/drawImage. smooth = LINEAR upscale.
  // TRLC-LINKS: REQ-DSO-071
  R.blit = function (rgba, w, h, dx, dy, dw, dh, smooth) {
    flush();                                   // emit anything queued on the atlas first
    if (!blitTex) blitTex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, blitTex);
    const filt = smooth ? gl.LINEAR : gl.NEAREST;
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, filt);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filt);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    // WebGL1 texImage2D wants a Uint8Array, not the Uint8ClampedArray ImageData
    // hands back — wrap as a view (no copy).
    const u8 = rgba instanceof Uint8Array ? rgba : new Uint8Array(rgba.buffer, rgba.byteOffset, rgba.byteLength);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, u8);
    curTex = blitTex;
    R.image(blitTex, dx, dy, dw, dh);
    flush();                                   // draw now; texture is reused next blit
    curTex = atlasTex;
  };

  // --- persistence / afterglow ------------------------------------------------
  // An accumulation framebuffer: each frame the old content decays toward
  // transparent (only alpha fades, so colour is preserved) and the new trace is
  // drawn on top; the whole layer is then composited over the grid, so the grid
  // shows through wherever the afterglow has faded out.
  // TRLC-LINKS: REQ-DSO-071
  function ensurePersist() {
    if (persistTex && persistW === R.w && persistH === R.h) return;
    if (!persistFB) persistFB = gl.createFramebuffer();
    if (!persistTex) persistTex = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, persistTex);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, R.w, R.h, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.bindFramebuffer(gl.FRAMEBUFFER, persistFB);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, persistTex, 0);
    gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT); // start fully transparent
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    persistW = R.w; persistH = R.h;
    curTex = atlasTex;
  }
  // TRLC-LINKS: REQ-DSO-071
  R.persistClear = function () {
    if (!persistTex || gl.isContextLost()) return;
    gl.bindFramebuffer(gl.FRAMEBUFFER, persistFB);
    gl.viewport(0, 0, persistW, persistH);
    gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, R.w, R.h);
  };
  // route subsequent draws into the accumulation FBO, first decaying old content
  // TRLC-LINKS: REQ-DSO-071
  R.persistFade = function (fade) {
    flush();                                   // emit the grid/refs to the screen first
    ensurePersist();
    gl.bindFramebuffer(gl.FRAMEBUFFER, persistFB);
    gl.viewport(0, 0, R.w, R.h);
    // dst.a *= (1-fade) (colour preserved) — a full-screen quad with src ignored
    const k = 1 - fade;
    gl.blendFunc(gl.ZERO, gl.CONSTANT_COLOR);
    gl.blendColor(1, 1, 1, k);
    curTex = atlasTex; curMode = 0;
    rectQ(0, 0, R.w, R.h);
    emit([0, 0, 0, 1], false);
    flush();
    gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA); // normal blend for the new trace
  };
  // composite the accumulation FBO back over the screen (over the grid)
  // TRLC-LINKS: REQ-DSO-071
  R.persistComposite = function () {
    flush();                                   // emit the new trace into the FBO
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, R.w, R.h);
    curTex = persistTex; curMode = 1;
    // the FBO is y-flipped vs the screen convention, so map top-left → v=1
    rectQ(0, 0, R.w, R.h); rectT(0, 1, 1, 0);
    emit([1, 1, 1, 1], true);
    flush();
    curTex = atlasTex; curMode = 0;
  };
  R.gl = gl;

  // ---- context-loss recovery: no 2D fallback exists, so the box must self-heal.
  // On loss we cancel the default (which would forbid restore); on restore we
  // rebuild all GL resources and repaint. Dynamic textures (blitTex) are rebuilt
  // by the next card render.
  canvas.addEventListener("webglcontextlost", function (e) { e.preventDefault(); }, false);
  canvas.addEventListener("webglcontextrestored", function () {
    initGL();
    if (typeof scheduleRender === "function") scheduleRender();
  }, false);

  return R;
}

// TRLC-LINKS: REQ-DSO-071
function glCompile(gl, vsSrc, fsSrc) {
  // TRLC-LINKS: REQ-DSO-071
  const sh = (type, src) => { const s = gl.createShader(type); gl.shaderSource(s, src); gl.compileShader(s); return gl.getShaderParameter(s, gl.COMPILE_STATUS) ? s : (gl.deleteShader(s), 0); };
  const v = sh(gl.VERTEX_SHADER, vsSrc), f = sh(gl.FRAGMENT_SHADER, fsSrc);
  if (!v || !f) return 0;
  const p = gl.createProgram(); gl.attachShader(p, v); gl.attachShader(p, f); gl.linkProgram(p);
  return gl.getProgramParameter(p, gl.LINK_STATUS) ? p : 0;
}

// ---- colour parsing → [r,g,b,a] 0..1 (cached) ----
const _glColCache = new Map(), GL_COLS = 1024;
// TRLC-LINKS: REQ-DSO-071
function glCol(css, alpha) {
  if (Array.isArray(css) || css instanceof Float32Array) return css;
  // Looked up by the colour, then the alpha: no key string built a call
  // (every fill and stroke of a frame asks).
  let byA = _glColCache.get(css);
  if (!byA) {
    if (_glColCache.size >= GL_COLS) _glColCache.clear(); // an LED strip's colours are any of 16 million
    byA = new Map(); _glColCache.set(css, byA);
  } else if (byA.size >= GL_COLS) byA.clear();
  const ak = alpha == null ? "" : alpha;
  let c = byA.get(ak);
  if (c) return c;
  let r = 1, g = 1, b = 1, a = alpha == null ? 1 : alpha;
  const s = String(css).trim();
  if (s[0] === "#") {
    const h = s.slice(1);
    if (h.length === 3) { r = parseInt(h[0] + h[0], 16); g = parseInt(h[1] + h[1], 16); b = parseInt(h[2] + h[2], 16); }
    else { r = parseInt(h.slice(0, 2), 16); g = parseInt(h.slice(2, 4), 16); b = parseInt(h.slice(4, 6), 16); }
    r /= 255; g /= 255; b /= 255;
  } else {
    const m = s.match(/rgba?\(([^)]+)\)/);
    if (m) { const p = m[1].split(",").map(parseFloat); r = p[0] / 255; g = p[1] / 255; b = p[2] / 255; if (p[3] != null && alpha == null) a = p[3]; }
  }
  c = [r, g, b, a]; byA.set(ak, c); return c;
}

// ---- glContext2D: a CanvasRenderingContext2D-shaped facade over a GL renderer.
// Draw code keeps its expressive 2D-canvas form; every call becomes GPU
// triangles. Only the subset the UI actually uses is implemented.
// TRLC-LINKS: REQ-DSO-071
function glContext2D(R, canvasEl) {
  const ctx = {
    canvas: canvasEl,
    fillStyle: "#fff", strokeStyle: "#fff", lineWidth: 1, globalAlpha: 1,
    font: "12px monospace", textAlign: "left", textBaseline: "alphabetic",
    lineJoin: "miter", lineCap: "butt", imageSmoothingEnabled: true,
    _dash: [], _sv: [],
    _R: R,
  };
  // the path: every subpath's points in one array kept from path to path, and
  // where each subpath starts
  let P = new Float64Array(8192), pN = 0;
  const subs = [];
  // TRLC-LINKS: REQ-DSO-071
  const room = n => { if (pN + n > P.length) { const b = new Float64Array(Math.max(2 * P.length, pN + n)); b.set(P.subarray(0, pN)); P = b; } };
  // TRLC-LINKS: REQ-DSO-071
  const pt = (x, y) => { if (pN + 2 > P.length) room(2); P[pN] = x; P[pN + 1] = y; pN += 2; };
  // the colour of a style at the current alpha, and the font's size: worked
  // out when they change
  let aCss = null, aAl = -1, aCol = null, fTxt = "", fPx = 12;
  // TRLC-LINKS: REQ-DSO-071
  const A = c => {
    const al = ctx.globalAlpha;
    if (!(al < 1)) return glCol(c);
    if (c !== aCss || al !== aAl) { const g = glCol(c); aCss = c; aAl = al; aCol = [g[0], g[1], g[2], g[3] * al]; }
    return aCol;
  };
  // TRLC-LINKS: REQ-DSO-071
  const px = () => { if (ctx.font !== fTxt) { fTxt = ctx.font; const m = /(\d+(?:\.\d+)?)px/.exec(fTxt); fPx = m ? parseFloat(m[1]) : 12; } return fPx; };
  // TRLC-LINKS: REQ-DSO-071
  ctx.beginPath = () => { pN = 0; subs.length = 0; };
  // TRLC-LINKS: REQ-DSO-071
  ctx.moveTo = (x, y) => { subs.push(pN); pt(x, y); };
  // TRLC-LINKS: REQ-DSO-071
  ctx.lineTo = (x, y) => { if (!subs.length) subs.push(pN); pt(x, y); };
  // TRLC-LINKS: REQ-DSO-071
  ctx.closePath = () => { if (subs.length) { const s = subs[subs.length - 1]; pt(P[s], P[s + 1]); } };
  // TRLC-LINKS: REQ-DSO-071
  ctx.rect = (x, y, w, h) => { subs.push(pN); pt(x, y); pt(x + w, y); pt(x + w, y + h); pt(x, y + h); pt(x, y); };
  // TRLC-LINKS: REQ-DSO-071
  ctx.arc = (x, y, r, a0, a1) => { const seg = Math.max(10, Math.ceil(r) * 2); subs.push(pN); for (let i = 0; i <= seg; i++) { const a = a0 + (a1 - a0) * i / seg; pt(x + Math.cos(a) * r, y + Math.sin(a) * r); } };
  // TRLC-LINKS: REQ-DSO-071
  ctx.stroke = () => {
    const c = A(ctx.strokeStyle), w = ctx.lineWidth;
    for (let k = 0; k < subs.length; k++) {
      const s = subs[k], e = k + 1 < subs.length ? subs[k + 1] : pN;
      if (ctx._dash.length >= 2) { for (let i = s + 2; i < e; i += 2) R.dashedLine(P[i - 2], P[i - 1], P[i], P[i + 1], c, ctx._dash[0], ctx._dash[1] || ctx._dash[0], w); }
      else R.polyline(P, s, e, c, w);
    }
  };
  // TRLC-LINKS: REQ-DSO-071
  ctx.fill = () => { const c = A(ctx.fillStyle); for (let k = 0; k < subs.length; k++) glFillFan(R, P, subs[k], k + 1 < subs.length ? subs[k + 1] : pN, c); };
  // TRLC-LINKS: REQ-DSO-071
  ctx.fillRect = (x, y, w, h) => R.fillRect(x, y, w, h, A(ctx.fillStyle));
  // TRLC-LINKS: REQ-DSO-071
  ctx.strokeRect = (x, y, w, h) => R.strokeRect(x, y, w, h, A(ctx.strokeStyle), ctx.lineWidth);
  // TRLC-LINKS: REQ-DSO-071
  ctx.clearRect = () => { /* whole-frame clear is R.begin(bg); partial clears unused */ };
  // TRLC-LINKS: REQ-DSO-071
  ctx.fillText = (t, x, y) => {
    const p = px(), al = ctx.textAlign === "center" ? "c" : (ctx.textAlign === "right" || ctx.textAlign === "end") ? "r" : "l";
    let top = y - p * 0.78;                 // alphabetic baseline
    if (ctx.textBaseline === "middle") top = y - p * 0.5;
    else if (ctx.textBaseline === "top" || ctx.textBaseline === "hanging") top = y;
    else if (ctx.textBaseline === "bottom") top = y - p;
    R.text(t, x, top, A(ctx.fillStyle), p, al);
  };
  ctx.strokeText = ctx.fillText;
  // TRLC-LINKS: REQ-DSO-071
  ctx.measureText = t => ({ width: R.textWidth(t, px()) });
  // TRLC-LINKS: REQ-DSO-071
  ctx.setLineDash = d => { ctx._dash = d || []; };
  // TRLC-LINKS: REQ-DSO-071
  ctx.getLineDash = () => ctx._dash;
  // TRLC-LINKS: REQ-DSO-071
  ctx.save = () => { R.save(); ctx._sv.push([ctx.fillStyle, ctx.strokeStyle, ctx.lineWidth, ctx.globalAlpha, ctx.font, ctx.textAlign, ctx.textBaseline, ctx._dash.slice()]); };
  // TRLC-LINKS: REQ-DSO-071
  ctx.restore = () => { R.restore(); const s = ctx._sv.pop(); if (s) { ctx.fillStyle = s[0]; ctx.strokeStyle = s[1]; ctx.lineWidth = s[2]; ctx.globalAlpha = s[3]; ctx.font = s[4]; ctx.textAlign = s[5]; ctx.textBaseline = s[6]; ctx._dash = s[7]; } };
  // TRLC-LINKS: REQ-DSO-071
  ctx.translate = (x, y) => R.translate(x, y);
  // TRLC-LINKS: REQ-DSO-071
  ctx.rotate = r => R.rotate(r);
  // TRLC-LINKS: REQ-DSO-071
  ctx.scale = (sx, sy) => R.scale(sx, sy === undefined ? sx : sy);
  // TRLC-LINKS: REQ-DSO-071
  ctx.drawImage = (src, dx, dy, dw, dh) => { if (src && src._glTex) R.image(src._glTex, dx || 0, dy || 0, dw || src.width, dh || src.height); };
  // blit a raw RGBA buffer (heatmaps); in one texture upload, without a
  // temporary canvas.
  // TRLC-LINKS: REQ-DSO-071
  ctx.blit = (rgba, w, h, dx, dy, dw, dh, smooth) => R.blit(rgba, w, h, dx, dy, dw, dh, smooth);
  // TRLC-LINKS: REQ-DSO-071
  ctx.clip = () => { /* rect clips are applied via R.clip directly where needed */ };
  return ctx;
}

// triangle-fan fill of the points pts[s..e) (convex shapes: rects, circles, arrows)
// TRLC-LINKS: REQ-DSO-071
function glFillFan(R, pts, s, e, col) {
  for (let i = s + 4; i < e; i += 2) R.triangle(pts[s], pts[s + 1], pts[i - 2], pts[i - 1], pts[i], pts[i + 1], col);
}

// ---- boot: the scope + navigator become WebGL canvases; `ctx`/`navCtx` (app.js
// globals) are their 2D facades ----
let GLR = null;      // main-scope renderer
let NAVR = null;     // navigator renderer
// TRLC-LINKS: REQ-DSO-071
function glInit() {
  const cv = document.getElementById("scope");
  GLR = glRenderer(cv);
  if (!GLR) { console.error("WebGL unavailable — scope cannot render"); return false; }
  ctx = glContext2D(GLR, cv);        // `ctx` (app.js global) now routes 2D calls to GPU
  const nv = document.getElementById("nav");
  NAVR = glRenderer(nv);
  if (NAVR) navCtx = glContext2D(NAVR, nv);
  return true;
}
// TRLC-LINKS: REQ-DSO-071
function glBeginFrame(bg) { if (GLR && !GLR.lost()) GLR.begin(bg); }
// TRLC-LINKS: REQ-DSO-071
function glEndFrame() { if (GLR) GLR.end(); }

// ---- per-card GL box: the analysis cards (eye/hist/spec/bode/spectrogram, and
// the enlarge modal) each own a WebGL context created lazily on first draw.
// glCardCtx(cv,bg) returns the card's 2D facade with a fresh frame begun (cleared
// to bg); pair every successful call with glCardEnd(cv) to flush. Returns null if
// WebGL is unavailable or the context is currently lost (caller skips the frame).
// TRLC-LINKS: REQ-DSO-071
function glCardCtx(cv, bg) {
  if (!cv) return null;
  let box = cv._glbox;
  if (!box) {
    const R = glRenderer(cv);
    if (!R) return null;
    box = cv._glbox = { R, ctx: glContext2D(R, cv) };
  }
  if (box.R.lost()) return null;
  box.R.begin(bg);
  return box.ctx;
}
// TRLC-LINKS: REQ-DSO-071
function glCardEnd(cv) { const box = cv && cv._glbox; if (box) box.R.end(); }
