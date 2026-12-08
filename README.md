# kino

[![Release](https://github.com/wnanbei/kino/actions/workflows/release.yml/badge.svg)](https://github.com/wnanbei/kino/actions/workflows/release.yml)

A minimal, distraction-free local video player for Android built with Go and [MyGo](https://github.com/egoist/mygo).

## Local Development

```bash
# Run Go static checks and race tests
gofmt -l .
go vet ./...
go test -race -count=1 ./...

# Build Android arm64 APK & AAB (uses ~/.config/kino/signing.env if present, matching GitHub Releases)
./scripts/build-android.sh

# Install to a connected device
adb install -r build/android/kino-0.2.0.apk
```

## CI & Release

- **Release (`.github/workflows/release.yml`)**: Triggered exclusively on pushing a `v*` tag (e.g. `v0.1.0`). Runs `gofmt`, `go vet`, and `go test -race`, builds release `android/arm64` APK/AAB packages + `SHA256SUMS.txt`, and publishes them to GitHub Releases.
  - Optional GitHub Actions secrets for release keystore signing (falls back to debug signing when unset):
    - `ANDROID_KEYSTORE_BASE64`
    - `ANDROID_KEY_ALIAS`
    - `ANDROID_KEYSTORE_PASSWORD`
    - `ANDROID_KEY_PASSWORD` (optional, defaults to keystore password)
