/* C7 design review minors M8-M12. Run: node test_design_minors.cjs (from frontend) */
const fs = require('fs'), path = require('path');
const R = (p) => { try { return fs.readFileSync(path.join(__dirname, 'src', p), 'utf8'); } catch { return ''; } };
let fail = 0, n = 0;
const ok = (l, c) => { n++; if (!c) { fail++; console.log('FAIL', l); } };

// M8: the "Fake lossless?" badge only shows with a "bad" verdict, so it takes the verdict's colour, not a second warning colour.
const an = R('components/analyzer/Analyzer.svelte');
const badge = (an.match(/\.badge \{[^}]*\}/) || [''])[0];
ok('M8 badge uses --negative like the bad verdict', /var\(--negative\)/.test(badge) && !/--caution/.test(badge));
ok('M8 bad verdict is --negative', /\.vt\.bad \{ color: var\(--negative\); \}/.test(an));
// M9: lyric lines on the type scale.
const ly = R('components/local/Lyrics.svelte');
ok('M9 lyrics use --fs-16', /\.line \{[^}]*font-size: var\(--fs-16\)/.test(ly) && !/font-size: 18px/.test(ly));
// M10: Tab order follows the visual order: title strip, sidebar, then the page.
const app = R('App.svelte');
const at = (s) => app.indexOf(s);
ok('M10 title strip, sidebar, main in DOM order', at('<TitleStrip') > 0 && at('<TitleStrip') < at('<Sidebar') && at('<Sidebar') < at('<main'));
ok('M10 no positive tabindex anywhere in the shell', !/tabindex="[1-9]/.test(app + R('components/shell/Sidebar.svelte') + R('components/shell/TitleStrip.svelte')));
// M11: Search shows a visible title like every other screen.
const se = R('views/Search/Search.svelte');
ok('M11 Search h1 is visible', /<h1 class="t-22">\{t\('search\.title'\)\}<\/h1>/.test(se) && !/<h1 class="sr-only"/.test(se));
// M12: Setup fills the height under the title strip so the card sits centred.
const st = R('views/Start/Start.svelte');
ok('M12 Setup fills the window height', /\.fr \{[^}]*place-items: center;[^}]*min-height: calc\(100vh - var\(--title-h\)/.test(st));

// Discord report: selecting text in a dialog (the post-command gate) and releasing on the backdrop closed it. A dialog
// closes from the backdrop only when the press also started there; sabotage proves the check reads the guard.
const dlgOk = (src) => /onpointerdown=\{\(e\) => \(fromBackdrop = e\.target === el\)\}/.test(src)
  && /onclick=\{\(e\) => \{ if \(fromBackdrop && e\.target === el\) el\?\.close\(\); fromBackdrop = false; \}\}/.test(src);
const dlg = R('components/ui/Dialog.svelte');
ok('dialog: a drag that ends on the backdrop does not close it', dlgOk(dlg));
ok('dialog: sabotage (old click-only close) is caught', !dlgOk(dlg.replace('fromBackdrop && e.target === el', 'e.target === el')));
ok('dialog: no other backdrop click-to-close left', !/onclick=\{\(e\) => \{ if \(e\.target === el\)/.test(dlg));

console.log(fail ? `design minors: ${fail} of ${n} FAILED` : `design minors: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
