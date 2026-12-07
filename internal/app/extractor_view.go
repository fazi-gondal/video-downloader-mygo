package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/i18n"
	"github.com/fazi-gondal/video-downloader-mygo/internal/models"
	"github.com/fazi-gondal/video-downloader-mygo/internal/services"
	appui "github.com/fazi-gondal/video-downloader-mygo/internal/ui"
)

// tr translates key for the app's current language.
func (a *App) tr(key string, args ...map[string]any) string {
	var params map[string]any
	if len(args) > 0 {
		params = args[0]
	}
	return i18n.T(a.lang, key, params)
}

// SetInitialLocale picks the UI language before the first frame, so the app
// never paints the source language and then switches.
func (a *App) SetInitialLocale() {
	a.lang = a.preferredLocale()
	mygo.App.SetLocale(a.lang)
}

// preferredLocale resolves the language setting: an explicit choice wins,
// otherwise the user's preferred languages decide.
func (a *App) preferredLocale() string {
	switch a.settingsDraft.Language {
	case i18n.English:
		return i18n.English
	case i18n.Chinese:
		return i18n.Chinese
	}
	for _, tag := range mygo.App.PreferredLanguages() {
		if i18n.Detect(tag) == i18n.Chinese {
			return i18n.Chinese
		}
	}
	return i18n.English
}

// extractItem is one player found on a page, with the metadata yt-dlp could
// recover for it. Probing runs in the background so a page with many players
// shows up immediately.
type extractItem struct {
	video   services.SiteVideo
	media   *models.MediaInfo
	probing bool
}

func (i extractItem) duration() float64 {
	if i.media == nil {
		return 0
	}
	return i.media.Duration
}

func (i extractItem) height() int {
	return mediaHeight(i.media)
}

func mediaHeight(media *models.MediaInfo) int {
	if media == nil {
		return 0
	}
	best := 0
	for _, format := range media.Formats {
		if height := formatHeight(format); height > best {
			best = height
		}
	}
	return best
}

// extractorCollapsible is the page extractor, folded into the Home hero. The
// trigger keeps the same spot under the search field and the panel grows from
// it, so the page never swaps to a different layout.
func (a *App) extractorCollapsible(panelWidth float32) {
	a.ensureSignals()
	parts := ui.CollapsibleBase(a.sigs.extractOpen)
	parts.Trigger.Style(
		s.AlignSelf(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(999),
		s.Padding(8, 16),
		s.Gap(6),
	).Children(func() {
		ui.Icon(appui.IconWand).Style(s.FontSize(14), s.TextColor(s.Palette.Accent))
		ui.Text(func() string {
			_ = a.sigs.lang.Get()
			if a.sigs.extractOpen.Get() {
				return a.tr("extractor.collapse")
			}
			return a.tr("extractor.link")
		}).Style(s.FontSize(13))
	})
	parts.Panel(func(panel ui.Element) {
		ui.Column().Style(s.Width(panelWidth), s.MaxWidth(720), s.AlignSelf(s.Center), s.Gap(8), s.Padding(12, 0, 0, 0)).Children(func() {
			// Input card — same shape as the Home search field.
			ui.Row().Style(s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Padding(8, 10), s.Gap(8), s.Align(s.Center)).Material(glass.Glass{Clarity: 0.25}).Children(func() {
				ui.Icon(appui.IconWand).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted), s.Width(20))
				ui.TextInput(a.sigs.extractInput).Placeholder(a.trFn("extractor.placeholder")).OnSubmit(func() {
					a.extractInput = a.sigs.extractInput.Peek()
					a.startExtract()
				}).Label(a.trFn("extractor.urlLabel")).Style(s.Grow(1))
				ui.PrimaryButton(a.trFn("extractor.resolve")).Key("extract-resolve").Disabled(a.sigs.extractBusy).OnClick(func() {
					a.extractInput = a.sigs.extractInput.Peek()
					a.startExtract()
				})
			})

			ui.Text(a.trFn("extractor.hint")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

			ui.Show(func() bool { return a.sigs.extractError.Get() != "" }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Danger), s.Radius(10), s.Padding(10, 12)).Children(func() {
					ui.Text(a.sigs.extractError).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.Grow(1))
				})
			})

			ui.Show(a.sigs.extractBusy, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Spinner()
					ui.Text(a.trFn("extractor.busy")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})

			ui.Show(func() bool { return a.sigs.extractResult.Get() != nil }, func() {
				a.extractorResultCard()
			})
		})
	})
}

func (a *App) extractorResultCard() {
	res := a.sigs.extractResult.Peek()
	if res == nil {
		return
	}
	title := strings.TrimSpace(res.Title)
	if title == "" {
		title = a.tr("extractor.fallback")
	}

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(720), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(14), s.Padding(14, 16), s.Gap(10)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Box().Style(s.Width(32), s.Height(32), s.Background(s.Palette.Accent), s.Radius(9), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(appui.IconWand).Style(s.FontSize(16), s.TextColor(s.RGB(255, 255, 255)))
			})
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.MaxWidth(540), s.Ellipsis("…"))
				ui.Text(func() string {
					lang := a.sigs.lang.Get()
					meta := i18n.Count(lang, len(res.Videos), "extractor.countOne", "extractor.countMany")
					if host := hostLabel(res.PageURL); host != "" {
						meta += " · " + host
					}
					return meta
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Ellipsis("…"))
			})
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(a.trFn("extractor.selectAll")).Key("extract-select-all").OnClick(func() {
				if a.extractSelected == nil {
					a.extractSelected = map[int]bool{}
				}
				for i := range a.extractItems {
					a.extractSelected[i] = true
				}
				a.invalidate()
			})
			ui.Button(a.trFn("extractor.selectNone")).Key("extract-select-none").OnClick(func() {
				a.extractSelected = map[int]bool{}
				a.invalidate()
			})
			ui.Spacer().Style(s.Grow(1))
			ui.Text(func() string {
				_ = a.sigs.extractSelVer.Get()
				_ = a.sigs.lang.Get()
				selected := 0
				for i := range a.extractItems {
					if a.extractSelected[i] {
						selected++
					}
				}
				return a.tr("extractor.selected", map[string]any{"n": selected})
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))

		ui.Dynamic(func() {
			items := a.sigs.extractItems.Get()
			for i := range items {
				index := i
				item := items[i]
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					onSig := ui.NewSignal(a.extractSelected[index])
					ui.Watch(func() bool {
						_ = a.sigs.extractSelVer.Get()
						return a.extractSelected[index]
					}, func(v, _ bool) {
						onSig.Set(v)
					})
					ui.Checkbox(onSig, "").Key(fmt.Sprintf("extract-entry-%d", index)).Label(fmt.Sprintf("extract-entry-label-%d", index)).OnChange(func() {
						if a.extractSelected == nil {
							a.extractSelected = map[int]bool{}
						}
						a.extractSelected[index] = onSig.Peek()
						a.sigs.extractSelVer.Set(a.sigs.extractSelVer.Peek() + 1)
					})
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(a.extractItemTitle(index)).Style(s.FontSize(13), s.MaxWidth(500), s.Ellipsis("…"))
						ui.Text(a.extractItemMeta(item)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Ellipsis("…"))
					})
					ui.Button(a.trFn("extractor.copy")).Key(fmt.Sprintf("extract-copy-%d", index)).OnClick(func() {
						mygo.Clipboard.WriteText(item.video.MediaURL)
						a.showToast(a.tr("extractor.copiedOne"))
					})
				})
			}
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(a.tr("extractor.copyAll")).Key("extract-copy-all").OnClick(func() {
				urls := make([]string, 0, len(res.Videos))
				for _, video := range res.Videos {
					urls = append(urls, video.MediaURL)
				}
				mygo.Clipboard.WriteText(strings.Join(urls, "\n"))
				a.showToast(a.tr("extractor.copiedMany", map[string]any{"n": len(urls)}))
			})
			ui.Button(a.tr("extractor.downloadAll")).Key("extract-download-all").OnClick(func() {
				a.downloadAllExtracted()
			})
			ui.Spacer().Style(s.Grow(1))
			ui.PrimaryButton(func() string {
				_ = a.sigs.extractSelVer.Get()
				_ = a.sigs.lang.Get()
				selected := 0
				for i := range a.extractItems {
					if a.extractSelected[i] {
						selected++
					}
				}
				if selected > 1 {
					return a.tr("extractor.continue", map[string]any{"n": selected})
				}
				return a.tr("extractor.continueOne")
			}).Key("extract-continue").OnClick(func() {
				a.continueExtract()
			})
		})
	})
}

func (a *App) extractItemTitle(index int) string {
	if title := strings.TrimSpace(a.extractItems[index].video.Title); title != "" {
		return title
	}
	return a.tr("extractor.videoN", map[string]any{"n": index + 1})
}

func (a *App) extractItemMeta(item extractItem) string {
	parts := make([]string, 0, 4)
	if item.probing {
		parts = append(parts, a.tr("extractor.probing"))
	}
	if duration := item.duration(); duration > 0 {
		parts = append(parts, formatDuration(duration))
	}
	if height := item.height(); height > 0 {
		parts = append(parts, fmt.Sprintf("%dp", height))
	}
	parts = append(parts, strings.ToUpper(item.video.Format))
	return strings.Join(parts, " · ")
}

func hostLabel(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func (a *App) startExtract() {
	if a.extractBusy {
		return
	}
	raw := strings.TrimSpace(a.extractInput)
	if raw == "" {
		a.extractError = a.tr("extractor.emptyInput")
		a.invalidate()
		return
	}
	if a.extractCancel != nil {
		a.extractCancel()
	}
	probeCtx, cancel := context.WithCancel(context.Background())
	a.extractCancel = cancel
	a.extractToken++
	token := a.extractToken
	a.extractBusy = true
	a.extractError = ""
	a.extractResult = nil
	a.extractItems = nil
	a.extractSelected = map[int]bool{}
	a.invalidate()
	go a.doExtract(probeCtx, token, raw)
}

func (a *App) doExtract(ctx context.Context, token uint64, pageURL string) {
	fetchCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	res, err := services.ExtractSiteMedia(fetchCtx, pageURL)
	cancel()
	if err != nil {
		a.updateOnMain(func() {
			if token != a.extractToken {
				return
			}
			a.extractBusy = false
			a.extractError = a.extractErrorText(err)
			a.invalidate()
		})
		return
	}

	a.updateOnMain(func() {
		if token != a.extractToken {
			return
		}
		a.extractBusy = false
		a.extractResult = res
		a.extractItems = make([]extractItem, len(res.Videos))
		a.extractSelected = make(map[int]bool, len(res.Videos))
		for i, video := range res.Videos {
			a.extractItems[i] = extractItem{video: video, probing: true}
			a.extractSelected[i] = true
		}
		a.invalidate()
	})
	a.probeExtractVideos(ctx, token, res.Videos)
}

// probeExtractVideos fills in duration and best height for each player with a
// small worker pool, so many-player pages finish quickly. A failed probe only
// leaves the row without metadata; the stream is still usable. ctx is
// cancelled when the user resolves another page.
func (a *App) probeExtractVideos(ctx context.Context, token uint64, videos []services.SiteVideo) {
	const workers = 3
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range videos {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		index := i
		video := videos[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			media, err := a.probeVideo(probeCtx, video)
			cancel()

			a.updateOnMain(func() {
				if token != a.extractToken || index >= len(a.extractItems) {
					return
				}
				item := a.extractItems[index]
				item.probing = false
				if err == nil {
					item.media = media
				}
				a.extractItems[index] = item
				a.invalidate()
			})
		}()
	}
	wg.Wait()
}

func (a *App) probeVideo(ctx context.Context, video services.SiteVideo) (*models.MediaInfo, error) {
	analyzed, err := a.ytdlp.Analyze(ctx, video.MediaURL)
	if err != nil {
		return nil, err
	}
	media, ok := analyzed.(*models.MediaInfo)
	if !ok || media == nil {
		return nil, errors.New("resolved URL is a playlist")
	}
	return media, nil
}

func (a *App) extractErrorText(err error) string {
	switch {
	case errors.Is(err, services.ErrEncryptedConfig):
		return a.tr("extractor.errEncrypted")
	case errors.Is(err, services.ErrNoPlayableMedia):
		return a.tr("extractor.errNoMedia")
	case errors.Is(err, services.ErrNonPublicPage):
		return a.tr("extractor.errPrivate")
	case strings.Contains(strings.ToLower(err.Error()), "request failed"):
		return a.tr("errors.network")
	default:
		return a.tr("extractor.errLoad", map[string]any{"err": err})
	}
}

// continueExtract sends the selected players to the download-options page.
func (a *App) continueExtract() {
	res := a.extractResult
	if res == nil {
		return
	}
	chosen := make([]int, 0, len(a.extractItems))
	for i := range a.extractItems {
		if a.extractSelected[i] {
			chosen = append(chosen, i)
		}
	}
	if len(chosen) == 0 {
		a.showToast(a.tr("extractor.nothing"))
		a.invalidate()
		return
	}

	if len(chosen) == 1 {
		item := a.extractItems[chosen[0]]
		if item.media != nil {
			media := *item.media
			media.Title = a.extractItemTitle(chosen[0])
			if media.Thumbnail == "" {
				media.Thumbnail = res.Thumbnail
			}
			media.OriginalURL = res.PageURL
			media.SourcePageURL = res.PageURL
			media.SourceIndex = chosen[0]
			a.resetMediaSelection()
			a.currentMedia = &media
			a.page = PageConfig
			a.invalidate()
			return
		}
	}

	entries := make([]models.PlaylistEntry, 0, len(chosen))
	for n, index := range chosen {
		item := a.extractItems[index]
		entries = append(entries, models.PlaylistEntry{
			ID:            item.video.ID,
			Title:         a.extractItemTitle(index),
			URL:           item.video.MediaURL,
			Duration:      item.duration(),
			Thumbnail:     res.Thumbnail,
			Index:         n,
			SourcePageURL: res.PageURL,
			SourceIndex:   index,
		})
	}
	playlistTitle := strings.TrimSpace(res.Title)
	if playlistTitle == "" {
		playlistTitle = a.tr("extractor.fallback")
	}

	a.resetMediaSelection()
	a.currentPlaylist = &models.PlaylistInfo{
		Title:       playlistTitle,
		Uploader:    hostLabel(res.PageURL),
		WebpageURL:  res.PageURL,
		OriginalURL: res.PageURL,
		Entries:     entries,
	}
	for i := range entries {
		a.selectedEntries[i] = true
	}
	a.page = PageConfig
	a.invalidate()
}

// downloadAllExtracted queues every recovered video with the current defaults,
// skipping the options page for people who just want the files.
func (a *App) downloadAllExtracted() {
	res := a.extractResult
	if res == nil || len(a.extractItems) == 0 {
		return
	}
	if !a.requireTools(true, false) {
		return
	}
	playlistTitle := strings.TrimSpace(res.Title)
	if playlistTitle == "" {
		playlistTitle = a.tr("extractor.fallback")
	}
	requests := make([]models.DownloadRequest, 0, len(a.extractItems))
	for i := range a.extractItems {
		item := a.extractItems[i]
		req := a.buildBestQualityRequest(item.video.MediaURL, a.extractItemTitle(i), res.Thumbnail, playlistTitle, i)
		req.SourcePageURL = res.PageURL
		req.SourceIndex = i
		requests = append(requests, req)
	}
	a.page = PageDownloads
	a.showToast(a.tr("downloads.queueingMany", map[string]any{"n": len(requests)}))
	go func() {
		for _, req := range requests {
			if _, err := a.manager.EnqueueContext(context.Background(), req); err != nil {
				err := err
				a.updateOnMain(func() { a.showToast(a.tr("Could not queue download: ") + err.Error()) })
			}
		}
	}()
}

// heroContentWidth is the hero's content width: the window minus the sidebar,
// the page padding (16 each side) and the hero padding (40 each side), capped
// at 720. Panels inside a shrink-to-fit container need it explicitly.
func heroContentWidth() float32 {
	c := ui.Current()
	windowWidth := c.Size().Peek().Width
	width := windowWidth - sidebarWidth - 2*pageInset - 2*heroInset
	if width > contentMaxWidth {
		width = contentMaxWidth
	}
	if width < contentMinWidth {
		width = contentMinWidth
	}
	return width
}

// pageContentWidth is the width available inside a normal page: window minus
// sidebar and page padding, capped at 720.
func pageContentWidth() float32 {
	c := ui.Current()
	windowWidth := c.Size().Peek().Width
	width := windowWidth - sidebarWidth - 2*pageInset
	if width > contentMaxWidth {
		width = contentMaxWidth
	}
	if width < contentMinWidth {
		width = contentMinWidth
	}
	return width
}

// buildBestQualityRequest builds a request that ignores whatever the download
// options page was last set to: "Download all (best quality)" must not inherit
// a stale audio-only mode, height cap, or explicit format id.
func (a *App) buildBestQualityRequest(url, title, thumb, playlistTitle string, index int) models.DownloadRequest {
	settings := a.settingsDraftSnapshot()
	return models.DownloadRequest{
		URL: url, Title: title, Mode: models.ModeVideoAudio,
		OutputDir:             settings.DownloadDir,
		Container:             "mp4",
		EmbedThumbnail:        settings.EmbedThumbnail,
		EmbedMetadata:         settings.EmbedMetadata,
		PreferVP9:             settings.PreferVP9Video,
		PlaylistTitle:         playlistTitle,
		PlaylistIndex:         index,
		ThumbnailURL:          thumb,
		AudioSelectionMode:    models.AudioSelectionDefault,
		AudioSelection:        models.AudioSelectionDefault,
		SubtitleSelectionMode: models.SubtitleSelectionDefault,
		SubtitleSelection:     models.SubtitleSelectionDefault,
	}
}
