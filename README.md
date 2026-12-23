<a href="#download">
  <picture>
    <source media="(max-width: 600px)" srcset="assets/readme/hero-phone.svg">
    <source media="(prefers-color-scheme: dark)" srcset="assets/readme/hero-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/readme/hero-light.svg">
    <img src="assets/readme/hero-light.svg" width="100%" alt="Antra downloading the album La mer: the cover fills from grey to colour track by track until all nine are saved as FLAC 24/96 in Music / Claude Debussy / La mer.">
  </picture>
</a>

<p align="center">
  <strong>Antra builds your music library from links.</strong><br>
  Paste an album, playlist or track from Spotify, Apple Music, Tidal, Qobuz, Deezer, Amazon Music, YouTube Music or SoundCloud. Antra finds a lossless copy, tags it, and files it in your music folder.
</p>

<p align="center">
  <a href="#download"><b>Download</b></a> &nbsp;·&nbsp;
  <a href="#how-it-works">How it works</a> &nbsp;·&nbsp;
  <a href="https://github.com/anandprtp/Antra-Go">Antra-GO</a> &nbsp;·&nbsp;
  <a href="https://discord.gg/gAJ3QymUta">Discord</a> &nbsp;·&nbsp;
  <a href="https://t.me/antraaverse">Telegram</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/library-dark.webp">
  <img src="assets/readme/library-light.webp" width="100%" alt="The Antra window showing Downloaded Music: a grid of album covers with titles, composers and years.">
</picture>

Free for Windows, macOS and Linux. One app, nothing else to install.

## Download

| Your computer | Download |
|:--|:--|
| Windows 10 or 11 | [**Antra.exe**](https://github.com/anandprtp/Antra/releases/latest/download/Antra.exe) |
| Mac with Apple silicon | [**Antra-macOS.dmg**](https://github.com/anandprtp/Antra/releases/latest/download/Antra-macOS.dmg) |
| Mac with Intel | [**Antra-macOS-Intel.dmg**](https://github.com/anandprtp/Antra/releases/latest/download/Antra-macOS-Intel.dmg) |
| Linux | [**Antra-Linux.AppImage**](https://github.com/anandprtp/Antra/releases/latest/download/Antra-Linux.AppImage) (needs `webkit2gtk-4.1`)<br>[**Antra-Linux.flatpak**](https://github.com/anandprtp/Antra/releases/latest/download/Antra-Linux.flatpak) (nothing else needed) |

Downloads need a free Antra account. Antra opens your browser to sign you in, so the app never sees your password. A free account has a daily download allowance.

<details>
<summary><b>First launch:</b> Windows or macOS says the app is not trusted</summary>

<br>

Antra is not signed with a paid developer certificate, so your computer warns you the first time. The source code is all in this repository.

**Windows.** If SmartScreen says *Windows protected your PC*, click **More info**, then **Run anyway**.

**macOS.** Drag Antra to Applications and open it. When macOS says it cannot check the app, open **System Settings → Privacy & Security**, scroll down and click **Open Anyway**. If macOS says the app is damaged, run this once in Terminal:

```sh
xattr -dr com.apple.quarantine /Applications/Antra.app
```

**Linux.** Make the AppImage executable (`chmod +x Antra-Linux.AppImage`), or install the Flatpak with `flatpak install --user Antra-Linux.flatpak`.

</details>

## How it works

### Paste and preview

Paste one link or many. Antra shows the cover, every track and its length before anything downloads, so you can untick what you don't want. Artist links open the full discography.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/preview-dark.webp">
  <img src="assets/readme/preview-light.webp" width="100%" alt="A pasted album link previewed: cover, title, composer, and nine selectable tracks with play buttons and lengths, above a Download now button.">
</picture>

### Download in the format you want

FLAC at 24-bit or 16-bit, ALAC, AAC, Opus or MP3. Antra downloads from Tidal, Qobuz, Amazon Music, Deezer and more, and tries the best sources for each format in turn, and each row shows where the track came from and at what quality. You can also pick the sources yourself and set their order.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/download-dark.webp">
  <img src="assets/readme/download-light.webp" width="100%" alt="The download queue: five of nine tracks done, each labelled FLAC 24/96 with its source, the sixth in progress with its size.">
</picture>

### A library that is already organised

Every file gets its cover, tags and lyrics, and lands in an Artist / Album folder. You choose how folders and files are named. Playlists can be saved as `.m3u` files, and the playlists you track in **My Library** download their new tracks by themselves.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/album-dark.webp">
  <img src="assets/readme/album-light.webp" width="100%" alt="A downloaded album open in Antra: large cover, title, composer and year, Play and Shuffle buttons, and the track list with lengths.">
</picture>

### Check what you have

The audio analyser draws a spectrogram of any file and tells you whether it is really lossless or was made from a lossy copy. The availability tool shows the countries where an album can be played.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/tools-dark.webp">
  <img src="assets/readme/tools-light.webp" width="100%" alt="The Tools screen: a drop zone for audio files next to two example spectrograms, one real lossless and one made from an MP3 with a flat ceiling near 16 kHz.">
</picture>

## Antra or Antra-GO?

[**Antra-GO**](https://github.com/antraverse/Antra-Go) is the app for Antra's supporters. It also plays your lossless and hi-res library, and adds Dolby Atmos and faster downloads. Antra stays free, and it is a good choice if one track at a time is fine for you.

|  | Antra (this app) | Antra-GO |
|:--|:--|:--|
| **Price** | Free | For supporters on [Patreon](https://www.patreon.com/cw/AntraVerse) |
| **Getting in** | A free Antra account; you sign in through your browser | A supporter key; one key works on three computers |
| **Downloads per day** | A daily allowance; the app shows what is left | Unlimited, no daily limit |
| **Downloads at once** | One track at a time | Up to 4 at once (you pick 1 to 4) |
| **Server accounts** | The shared free pool | Its own pools, apart from the free one (rolling out) |
| **When it is busy** | A fair queue: you may wait up to about 25 seconds for your turn | No free-lane queue. Expected to stay fast, but not guaranteed |
| **Status page** | [status.anandserver.cfd](https://status.anandserver.cfd/), Antra-Free tab coming | Same page, Antra-GO tab coming |
| **Sources and quality** | Lossless and hi-res from the same music services | The same, plus Dolby Atmos and a player to listen before you keep |
| **Open source** | Yes | No |

**Why Antra-GO is faster.** Antra downloads one track at a time, and when the free lane is busy you wait your turn in a short queue. Antra-GO downloads up to four tracks at once, so albums and playlists finish sooner. It is also moving to its own server accounts, apart from the free ones, so a busy free lane does not slow it down; that split is rolling out now.

**Only in Antra-GO.** Antra-GO is also a full music app, so it does a lot the free app does not:

- **A full player.** Play any song from the services before you keep it, with gapless playback, crossfade, loudness levelling, a 10-band equaliser, and word-timed lyrics with romanisation and translation.
- **Dolby Atmos.** Play and keep Atmos mixes, in their own folder if you like.
- **Hi-res upgrades.** Antra-GO looks for 24-bit versions of the 16-bit songs you kept and upgrades them.
- **Your own account.** Use your own Deezer, TIDAL or Qobuz login if you have one.
- **Casting.** Play to Chromecast and DLNA speakers on your network.
- **All your computers.** Control playback from another of your computers, hand a song over, listen together, and keep your playlists, likes and settings in sync.
- **Portable players.** Send kept songs to a Snowsky Disc, or to any player that shows up as a folder.
- **Other apps.** A built-in OpenSubsonic server for your library, and Lidarr support as an indexer and download client.
- **Your listening.** Hearts, 1 to 5 star ratings, smart playlists, listening stats, and scrobbling to Last.fm and ListenBrainz.
- **On your desktop.** A tray icon, global hotkeys and Discord presence.

Get Antra-GO on its [download page](https://go.anandserver.cfd/go/v1/get) once you have a key.

## Third-party software

Antra runs two helper programs as separate processes. On Windows they are packed inside `Antra.exe`.

- **ffmpeg**: an audio-only FFmpeg build ([FFmpeg-Audio](https://github.com/anandprtp/FFmpeg-Audio)), LGPL 2.1 or later, with LAME (LGPL) and Opus (BSD). The full source and build scripts are in that repository. To use your own build, put it next to Antra or set `ANTRA_FFMPEG`.
- **fpcalc**: [Chromaprint](https://github.com/acoustid/chromaprint), LGPL 2.1 or later, for the optional audio fingerprint check. Swap it the same way, or set `ANTRA_FPCALC`.

The licence texts ship with every build and are shown in **Settings → About**.

## Licence

Antra is source-available under the [Elastic License 2.0](LICENSE).

## Support Antra

Antra takes real time to build and keep running. If it is useful to you, you can support it on [Patreon](https://www.patreon.com/AntraVerse). Starring the repository gets you notified of new releases.

## Contributing

I am not looking for contributions at the moment, and pull requests may not be merged. If you find a bug or have an idea, [open an issue](https://github.com/anandprtp/Antra/issues) and I will look at it when I can.

## Disclaimer

This repository and its contents are provided strictly for educational and research purposes. The software is provided "as-is" without warranty of any kind, express or implied, as stated in the LICENSE file.

- No copyrighted content is hosted, stored, mirrored, or distributed by this repository.
- Users are solely responsible for ensuring that their use of this software is properly authorised and complies with all applicable laws, regulations, and third-party terms of service.
- This software is provided free of charge by the maintainer. If you paid a third party for access to this software in its original form from this repository, you may have been misled. Any redistribution or commercial use by third parties must comply with the terms of the repository license. No affiliation, endorsement, or support by the maintainer is implied unless explicitly stated in writing.
- Antra is an independent project. It is not affiliated with, endorsed by, or connected to any other project or version on other platforms that may share a similar name. The maintainer has no control over or responsibility for third-party projects.
- The author(s) disclaim all liability for any direct, indirect, incidental, or consequential damages arising from the use or misuse of this software. Users assume all risk associated with its use.
- If you are a copyright holder or authorised representative and believe this repository infringes upon your rights, please contact the maintainer with sufficient detail (including relevant URLs and proof of ownership). The matter will be promptly investigated and appropriate action taken, which may include removal of the referenced material.

## Thanks

To the day ones who brought ideas, feedback and tested the beta builds before everyone else: [@rafaelmolivebh](https://github.com/rafaelmolivebh), [@robarnoldio](https://github.com/robarnoldio) and [@mishrabiswajit](https://github.com/mishrabiswajit).

Album covers in the screenshots are public-domain works from [The Metropolitan Museum of Art](https://www.metmuseum.org/about-the-met/policies-and-documents/open-access).

<br>

<p align="center">
  <sub>Made by <a href="https://github.com/anandprtp">Hoshiyaar Singh</a> · <a href="https://github.com/anandprtp/Antra/issues">Report an issue</a> · <a href="https://discord.gg/gAJ3QymUta">Discord</a> · <a href="https://t.me/antraaverse">Telegram</a></sub>
</p>
