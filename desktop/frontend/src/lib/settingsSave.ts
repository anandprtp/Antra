// Pure helpers for the Settings screen's saving (tested by test_settings_save.cjs).

// number ranges normalize() enforces; padding is capped at 9 in the UI because Go's pad() is O(w^2) and only needs >= 1
export const RANGE: Record<string, [number, number, number]> = {
  track_number_padding: [1, 9, 1], embedded_artwork_size: [0, 10000, 100], local_artwork_size: [0, 10000, 100],
  jpeg_image_quality: [50, 100, 1], post_command_timeout: [1, 600, 1], verify_audio_threshold: [0.2, 0.45, 0.01],
};

// A typed number, clamped to its range; null for an empty or non-numeric field (the caller keeps the stored value).
export function parseNumber(key: string, raw: string): number | null {
  if (raw.trim() === '') return null;
  const n = Number(raw);
  if (!Number.isFinite(n)) return null;
  const [lo, hi] = RANGE[key] ?? [0, Infinity];
  const c = Math.min(hi, Math.max(lo, n));
  return key === 'verify_audio_threshold' ? c : Math.round(c);
}

// What Go stored, except the fields the user has typed into since the save began (their keystrokes win).
export function mergeStored<T extends Record<string, unknown>>(local: T, stored: T, dirty: Iterable<string>): T {
  const out = { ...stored };
  for (const k of dirty) if (k in local) (out as Record<string, unknown>)[k] = local[k];
  return out;
}

// One save in flight; a call made meanwhile runs once more afterwards with the latest state.
// run gets the keys changed since the last run and whether yet another run is already queued.
export function serialSaver(run: (keys: string[], more: () => boolean) => Promise<void>) {
  let busy = false, again = false;
  let keys = new Set<string>();
  return async function save(key: string) {
    keys.add(key);
    if (busy) { again = true; return; }
    busy = true;
    try {
      do {
        again = false;
        const batch = [...keys]; keys = new Set();
        await run(batch, () => again);
      } while (again);
    } finally { busy = false; }
  };
}
