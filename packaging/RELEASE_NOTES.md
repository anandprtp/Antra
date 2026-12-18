## Antra 3: rewritten in Go

Antra is now one native app. The Python engine is gone: metadata, matching, downloading, tagging and the library all run in Go, with the same features you had in Antra 2.

- **Sign in with a free Antra account** from your browser. Downloads use the Antra free lane (Deezer, Tidal, Amazon Music, Apple Music) plus YouTube Music, JioSaavn and NetEase, and the app shows what is left of your daily allowance.
- **Everything from Antra 2:** preview before you download, the queue (survives a restart), search, Discover, artist discographies, My Library (Spotify and Apple), auto-sync for tracked playlists, History, Downloaded Music with synced lyrics, the Audio Analyzer and spectrogram, Album Availability, podcasts, themes, the command palette, every tag and naming setting.
- **Bring your settings over:** on first start Antra offers to import your Antra 2 settings, history and tracked playlists. Your old files are not changed.
- **Supporters:** Dolby Atmos, Qobuz downloads and the faster lanes are in **Antra-GO**.

### Downloads

- `Antra-Windows.zip`: Windows 10+. Unzip and run `Antra.exe`; keep `ffmpeg.exe` and `fpcalc.exe` next to it.
- `Antra-macOS.dmg`: macOS, Apple Silicon.
- `Antra-macOS-Intel.dmg`: macOS, Intel.
- `Antra-Linux.flatpak`: Linux, nothing else to install (`flatpak install --user ./Antra-Linux.flatpak`).
- `Antra-Linux.AppImage`: Linux; needs `webkit2gtk-4.1` (Ubuntu/Debian `libwebkit2gtk-4.1-0`, Arch `webkit2gtk-4.1`, Fedora `webkit2gtk4.1`).
- `Antra.exe`, `*.app.tar.gz`, `latest.json(.sig)`: used by the in-app updater; download the zip/DMG/AppImage above instead.

From 3.0 on, Antra updates itself: it checks for a new version at start and every few hours, and installs only what the release key signed (Settings > About; the Flatpak is updated by Flathub).

<details>
<summary>macOS first launch</summary>

The build is not notarized. If macOS says it cannot verify Antra: open `Applications`, right-click `Antra`, choose `Open`, then `Open` again. If that is not offered, use `System Settings → Privacy & Security → Open Anyway`.

</details>

### Third-party software

Every build ships `ffmpeg` ([FFmpeg-Audio](https://github.com/anandprtp/FFmpeg-Audio), audio-only FFmpeg 9.1, LGPL 2.1 or later, with LAME and Opus) and `fpcalc` ([Chromaprint](https://github.com/acoustid/chromaprint) 1.6.1, LGPL 2.1 or later). Their source and licences are linked from `licenses/` in each download and from **Settings → About**.

Community: [Telegram](https://t.me/antraaverse) · [Discord](https://discord.gg/gAJ3QymUta) · support on [Patreon](https://patreon.com/AntraVerse)
