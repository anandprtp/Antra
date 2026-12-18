// The one support link of the free app (the public Antra app's own) (test_public_clean.cjs allows patreon links only here).
export const PATREON_URL = 'https://patreon.com/AntraVerse';
// The community links of the title strip and the sidebar (Star on GitHub, Patreon, Telegram, Discord). Only here may
// these hosts appear (test_public_clean.cjs); Telegram and Discord are the v2 app's own invites.
export const GITHUB_URL = 'https://github.com/anandprtp/Antra';
export const TELEGRAM_URL = 'https://t.me/antraaverse';
export const DISCORD_URL = 'https://discord.gg/gAJ3QymUta';
export const COMMUNITY = [
  { id: 'github', url: GITHUB_URL, icon: 'star' },
  { id: 'patreon', url: PATREON_URL, icon: 'heart' },
  { id: 'telegram', url: TELEGRAM_URL, icon: 'send' },
  { id: 'discord', url: DISCORD_URL, icon: 'messages-square' },
] as const;
