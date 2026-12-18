package selfupdate

// PublicKey is the release key's public half (base64, 32 bytes), from `go run ./cmd/relsign keygen`.
// Empty = in-app updates are off in this build. It is public by design; the private half lives only in the
// ANTRA_RELEASE_SIGNING_KEY GitHub Actions secret (and the owner's offline copy). docs/UPDATES.md.
// The release workflow refuses to publish a v* tag while this is empty or does not match the secret.
const PublicKey = "kpujxKR63MT2jF2IWuFk62zH111O4Af46k8Yul7QOWE="

// Repo is the public repository whose Releases the app reads.
const Repo = "anandprtp/Antra"
