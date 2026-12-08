# Video Downloader for MyGo

[![Go Version](https://img.shields.io/github/go-mod/go-version/fazi-gondal/video-downloader-mygo)](https://go.dev/)
[![License](https://img.shields.io/github/license/fazi-gondal/video-downloader-mygo)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/fazi-gondal/video-downloader-mygo/ci.yml?branch=main&label=CI)](https://github.com/fazi-gondal/video-downloader-mygo/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/fazi-gondal/video-downloader-mygo.svg)](https://pkg.go.dev/github.com/fazi-gondal/video-downloader-mygo)

This Project is also Listed on

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/video-downloader)

**Current release:** `v3.5.0`

Native desktop video downloader built with [Go](https://go.dev/), [MyGo](https://mygo.egoist.dev/), [yt-dlp](https://github.com/yt-dlp/yt-dlp), and [FFmpeg](https://ffmpeg.org/). The application analyzes videos and playlists, lets users choose quality, audio, subtitles, and containers, manages downloads in a queue, converts local media, and stores download history.

This project is the native Go/MyGo rewrite of [Video-Downloader](https://github.com/fazi-gondal/Video-Downloader), the original Flet/Python application by Fazi Gondal.

## Contents

- [Features](#features)
- [Requirements](#requirements)
- [Install prebuilt releases](#install-prebuilt-releases)
- [Run from source](#run-from-source)
- [Build and package](#build-and-package)
- [Bundled tools](#bundled-tools)
- [Using the application](#using-the-application)
- [Configuration](#configuration)
- [Architecture](#architecture)
- [GitHub Actions](#github-actions)
- [Testing and verification](#testing-and-verification)
- [Troubleshooting](#troubleshooting)
- [Project files](#project-files)
- [Contributing](#contributing)
- [License](#license)

### Screenshots

### Main Window & URL Extraction

| Light Mode | Dark Mode |
| :---: | :---: |
| ![home](/resources/home.png) | ![home](/resources/home-dark.png) |

### Download Configuration & Multi-Track Selection

| History | Multi-Audio & Subtitle Picker |
| :---: | :---: |
| ![history](/resources/history-dark.png) | ![audio](/resources/audio.png) |

### Format Explorer Table & Settings

| Format Explorer | Settings & Dependency Inspector |
| :---: | :---: |
| ![convert](/resources/convert.png) | ![setting](/resources/setting-dark.png) |

## Features

### Home and media analysis

- Native MyGo desktop UI with the operating system title bar.
- MyGo Glass surfaces across the navigation, toolbar, settings cards, and
  primary panels. The built-in material is rendered on Windows, macOS, and
  Linux; its translucency lets content beneath each surface show through.
- URL analysis for individual videos and playlists through yt-dlp.
- Press **Enter** in the Home URL field to start analysis without clicking the
  Analyze button.
- Direct one-click HD downloads for TikTok, Instagram, X/Twitter, and YouTube Shorts. The metadata card provides the download action without a quality picker and without browser cookies.
- ARY Plus episode and series downloads through the native resolver, with a user-provided API key.
- Video thumbnail loading with bounded, validated image decoding.
- Human-readable media title, uploader, duration, extractor, audio-track, and subtitle information.
- Playlist selection with select-all, select-none, persistent per-entry checkboxes, and batch progress.
- Lazy format loading so initial analysis can remain fast.

### Download configuration

- Video + audio, video-only, and audio-only modes.
- Resolution presets from best quality through 360p.
- MP4, MKV, and WebM container selection when the selected media allows it.
- Format explorer with format ID, resolution, frame rate, codec, and size information.
- Explicit video or audio format choices are preserved when yt-dlp builds the final selector; reset to Auto to return to automatic container-aware selection.
- VP9 preference is managed centrally from Settings and falls back automatically when VP9 is unavailable.
- YouTube 360° videos prefer equirectangular streams; packed mesh streams are excluded from automatic and manual video choices.
- YouTube downloads use a public embedded client by default and do not require browser cookies. Browser-cookie import remains optional in Network settings.
- TikTok, Instagram, X/Twitter, and YouTube Shorts downloads bypass configured browser cookies and download the best available video/audio stream as MP4. A watermark already embedded in a source video cannot be removed by the downloader.
- Combined final-size estimate based on the physical video/audio streams that will be downloaded, their sizes or bitrates, duration, and selected tracks.
- Approximate estimates are marked with `~`; container overhead, metadata, thumbnails, subtitles, and remuxing can change the final file size.
- Download folder picker.
- Thumbnail and metadata embedding options.
- Settings sliders for concurrent downloads (1–16) and per-download fragments
  (1–32); changes take effect after saving.

### Multiple audio tracks

- Default, All, and Custom audio-track modes.
- One best Opus track is kept per language; bitrate/quality variants of the same language are not shown as separate tracks.
- The audio-track selector is shown only when the analyzed media provides multiple languages.
- Human-readable language labels while preserving yt-dlp language/format IDs internally.
- Individual audio-track labels include an approximate contribution to the final size when metadata permits.
- Responsive three-column custom picker with a bounded vertical scroll area.
- Multiple audio tracks automatically require MKV and disable incompatible container choices.
- Audio-track selection is passed to yt-dlp with multistream support.

The size shown on the configuration page sums the selected physical stream
payloads once. If an automatic fallback is already a combined video+audio
stream, its embedded audio is not counted a second time. Custom multi-audio
selection adds only the checked tracks. If yt-dlp does not report an exact
stream size, the app estimates it from bitrate and duration and displays `~`.

### Subtitles

- None, All, and Custom subtitle modes.
- Only subtitle languages reported as available for the analyzed media are shown.
- Only creator-provided subtitles are shown and downloaded; YouTube automatic captions are excluded.
- Human-readable labels such as English, Hindi, German, and Urdu.
- Custom subtitle languages are sent to yt-dlp using their original codes.
- Multiple subtitles automatically require MKV.
- Subtitles are converted to SRT before embedding for better player compatibility.
- Temporary subtitle sidecars are removed after successful embedding.
- Subtitle HTTP 429 failures do not discard an otherwise successful video/audio download; the UI shows a warning for missing subtitles.

### Download queue

- Concurrent worker queue with configurable worker count.
- Pause, resume, cancel, retry, and clear-finished actions. Paused yt-dlp partial files are preserved and resumed instead of restarting from zero, including after closing and reopening the app.
- Closing while downloads are pending or active opens a custom Nocturnal Studio modal to **Keep downloading**, **Minimize to tray** (running in the background with a system-tray menu), **Pause and close**, or **Cancel downloads and close**. Paused tasks reappear in the Downloads list on the next launch.
- Thumbnail cards with video/audio fallback icons.
- Status pills for preparing, pending, downloading, processing, paused, completed, failed, and cancelled states.
- Determinate progress from downloaded/total bytes or percentage.
- Downloaded bytes, total bytes, approximate-total marker, speed, and ETA.
- Unknown values are shown as calculating/unknown instead of being silently hidden.
- Separate processing state for stream merging, post-processing, and remuxing so a completed stream does not look like a completed file.
- Show completed files in the operating-system file manager.

### Converter

- Drag-and-drop and native file picker input.
- Audio extraction and video conversion targets.
- Audio bitrate choices of 128, 192, 256, and 320 kbps for lossy MP3, M4A, AAC, and Opus output.
- Lossless FLAC and WAV output intentionally ignores the bitrate selection.
- Container-aware video codec defaults for MP4, MKV, WebM, AVI, MOV, and TS targets.
- FFmpeg-backed conversion queue.
- Lossless remux when source and target containers are compatible.
- Re-encode fallback when a remux is not safe.
- Progress, cancellation, errors, output path, and show-in-folder action.

### History, settings, updates, and about

- JSON-backed history for completed, failed, and cancelled tasks.
- History search and filters for `All`, `Video`, `Audio`, and `Error`.
- Re-download, open-folder, delete-entry, refresh, and clear-all actions.
- Re-download preserves the original resolution/frame-rate limits and selected
  format IDs. For older history entries, it reads the existing output's video
  height when that file is still available. If quality cannot be recovered, the
  app stops instead of silently queuing the best available quality.
- **In-app auto-updates** via `mygo.Updater`: signed GitHub release checks on startup (when enabled), **Settings → Updates** toggles (automatic checks and automatic downloads), and a **Check for Updates…** tray menu item. Available updates open a custom Nocturnal Studio modal with version comparison, release notes, download progress bar, **Skip version**, and one-click relaunch.
- Settings for download folder, concurrency, fragments, proxy, cookies, rate limiting, headers, subtitles, multi-audio, metadata, thumbnails, VP9, theme, updates, and conversion defaults.
- Glass-backed settings cards, including discrete performance sliders with
  current values shown.
- Light, dark, and system theme choices.
- About page with project links, technology list, and license information.

## Requirements

### Build requirements

- Go **1.27.3** or a compatible Go 1.27 toolchain. The version is declared in `go.mod`.
- Git.
- MyGo CLI **v1.0.0-beta.6**, pinned as a Go tool in `go.mod` (Linux uses GTK 4 + Vulkan).
- A C compiler is not required for normal MyGo builds; CI sets `CGO_ENABLED=0`.

### Runtime requirements

- Release packages include `yt-dlp`. Windows and Linux packages also include
  static `ffmpeg`/`ffprobe` for merging, post-processing, and conversion.
- macOS packages use the FFmpeg you install or one installed from the Home
  setup card (Homebrew or a pinned static build). The app finds it in its managed
  directory, on `PATH`, or through the path field in Settings → Tools.
- Local source runs can use the bundled platform directory or matching tools on
  `PATH`.
- Internet access for media extraction and remote thumbnails.
- On Linux, the native MyGo runtime libraries required by the distribution format, including GTK/WebKit dependencies where they are not already installed by the package manager.

The application uses an explicit path from Settings first. For FFmpeg and
FFprobe it then prefers its app-managed install, then the bundled copy, then the
system; for yt-dlp it uses the newest of the app-managed, bundled, and system
copies. See [Bundled tools](#bundled-tools) and
[docs/design/tool-resolution.md](docs/design/tool-resolution.md).

yt-dlp can be updated from Settings → Tools without reinstalling the app. The
update is fetched from a signed manifest channel, verified with an embedded
Ed25519 public key, checksum-checked, self-checked, and installed into the
app-managed directory with rollback. The default source is a
`yt-dlp-channel` release; a fork can point the update-source field at its own
channel. See [Signed yt-dlp updates](docs/design/yt-dlp-updates.md).

## Install prebuilt releases

Release artifacts are published from version tags by `.github/workflows/release.yml`.

### Windows

1. Download the Windows setup executable from the GitHub Releases page.
2. Run the installer.
3. If Windows SmartScreen warns about an unsigned build, use **More info** and verify that the file came from the intended release before continuing.

The Windows release includes the application executable and bundled yt-dlp/FFmpeg tools when the release workflow completes successfully.

### Linux

Preferred options:

- Install the generated `.deb` package on Debian/Ubuntu-based systems.
- Extract the `.tar.gz` archive and run the included `install.sh`.

The Linux archive may require GTK/WebKit runtime packages on minimal distributions. The package manager version is preferred because it can declare system dependencies.

### macOS

The current release workflow targets macOS arm64. Local builds can also target macOS amd64 when run on a compatible environment. The macOS package bundles yt-dlp only; it uses the FFmpeg you install (Homebrew, MacPorts, or a static build) so the installer stays small and a broken bundled dylib cannot shadow a working copy.

**No paid Apple Developer account is required to use the app.** Release packages are ad-hoc signed unless the repository owner configures Developer ID signing. On first launch, open **System Settings → Privacy & Security**, scroll to **Security**, and choose **Open Anyway** for Video Downloader (or right-click the app and choose **Open**). Locally built apps are not quarantined. Developer ID signing and notarization are optional for maintainers; see [BUILD.md](BUILD.md#macos).

## Run from source

Clone the repository and enter the project directory:

```bash
git clone https://github.com/fazi-gondal/video-downloader-mygo.git
cd video-downloader-mygo
```

Use the pinned dependency graph. Do not run `go get github.com/egoist/mygo@latest` as part of normal setup because it changes the tested version:

```bash
go mod download
go run .
```

For MyGo development mode with live rebuilding:

```bash
go tool mygo dev
```

On Windows, these commands work from PowerShell. The bundled-tool helper is a Bash script; use Git Bash, WSL, or another Bash environment when running it locally.

## Build and package

The complete build instructions are in [BUILD.md](BUILD.md). Common commands are:

```bash
# Native application build for the current/default target.
go tool mygo build

# Explicit targets. MyGo can cross-compile native UI targets without cgo.
go tool mygo build -platform windows/amd64
go tool mygo build -platform linux/amd64
go tool mygo build -platform linux/arm64
```

Artifacts are written below `build/`, as configured by `mygo.json`:

- Windows executable and NSIS installer.
- Linux executable, Debian package, tarball, and `install.sh`.
- macOS app and disk image when built on macOS with the required signing/image tooling.

Before packaging a release, download the matching helper tools:

```bash
bash scripts/fetch-tools.sh windows-amd64
bash scripts/fetch-tools.sh linux-amd64
# Or fetch every supported helper directory:
bash scripts/fetch-tools.sh all
```

Do not commit downloaded binaries from `resources/*/bin/`; they are ignored intentionally because FFmpeg archives are large.

## Bundled tools

`resources/README.md` describes the resource layout and resolution order. The expected development layout is:

```text
resources/
  icon.png
  windows-amd64/bin/
    yt-dlp.exe
    ffmpeg.exe
    ffprobe.exe
  linux-amd64/bin/
    yt-dlp
    ffmpeg
    ffprobe
  linux-arm64/bin/       # same three Unix executables
  darwin-amd64/bin/      # yt-dlp only; FFmpeg comes from the system
  darwin-arm64/bin/      # yt-dlp only; FFmpeg comes from the system
```

The helper script supports these environment variables:

| Variable | Default | Purpose |
| --- | --- | --- |
| `YTDLP_TAG` | `2026.11.23` | yt-dlp release tag used for the download URL |
| `FFMPEG_RELEASE` | `latest` | FFmpeg-Builds release tag used for the archive URL |

Example:

```bash
YTDLP_TAG=2026.11.23 FFMPEG_RELEASE=latest bash scripts/fetch-tools.sh linux-amd64
```

The script requires `curl`, `unzip`, and `tar`/`xz` as appropriate for the
target archive. It verifies SHA-256 checksums before extracting `yt-dlp` (and
`ffmpeg`/`ffprobe` on Windows/Linux) into the platform resource directory, and
marks Unix executables as executable. Update the recorded checksum when
intentionally upgrading a helper release. macOS intentionally downloads only
yt-dlp; the app uses the FFmpeg installed on the machine.

The app does not bundle a JavaScript runtime and currently passes
`--no-js-runtimes` to yt-dlp. The configured YouTube clients returned the same
format count and maximum resolution with and without that flag on the tested
public video, a Shorts URL, and a 360-candidate URL; the flag stays until a URL
shows a real difference. A system yt-dlp installed with Homebrew, MacPorts, or
on `PATH` is used automatically when it is newer than the bundled copy, and a
custom binary path can be set in Settings → Tools.

Runtime lookup order:

For `ffmpeg` and `ffprobe`:

1. Explicit path from Settings → Tools (only when the binary runs).
2. App-managed directory: `~/Library/Application Support/VideoDownloader/bin`
   on macOS, the platform config directory elsewhere.
3. Packaged `resources/bin/<tool>` or `resources/<tool>` (Windows/Linux).
4. Development `resources/<os>-<arch>/bin/<tool>`.
5. System `PATH` and common package-manager directories.

For `yt-dlp`, an explicit path wins, then the highest version among the
app-managed, bundled, and system copies. Ties prefer the app-managed copy, then
the bundled copy, then the system copy. A system copy that is newer than the
bundled one is used automatically; `youtube-dl` is the last fallback.

On macOS, the Home setup card can install FFmpeg with Homebrew or a pinned
static build. The download is verified, self-checked, and moved into the
managed directory only after both binaries pass; failures and cancellation keep
the previous working copy. Nothing is installed without a click, and nothing
writes inside the `.app` bundle.

The bundled ARY Plus extractor supports aryplus.tv episode URLs and series
playlists, multi-quality HLS streams up to 4K, thumbnails, and DRM checks.
A default public API key is bundled so ARY Plus works out of the box; you can
optionally override it in Settings → ARY Plus (stored locally and excluded from
exported settings) or via `ARYPLUS_API_KEY`. `ARYPLUS_API_BASE` can select a
compatible API endpoint.

## Using the application

### 1. Analyze a URL

1. Open the application.
2. Paste a valid HTTP(S) video or playlist URL into the Home input.
3. Press **Enter** or select **Analyze**.
4. Wait for yt-dlp to return the media metadata.

The app accepts HTTP and HTTPS URLs with a host for yt-dlp analysis and
downloads. ARY Plus episode and series URLs remain supported through the
application's dedicated resolver.

For a single video, the result card shows its thumbnail, title, uploader, duration, extractor, available audio tracks, and available subtitles. For a playlist, use **Select all**, **Select none**, or click individual checkboxes. Individual checkbox changes are committed immediately, so the tick remains visible when the list redraws.

For a TikTok, Instagram, X/Twitter, or YouTube Shorts video, the result card is
also the download screen: review the metadata and click **Download HD**. The
app skips the normal quality picker, uses the best available video/audio
source, writes an MP4, and does not use configured browser cookies.

Downloaded filenames use the media title and extension. The app does not append
yt-dlp video IDs to final filenames; playlist entries retain their playlist
index to keep entries distinguishable.

### 2. Open download options

Select **Continue to download options** for a single video or **Download selected** for a playlist.

The configuration page is scrollable. It contains:

- Download mode.
- Maximum quality.
- Container.
- Audio-track mode.
- Subtitle mode.
- Estimated final size.
- Advanced format selection when formats have been loaded.

### 3. Select audio and subtitles

The custom audio and subtitle pickers use three columns and a bounded internal scroll area. Long labels are truncated inside their cells so the grid remains inside the window.

Selecting multiple audio tracks or any subtitle tracks changes the container to **MKV** and locks the container selector. MKV is used because it can carry multiple audio and text-subtitle streams reliably. When the selections return to default/none, the previous container choice is restored.

### 4. Start and monitor downloads

Select **Start download**. The application opens the Downloads page, where each task displays:

- Thumbnail or media-type fallback icon.
- Title and status.
- Progress bar.
- Downloaded and total bytes.
- Approximate total marker when yt-dlp reports an estimate.
- Speed and ETA.
- A processing state while yt-dlp merges streams or applies post-processing.
- Retry, cancel, and show-in-folder actions where applicable.

At the beginning of a download, size or ETA can be unavailable while yt-dlp
initializes. The card displays `size unknown`, `speed calculating`, or
`ETA calculating` until a value is available. The progress bar becomes
determinate when yt-dlp reports a total or the configuration estimate can be
used as a fallback.

Subtitle HTTP 429 responses are treated as partial subtitle warnings when the media download succeeds. The video/audio file still completes, but the blocked language may be missing until a later retry.

### 5. Convert local media

Open **Converter**, drop a media file onto the drop zone or select **Browse**, choose Audio or Video, select an output format, and select **Convert**. Lossy audio supports bitrates up to **320 kbps**, including MP3 conversion. FLAC and WAV are lossless and ignore bitrate. Video uses a lossless remux only when FFprobe confirms that the source codecs fit the target container; other conversions use container-appropriate FFmpeg re-encoding.

### 6. Review history and settings

- **History** stores terminal download records in a JSON file and supports search, filters, re-download, deletion, and opening the output folder.
- Paused downloads and their recovery data are stored locally in `downloads.json` alongside app data; choose **Pause and close** to safely stop active transfers for later resumption.
- **Settings** controls defaults and validates values before saving.
- **About** contains project, source, technology, and license links.

## Configuration

Settings are stored in `settings.json` under the platform application directory:

| Platform | Location |
| --- | --- |
| Windows | `%LOCALAPPDATA%\\VideoDownloader\\settings.json` |
| macOS | `~/Library/Application Support/VideoDownloader/settings.json` |
| Linux | `~/.config/VideoDownloader/settings.json` |

Current settings fields are:

| JSON field | Type | Description |
| --- | --- | --- |
| `download_dir` | string | Default output directory. |
| `max_concurrent` | integer | Download workers, from 1 through 16. |
| `concurrent_fragments` | integer | yt-dlp fragment concurrency. |
| `proxy` | string | HTTP, HTTPS, SOCKS4, SOCKS4A, SOCKS5, or SOCKS5H proxy URL. |
| `cookies_browser` | string | Browser/profile value passed to yt-dlp. |
| `custom_headers` | object | Header name/value pairs used by extraction/download configuration. |
| `rate_limit_kbps` | integer | Per-download rate limit; zero means unlimited. |
| `keep_originals` | boolean | Keep source files after conversion. |
| `write_subtitles` | boolean | Enable subtitles by default. |
| `subtitle_langs` | string array | Default language codes or `all`. |
| `multi_audio` | boolean | Enable all available audio tracks by default. |
| `embed_thumbnail` | boolean | Embed thumbnail metadata where supported. |
| `embed_metadata` | boolean | Embed metadata and chapters. |
| `prefer_vp9_video` | boolean | Prefer VP9 in MKV/WebM. MP4 stays MP4; the selected container is always honored. |
| `theme_mode` | string | `system`, `dark`, or `light`. |
| `ytdlp_path` | string | Optional yt-dlp binary path; empty selects automatically. |
| `ffmpeg_path` | string | Optional FFmpeg binary path; empty selects automatically. |
| `ytdlp_manifest_url` | string | Optional yt-dlp update channel base URL; empty uses the project channel. |
| `aryplus_api_key` | string | Optional user-provided ARY Plus API key; stored locally and excluded from exports. |
| `disable_auto_update_checks` | boolean | Disable background app-update checks on startup. |
| `auto_download_updates` | boolean | Automatically download available app updates after confirmation/check. |
| `skipped_update_version` | string | App version dismissed via **Skip version** in the update dialog. |

The Settings page is the preferred way to edit this file. It validates numeric ranges, proxy schemes, headers, cookies-browser input, subtitle languages, and theme values before writing.

## Architecture

```text
.
├── main.go                         Application entry point and native window.
├── mygo.json                       MyGo package metadata and output directory.
├── go.mod                          Go module and pinned MyGo CLI tool.
├── internal/
│   ├── app/
│   │   ├── app.go                  Root shell, pages, tray, close modal, and UI behavior.
│   │   ├── components.go           Shared cards, pills, and icon helpers.
│   │   ├── extractor_view.go       Inline Home page-extractor card.
│   │   ├── preferences_view.go     Refined Settings and About screens.
│   │   ├── setup_view.go           First-run yt-dlp/FFmpeg setup card.
│   │   ├── signals.go              Reactive UI signals and state sync.
│   │   ├── thumbnail_loader.go     Bounded thumbnail HTTP/image loader.
│   │   └── update_view.go          In-app updater and Nocturnal Studio update modal.
│   ├── config/                     Settings model and persistence.
│   ├── i18n/                       Localized string catalogs (`en`, `zh-Hans`).
│   ├── models/                     Media, download, and conversion models.
│   ├── services/
│   │   ├── ytdlp.go                Analysis, format parsing, and downloads.
│   │   ├── ytdlp_errors.go         User-facing yt-dlp error classification.
│   │   ├── download_manager.go     Concurrent download queue and events.
│   │   ├── ffmpeg.go               FFmpeg conversion and probing.
│   │   ├── conversion.go            Conversion worker queue.
│   │   └── history.go              JSON-backed download history.
│   ├── tools/                      Bundled/PATH executable resolution.
│   └── ui/                         Theme and embedded SVG icons.
├── resources/                      Shared and platform-specific resources.
├── scripts/fetch-tools.sh          Helper binary downloader.
├── .github/
│   ├── ISSUE_TEMPLATE/             Bug report and feature request forms.
│   ├── PULL_REQUEST_TEMPLATE.md    Pull request checklist.
│   └── workflows/                  CI, yt-dlp channel, and signed release workflows.
├── CODE_OF_CONDUCT.md              Contributor Covenant Code of Conduct.
└── BUILD.md                        Detailed development and packaging guide.
```

The application keeps worker processes away from UI widgets. yt-dlp and FFmpeg run in background services, publish task events, and the app invalidates/redraws from state on the UI side.

## GitHub Actions

### Continuous integration

`.github/workflows/ci.yml` runs on pushes to `main`/`master` and pull requests.
It verifies the module graph, runs the race-enabled test suite, runs `go vet`,
and performs a Linux native packaging smoke build. The packaging matrix also
checks Windows amd64/arm64, Linux amd64/arm64, and macOS arm64 artifacts.

```text
go test -race ./... -count=1
go vet ./...
CGO_ENABLED=0 go tool mygo build -platform linux/amd64 -skip-build-command
```

The CI job uses the Go version from `go.mod`, does not modify dependencies, and sets `CGO_ENABLED=0` for the native packaging smoke build.

### Tagged releases

`.github/workflows/release.yml` runs for tags matching `v*`. Before tagging:

1. Update `version` in `mygo.json`.
2. Run the local tests and builds.
3. Update `CHANGELOG.md` and review the release checklist in [BUILD.md](BUILD.md).
4. Create a matching tag, for example:

```bash
git tag v3.5.0
git push origin v3.5.0
```

The workflow checks that the tag matches `mygo.json`, downloads platform tools, uses the pinned MyGo CLI, builds Windows and Linux from Ubuntu, builds macOS from macOS, and uploads the generated artifacts to a draft GitHub release.

The workflow requires `contents: write` through the repository-provided `GITHUB_TOKEN`. Optional update/signing features require the secrets documented in the MyGo GitHub Actions guide.

## Testing and verification

Run the same checks used by the project locally:

```bash
go mod download
go run .
go tool mygo vet .
go test ./... -count=1
go vet ./...
go build ./...
git diff --check
```

Run the package smoke build:

```bash
CGO_ENABLED=0 go tool mygo build -platform linux/amd64 -skip-build-command
CGO_ENABLED=0 go tool mygo build -platform windows/amd64 -skip-build-command
```

On systems with Bash, check the helper script syntax:

```bash
bash -n scripts/fetch-tools.sh
```

Race tests may require a working C compiler on the host even though production MyGo builds use `CGO_ENABLED=0`:

```bash
CGO_ENABLED=1 go test -race ./... -count=1
```

## Troubleshooting

### `yt-dlp` or FFmpeg is not found

- On macOS, use the Home setup card to install FFmpeg with Homebrew or a
  pinned static build. The macOS package does not bundle FFmpeg.
- Or install the tools and ensure they are on `PATH`.
- Or set the binary path in Settings → Tools, then choose **Check again**.
- Or run `bash scripts/fetch-tools.sh <platform>` and rebuild (Windows/Linux
  bundles FFmpeg; macOS downloads yt-dlp only).
- Confirm the expected file exists under `resources/<platform>/bin`.
- Check the Settings dependency section for the resolved path and the bundled
  version, if any.

### Subtitle downloads return HTTP 429

Subtitle servers can rate-limit individual language requests. The app spaces subtitle requests, retries with backoff, ignores subtitle-only failures, and displays a warning. Retry later, select fewer languages, or choose **None** for subtitles.

### Multiple audio/subtitle options force MKV

This is intentional. MKV is the reliable container for several audio streams and embedded text subtitle streams. The UI locks the container selector while those options are selected.

### The format list is empty

Initial analysis is intentionally lightweight. Open the format section and choose **Load available formats**. This runs the full yt-dlp format extraction only when needed.

### macOS blocks the app after download

Ad-hoc signed builds are not notarized. To open one:

1. Double-click the app once and dismiss the warning.
2. Open **System Settings → Privacy & Security**.
3. In the **Security** section, choose **Open Anyway** for Video Downloader.
4. Confirm **Open**.

If the button is not shown, right-click the app in Finder and choose **Open**.
This is expected for an ad-hoc build; no Apple Developer account is needed.
Developer ID signing and notarization are optional for maintainers.

### Windows SmartScreen warns about the installer

Unsigned releases can trigger SmartScreen. Verify the release source and checksum/signature policy before running it. Configure Windows code signing in `mygo.json` for trusted distribution.

### Linux starts with missing GTK/WebKit libraries

Install the runtime dependencies required by MyGo for your distribution. Prefer the generated `.deb` package where available because it can integrate package dependencies more reliably than extracting the tarball manually.

### A release workflow fails before packaging

Check these first:

- The tag exactly matches `mygo.json`.
- The GitHub runner can access GitHub release assets.
- `curl`, `unzip`, and `xz-utils` are installed on the build runner.
- The requested FFmpeg asset exists for the selected Windows/Linux platform.
  macOS intentionally has no FFmpeg asset.
- The helper script was invoked with Bash.
- The Go tool is available through `go tool mygo`; do not replace it with an unpinned `go install ...@latest` command.

## Project files

- [BUILD.md](BUILD.md): development, packaging, release, signing, and bundled-tool instructions.
- [CHANGELOG.md](CHANGELOG.md): user-visible release history.
- [resources/README.md](resources/README.md): resource layout and helper-binary behavior.
- [.github/workflows/ci.yml](.github/workflows/ci.yml): test and packaging smoke checks.
- [.github/workflows/release.yml](.github/workflows/release.yml): tagged multi-platform release workflow.
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md): Contributor Covenant Code of Conduct.
- [mygo.json](mygo.json): application identity, version, updater config, desktop packaging, and mobile (`android`/`ios`) metadata.
- [go.mod](go.mod): Go version, dependencies, and pinned MyGo CLI tool.

## Contributing

Before opening a pull request:

1. Keep the existing native MyGo stack unless the change requires otherwise.
2. Add or update tests for behavior changes.
3. Run `gofmt`, `go test ./...`, `go vet ./...`, and `go build ./...`.
4. Run the relevant MyGo packaging smoke build when changing resources, packaging, or platform behavior.
5. Update the appropriate documentation when a command, setting, workflow, or user-visible behavior changes.
6. Do not commit downloaded binaries, credentials, cookies, API keys, or local settings files.

Use focused commits with conventional prefixes such as `feat:`, `fix:`, `docs:`, `test:`, and `chore:`.

## License

This project is distributed under the [MIT License](LICENSE).

Copyright © 2026 Fazi Gondal.
