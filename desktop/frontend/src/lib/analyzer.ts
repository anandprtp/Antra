// The audio analyzer's queue and report copy (C7-R8). Go measures one file at a time (Analyze); this keeps the list,
// runs it in add order, cancels, and turns a report into plain sentences. Files come in only as Go-issued ids
// (pick, folder, a Wails drop, a Downloaded Music id): the webview never holds a path.
import { writable, get, type Readable } from 'svelte/store';
import { t } from './i18n';
import { fmtHz, fmtSec } from './spectrogram';

export interface AFile { id: string; name: string }
export interface Report {
  codec: string; kbps: number; sampleRate: number; bits: number; channels: number; durationS: number;
  peakDb: number; rmsDb: number; truePeakDb: number; lufsI: number; lra: number;
  cutoffHz: number; cutoffConfidence: number; verdict: string; encoderGuess: string; truncated: boolean;
  spec: { cols: unknown; maxHz: number; seconds: number };
}
export type ItemState = 'queued' | 'running' | 'done' | 'error' | 'cancelled';
export interface Item { key: string; id: string; name: string; state: ItemState; report: Report | null; err: string }
export type Mode = 'single' | 'gallery';
export interface AState { items: Item[]; selected: string | null; mode: Mode; busy: boolean }

export interface AnalyzerApi {
  Analyze(id: string): Promise<{ report: Report | null; err: string }>;
  CancelAnalyze(): Promise<void>;
  AnalyzerPick(): Promise<AFile[]>;
  AnalyzerFolder(): Promise<AFile[]>;
  AnalyzerDropped(): Promise<AFile[]>;
  AnalyzerLocal(id: string): Promise<AFile>;
}

// shortcut: Go (app_tools.go) has no structured cancel flag, so a stop is matched on its literal text; switch to a field if Go adds one
const CANCELLED = 'Cancelled.';
export const LOW_CONFIDENCE = 0.6;
export const GALLERY_AT = 3;

export function createAnalyzer(api: AnalyzerApi, opts: { dropWaits?: number[] } = {}) {
  const state = writable<AState>({ items: [], selected: null, mode: 'single', busy: false });
  let seq = 0, running = false, gen = 0, lastDrop = '';
  const set = (f: (s: AState) => AState) => state.update(f);
  const patch = (key: string, p: Partial<Item>) => set((s) => ({ ...s, items: s.items.map((i) => (i.key === key ? { ...i, ...p } : i)) }));

  async function pump() {
    if (running) return;
    running = true;
    const my = gen;
    set((s) => ({ ...s, busy: true }));
    for (;;) {
      const next = get(state).items.find((i) => i.state === 'queued');
      if (!next) break;
      patch(next.key, { state: 'running', err: '' });
      let res: { report: Report | null; err: string };
      try { res = await api.Analyze(next.id); } catch { res = { report: null, err: t('tools.analyzer.err_generic') }; }
      if (my !== gen) return; // stopped meanwhile: a newer loop owns the queue
      const cur = get(state).items.find((i) => i.key === next.key);
      if (!cur || cur.state !== 'running') continue; // removed or cancelled meanwhile
      if (res?.report) patch(next.key, { state: 'done', report: res.report });
      else if (res?.err === CANCELLED) patch(next.key, { state: 'cancelled' });
      else {
        if (res?.err) console.debug('[analyzer]', res.err); // raw backend text goes to the log, never the screen
        patch(next.key, { state: 'error', err: t('tools.analyzer.err_generic') });
      }
    }
    running = false;
    set((s) => ({ ...s, busy: false }));
  }

  function add(files: AFile[]): number {
    const fresh: Item[] = (files ?? []).filter((f) => f && f.id).map((f) => ({ key: 'f' + seq++, id: f.id, name: f.name || f.id, state: 'queued', report: null, err: '' }));
    if (!fresh.length) return 0;
    set((s) => {
      const items = [...s.items, ...fresh];
      const mode: Mode = s.items.length < GALLERY_AT && items.length >= GALLERY_AT ? 'gallery' : s.mode;
      return { ...s, items, mode, selected: s.selected ?? fresh[0].key };
    });
    void pump();
    return fresh.length;
  }

  async function cancel() {
    // shown as stopped at once; Go's late "Cancelled." for the running one is then ignored
    set((s) => ({ ...s, items: s.items.map((i) => (i.state === 'queued' || i.state === 'running' ? { ...i, state: 'cancelled' } : i)) }));
    stopLoop();
    try { await api.CancelAnalyze(); } catch { /* the run ends on its own */ }
  }
  // the loop still waiting on Go's answer for a stopped file must not hold up files added after the stop
  function stopLoop() { gen++; running = false; set((s) => ({ ...s, busy: false })); }

  const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
  return {
    state: state as Readable<AState>,
    add,
    cancel,
    async pick() { try { return add(await api.AnalyzerPick()); } catch { return 0; } },
    async folder() { try { return add(await api.AnalyzerFolder()); } catch { return 0; } },
    async local(localId: string) { try { return add([await api.AnalyzerLocal(localId)]); } catch { return 0; } },
    /** After a drop on the window Go collects the files a moment later: read until a new set shows up. */
    async dropped() {
      for (const ms of opts.dropWaits ?? [60, 150, 300, 600, 1200]) {
        await wait(ms);
        let l: AFile[] = [];
        try { l = (await api.AnalyzerDropped()) ?? []; } catch { return 0; }
        const k = l.map((f) => f.id).join();
        if (l.length && k !== lastDrop) { lastDrop = k; return add(l); }
      }
      return 0;
    },
    retry(key: string) { patch(key, { state: 'queued', err: '', report: null }); void pump(); },
    remove(key: string) {
      const was = get(state).items.find((i) => i.key === key);
      set((s) => {
        const at = s.items.findIndex((i) => i.key === key);
        const items = s.items.filter((i) => i.key !== key);
        const selected = s.selected !== key ? s.selected : (items[Math.min(at, items.length - 1)]?.key ?? null);
        return { ...s, items, selected };
      });
      if (was?.state === 'running') void api.CancelAnalyze().catch(() => {});
    },
    async clear() {
      const busy = get(state).items.some((i) => i.state === 'running');
      set((s) => ({ ...s, items: [], selected: null }));
      stopLoop();
      if (busy) try { await api.CancelAnalyze(); } catch { /* ignore */ }
    },
    select(key: string) { set((s) => ({ ...s, selected: key })); },
    setMode(m: string) { if (m === 'single' || m === 'gallery') set((s) => ({ ...s, mode: m })); },
  };
}
export type Analyzer = ReturnType<typeof createAnalyzer>;
export const read = (q: Analyzer) => get(q.state);

export function summary(items: Item[]) {
  const c = { done: 0, error: 0, left: 0, total: items.length };
  for (const i of items) {
    if (i.state === 'done') c.done++;
    else if (i.state === 'error') c.error++;
    else if (i.state === 'queued' || i.state === 'running') c.left++;
  }
  return c;
}
export const exportable = (items: Item[]) => items.filter((i) => i.state === 'done' && i.report);

// --- report copy ---

const LOSSY = new Set(['mp3', 'mp2', 'aac', 'opus', 'vorbis', 'ac3', 'eac3', 'wmav1', 'wmav2', 'wmapro', 'amr_nb', 'amr_wb']);
export const isLossyCodec = (c: string) => LOSSY.has((c || '').toLowerCase());

export const BADGE_TEXT = t('tools.analyzer.badge');
/** The "Fake lossless?" badge: a lossless container whose spectrum says lossy or upsampled. */
export const fakeBadge = (r: Report | null) => !!r && (r.verdict === 'likely_lossy' || r.verdict === 'upsampled') && !isLossyCodec(r.codec);

const NAMES: Record<string, string> = { flac: 'FLAC', alac: 'ALAC', mp3: 'MP3', aac: 'AAC', opus: 'Opus', vorbis: 'Vorbis', wavpack: 'WavPack', ape: 'APE', tta: 'TTA', ac3: 'AC-3', eac3: 'E-AC-3' };
export function codecName(c: string): string {
  const k = (c || '').toLowerCase();
  if (k.startsWith('pcm_')) return 'PCM';
  if (k.startsWith('dsd_')) return 'DSD';
  return NAMES[k] ?? (k ? k.toUpperCase() : '—');
}
const kHz = (hz: number) => `${+(hz / 1000).toFixed(1)} kHz`;

export function cutoffText(r: Report): string {
  if (!(r.cutoffHz > 0)) return '—';
  return r.cutoffConfidence < LOW_CONFIDENCE ? t('tools.analyzer.uncertain', { hz: fmtHz(r.cutoffHz) }) : fmtHz(r.cutoffHz);
}

export interface Verdict { tone: 'good' | 'bad' | 'plain'; title: string; detail: string }
export function verdict(r: Report): Verdict {
  const cut = cutoffText(r);
  if (isLossyCodec(r.codec)) return { tone: 'plain', title: t('tools.analyzer.v_lossy_file'), detail: t('tools.analyzer.v_lossy_file_d', { codec: codecName(r.codec), cut }) };
  switch (r.verdict) {
    case 'lossless': return { tone: 'good', title: t('tools.analyzer.v_lossless'), detail: t('tools.analyzer.v_lossless_d', { cut }) };
    case 'likely_lossy': return { tone: 'bad', title: t('tools.analyzer.v_lossy'), detail: r.encoderGuess ? t('tools.analyzer.v_lossy_d', { cut, guess: r.encoderGuess }) : t('tools.analyzer.v_lossy_d0', { cut }) };
    case 'upsampled': return { tone: 'bad', title: t('tools.analyzer.v_upsampled'), detail: t('tools.analyzer.v_upsampled_d', { rate: kHz(r.sampleRate), guess: r.encoderGuess || t('tools.analyzer.lower_rate') }) };
  }
  return { tone: 'plain', title: t('tools.analyzer.v_unknown'), detail: t('tools.analyzer.v_unknown_d') };
}

const db = (v: number, unit: string, sign = false) => (Number.isFinite(v) && v > -99 ? `${sign && v > 0 ? '+' : ''}${v.toFixed(1)} ${unit}` : '—');
export interface Fact { key: string; group: 'format' | 'level' | 'spectrum'; label: string; value: string }
export function facts(r: Report): Fact[] {
  const ch = r.channels === 1 ? t('tools.analyzer.mono') : r.channels === 2 ? t('tools.analyzer.stereo') : t('tools.analyzer.ch', { n: r.channels });
  const fmt = [codecName(r.codec), r.bits > 0 ? `${r.bits}-bit` : '', r.sampleRate > 0 ? kHz(r.sampleRate) : '', r.channels > 0 ? ch : ''].filter(Boolean).join(' · ');
  const dur = fmtSec(Math.round(r.durationS)) + (r.truncated ? ' ' + t('tools.analyzer.truncated') : '');
  const F = (key: string, group: Fact['group'], value: string): Fact => ({ key, group, label: t('tools.analyzer.f_' + key), value });
  return [
    F('format', 'format', fmt), F('bitrate', 'format', r.kbps > 0 ? `${r.kbps} kbps` : '—'), F('duration', 'format', dur),
    F('lufs', 'level', r.lufsI > -70 ? db(r.lufsI, 'LUFS') : '—'), F('truepeak', 'level', db(r.truePeakDb, 'dBTP', true)),
    F('peak', 'level', db(r.peakDb, 'dBFS', true)), F('rms', 'level', db(r.rmsDb, 'dBFS')), F('lra', 'level', Number.isFinite(r.lra) ? `${r.lra.toFixed(1)} LU` : '—'),
    F('cutoff', 'spectrum', cutoffText(r)), F('encoder', 'spectrum', r.encoderGuess || '—'),
  ];
}
