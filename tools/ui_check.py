"""Download screen render check (C6 Task 6, Review Focus 3): the built frontend dist in headless Chromium with the Wails
bindings stubbed. A 2,000-row job: no frame over 100 ms while expanding the rows or while polls change them; hostile titles stay
text; raw errors never show; screenshots of the queue, rows, summary, banner and preview.
Run (after `npm run build` in desktop/frontend): python tools/ui_check.py [dist_dir] [out_dir]
Needs Python Playwright with Chromium (pip install playwright; playwright install chromium). Exits 1 on any failure."""
import json, mimetypes, pathlib, sys, tempfile
from playwright.sync_api import sync_playwright

ROOT = pathlib.Path(__file__).resolve().parent.parent
DIST = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / 'desktop' / 'frontend' / 'dist'
OUT = pathlib.Path(sys.argv[2]) if len(sys.argv) > 2 else pathlib.Path(tempfile.gettempdir()) / 'antra_ui_check'
OUT.mkdir(parents=True, exist_ok=True)

STUB = r"""
(() => {
  const N = 2000;
  const hostile = ['<script>window.__pwned=1</script>', 'x'.repeat(2000), '\u202Eevil\u202C rtl', '<img src=x onerror=window.__pwned=1>'];
  let tick = 0;
  const rows = () => Array.from({length: N}, (_, i) => {
    const state = i < tick * 3 ? 'done' : i === tick * 3 ? 'running' : (i % 97 === 5 ? 'failed' : 'queued');
    return { id: 'j1:r' + i, title: i < 4 ? hostile[i] : 'Track ' + i, artist: 'Artist ' + (i % 7), state,
      kind: state === 'failed' ? (['no_source','daily_limit','signed_out','no_ffmpeg'][i % 4]) : '',
      err: state === 'failed' ? 'RAW upstream text C:\\secret\\path' : '', notes: '', done: state === 'running' ? 1000 : 0,
      total: state === 'running' ? 4000 : 0, quality: state === 'done' ? 'FLAC 16/44.1' : '', source: 'deezer', file: state === 'done' };
  });
  window.__mode = 'running';
  const snap = () => {
    tick++;
    if (window.__mode === 'empty') return { paused: false, reason: '', reset_at: '', jobs: [] };
    if (window.__mode === 'banner') return { paused: true, reason: 'daily_limit', reset_at: new Date(Date.now()+3600e3).toISOString(), jobs: [] };
    const r = rows();
    const done = r.filter(x => x.state === 'done').length, failed = r.filter(x => x.state === 'failed').length;
    const ended = window.__mode === 'ended';
    return { paused: false, reason: '', reset_at: '', jobs: [{ id: 'j1', name: 'Big playlist', art: '', kind: 'playlist',
      state: ended ? 'done' : 'running', counts: { done, skipped: 0, failed, total: N }, rows: r, more_rows: 0,
      summary: ended ? { Done: done, Skipped: 3, Failed: failed, DailyLimit: 2, Cancelled: 0, SignedOut: 0,
        Reset: new Date(Date.now()+3600e3).toISOString(), Notes: ['Cover art missing for 1 track'], Orphans: ['old.flac'], Pruned: 0 } : null,
      orphan_set: ended ? 'set1' : '' }] };
  };
  const release = { ID: 'rel1', Service: 'deezer', Kind: 'album', Title: 'Some Album', Artist: 'Some Artist', ArtURL: '', Date: '2020',
    Truncated: false, Note: '', Tracks: Array.from({length: 12}, (_, i) => ({ RowID: 'p' + i, Title: 'Song ' + i, Artist: 'Some Artist',
      Album: 'Some Album', DurationMs: 200000, Explicit: false, PreviewURL: '', HasISRC: true, Guessed: false })) };
  const impl = {
    AccountStatus: () => ({ signedIn: true, tracksToday: 3, tracksPerDay: 2000, usageKnown: true, resetsAt: new Date().toISOString() }),
    DownloadStatus: () => snap(),
    LogTail: (n) => ({ next: n + 1, lines: ['line ' + n + ' saved Track ' + n] }),
    PreviewLinks: () => ({ Releases: [release], Junk: ['not a link'], Errors: [{ Link: 'https://x', Message: 'link is private' }], Cancelled: false }),
    Settings: () => ({ library: 'X', format: 'flac', prefer_explicit: false, strict_matching: false, allow_16bit_fallback: true }),
    Version: () => '0.0.0', FFmpegFound: () => true, GatewayStatus: () => ({}), Library: () => 'Music',
  };
  window.go = { main: { App: new Proxy({}, { get: (_, k) => (...a) => Promise.resolve(k in impl ? impl[k](...a) : null) }) } };
  window.runtime = new Proxy({}, { get: (_, k) => (k === 'EventsOnMultiple' ? () => () => {} : () => {}) });
})();
"""

FRAMES = """async (action) => {
  const gaps = []; let last = performance.now(), run = true; let long = 0;
  try { new PerformanceObserver(l => { for (const e of l.getEntries()) long = Math.max(long, e.duration); }).observe({type:'longtask', buffered:false}); } catch {}
  const loop = (t) => { gaps.push(t - last); last = t; if (run) requestAnimationFrame(loop); };
  requestAnimationFrame(loop);
  await action();
  await new Promise(r => setTimeout(r, 3000));
  run = false;
  return { maxFrame: Math.max(...gaps.slice(1)), frames: gaps.length, maxLongTask: long };
}"""

with sync_playwright() as p:
    b = p.chromium.launch()
    pg = b.new_page(viewport={'width': 1280, 'height': 860})
    def serve(route):
        path = route.request.url.split('app.test', 1)[1].split('?')[0] or '/'
        f = DIST / (path.lstrip('/') or 'index.html')
        if not f.is_file(): f = DIST / 'index.html'
        route.fulfill(body=f.read_bytes(), content_type=mimetypes.guess_type(str(f))[0] or 'text/html')
    pg.route('http://app.test/**', serve)
    errors = []
    pg.on('pageerror', lambda e: errors.append(str(e)))
    pg.add_init_script(STUB)
    pg.goto('http://app.test/#/download')
    pg.wait_for_selector('text=Big playlist', timeout=15000)
    pg.screenshot(path=str(OUT / 'queue-running.png'))
    res_expand = pg.evaluate(FRAMES.replace('await action();', "document.querySelector('button.tog').click();"))
    pg.wait_for_timeout(500)
    rendered = pg.locator('li, .row, [data-row]').count()
    res_poll = pg.evaluate(FRAMES.replace('await action();', "window.scrollTo(0, 4000);"))
    pg.screenshot(path=str(OUT / 'rows-expanded.png'))
    text = pg.inner_text('body')
    checks = {
      'no_script_ran': pg.evaluate('() => !window.__pwned'),
      'hostile_shown_as_text': '<script>window.__pwned=1</script>' in text,
      'raw_err_hidden': 'RAW upstream' not in text and 'secret' not in text,
    }
    pg.evaluate("() => { window.__mode = 'ended'; }")
    pg.wait_for_selector('dialog[open]', timeout=15000)
    pg.screenshot(path=str(OUT / 'summary.png'))
    pg.keyboard.press('Escape')
    pg.evaluate("() => { window.__mode = 'banner'; }")
    pg.wait_for_timeout(6500)
    pg.screenshot(path=str(OUT / 'banner.png'))
    pg.fill('textarea', 'https://www.deezer.com/album/1')
    pg.keyboard.press('Control+Enter')
    pg.wait_for_selector('text=Some Album', timeout=10000)
    pg.screenshot(path=str(OUT / 'preview.png'))
    b.close()
result = {'expand': res_expand, 'poll_scroll': res_poll, 'row_nodes': rendered, 'checks': checks, 'page_errors': errors}
print(json.dumps(result, indent=1))
bad = [k for k, v in checks.items() if not v]
if res_expand['maxFrame'] > 100: bad.append('expand frame over 100 ms')
if res_poll['maxFrame'] > 100: bad.append('poll frame over 100 ms')
if rendered < 2000: bad.append('not all rows rendered')
if errors: bad.append('page errors')
print('FAIL: ' + ', '.join(bad) if bad else 'ui_check: ok')
sys.exit(1 if bad else 0)
