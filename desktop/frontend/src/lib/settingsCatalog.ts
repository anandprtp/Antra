// One table of every setting row (C6-R4): the settings screen renders from it and the command palette searches it.
// Task 7 fills CATALOG; Task 8 reads it.
export type SettingRow = {
  key: string; area: string; label: string;
  kind: 'switch' | 'segmented' | 'select' | 'number' | 'text' | 'template' | 'path' | 'app';
  values?: string[]; help?: string;
};
export const CATALOG: SettingRow[] = [];
