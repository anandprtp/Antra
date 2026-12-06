// Strings (C6-R14): English only. Each view owns locales/en/<area>.json; they are merged here at import, keys
// prefixed by the file name (shell.json "back" -> "shell.back"). `{name}` substitution, plurals via key_one / key_other.
type Vars = Record<string, unknown>;
type Dict = Record<string, unknown>;

/** Flatten nested string tables into dotted keys. */
export function flatten(o: Dict, p = '', out: Record<string, string> = {}): Record<string, string> {
  for (const [k, v] of Object.entries(o)) {
    const key = p ? `${p}.${k}` : k;
    if (v && typeof v === 'object') flatten(v as Dict, key, out);
    else if (typeof v === 'string') out[key] = v;
  }
  return out;
}

/** A translator over the given area files (path -> table); the area is the file's base name. */
export function makeT(files: Record<string, Dict>) {
  const flat: Record<string, string> = {};
  for (const [file, table] of Object.entries(files)) flatten(table, file.replace(/^.*\//, '').replace(/\.json$/, ''), flat);
  const plural = new Intl.PluralRules('en');
  return (key: string, vars?: Vars): string => {
    let s = flat[key];
    if (s === undefined && vars && typeof vars.count === 'number') s = flat[`${key}_${plural.select(vars.count)}`] ?? flat[`${key}_other`];
    if (s === undefined) return key;
    return vars ? s.replace(/\{(\w+)\}/g, (m, n) => (n in vars ? String(vars[n]) : m)) : s;
  };
}

export const t = makeT(import.meta.glob('../locales/en/*.json', { eager: true, import: 'default' }) as Record<string, Dict>);
