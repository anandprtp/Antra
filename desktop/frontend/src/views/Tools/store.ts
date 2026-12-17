// The analyzer's list lives across routes (a run keeps going while you look elsewhere). Real bindings through lib/api.
import { writable } from 'svelte/store';
import { createAnalyzer, type AnalyzerApi } from '../../lib/analyzer';
import { isMap, type MapName } from '../../lib/spectrogram';
import { go } from '../../lib/route';
import { Analyze, CancelAnalyze, AnalyzerPick, AnalyzerFolder, AnalyzerDropped, AnalyzerLocal } from '../../lib/api';

export const analyzer = createAnalyzer({ Analyze, CancelAnalyze, AnalyzerPick, AnalyzerFolder, AnalyzerDropped, AnalyzerLocal } as unknown as AnalyzerApi);

const KEY = 'antra.free.analyzer.colours';
const saved = typeof localStorage !== 'undefined' ? localStorage.getItem(KEY) : null;
export const colours = writable<MapName>(isMap(saved) ? saved : 'magma');
colours.subscribe((m) => { try { localStorage.setItem(KEY, m); } catch { /* private mode */ } });

/** Open a Downloaded Music file in the analyzer (Task 13 wires the button). */
export async function analyzeLocalFile(localId: string): Promise<boolean> {
  const n = await analyzer.local(localId);
  if (n) go('tools', 'analyzer');
  return n > 0;
}
