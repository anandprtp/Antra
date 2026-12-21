# In-app updates

Antra checks the public repo's GitHub Releases for a newer version, downloads it when you press **Update**,
checks it, swaps it in and offers **Restart now**. Nothing is installed that the release key did not sign.

## How it works

1. **Check** (at start + 15 s, then every 6 hours, while Settings > About "Check for updates" is on; or "Check now").
   The app reads `https://github.com/anandprtp/Antra/releases/latest/download/latest.json`. That URL always points
   at the newest release marked *latest*, which is never a pre-release. It is a plain download, not the GitHub
   REST API, so there is no 60-requests-per-hour API quota and no token. A 403/429 answer is treated as a rate
   limit: the app waits `Retry-After` (at least 1 hour) before it asks again.
2. **Verify the manifest**. The signature is read from the release the manifest names
   (`/releases/download/v<version>/latest.json.sig`), so two releases are never mixed. The app checks the Ed25519
   signature over the exact bytes of `latest.json` with the public key compiled into it
   (`desktop/internal/selfupdate/key.go`). Then it checks the content: the version is a plain `MAJOR.MINOR.PATCH`
   strictly newer than the running one (never the same, never a downgrade, never a pre-release), and each asset is
   a plain file name with a sha256 and a size.
3. **Download** (only after the user presses Update) from `.../releases/download/v<version>/<asset>`. Requests and
   redirects may only reach `github.com`, `objects.githubusercontent.com` and `release-assets.githubusercontent.com`
   over https. The bytes must match the signed size and sha256, or the file is deleted.
4. **Swap**. The running file is renamed to `<name>.old` (Windows allows renaming a running exe) and the new one
   takes its name. Any failure puts the old one back.
5. **Restart now** starts the new copy and waits up to 30 s for it to write a start marker
   (`%TEMP%/antra-update-<random>.ok`). If it does not, the new copy is stopped and the old one is put back.
   Restart is refused while a download job runs. On its next start the new copy removes the `.old` file.

Any failure leaves the running app as it was and shows plain copy (`update.problem.*`), never error text.
GitHub, a CDN or a network attacker can only withhold an update. They cannot make the app install a file.

| Platform | Asset the updater uses | What is replaced |
|---|---|---|
| Windows | `Antra.exe` (ffmpeg and fpcalc embedded) | `Antra.exe`, and with it the embedded ffmpeg/fpcalc |
| macOS arm64 / Intel | `Antra-macOS-arm64.app.tar.gz` / `Antra-macOS-Intel.app.tar.gz` | the whole `Antra.app` bundle |
| Linux AppImage | `Antra-Linux.AppImage` | the AppImage file (`$APPIMAGE`) |
| Linux Flatpak | none | nothing: in-app updates are **off**; Flathub updates it, and About says so |
| anything else (plain binary, read-only folder) | none | the bar offers the release page instead |

## One-time setup (owner)

1. Create the release key, **outside** the repository (the tool refuses a path inside a git checkout):

   ```
   cd desktop
   go run ./cmd/relsign keygen -out C:\Users\<you>\antra-release.key
   ```

   It prints only the public key. Keep the key file in your password manager plus one offline copy. If you lose
   it, every installed copy needs one manual reinstall.
2. Paste the printed public key into `desktop/internal/selfupdate/key.go` (`const PublicKey = "..."`) and commit.
   While it is empty, the updater is off and the release workflow refuses to publish a `v*` tag.
3. GitHub > repository Settings > Secrets and variables > Actions > **New repository secret**:
   name `ANTRA_RELEASE_SIGNING_KEY`, value = the single line in the key file.
4. Check that they match: `ANTRA_RELEASE_SIGNING_KEY=<line> go run ./cmd/relsign pubkey` prints the key.go value.

## Each release

Push a `v*` tag as before. For a stable tag (`v3.0.1`), the release job runs `relsign manifest`. It hashes
`Antra.exe`, the AppImage and both `.app.tar.gz` files, writes and signs `latest.json`, checks the result against
key.go, and uploads it with the assets. A pre-release tag (`v3.1.0-rc.1`) is published as a GitHub pre-release with
no manifest, so installed apps ignore it.

To pull a bad release, un-publish or delete it. The app never installs an older version, so ship the fix as a
higher version.

## If the key leaks

Make a new key, ship one release signed with the **old** key whose key.go holds the **new** public key, then
replace the secret and stop using the old key.

## Limits

- Builds are not code-signed. The first manual download shows Windows SmartScreen or macOS Gatekeeper
  ("Open Anyway" in System Settings > Privacy & Security). A file the updater downloads carries no
  quarantine or Mark-of-the-Web flag, so updates do not prompt again.
- Windows: `Antra.exe` carries ffmpeg and fpcalc inside it (`internal/bundled`) and unpacks them to `%LOCALAPPDATA%\Antra\bin\<hash>`, so an update brings its own ffmpeg. An `ffmpeg.exe` placed next to `Antra.exe` still wins.
- If the user quits instead of pressing Restart now, the new version simply starts next time. The 30-second start
  check only runs on Restart now.

## Testing without publishing

`go test ./internal/selfupdate ./cmd/relsign .` covers tampered and garbage manifests, a wrong key, a missing
signature, a pre-release, malformed JSON, a bad sha256 or size, an interrupted or cancelled download, a 403/429
rate limit, off-host redirects, older and same versions, unsafe `.app.tar.gz` entries, and a relaunch that works,
crashes or hangs. Frontend: `node test_update.cjs` and `node test_update_negctl.cjs`.

Live cycle on Windows (a fake release server on loopback, reachable only in a `-tags updatetest` build. Release
builds do not contain `app_update_testhook.go`):

```
cd desktop
wails build -clean -tags updatetest -ldflags "-X main.version=3.0.1"   # the "new" build -> srv/download/v3.0.1/Antra.exe
wails build -clean -tags updatetest -ldflags "-X main.version=3.0.0"   # the "old" build -> a writable test folder
go run ./cmd/relsign keygen -out <scratch>/test.key                    # throwaway key
ANTRA_RELEASE_SIGNING_KEY=$(cat <scratch>/test.key) go run ./cmd/relsign manifest -any-key -version 3.0.1 -out <scratch> windows/amd64=srv/download/v3.0.1/Antra.exe
# then: srv/latest/download/latest.json and srv/download/v3.0.1/latest.json.sig
python -m http.server 8765 --bind 127.0.0.1 --directory srv
ANTRA_UPDATE_TEST_URL=http://127.0.0.1:8765 ANTRA_UPDATE_TEST_KEY=<test public key> ANTRA_UPDATE_TEST_SOON=1 <test folder>/Antra.exe
```

Afterwards, restore `desktop/go.mod` and `desktop/frontend/dist/.gitkeep` (wails rewrites them).
