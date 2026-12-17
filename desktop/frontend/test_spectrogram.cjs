/* Spectrogram maths (src/lib/spectrogram.ts, C7-R9): colour maps hit their end stops, zoom keeps the point under the
   cursor, pan clamps at the edges, hover reads Hz and seconds from the column grid, painting follows the view, base64
   columns decode, ticks are round. Run: node test_spectrogram.cjs (from frontend) */
const path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const out = esbuild.buildSync({ entryPoints: [path.join(__dirname, 'src/lib/spectrogram.ts')], bundle: true, format: 'cjs', platform: 'node', write: false, absWorkingDir: __dirname, logLevel: 'silent' });
const g = { module: { exports: {} }, console, Math, Object, Array, Uint8Array, Uint8ClampedArray, Int32Array, Number, String, atob };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {});
const S = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const near = (a, b, e = 1e-9) => Math.abs(a - b) < e;
const px = (m, v) => [m[v * 3], m[v * 3 + 1], m[v * 3 + 2]].join();

// colour maps: 0 -> first stop, 255 -> last stop, for all three
const ends = { magma: ['0,0,4', '252,253,191'], viridis: ['68,1,84', '253,231,37'], grey: ['0,0,0', '255,255,255'] };
for (const [name, [a, b]] of Object.entries(ends)) {
  const m = S.lut(name);
  ok(`${name} 0 is the first stop`, px(m, 0) === a, px(m, 0));
  ok(`${name} 255 is the last stop`, px(m, 255) === b, px(m, 255));
  ok(`${name} has 256 entries`, m.length === 768);
}
ok('grey is linear', px(S.lut('grey'), 128) === '128,128,128', px(S.lut('grey'), 128));
ok('maps differ in the middle', px(S.lut('magma'), 128) !== px(S.lut('viridis'), 128));
ok('MAPS lists the three', S.MAPS.join() === 'magma,viridis,grey' && S.isMap('grey') && !S.isMap('jet') && !S.isMap(undefined));

// zoom keeps the data point under the cursor
const under = (v, x, y) => [v.x0 + x * (v.x1 - v.x0), v.y1 - y * (v.y1 - v.y0)];
let v = S.FULL;
const before = under(v, 0.3, 0.6);
v = S.zoomAt(v, 0.3, 0.6, 2);
ok('zoom in halves the span', near(v.x1 - v.x0, 0.5) && near(v.y1 - v.y0, 0.5), v);
const after = under(v, 0.3, 0.6);
ok('zoom keeps the point under the cursor', near(before[0], after[0]) && near(before[1], after[1]), [before, after]);
const v2 = S.zoomAt(v, 0.8, 0.1, 3);
ok('a second zoom keeps its point too', near(under(v, 0.8, 0.1)[0], under(v2, 0.8, 0.1)[0]) && near(under(v, 0.8, 0.1)[1], under(v2, 0.8, 0.1)[1]));
ok('zoom out never passes the whole picture', JSON.stringify(S.zoomAt(v, 0.5, 0.5, 0.01)) === JSON.stringify(S.FULL));
ok('zoom in stops at MAX_ZOOM', near(S.zoomAt(S.FULL, 0.5, 0.5, 1e6).x1 - S.zoomAt(S.FULL, 0.5, 0.5, 1e6).x0, 1 / S.MAX_ZOOM));
const xo = S.zoomAt(S.FULL, 0.5, 0.5, 4, 'x');
ok('x-only zoom keeps the frequency span', near(xo.y1 - xo.y0, 1) && near(xo.x1 - xo.x0, 0.25));
const edge = S.zoomAt(S.FULL, 0, 1, 2);
ok('zoom at a corner stays inside', edge.x0 >= 0 && edge.y0 >= 0 && edge.x1 <= 1 && edge.y1 <= 1 && near(edge.x0, 0) && near(edge.y0, 0), edge);

// pan follows the hand and clamps
const z = S.zoomAt(S.FULL, 0.5, 0.5, 4); // 0.375..0.625
const p = S.pan(z, 0.5, 0); // drag right half a canvas -> earlier time by half a span
ok('drag right shows earlier time', near(p.x0, 0.375 - 0.125) && near(p.x1 - p.x0, 0.25), p);
const pd = S.pan(z, 0, 0.5); // drag down -> higher frequency
ok('drag down shows higher frequency', near(pd.y0, 0.375 + 0.125), pd);
const far = S.pan(z, 100, -100);
ok('pan clamps at the start and the bottom', near(far.x0, 0) && near(far.y0, 0) && near(far.x1, 0.25), far);
const far2 = S.pan(z, -100, 100);
ok('pan clamps at the end and the top', near(far2.x1, 1) && near(far2.y1, 1), far2);
ok('panning the full view changes nothing', JSON.stringify(S.pan(S.FULL, 0.3, 0.3)) === JSON.stringify(S.FULL));
ok('isFull', S.isFull(S.FULL) && !S.isFull(z));

// hover reads the column grid
const cols = []; for (let c = 0; c < 10; c++) { const u = new Uint8Array(4); for (let r = 0; r < 4; r++) u[r] = c * 4 + r; cols.push(u); }
const grid = { cols, maxHz: 22050, seconds: 100 };
const r = S.readAt(S.FULL, 0.25, 0.2, grid); // col 2, row from top 0.2 -> f 0.8 -> row 3
ok('hover cell', r && r.col === 2 && r.row === 3, r);
ok('hover seconds is the cell centre', r && near(r.sec, 25), r);
ok('hover Hz is the cell centre', r && near(r.hz, 3.5 / 4 * 22050), r);
ok('hover dB from the byte', r && near(r.db, (11 / 255) * 100 - 100), r);
const rz = S.readAt(z, 0, 1, grid); // left-bottom of the zoomed view: x 0.375 -> col 3, y 0.375 -> row 1
ok('hover follows the zoom', rz && rz.col === 3 && rz.row === 1, rz);
ok('hover outside -> null', S.readAt(S.FULL, 1.2, 0.5, grid) === null && S.readAt(S.FULL, 0.5, 0.5, { cols: [], maxHz: 1, seconds: 1 }) === null);
ok('hover at the far edge stays on the grid', S.readAt(S.FULL, 1, 0, grid).col === 9 && S.readAt(S.FULL, 1, 0, grid).row === 3);

// paint: top row is the highest frequency, follows the view
const grey = S.lut('grey');
const buf = new Uint8ClampedArray(10 * 4 * 4);
S.paint(buf, 10, 4, cols, grey, S.FULL);
ok('paint top-left = col 0 top row', buf[0] === 3 && buf[3] === 255, Array.from(buf.slice(0, 4)));
ok('paint bottom-right = col 9 row 0', buf[(3 * 10 + 9) * 4] === 36, buf[(3 * 10 + 9) * 4]);
const b2 = new Uint8ClampedArray(4);
S.paint(b2, 1, 1, cols, grey, { x0: 0.9, x1: 1, y0: 0, y1: 0.25 });
ok('paint a zoomed view', b2[0] === 36, Array.from(b2));
const b3 = new Uint8ClampedArray(8).fill(9); S.paint(b3, 2, 1, [], grey, S.FULL);
ok('paint with no columns clears', b3.every((x) => x === 0));

// decoding: base64 strings and plain arrays
const d = S.decodeCols(['AAH/', [1, 2, 3], 7]);
ok('base64 column', d[0].length === 3 && d[0][0] === 0 && d[0][1] === 1 && d[0][2] === 255, Array.from(d[0]));
ok('array column', Array.from(d[1]).join() === '1,2,3');
ok('junk column is empty', d[2].length === 0);
ok('not an array -> []', S.decodeCols(null).length === 0);

const ex = S.example(16000);
ok('example: nothing above the wall', ex.cols.every((c) => c.slice(Math.ceil(16000 / 22050 * 96)).every((v) => v === 0)));
ok('example: energy below the wall', ex.cols[5][10] > 100 && ex.cols.length === 240);
ok('example cols pass through decodeCols', S.decodeCols(ex.cols)[3] === ex.cols[3]);

// ticks and formats
ok('kHz ticks', S.ticks(0, 22050, 5).join() === '0,5000,10000,15000,20000', S.ticks(0, 22050, 5));
ok('time ticks inside a zoom', S.ticks(12, 37, 5).join() === '15,20,25,30,35', S.ticks(12, 37, 5));
ok('no range -> none', S.ticks(5, 5, 4).length === 0);
ok('fmtHz', S.fmtHz(16500) === '16.5 kHz' && S.fmtHz(950) === '950 Hz' && S.fmtHz(2500) === '2.5 kHz', [S.fmtHz(16500), S.fmtHz(2500)]);
ok('fmtSec', S.fmtSec(65) === '1:05' && S.fmtSec(9.96) === '0:10' && S.fmtSec(4.5) === '0:04.5' && S.fmtSec(-3) === '0:00', [S.fmtSec(9.96), S.fmtSec(4.5)]);

console.log(fail ? `spectrogram: ${fail} of ${n} FAILED` : `spectrogram: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
