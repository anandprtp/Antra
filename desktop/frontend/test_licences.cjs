/* Font licences ship next to the fonts and About shows them. Run: node test_licences.cjs (from frontend) */
const fs = require('fs'), path = require('path');
const R = (p) => { try { return fs.readFileSync(path.join(__dirname, p), 'utf8'); } catch { return ''; } };
let fail = 0, n = 0;
const ok = (l, c) => { n++; if (!c) { fail++; console.log('FAIL', l); } };

const od = R('public/fonts/LICENSE-OpenDyslexic.txt');
ok('OpenDyslexic licence names CC BY 3.0', /Creative Commons Attribution 3\.0 Unported/.test(od));
ok('OpenDyslexic licence carries the Bitstream Vera text', /Bitstream Vera Fonts Copyright/.test(od) && /Permission is hereby granted, free of charge/.test(od) && /contact: fonts at gnome dot/.test(od));
ok('no "not reproduced" placeholder left', !/not reproduced here/.test(od));
const about = R('src/views/Settings/About.svelte');
for (const f of ['LICENSE-OpenDyslexic.txt', 'OFL-Geist.txt', 'OFL-Nunito.txt']) {
  ok(`About links ${f}`, about.includes(`'/fonts/${f}'`));
  ok(`${f} exists next to the fonts`, R(`public/fonts/${f}`).length > 500);
}
const tp = R('public/licenses/THIRD-PARTY.txt');
ok('third-party notice gives the FFmpeg source and replacement note', /github\.com\/anandprtp\/FFmpeg-Audio/.test(tp) && /ANTRA_FFMPEG/.test(tp) && /acoustid\/chromaprint/.test(tp));
for (const f of ['THIRD-PARTY.txt', 'FFmpeg-COPYING.LGPLv2.1', 'LAME-COPYING', 'Opus-COPYING']) {
  ok(`About links ${f}`, about.includes(`'/licenses/${f}'`));
  ok(`${f} ships`, R(`public/licenses/${f}`).length > 500);
}
ok('About renders the licence file', /<details ontoggle=.*loadText\(file\)/.test(about));

console.log(fail ? `licences: ${fail} of ${n} FAILED` : `licences: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
