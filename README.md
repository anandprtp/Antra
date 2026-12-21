<p align="center">
  <img src="assets/antra-flow.svg" width="100%" alt="Paste a link, Antra resolves it across six sources, you get a tagged lossless file."/>
</p>

<p align="center">
  <img src="assets/antra-showcase.svg" width="100%" alt="The Antra desktop app previewing a playlist, and the Antra website showing a live download."/>
</p>

<p align="center">
  <sub>🌐 Running live at <a href="https://antra.hoshi.cfd/">antra.hoshi.cfd</a></sub>
</p>

<p align="center">
  <strong>A desktop music library builder that turns Spotify, YouTube Music, Apple Music, Amazon Music, Tidal, Qobuz, and Deezer links into a fully tagged local library in FLAC, ALAC, AAC, Opus or MP3.</strong>
</p>

<h3 align="center">
  Want a player too? <a href="https://github.com/anandprtp/Antra-Go">Antra-GO</a> plays lossless and hi-res, made for Antra's supporters
</h3>

<p align="center">
  <a href="https://github.com/anandprtp/Antra/releases"><img src="https://img.shields.io/github/v/release/anandprtp/Antra?color=0ea5e9&label=latest&style=flat-square&labelColor=0d1117"/></a>
  <img src="https://img.shields.io/badge/Windows%20·%20macOS%20·%20Linux-supported-0ea5e9?style=flat-square&labelColor=0d1117"/>
  <a href="https://t.me/antraaverse"><img src="https://img.shields.io/badge/Community-Telegram-26A5E4?style=flat-square&labelColor=0d1117&logo=telegram&logoColor=white"/></a>
  <a href="https://discord.com/invite/gAJ3QymUta"><img src="https://img.shields.io/badge/Community-Discord-5865F2?style=flat-square&labelColor=0d1117&logo=discord&logoColor=white"/></a>
</p>

<p align="center">
  <a href="https://github.com/anandprtp/Antra/releases">
    <img src="https://img.shields.io/badge/⬇_Download_Latest_Release-0ea5e9?style=for-the-badge&labelColor=0d1117"/>
  </a>
  &nbsp;
  <a href="FEATURES.md">
    <img src="https://img.shields.io/badge/✦_Feature_Guide-7DD3FC?style=for-the-badge&labelColor=0d1117"/>
  </a>
</p>

---

## What it is

Antra is a desktop music library manager. It helps you bring tracks into a tidy local library — automatically tagged with full metadata (title, artist, album, artwork, genre, and lyrics) and filed into a clean `Artist / Album` folder structure that works out of the box with media servers like Navidrome, Jellyfin, and Plex.

Built-in themes let you set the look and feel from Settings.

Written in Go. No Python, no setup: unzip or install and run. Sign in with a free Antra account (in your browser) and paste a link.

```
Formats:  FLAC (16 or 24-bit) · ALAC · AAC · Opus · MP3
Output:   Auto-tagged · artwork + lyrics · media-server ready
```

→ **[Feature guide](FEATURES.md)**

---

## Install

Download the build for your platform from [Releases](https://github.com/anandprtp/Antra/releases) and run it. No installation required.

| Platform | File |
|---|---|
| Windows 10+ | `Antra-Windows.zip` (unzip, keep `ffmpeg.exe` and `fpcalc.exe` next to `Antra.exe`) |
| macOS 12+ (Apple Silicon) | `Antra-macOS.dmg` |
| macOS 12+ (Intel) | `Antra-macOS-Intel.dmg` |
| Linux | `Antra-Linux.AppImage` (needs `webkit2gtk-4.1`) or `Antra-Linux.flatpak` (nothing else to install) |

> **Windows Defender flag?** False positive — packaged app bundles sometimes trip AV heuristics. The full source is in this repository and is auditable.

---

## Quick start

1. Launch Antra and sign in with your free Antra account (the app opens your browser; no password is typed into the app)
2. Pick your music library folder
3. Choose your preferred output format
4. Paste one or more links, preview, and press **Download now**

> Supporters: Dolby Atmos, Qobuz downloads and the faster lanes are in **Antra-GO**, not in this free app.

Everything is fetched, tagged, and filed into the right folder automatically.

---

## Third-party software

Antra ships two helper programs next to itself and runs them as separate processes:

- **ffmpeg**: an audio-only FFmpeg 9.1 build ([FFmpeg-Audio](https://github.com/anandprtp/FFmpeg-Audio)), LGPL 2.1 or later, with LAME (LGPL) and Opus (BSD). Full source and build scripts are in that repository. You can swap in your own build: put it next to Antra or set `ANTRA_FFMPEG`.
- **fpcalc**: [Chromaprint](https://github.com/acoustid/chromaprint) 1.6.1, LGPL 2.1 or later, for the optional audio fingerprint check. Swap it the same way, or set `ANTRA_FPCALC`.

The licence texts ship with every build (`licenses/`) and are shown in **Settings → About**.

---

## Keep Antra alive

Antra takes real time to maintain and improve. If it's useful to you, consider becoming a patron:

<p align="center">
  <a href="https://www.patreon.com/AntraVerse">
    <img src="https://img.shields.io/badge/Support_on_Patreon-F96854?style=for-the-badge&logo=patreon&logoColor=white" alt="Support Antra on Patreon"/>
  </a>
</p>

---

> [!TIP]
> Star the repo to get notified about new releases directly from GitHub.

---

## Contributing

Thank you for your interest in contributing to Antra. At this time I am not actively looking for contributions, and pull requests may not be merged into the main codebase. I appreciate the thought and effort behind them regardless.

If you have found a bug or have a feature idea, feel free to open an issue and I will take a look when I can.

---

## Disclaimer

This repository and its contents are provided strictly for educational and research purposes. The software is provided "as-is" without warranty of any kind, express or implied, as stated in the LICENSE file.

- No copyrighted content is hosted, stored, mirrored, or distributed by this repository.
- Users are solely responsible for ensuring that their use of this software is properly authorised and complies with all applicable laws, regulations, and third-party terms of service.
- This software is provided free of charge by the maintainer. If you paid a third party for access to this software in its original form from this repository, you may have been misled. Any redistribution or commercial use by third parties must comply with the terms of the repository license. No affiliation, endorsement, or support by the maintainer is implied unless explicitly stated in writing.
- Antra is an independent project. It is not affiliated with, endorsed by, or connected to any other project or version on other platforms that may share a similar name. The maintainer has no control over or responsibility for third-party projects.
- The author(s) disclaim all liability for any direct, indirect, incidental, or consequential damages arising from the use or misuse of this software. Users assume all risk associated with its use.
- If you are a copyright holder or authorised representative and believe this repository infringes upon your rights, please contact the maintainer with sufficient detail (including relevant URLs and proof of ownership). The matter will be promptly investigated and appropriate action taken, which may include removal of the referenced material.

---

## Shoutout to the Day Ones

Huge thanks to these folks for bringing new ideas, feedback, and testing the beta builds before everyone else:

<p align="center">
  <a href="https://github.com/rafaelmolivebh">@rafaelmolivebh</a> &nbsp;·&nbsp;
  <a href="https://github.com/robarnoldio">@robarnoldio</a> &nbsp;·&nbsp;
  <a href="https://github.com/mishrabiswajit">@mishrabiswajit</a>
</p>

---

<p align="center">
  <sub>Built with ❤️ by <a href="https://github.com/anandprtp">Hoshiyaar Singh</a> · <a href="https://github.com/anandprtp/Antra/issues">Report an Issue</a> · <a href="https://t.me/antraaverse">Telegram</a> · <a href="https://discord.gg/gAJ3QymUta">Discord</a></sub>
</p>
