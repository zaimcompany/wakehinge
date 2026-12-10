# Contributing to WakeHinge

Bug reports, hardware test results, translations and code contributions are welcome in English or Turkish. Use an issue to describe what you tried, which operating system and WakeHinge version you used, and what happened. For sleep or lid problems, include the power source and the status shown in the app. [Open an issue](https://github.com/zaimcompany/wakehinge/issues/new/choose) · [Private security reports](SECURITY.md)

## Run the core tests

To scan staged changes before each commit, install Gitleaks and run `git config --local core.hooksPath .githooks` in your clone. The same scanner runs in CI against Git history. Keep local session files, credentials and signing material outside the repository. [Gitleaks](https://github.com/gitleaks/gitleaks)

Install Go 1.24 or later. From the repository root, run the following on the platform you are changing. The Go test runner selects the platform-specific tests automatically.

```sh
go test ./...
go vet ./...
```

To run the local service in the foreground on macOS or Linux, quit any running WakeHinge session first, then use the following command. Press Ctrl+C to stop it.

```sh
go run ./cmd/wakehinge --service
```

The native interface ships in the release packages. The service listens on the loopback interface and creates session credentials in the current user’s application configuration directory.

## Build the desktop packages

Run the packaging script on macOS with Go, Xcode Command Line Tools or Xcode, `zip`, `tar`, `gzip` and either `dpkg-deb` or a running Docker engine. The script uses Apple’s Swift compiler and icon tools and cross-compiles the Go components for x86-64 and Arm64.

```sh
./scripts/build-release.sh
(cd dist && shasum -a 256 -c SHA256SUMS)
```

The `dist/` directory contains native macOS and Windows ZIPs, Linux portable archives and Debian packages. To test installation, use the package for your own system and follow the installation steps in the README. [Install WakeHinge](README.md#install)

Each package carries the Go toolchain’s license and patent grant plus notices for third-party components in the compiled standard library. Review the additional notices when changing toolchain versions or dependencies. [Additional notices](scripts/third-party-notices.txt)

## Test a change

For changes to power handling, start a manual session, confirm the status in the native window, stop it and check that protection is released. For a change to lid handling, run a local task that records timestamps, close the physical lid, and compare its records with the system sleep log after reopening. State whether the device was on battery or external power.

For an integration change, connect the tool, start and finish a job and confirm that it appears and disappears in WakeHinge. Disconnect the tool and check that other hooks in its user settings remain intact. Remove API keys and local session identifiers from any output you share.

Send a focused pull request with the user-visible change, the operating systems tested and any hardware behavior you could not verify. Include screenshots for changes to the native controls and update the English and Turkish README when the documented behavior changes.

## Releases

The CI workflow builds the desktop packages and runs native tests on macOS, Windows and Linux. To prepare a release, update `cmd/wakehinge/VERSION` and write its GitHub release notes in `docs/releases/<version>.md`. The local build reads this version by default. When a matching version tag such as `v0.4.0` is pushed, the release workflow runs CI, verifies the uploaded assets against the build’s SHA-256 digests and publishes the release. [CI workflow](.github/workflows/ci.yml) · [Release workflow](.github/workflows/release.yml)

## Project website and GitHub profile

Build the English and Turkish pages locally with `python3 scripts/build-pages.py dist/pages`. Run `python3 -m http.server 8000 --bind 127.0.0.1 --directory dist/pages` and open `http://127.0.0.1:8000` to preview them.

When setting up the public `zaimcompany/wakehinge` repository, select **Settings → Pages → Build and deployment → Source → GitHub Actions**. The project URL is `https://zaimcompany.github.io/wakehinge/`. Check that both language pages load after the first deployment, then use that URL for the repository’s **About → Website**. [GitHub Pages setup](https://docs.github.com/en/pages/getting-started-with-github-pages/configuring-a-publishing-source-for-your-github-pages-site)

For **About → Description**, use “Keep your laptop awake while AI tasks run. A free desktop app for macOS, Windows and Linux.” Suggested topics are `desktop-app`, `power-management`, `macos`, `windows`, `linux` and `ai-tools`. Upload the 1280 × 640 sharing image under **Settings → Social preview**. [Social preview](assets/brand/social-preview.png)
