# kino

[![CI](https://github.com/wnanbei/kino/actions/workflows/ci.yml/badge.svg)](https://github.com/wnanbei/kino/actions/workflows/ci.yml)

A minimal, distraction-free local video player for Android built with Go and [MyGo](https://github.com/egoist/mygo).

## Local Development

```bash
# Run Go static checks and race tests
gofmt -l .
go vet ./...
go test -race -count=1 ./...

# Build Android arm64 APK & AAB
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 build -platform android/arm64

# Install to a connected device
adb install -r build/android/kino-0.1.0.apk
```

## CI & Release

- **CI (`.github/workflows/ci.yml`)**: Runs on pushes/PRs to `main` (`gofmt`, `go vet`, `go test -race`, host build, and `android/arm64` APK/AAB build + `SHA256SUMS.txt` artifacts).
- **Release (`.github/workflows/release.yml`)**: Triggered by pushing a `v*` tag (e.g. `v0.1.0`) or via `workflow_dispatch`. Builds release APK/AAB packages and publishes them to GitHub Releases on tag pushes.
  - Optional GitHub Actions secrets for release keystore signing (falls back to debug signing when unset):
    - `ANDROID_KEYSTORE_BASE64`
    - `ANDROID_KEY_ALIAS`
    - `ANDROID_KEYSTORE_PASSWORD`
    - `ANDROID_KEY_PASSWORD` (optional, defaults to keystore password)
