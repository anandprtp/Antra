/* Router (src/lib/route.ts): the free routes only, hash round trip, back/forward history, unknown = download.
   Run: node test_route.cjs (from frontend) */
const path = require('path'), vm = require('vm'), esbuild = require('esbuild');
const out = esbuild.buildSync({ stdin: { contents: "export * from './src/lib/route.ts'; export { get } from 'svelte/store';", resolveDir: __dirname, loader: 'ts' },
  bundle: true, format: 'cjs', platform: 'node', write: false, absWorkingDir: __dirname, logLevel: 'silent' });
const g = { module: { exports: {} }, console, Object, Array, JSON, String };
g.exports = g.module.exports;
vm.runInNewContext(out.outputFiles[0].text, g, {}); // no window: the hash mirror stays off
const R = g.module.exports;
let fail = 0, n = 0;
const ok = (l, c, d) => { n++; if (!c) { fail++; console.log('FAIL', l, d === undefined ? '' : JSON.stringify(d)); } };
const cur = () => R.get(R.route);

ok('starts on download', cur().name === 'download');
ok('parse: settings with area', JSON.stringify(R.parseHash('#/settings/naming')) === '{"name":"settings","id":"naming"}');
ok('parse: start', R.parseHash('#/start').name === 'start');
ok('parse: unknown and old Antra-GO routes fall back to download', ['#/home', '#/library', '#/nope', '', '#/'].every((h) => R.parseHash(h).name === 'download'));
const NEW = ['search', 'artist', 'discover', 'mylibrary', 'local', 'history', 'tools'];
ok('every C7 route parses from and back to a hash', NEW.every((n) => R.parseHash('#/' + n).name === n && R.toHash({ name: n }) === '#/' + n));
ok('ids survive on new routes', JSON.stringify(R.parseHash('#/tools/analyzer')) === '{"name":"tools","id":"analyzer"}' && R.parseHash(R.toHash({ name: 'artist', id: 'spotify:abc/1' })).id === 'spotify:abc/1');
ok('hash round trip with an encoded id', JSON.stringify(R.parseHash(R.toHash({ name: 'settings', id: 'a b/c' }))) === '{"name":"settings","id":"a b/c"}');
ok('no history yet', !R.canBack() && !R.canForward());
R.go('settings', 'appearance');
ok('go moves', cur().name === 'settings' && cur().id === 'appearance' && R.lastNav() === 'push' && R.canBack());
R.go('settings', 'appearance');
ok('same route again is not a new step', (R.goBack(), cur().name === 'download'));
ok('back makes forward possible', R.canForward() && R.lastNav() === 'back');
R.goForward();
ok('forward returns', cur().id === 'appearance' && R.lastNav() === 'forward' && !R.canForward());
R.goBack(); R.go('start');
ok('a new page clears forward', !R.canForward() && cur().name === 'start');
R.goBack(); R.goBack(); R.goBack();
ok('back past the start stays put', cur().name === 'download' && !R.canBack());

console.log(fail ? `route: ${fail} of ${n} FAILED` : `route: ${n}/${n} ok`);
process.exit(fail ? 1 : 0);
