<p align="center">
  <img src="assets/features-header.svg" width="100%" alt="Antra Features"/>
</p>

<p align="center">
  <a href="README.md">← Back to README</a> &nbsp;·&nbsp;
  <a href="https://github.com/anandprtp/Antra/releases">Download</a> &nbsp;·&nbsp;
  <a href="https://patreon.com/AntraVerse">Support Development</a>
</p>

<br/>

---

## Multi-Source Audio Engine

Antra loads links from Spotify, Apple Music, Amazon Music, Tidal, Qobuz, Deezer, SoundCloud and YouTube Music, then finds each track on a free download source. For each track it walks a fixed ladder for the format you picked and stops at the first source that delivers the right file; every fallback and its reason goes to the activity log.

```
Source ladder (per track):

  Antra free lane  →  Tidal · Qobuz · Amazon Music · Deezer · Apple Music
  Direct sources   →  YouTube Music (Opus/MP3 only) · JioSaavn · NetEase
```

The free lane needs a free Antra account: sign in once from the app (it opens your browser). Downloads are counted against a daily free allowance; the app shows what is left. Supporter features (no daily limit, up to 4 downloads at once, Dolby Atmos, a full player and more) live in **Antra-GO**. See [Antra or Antra-GO?](README.md#antra-or-antra-go) for the full comparison.

---

## Download Source Selector

**Settings → Sources → Sources to skip** leaves any source out of the ladder (Deezer, Tidal, Amazon Music, Apple Music, YouTube Music, JioSaavn, NetEase, the NetEase FLAC site). The command palette (Ctrl+K) can toggle them too.

---

## ISRC-Based Exact Matching

Most tools match by title and artist and often grab the wrong version: a remaster, a radio edit, a regional pressing. Antra uses **ISRC codes** (the unique identifier of every recording) to guarantee you get the exact track from the exact release you requested.

When ISRCs are available, Antra uses them to match against source APIs directly. When they are not, it falls back to a scored similarity search with title-artist weighting.

---

## Explicit Version Preference

If the track you requested is the explicit (unedited) version, Antra will prefer it. Radio edits and censored versions are penalised in the match scoring and skipped when a clean result is the only option, keeping the rest of the queue searching until an explicit source is found.

Configurable in Settings: **Prefer explicit versions** (on by default).

---

## Strict Matching Mode

Opt-in safety mode for niche music. When enabled, Antra requires stronger confidence for non-ISRC matches and applies tighter post-download duration validation, preferring a clean failure over a risky wrong-audio save. Default is off so current behaviour is unchanged unless you opt in.

---

## Hi-Res Awareness

Pick **FLAC 24-bit** to ask every source for its hi-res master first, or **FLAC 16-bit** for CD quality. The file's real bit depth and sample rate are read back after download and shown in the job view, so a 16-bit file is never reported as 24-bit.

---

## Auto-Tagging

Every downloaded file is tagged automatically. No manual editing, no missing artwork, no "Track 01".

| Tag | Source |
|---|---|
| Title, Artist, Album, Track # | Spotify / Apple Music / Amazon metadata |
| Album artwork | Full-resolution cover from the streaming catalog |
| Release date | Full ISO date where available; year as fallback |
| Genre | Deezer album-level genre via ISRC, with MusicBrainz fallback |
| Composer | From the source metadata (Tidal, Deezer, Qobuz links) |
| Disc number | Correct disc tagging for multi-disc albums |
| Lyrics | LRCLIB synced lyrics, Genius / Musixmatch fallback |
| ISRC | Embedded for future matching |

Tags are written in the correct format for every container: ID3v2 for MP3, Vorbis comments for FLAC, MP4 atoms for M4A — fully readable by Windows Media Player, VLC, foobar2000, and all major media servers.

---

## Smart Library Organisation

Output is structured the way every media server expects:

```
~/Music/
  Artist Name/
    Album Name (Year)/
      101 - Track Title.flac
      102 - Track Title.flac
      cover.jpg
```

Downloads land directly inside the library root — no intermediate `Albums/` or `Playlists/` subfolders. All tracks use disc-prefixed numbering (`101`, `102`, ..., `201`, `202`, ...) so Plex, Navidrome, and Jellyfin always know which disc a track belongs to.

### Template-Based Filenames and Folders

Set your own naming scheme using tokens. Three template fields in Folder Settings:

| Template | Default | Example output |
|---|---|---|
| Single track filename | `{artist} - {title}` | `The Beatles - Come Together.flac` |
| Album track filename | `{track} - {title}` | `07 - Come Together.flac` |
| Folder structure | `{album_artist}/{year} - {album}` | `The Beatles/1969 - Abbey Road/` |

Available tokens: `{title}` `{artist}` `{album_artist}` `{album}` `{year}` `{track}` `{disc}` `{genre}` `{composer}` `{isrc}` `{codec}` `{bitrate}` `{quality}`

Each template field shows a live preview as you type. Click any token chip to insert it at the cursor position.

### Multi-Disc Handling

| Mode | Example |
|---|---|
| **Disc prefix** (default) | `2-05 - Track.flac` |
| **Offset 101/201** | `205 - Track.flac` |
| **Track only** | `05 - Track.flac` |

---

## Smart Deduplication

Antra builds an identity index of your library using ISRCs, track IDs, and normalised title+artist keys. Before downloading, it checks if a track already exists, even if it was saved under a different artist folder name or album edition.

### Library Mode Options

| Mode | Behaviour |
|---|---|
| **Smart Dedup** (default) | Skip a track if the same ISRC exists anywhere in your library. Saves storage. |
| **Full Albums** | Skip only if the file already exists in the same destination folder. Lets you own the same track across multiple album contexts. |

---

## Themes

11 built-in themes accessible from the full-screen theme picker (🎨 button in the header).

**Antra Originals:** Antra (default deep teal), Ember (warm amber), Ocean (deep navy), Graphite (monochrome), Sunset (magenta and gold), Linen (light mode)

**Service-Inspired:** Spotify, TIDAL, Qobuz, Deezer, Apple Music, Amazon Music

Each card shows three colour swatches, a name, and a description. Selecting a theme applies it instantly and saves it to config so it restores on next launch.

---

## Album Availability Studio

Paste a Spotify or Deezer album link to see country-by-country availability on a live world map. Shows full-access markets, partial access, region locks, label, UPC, and confirmed track counts. Useful for checking if a release is available in a specific territory before downloading.

Accessible from the 🌍 button in the header.

---

## My Library

Connect your Spotify and Apple Music accounts to browse and download your own library directly inside Antra — no copy-pasting URLs.

**One-click connect.** The "Connect Spotify Account" button opens your system browser, you log in, and Antra captures the session automatically (no manual cookie extraction). A manual paste field is still available as a fallback.

**Spotify library** shows your **Liked Songs**, algorithmic mixes (Discover Weekly, Daily Mixes, Release Radar, On Repeat…), all personal **playlists**, **saved albums**, and **followed artists**. Each section is collapsible. Click any card to download it; click a followed artist to open their discography.

**Apple Music library** shows your Saved Songs and all library playlists via a Spotify | Apple Music switcher at the top of the tab.

My Library is the default tab on launch.

---

## Auto-Sync / Scheduled Downloads

Keep playlists mirrored to your library automatically. Toggle auto-sync on any playlist card (the ↺ button), then set a schedule in Settings (time + days of week). Antra checks your tracked playlists on schedule, diffs against what it downloaded last time, and pulls **only the new tracks**. A "Sync Now" button runs it on demand.

---

## YouTube Music URLs

Paste a `music.youtube.com` link — single track, playlist, or album — and Antra resolves it through the same lossless source chain as a Spotify or Apple Music link. yt-dlp extracts the metadata (and ISRC where available); the actual audio comes from Tidal / Qobuz / Amazon / Deezer, so every quality tier (FLAC, ALAC, AAC, MP3) is supported.

---

## Artist Discography Download

Search for any artist by Spotify or Apple Music URL. Antra fetches their full discography and presents it grouped by release type.

- Browse **Albums**, **Singles**, **EPs and Compilations** separately
- Bulk-select or deselect entire groups with one click
- Queue individual albums or the full catalogue in one batch

---

## Download Queue

Links you add wait in a queue that survives a restart (interrupted jobs come back paused, ready to resume). Free downloads run one track at a time, which keeps the free lane fair for everyone.

---

## Rich Tracklist UI

When a URL is pasted, the full tracklist appears immediately before any download starts. For playlists with 1000+ tracks, rows appear progressively as pages load — you are not waiting for the full fetch to complete.

Each row shows the track title, artist, duration, and a real-time progress bar as the file downloads. The playlist header displays the cover art, type (ALBUM / PLAYLIST / SINGLE), artist, track count, total duration, and release date in the same layout as a streaming app.

When multiple URLs are queued in one session, a divider with the album cover and title separates each batch so you always know which tracks belong where.

A dedicated log panel (accessible via the 📋 button) shows verbose download output without disrupting the tracklist view.

---

## Failed Downloads Viewer

When a playlist or album finishes, any tracks that failed are collected into a dedicated **Failed (N)** panel below the tracklist — no scrolling to hunt for red rows. Retry a single track, **Retry All** (runs them one by one with live progress), or dismiss entries you don't care about. The panel collapses and auto-hides once everything is retried or dismissed.

---

## Synced Lyrics in the Player

The built-in player for downloaded tracks reads embedded LRC lyrics and shows a scrolling panel that auto-highlights the current line in sync with playback. Toggle it with the ♪ button; it appears automatically when a track has synced lyrics. Plain (unsynced) lyrics are shown too.

---

## Gateway Status and Network Check

A status dot in the title bar shows whether the Antra free lane is reachable. **Settings → Account → Network check** tests each host stage by stage and gives a plain-language reason and a report you can copy when something blocks the connection.

---

## Library History

Every completed download session is saved to history with its cover art thumbnail, album/playlist title, URL, track count, and timestamp, so you can quickly identify what you have downloaded without opening the folder.

---

## Built-in Audio Analyzer

Not sure if a file is genuinely lossless or an MP3 in a FLAC wrapper? Drop any audio file into the Analyzer.

**Spectrogram:** Full frequency spectrum view. A real FLAC recorded from lossless masters looks unmistakably different from a transcoded lossy file.

**Stats panel:**

| Metric | What it tells you |
|---|---|
| Peak dBFS | Loudest sample in the file |
| RMS dBFS | Average loudness |
| True Peak dBTP | Inter-sample peak (important for streaming delivery) |
| Integrated Loudness | LUFS over the full file |
| Loudness Range | LRA — dynamic range |
| Frequency Cutoff | Highest frequency with meaningful content |

**Quality badges** are assigned automatically: FLAC/ALAC files with a cutoff below 14 kHz are flagged as "Fake Lossless"; below 17 kHz as "Likely Transcode"; below 19.5 kHz as "Suspect Quality".

Supports batch analysis with gallery view, per-item removal, and a Clear All button.

---

## Podcast Downloads

Paste an Apple Podcasts or Spotify episode or show link. Antra finds the show's public RSS feed first and downloads the episode file from it; only when a show has no public feed does it use your own Spotify account (connected in **Settings → Spotify account**, through your browser or a pasted `sp_dc` cookie).

### Supported URLs

| URL type | Example |
|---|---|
| Single episode | `https://open.spotify.com/episode/4rOoJ6Egrf8K2IrywzwOMk` |
| Full show (all episodes) | `https://open.spotify.com/show/0ofXAdFIQQRsCYj9754UFx` |
| Apple Podcasts | `https://podcasts.apple.com/...` |

> Subscriber-only episodes (paywalled by the creator) cannot be downloaded.

### Output and tagging

Episodes are saved inside your library folder and tagged:

```
<Library>/
  Podcasts/
    Show Name/
      2024-03-15 - Episode Title.mp3
```

---

## Audio Format Options

| Mode | Output |
|---|---|
| **FLAC (best available)** | Highest lossless quality any source gives. |
| **FLAC 24-bit** | Hi-res sources first, CD quality only when no hi-res copy exists. |
| **FLAC 16-bit** | CD-quality lossless. |
| **ALAC** | Apple-compatible lossless (`.m4a`). |
| **AAC** | Native AAC first; lossless is converted only as a fallback. |
| **Opus** | Native Opus (YouTube Music) first. |
| **MP3** | Native MP3 first; lossless is converted only as a fallback. |

A lossy file from a lossless source is never accepted, and a lossy file is not re-encoded into a different lossy format: that source is refused and the next one is tried. YouTube Music and JioSaavn, which only have lossy audio, are converted at no more than their own bitrate.

---

## Platform Support

No Python and no runtime to install. Each build ships `ffmpeg` (audio-only, LGPL) and `fpcalc`; on Windows they are packed inside `Antra.exe`.

| Platform | Minimum | File |
|---|---|---|
| Windows | 10+ | `Antra.exe` |
| macOS | 11+ (Apple Silicon) | `Antra-macOS.dmg` |
| macOS | 11+ (Intel) | `Antra-macOS-Intel.dmg` |
| Linux | Any (with `webkit2gtk-4.1`) | `Antra-Linux.AppImage` |
| Linux | Any | `Antra-Linux.flatpak` |

---

## Tech Stack

```
App             →  Go 1.25 · Wails v2 (one process: metadata, matching, download, tagging)
Frontend UI     →  Svelte 5 · TypeScript · Vite
Audio tools     →  FFmpeg-Audio (LGPL, audio-only FFmpeg 9.1) · Chromaprint fpcalc
Packaging       →  wails build · AppImage · Flatpak · create-dmg
CI/CD           →  GitHub Actions on tag push: Windows, macOS ×2, Linux
```

---

