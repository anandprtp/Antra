// Window chrome for the title strip (from Antra-GO's lib/api/window.ts), behind the same single door as the bindings.
import { WindowMinimise, WindowToggleMaximise, WindowIsMaximised, Quit, Environment } from './index';

export const FRAMELESS = true;

const safe = <T>(f: () => T, d: T): T => { try { return f(); } catch { return d; } };

export const minimise = () => safe(() => WindowMinimise(), undefined);
export const toggleMaximise = () => safe(() => WindowToggleMaximise(), undefined);
export const isMaximised = () => Promise.resolve(safe<Promise<boolean> | boolean>(() => WindowIsMaximised(), false)).catch(() => false);
export const quit = () => safe(() => Quit(), undefined);
/** 'windows' | 'darwin' | 'linux'; macOS keeps its own traffic lights, so the strip leaves room instead of drawing buttons. */
export async function platform(): Promise<string> {
  try { return (await Environment()).platform; } catch { return /Mac/.test(navigator.userAgent) ? 'darwin' : 'windows'; }
}
