package app

import (
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/config"
	"github.com/fazi-gondal/video-downloader-mygo/internal/services"
	"github.com/fazi-gondal/video-downloader-mygo/internal/tools"
	appui "github.com/fazi-gondal/video-downloader-mygo/internal/ui"
)

// refinedSettingsDraft contains the values that are represented as text in
// the settings form. Keeping the conversion here makes save validation
// independent from the UI and prevents partially parsed settings from being
// persisted.
type refinedSettingsDraft struct {
	settings       config.AppSettings
	maxConcurrent  string
	concurrentFrag string
	rateLimit      string
	headers        string
	subtitleLangs  string
}

func parseSettingsInt(raw, field string, min, max int) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("%s must be a whole number", field)
	}
	if value < min || value > max {
		return 0, fmt.Errorf("%s must be between %d and %d", field, min, max)
	}
	return value, nil
}

func parseSettingsHeaders(raw string) (map[string]string, error) {
	headers := make(map[string]string)
	seenNames := make(map[string]bool)
	for lineNumber, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("custom header line %d must use Key: Value", lineNumber+1)
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		if key == "" {
			return nil, fmt.Errorf("custom header line %d has an empty name", lineNumber+1)
		}
		if value == "" {
			return nil, fmt.Errorf("custom header %q has an empty value", key)
		}
		canonicalKey := strings.ToLower(key)
		if seenNames[canonicalKey] {
			return nil, fmt.Errorf("custom header %q is duplicated", key)
		}
		headers[key] = value
		seenNames[canonicalKey] = true
	}
	return headers, nil
}

func parseSubtitleLanguages(raw string) []string {
	seen := make(map[string]bool)
	langs := make([]string, 0)
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	}) {
		lang := strings.TrimSpace(item)
		if lang == "" || seen[lang] {
			continue
		}
		seen[lang] = true
		langs = append(langs, lang)
	}
	return langs
}

func validateSettingsDraft(draft refinedSettingsDraft) (config.AppSettings, error) {
	settings := draft.settings
	var err error
	settings.MaxConcurrent, err = parseSettingsInt(draft.maxConcurrent, "maximum concurrent downloads", 1, 16)
	if err != nil {
		return config.AppSettings{}, err
	}
	settings.ConcurrentFragments, err = parseSettingsInt(draft.concurrentFrag, "concurrent fragments", 1, 32)
	if err != nil {
		return config.AppSettings{}, err
	}
	settings.RateLimitKbps, err = parseSettingsInt(draft.rateLimit, "rate limit", 0, 1_000_000)
	if err != nil {
		return config.AppSettings{}, err
	}
	settings.CustomHeaders, err = parseSettingsHeaders(draft.headers)
	if err != nil {
		return config.AppSettings{}, err
	}
	if strings.TrimSpace(settings.DownloadDir) == "" {
		return config.AppSettings{}, fmt.Errorf("download folder cannot be empty")
	}
	if settings.Proxy != "" {
		proxy, parseErr := url.Parse(strings.TrimSpace(settings.Proxy))
		proxyScheme := ""
		if proxy != nil {
			proxyScheme = strings.ToLower(proxy.Scheme)
		}
		validProxyScheme := proxyScheme == "http" || proxyScheme == "https" ||
			proxyScheme == "socks4" || proxyScheme == "socks4a" ||
			proxyScheme == "socks5" || proxyScheme == "socks5h"
		if parseErr != nil || proxy == nil || proxy.Host == "" || !validProxyScheme {
			return config.AppSettings{}, fmt.Errorf("proxy must be a valid URL")
		}
		settings.Proxy = proxy.String()
	}
	settings.CookiesBrowser = strings.TrimSpace(settings.CookiesBrowser)
	if strings.ContainsAny(settings.CookiesBrowser, " \t\r\n") || strings.HasPrefix(settings.CookiesBrowser, "-") {
		return config.AppSettings{}, fmt.Errorf("cookies browser must be a browser/profile value without spaces")
	}
	settings.SubtitleLangs = parseSubtitleLanguages(draft.subtitleLangs)
	if settings.WriteSubtitles && len(settings.SubtitleLangs) == 0 {
		return config.AppSettings{}, fmt.Errorf("choose at least one subtitle language or use all")
	}
	if settings.ThemeMode != "system" && settings.ThemeMode != "dark" && settings.ThemeMode != "light" {
		return config.AppSettings{}, fmt.Errorf("theme must be system, dark, or light")
	}
	return settings, nil
}

func (a *App) refinedSettingsPage() {
	a.ensureSignals()
	a.ensureSettingsDraft()

	page := ui.ScrollView().Style(s.Grow(1), s.Gap(14))

	page.Children(func() {
		settingsCard(appui.IconSettings, a.trFn("Appearance"), a.trFn("Choose how MyGo follows your system theme."), func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				a.themeCard("light", appui.IconSun, a.trFn("Light"))
				a.themeCard("dark", appui.IconMoon, a.trFn("Dark"))
				a.themeCard("system", appui.IconMonitor, a.trFn("System"))
			})
		})

		settingsCard(appui.IconMonitor, a.trFn("settings.language.title"), a.trFn("settings.language.desc"), func() {
			values := []string{"system", "zh-Hans", "en"}
			optionsFn := func() []string {
				_ = a.sigs.lang.Get()
				return []string{a.tr("settings.language.system"), "简体中文", "English"}
			}
			currentLabel := func() string {
				lang := a.sigs.draftLanguage.Get()
				opts := optionsFn()
				for i, v := range values {
					if lang == v {
						return opts[i]
					}
				}
				return opts[0]
			}
			selSig := ui.NewSignal(currentLabel())
			ui.Watch(currentLabel, func(v, _ string) {
				selSig.Set(v)
			})
			ui.Select(selSig, optionsFn).Style(s.Width(220)).OnChange(func() {
				chosen := selSig.Peek()
				opts := optionsFn()
				for i, option := range opts {
					if option == chosen {
						a.settingsDraft.Language = values[i]
						a.sigs.draftLanguage.Set(values[i])
						a.persistLanguage()
						locale := a.preferredLocale()
						a.lang = locale
						a.sigs.lang.Set(locale)
						break
					}
				}
			})
		})

		settingsCard(appui.IconFolder, a.trFn("Download location"), a.trFn("Files are saved here unless a request chooses another folder."), func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(appui.IconFolder).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(a.sigs.draftDownloadDir).Placeholder(a.trFn("Download folder")).Style(s.Grow(1))
				ui.Button(a.trFn("Browse…")).OnClick(func() {
					go a.pickDownloadDir()
				})
			})
		})

		settingsCard(appui.IconRefresh, a.trFn("Performance"), a.trFn("Choose how many downloads or fragments may run in parallel."), func() {
			performanceSliderRow(a.trFn("Downloads"), a.tr("Maximum concurrent downloads"), a.sigs.maxConcurrentSlider, 1, 16)
			performanceSliderRow(a.trFn("Fragments"), a.tr("Concurrent fragments per download"), a.sigs.concurrentFragmentsSlider, 1, 32)
		})

		settingsCard(appui.IconDownload, a.trFn("Media defaults"), a.trFn("These options are applied to new download requests."), func() {
			ui.Checkbox(a.sigs.draftEmbedThumbnail, a.tr("Embed thumbnail"))
			ui.Checkbox(a.sigs.draftEmbedMetadata, a.tr("Embed metadata and chapters"))
			ui.Checkbox(a.sigs.draftMultiAudio, a.tr("Download multiple audio tracks when available"))
			ui.Checkbox(a.sigs.draftPreferVP9Video, a.tr("Prefer VP9 video in MKV or WebM"))
		})

		settingsCard(appui.IconVideo, a.trFn("Subtitles"), a.trFn("Use comma-separated yt-dlp language codes, such as en, ur, or all."), func() {
			ui.Checkbox(a.sigs.draftWriteSubtitles, a.tr("Write subtitles by default"))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(a.trFn("Languages")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(86))
				ui.TextInput(a.sigs.settingsSubtitleLangs).Placeholder(a.trFn("all, en, ur")).Style(s.Grow(1))
			})
		})

		settingsCard(appui.IconLink, a.trFn("Network"), a.trFn("Optional proxy, browser cookies, and a per-download rate limit."), func() {
			settingsLabeledInput(a.trFn("Proxy"), a.sigs.draftProxy, a.trFn("http://… or socks5://…"))
			settingsLabeledInput(a.trFn("Cookies"), a.sigs.draftCookiesBrowser, a.trFn("chrome, firefox, edge…"))
			settingsLabeledInput(a.trFn("Rate limit"), a.sigs.settingsRateLimit, a.trFn("0 = unlimited (Kbps)"))
		})

		settingsCard(appui.IconVideo, a.trFn("settings.aryplus.title"), a.trFn("settings.aryplus.desc"), func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(a.trFn("settings.aryplus.key")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(86))
				ui.TextInput(a.sigs.draftARYPlusAPIKey).Password(true).Placeholder(a.trFn("settings.aryplus.placeholder")).Style(s.Grow(1))
				ui.Show(func() bool { return strings.TrimSpace(a.sigs.draftARYPlusAPIKey.Get()) != "" }, func() {
					ui.Button(a.trFn("settings.aryplus.restore")).OnClick(func() {
						a.settingsDraft.ARYPlusAPIKey = ""
						a.sigs.draftARYPlusAPIKey.Set("")
					})
				})
			})
		})

		settingsCard(nil, a.trFn("Custom headers"), a.trFn("One header per line in the form Key: Value."), func() {
			ui.TextArea(a.sigs.settingsHeaders).Placeholder(a.trFn("Accept-Language: en-US")).Style(s.Width(s.Fill), s.Height(86))
		})

		settingsCard(appui.IconConverter, a.trFn("Conversion"), a.trFn("Defaults used by the local FFmpeg converter."), func() {
			ui.Checkbox(a.sigs.draftKeepOriginals, a.tr("Keep originals after conversion"))
		})

		settingsCard(appui.IconAbout, a.trFn("settings.tools.title"), a.trFn("settings.tools.desc"), func() {
			a.toolsCardContent()
		})

		settingsCard(appui.IconRefresh, a.trFn("settings.updates.title"), a.trFn("settings.updates.desc"), func() {
			ui.Checkbox(a.sigs.autoCheckUpdates, a.tr("settings.updates.autoCheck")).OnChange(func() {
				a.setAutomaticChecks(a.sigs.autoCheckUpdates.Peek())
			})
			ui.Checkbox(a.sigs.autoDownloadUpdates, a.tr("settings.updates.autoDownload")).OnChange(func() {
				a.setAutomaticDownloads(a.sigs.autoDownloadUpdates.Peek())
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(a.trFn("settings.updates.check")).OnClick(func() {
					a.checkForUpdates()
				})
				ui.Show(func() bool { return a.sigs.availableUpdateVer.Get() != "" }, func() {
					ui.Text(func() string {
						_ = a.sigs.lang.Get()
						return a.tr("settings.updates.available", map[string]any{"version": a.sigs.availableUpdateVer.Get()})
					}).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
				})
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button(a.trFn("Export settings")).OnClick(func() {
				a.syncSignalsToSettingsDraft()
				settings := a.settingsDraftSnapshot()
				go a.exportSettings(settings)
			})
			ui.Button(a.trFn("Import settings")).OnClick(func() {
				go a.importSettings()
			})
			ui.Spacer().Style(s.Grow(1))
			ui.PrimaryButton(a.trFn("Save settings")).OnClick(func() {
				a.syncSignalsToSettingsDraft()
				draft := refinedSettingsDraft{
					settings:       a.settingsDraftSnapshot(),
					maxConcurrent:  strconv.Itoa(int(a.maxConcurrentSlider)),
					concurrentFrag: strconv.Itoa(int(a.concurrentFragmentsSlider)),
					rateLimit:      a.settingsRateLimit,
					headers:        a.settingsHeaders,
					subtitleLangs:  a.settingsSubtitleLangs,
				}
				saved, err := validateSettingsDraft(draft)
				if err != nil {
					a.showToast(a.tr("Could not save settings: ") + err.Error())
					return
				}
				if a.settingsRepo == nil {
					a.showToast(a.tr("Could not save settings: settings repository unavailable"))
					return
				}
				if err := a.settingsRepo.Save(saved); err != nil {
					a.showToast(a.tr("Could not save settings: ") + err.Error())
					return
				}
				if a.applySettings(saved) {
					a.refreshToolChecks()
				}
				a.settingsRateLimit = strconv.Itoa(saved.RateLimitKbps)
				a.settingsSubtitleLangs = strings.Join(saved.SubtitleLangs, ", ")
				a.syncSettingsDraftToSignals()
				if a.manager != nil {
					a.manager.SetMaxWorkers(saved.MaxConcurrent)
				}
				a.showToast(a.tr("Settings saved"))
			})
		})
	})
}

func (a *App) refinedAboutPage() {
	// Center the card vertically: 1 unit of space above, 2 below (matches reference).
	ui.Column().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Spacer().Style(s.Grow(1))
		ui.ScrollView().Style(s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, 16)).Children(func() {
				// ── card ─────────────────────────────────────────────────────
				ui.Column().Style(s.Width(620), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(16), s.Padding(36, 40), s.Gap(14), s.Align(s.Center)).Children(func() {
					// Logo
					ui.Box().Style(s.Width(84), s.Height(84), s.Background(s.Palette.Accent), s.Radius(20), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(appui.IconDownload).Style(s.FontSize(40), s.TextColor(s.RGB(255, 255, 255)))
					})

					// App name
					ui.Text(a.trFn("Video Downloader")).Style(s.FontSize(28), s.FontWeight(s.Bold))

					// Version pill
					ui.Row().Style(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(999), s.Padding(5, 14)).Children(func() {
						ui.Text(a.trFn("v3.4.0 · Open-source media downloader")).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					})

					// Update check button hidden from About menu; available in Settings → Updates.
					// ui.Button(a.trFn("settings.updates.check")).OnClick(func() {
					// 	a.checkForUpdates()
					// })

					// Description
					ui.Text(a.trFn("Download, convert, and organize media from YouTube, TikTok, Instagram, X, ARY Plus, and more. Native Go desktop app — fast, lightweight, no Electron.")).
						Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.MaxWidth(460))

					// Divider
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))

					// Developer credit
					ui.Text(a.trFn("Developed by Faizan Gondal")).Style(s.FontSize(14), s.FontWeight(s.Bold))

					// Link buttons row (outlined style)
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
						aboutLinkBtn(appui.IconLink, "GitHub", "https://github.com/fazi-gondal")
						aboutLinkBtn(appui.IconLink, "Website", "https://codewithfazi.vercel.app/")
						aboutLinkBtn(appui.IconVideo, "Reference app", "https://github.com/fazi-gondal/Video-Downloader")
						aboutLinkBtn(appui.IconDownload, "Repository", "https://github.com/fazi-gondal/video-downloader-mygo")
						aboutLinkBtn(appui.IconSettings, "Report issue", "https://github.com/fazi-gondal/video-downloader-mygo/issues")
					})

					// Tech stack label + chips
					ui.Text(a.trFn("BUILT WITH")).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
						techChip("Go")
						techChip("MyGo")
						techChip("yt-dlp")
						techChip("FFmpeg")
					})

					// License line
					ui.Link(a.trFn("© 2026 Faizan Gondal · MIT License"), "https://github.com/fazi-gondal/video-downloader-mygo/blob/main/LICENSE").Style(s.FontSize(12))
				})
			})
		})
		ui.Spacer().Style(s.Grow(2))
	})
}

// aboutLinkBtn renders an outlined button that opens a URL when clicked.
func aboutLinkBtn(icon *ui.SVG, label, url string) {
	ui.Row().Key("abt-"+label).
		Style(s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(10, 16), s.Gap(6), s.Align(s.Center)).
		Children(func() {
			ui.Icon(icon).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			ui.Link(label, url).Style(s.FontSize(13))
		})
}

// settingsCard renders a glass surface card section. icon may be nil to omit the
// leading accent icon (matches the reference _section header style when provided).
func settingsCard[T1, T2 ui.StringValue](icon *ui.SVG, title T1, subtitle T2, children func()) {
	ui.Column().Style(s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Padding(16, 18), s.Gap(10)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
		// Header: icon (accent) + bold title on one row
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.FontSize(18), s.TextColor(s.Palette.Accent))
			}
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Bold))
		})
		ui.Text(subtitle).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxWidth(680))
		children()
	})
}

func performanceSliderRow[V ui.StringValue](label V, accessibleLabel string, value *ui.Signal[float64], min, max float64) {
	ui.Row().Style(s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(10, 12), s.Gap(12), s.Align(s.Center)).Material(glass.Glass{Clarity: 0.45}).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(86))
		ui.StepSlider(value, min, max, 1).Label(accessibleLabel).Style(s.Grow(1))
		ui.Text(func() string { return strconv.Itoa(int(value.Get())) }).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.Width(28))
	})
}

func settingsLabeledInput[V1, V2 ui.StringValue](label V1, value *ui.Signal[string], placeholder V2) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(86))
		ui.TextInput(value).Placeholder(placeholder).Style(s.Grow(1))
	})
}

// themeCard renders an icon card for one theme mode (light / dark / system).
func (a *App) themeCard(mode string, icon *ui.SVG, label func() string) {
	a.ensureSettingsDraft()
	onClick := func() {
		a.settingsDraft.ThemeMode = mode
		a.sigs.draftThemeMode.Set(mode)
		a.sigs.themeMode.Set(mode)
	}
	ui.Show(func() bool { return a.sigs.draftThemeMode.Get() == mode }, func() {
		ui.Column().Key("theme-card-sel-"+mode).
			Style(s.Grow(1), s.Background(s.Palette.Accent.Alpha(0.11)), s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Radius(10), s.Padding(14, 10), s.Gap(6), s.Align(s.Center)).
			OnClick(onClick).
			Children(func() {
				ui.Icon(icon).Style(s.FontSize(22), s.TextColor(s.Palette.Accent))
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Bold))
			})
	}, func() {
		ui.Column().Key("theme-card-"+mode).
			Style(s.Grow(1), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(14, 10), s.Gap(6), s.Align(s.Center)).
			Material(glass.Glass{Clarity: 0.3}).
			OnClick(onClick).
			Children(func() {
				ui.Icon(icon).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted))
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Bold))
			})
	})
}

func techChip(label string) {
	ui.Row().Style(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(999), s.Padding(4, 10)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

// toolsCardContent renders the path fields, health rows, and re-check action.
// It is kept separate so the settings snapshot can render the card alone.
func (a *App) toolsCardContent() {
	a.ensureSignals()
	ui.Text(a.trFn("settings.tools.pathsDesc")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	settingsLabeledInput(a.trFn("settings.tools.ytdlpPath"), a.sigs.draftYtDlpPath, a.trFn("settings.tools.autoPath"))
	settingsLabeledInput(a.trFn("settings.tools.ffmpegPath"), a.sigs.draftFFmpegPath, a.trFn("settings.tools.autoPath"))
	settingsLabeledInput(a.trFn("settings.tools.ytdlpManifestURL"), a.sigs.draftYtDlpManifestURL, services.DefaultYtDlpManifestBaseURL)
	ui.Show(func() bool { return len(a.sigs.toolChecks.Get()) == 0 }, func() {
		ui.Text(a.trFn("settings.tools.checking")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	}, func() {
		ui.For(a.sigs.toolChecks, func(c tools.Check) string { return c.Name }, func(check tools.Check) {
			a.toolStatusRow(check)
		})
	})
	a.toolInstallStatusBlock()
	ui.Show(func() bool { return !a.sigs.toolInstallRunning.Get() }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button(a.trFn("settings.tools.updateYtDlp")).OnClick(func() {
				a.syncSignalsToSettingsDraft()
				a.startYtDlpUpdate(a.settingsDraftSnapshot().YtDlpManifestURL)
			})
			ui.Button(a.trFn("settings.tools.recheck")).OnClick(func() {
				a.syncSignalsToSettingsDraft()
				a.appliedYtDlpPath = a.settingsDraft.YtDlpPath
				a.appliedFFmpegPath = a.settingsDraft.FFmpegPath
				a.sigs.appliedYtDlpPath.Set(a.appliedYtDlpPath)
				a.sigs.appliedFFmpegPath.Set(a.appliedFFmpegPath)
				tools.SetOverrides(a.settingsDraft.YtDlpPath, a.settingsDraft.FFmpegPath)
				a.refreshToolChecks()
			})
		})
	})
}

// toolStatusRow shows one dependency with its effective version, where it came
// from, and the bundled version when a newer system copy won.
func (a *App) toolStatusRow(check tools.Check) {
	c := ui.Current()
	t := c.Theme()
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(check.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.Width(70))
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				version := check.Version
				if version == "" {
					version = "—"
				}
				source := a.toolSourceLabel(check.Source)
				label := version
				if source != "" {
					label = a.tr("settings.tools.versionSource", map[string]any{"version": version, "source": source})
				}
				ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Ellipsis("…"))
				if check.Path != "" {
					ui.Text(check.Path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Ellipsis("…"))
				}
				if check.BuiltinPath != "" && check.BuiltinVersion != "" && check.Path != check.BuiltinPath {
					ui.Text(a.tr("settings.tools.builtinVersion", map[string]any{"version": check.BuiltinVersion})).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
			status, color := a.toolStatusLabel(check, t)
			ui.Row().Style(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(999), s.Padding(4, 10)).Children(func() {
				ui.Text(status).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(color))
			})
		})
		if check.TimedOut {
			ui.Text(a.tr("settings.tools.timedOutDetail")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
		if check.Name == "ffmpeg" && !check.OK && !check.TimedOut {
			hint := a.tr("settings.tools.ffmpegHint")
			if runtime.GOOS == "darwin" {
				hint = a.tr("settings.tools.ffmpegHintMac")
			}
			ui.Text(hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
		if check.OverridePath != "" && !check.OverrideOK {
			ui.Text(a.tr("settings.tools.overrideUnavailable", map[string]any{"path": check.OverridePath})).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
		}
	})
}

// persistLanguage saves the language immediately: unlike the rest of the form
// it is expected to survive without pressing Save settings.
func (a *App) persistLanguage() {
	if a.settingsRepo == nil {
		return
	}
	// Load first: only the language is meant to be committed, not the rest of
	// the form, which may still hold half-edited values.
	settings, err := a.settingsRepo.Load()
	if err != nil {
		a.showToast(a.tr("settings.language.saveFailed") + err.Error())
		return
	}
	settings = languageOnlySettings(settings, a.settingsDraft.Language)
	if err := a.settingsRepo.Save(settings); err != nil {
		a.showToast(a.tr("settings.language.saveFailed") + err.Error())
		return
	}
	a.setSettings(settings)
}

// languageOnlySettings applies just the language, so saving it cannot commit
// other half-edited form values.
func languageOnlySettings(settings config.AppSettings, language string) config.AppSettings {
	settings.Language = language
	return settings
}

// refreshToolChecks probes the tools off the render thread; yt-dlp can take
// seconds to answer on a cold start. Each result updates the UI as soon as it
// arrives, and the running services adopt the resolved paths immediately;
// already-running processes keep their own copy.
func (a *App) refreshToolChecks() {
	a.toolCheckToken++
	token := a.toolCheckToken
	tools.ResetProbeCache()
	go func() {
		done := make(chan struct{}, 3)
		for _, name := range []string{"yt-dlp", "ffmpeg", "ffprobe"} {
			name := name
			go func() {
				check := tools.Probe(name)
				a.updateOnMain(func() {
					if a.toolCheckToken != token {
						return
					}
					a.setToolCheck(check)
					switch check.Name {
					case "ffmpeg":
						if a.ffmpeg != nil {
							if check.OK {
								a.ffmpeg.SetFFmpegPath(check.Path)
							} else if !check.TimedOut {
								a.ffmpeg.SetFFmpegPath("")
							}
						}
						if a.ytdlp != nil {
							if check.OK {
								a.ytdlp.SetFFmpegPath(check.Path)
							} else if !check.TimedOut {
								a.ytdlp.SetFFmpegPath("")
							}
						}
					case "ffprobe":
						if a.ffmpeg != nil {
							if check.OK {
								a.ffmpeg.SetFFprobePath(check.Path)
							} else if !check.TimedOut {
								a.ffmpeg.SetFFprobePath("")
							}
						}
					case "yt-dlp":
						if a.ytdlp != nil && check.OK {
							a.ytdlp.SetBinaryPath(check.Path)
						}
					}
					a.invalidate()
				})
				done <- struct{}{}
			}()
		}
		for i := 0; i < 3; i++ {
			<-done
		}
		a.updateOnMain(func() {
			if a.toolCheckToken != token {
				return
			}
			ffmpegPath := ""
			if a.ffmpeg != nil {
				a.ffmpeg.RefreshTools()
				ffmpegPath = a.ffmpeg.Path()
			}
			if a.ytdlp != nil {
				a.ytdlp.RefreshPaths(ffmpegPath)
			}
			a.invalidate()
		})
	}()
}
