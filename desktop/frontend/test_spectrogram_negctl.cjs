/* Negative control for test_spectrogram.cjs: each sabotage mutates src/lib/spectrogram.ts in place, the suite must
   fail, and the file is restored byte-identically (md5). Run: node test_spectrogram_negctl.cjs */
const fs = require('fs'), cp = require('child_process'), crypto = require('crypto');
const md5 = (p) => crypto.createHash('md5').update(fs.readFileSync(p)).digest('hex');
const F = 'src/lib/spectrogram.ts', T = 'test_spectrogram.cjs';
const SAB = [
  ["const p = (v / 255) * (s.length - 1);", "const p = (v / 256) * (s.length - 1);", '255 misses the last stop'],
  ["grey: ['000000', 'ffffff'],", "grey: ['111111', 'ffffff'],", 'grey 0 is not black'],
  ["const x0 = place(dx - px * nw, nw), y0 = place(dy - (1 - py) * nh, nh);", "const x0 = place(dx - 0.5 * nw, nw), y0 = place(dy - 0.5 * nh, nh);", 'zoom about the centre, not the cursor'],
  ["const place = (lo: number, w: number) => Math.min(1 - w, Math.max(0, lo));", "const place = (lo: number, w: number) => lo;", 'pan does not clamp'],
  ["const x0 = place(v.x0 - dx * w, w), y0 = place(v.y0 + dy * h, h);", "const x0 = place(v.x0 + dx * w, w), y0 = place(v.y0 + dy * h, h);", 'pan goes against the hand'],
  ["const span = (w: number) => Math.min(1, Math.max(1 / MAX_ZOOM, w));", "const span = (w: number) => Math.min(1, w);", 'zoom has no floor'],
  ["sec: ((col + 0.5) / nc) * g.seconds", "sec: (col / nc) * g.seconds", 'hover seconds not the cell centre'],
  ["hz: ((row + 0.5) / nr) * g.maxHz", "hz: (row / nr) * g.maxHz", 'hover Hz not the cell centre'],
  ["Math.floor((v.y1 - py * (v.y1 - v.y0)) * nr)", "Math.floor((v.y0 + py * (v.y1 - v.y0)) * nr)", 'hover rows upside down'],
  ["const b = atob(c);", "const b = c;", 'base64 not decoded'],
  ["if (!nc || !nr) { out.fill(0); return; }", "if (!nc || !nr) return;", 'empty paint leaves old pixels'],
];
const orig = md5(F), body = fs.readFileSync(F);
let caught = 0, missed = 0, noop = 0;
try {
  for (const [a, b, why] of SAB) {
    const s = body.toString();
    if (!s.includes(a)) { noop++; console.log('NO-OP (anchor missing):', why); continue; }
    fs.writeFileSync(F, s.replace(a, b));
    let failed = false;
    try { cp.execFileSync(process.execPath, [T], { stdio: 'pipe' }); } catch { failed = true; }
    if (failed) caught++; else { missed++; console.log('MISSED:', why); }
    fs.writeFileSync(F, body);
  }
} finally { fs.writeFileSync(F, body); }
const ok = md5(F) === orig;
console.log(`spectrogram negctl: ${caught} caught, ${missed} missed, ${noop} no-op; restored ${ok ? 'byte-identical' : 'DIFFERENT'}`);
process.exit(missed || noop || !ok ? 1 : 0);
