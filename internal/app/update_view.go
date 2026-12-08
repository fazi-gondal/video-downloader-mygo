package app

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/config"
	appui "github.com/fazi-gondal/video-downloader-mygo/internal/ui"
)

type updateDialogState int

const (
	updateIdle updateDialogState = iota
	updateChecking
	updateUpToDate
	updateAvailable
	updateInstalling
	updateInstalled
	updateError
	updateUnavailable
)

const appVersionTag = "v3.5.0"

// EnableUpdater connects in-app updates using mygo.Updater and schedules a
// quiet background check shortly after startup when enabled in settings.
func (a *App) EnableUpdater() {
	a.updaterEnabled = true
	settings := a.settingsSnapshot()
	a.autoCheckUpdates = !settings.DisableAutoUpdateChecks
	a.autoDownloadUpdates = settings.AutoDownloadUpdates
	a.ensureSignals()
	a.sigs.autoCheckUpdates.Set(a.autoCheckUpdates)
	a.sigs.autoDownloadUpdates.Set(a.autoDownloadUpdates)

	if !a.autoCheckUpdates || !mygo.Updater.Enabled() {
		return
	}
	go func() {
		time.Sleep(10 * time.Second)
		a.runUpdateCheck(true)
	}()
}

func (a *App) checkForUpdates() {
	a.ensureSignals()
	a.updateDialogOpen = true
	a.sigs.updateDialogOpen.Set(true)
	if !mygo.Updater.Enabled() {
		a.updateStatus = updateUnavailable
		a.sigs.updateStatus.Set(updateUnavailable)
		return
	}
	if a.updateStatus == updateChecking || a.updateStatus == updateInstalling || a.updateStatus == updateInstalled {
		return
	}
	go a.runUpdateCheck(false)
}

func (a *App) runUpdateCheck(background bool) {
	a.updateOnMain(func() {
		if a.updateStatus == updateChecking || a.updateStatus == updateInstalling {
			return
		}
		a.updateStatus = updateChecking
		a.updateErr = ""
		a.sigs.updateStatus.Set(updateChecking)
		a.sigs.updateErr.Set("")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	update, err := mygo.Updater.Check(ctx)

	a.updateOnMain(func() {
		if err != nil {
			a.updateStatus = updateError
			a.updateErr = err.Error()
			a.sigs.updateStatus.Set(updateError)
			a.sigs.updateErr.Set(err.Error())
			return
		}
		if update == nil {
			a.updateInfo = nil
			a.availableUpdateVer = ""
			a.updateStatus = updateUpToDate
			a.sigs.updateInfo.Set(nil)
			a.sigs.availableUpdateVer.Set("")
			a.sigs.updateStatus.Set(updateUpToDate)
			return
		}

		if background {
			skipped := strings.TrimSpace(a.settingsSnapshot().SkippedUpdateVersion)
			if skipped != "" && skipped == strings.TrimSpace(update.Version) {
				return
			}
		}

		a.updateInfo = update
		a.availableUpdateVer = update.Version
		a.updateStatus = updateAvailable
		a.sigs.updateInfo.Set(update)
		a.sigs.availableUpdateVer.Set(update.Version)
		a.sigs.updateStatus.Set(updateAvailable)

		if background && a.autoDownloadUpdates {
			a.startUpdateInstall()
			return
		}
		if background {
			a.updateDialogOpen = true
			a.sigs.updateDialogOpen.Set(true)
		}
	})
}

func (a *App) startUpdateInstall() {
	up := a.updateInfo
	if up == nil {
		return
	}
	if a.updateCancel != nil {
		a.updateCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.updateCancel = cancel
	a.updateStatus = updateInstalling
	a.updateErr = ""
	a.updateDownloaded = 0
	a.updateTotal = 0
	a.sigs.updateStatus.Set(updateInstalling)
	a.sigs.updateErr.Set("")
	a.sigs.updateDownloaded.Set(0)
	a.sigs.updateTotal.Set(0)

	go func() {
		defer cancel()
		var lastReport time.Time
		err := up.Install(ctx, func(downloaded, total int64) {
			if !lastReport.IsZero() && time.Since(lastReport) < 150*time.Millisecond && (total <= 0 || downloaded < total) {
				return
			}
			lastReport = time.Now()
			a.updateOnMain(func() {
				a.updateDownloaded = downloaded
				a.updateTotal = total
				a.sigs.updateDownloaded.Set(downloaded)
				a.sigs.updateTotal.Set(total)
			})
		})
		a.updateOnMain(func() {
			a.updateCancel = nil
			if err != nil {
				if ctx.Err() == context.Canceled {
					a.updateStatus = updateAvailable
					a.sigs.updateStatus.Set(updateAvailable)
					return
				}
				a.updateStatus = updateError
				a.updateErr = err.Error()
				a.sigs.updateStatus.Set(updateError)
				a.sigs.updateErr.Set(err.Error())
				return
			}
			a.updateStatus = updateInstalled
			a.sigs.updateStatus.Set(updateInstalled)
		})
	}()
}

func (a *App) closeUpdateDialog() {
	a.updateDialogOpen = false
	a.sigs.updateDialogOpen.Set(false)
}

func (a *App) saveUpdaterSettings(mutate func(*config.AppSettings)) {
	if a.settingsRepo == nil {
		return
	}
	settings, err := a.settingsRepo.Load()
	if err != nil {
		settings = a.settingsSnapshot()
	}
	mutate(&settings)
	if err := a.settingsRepo.Save(settings); err != nil {
		log.Println("updater settings:", err)
		return
	}
	a.setSettings(settings)
}

func (a *App) setAutomaticChecks(on bool) {
	a.autoCheckUpdates = on
	a.saveUpdaterSettings(func(st *config.AppSettings) {
		st.DisableAutoUpdateChecks = !on
	})
}

func (a *App) setAutomaticDownloads(on bool) {
	a.autoDownloadUpdates = on
	a.saveUpdaterSettings(func(st *config.AppSettings) {
		st.AutoDownloadUpdates = on
	})
}

func (a *App) skipCurrentUpdate() {
	if a.updateInfo != nil {
		ver := a.updateInfo.Version
		a.saveUpdaterSettings(func(st *config.AppSettings) {
			st.SkippedUpdateVersion = ver
		})
	}
	a.closeUpdateDialog()
}

// updateDialog renders the in-app update modal using the project's Nocturnal
// Studio typography, glass card surface, pill badges, and button hierarchy.
func (a *App) updateDialog() {
	a.ensureSignals()
	ui.DialogBase(a.sigs.updateDialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.48)))
		panel.Style(
			s.Width(480),
			s.MaxWidth(520),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Radius(16),
			s.Padding(24, 28),
			s.Gap(14),
		).Material(glass.Glass{Clarity: 0.25})

		// ── Header: icon badge + title + version pill ───────────────────────
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Box().Style(
				s.Width(44),
				s.Height(44),
				s.Background(s.Palette.Accent),
				s.Radius(12),
				s.Align(s.Center),
				s.Justify(s.Center),
			).Children(func() {
				ui.Icon(appui.IconRefresh).Style(s.FontSize(22), s.TextColor(s.RGB(255, 255, 255)))
			})
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text(a.trFn("update.dialog.title")).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Row().Style(
					s.Background(s.Palette.SurfaceHover),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Radius(999),
					s.Padding(3, 10),
					s.AlignSelf(s.Start),
				).Children(func() {
					ui.Text(func() string {
						_ = a.sigs.lang.Get()
						if up := a.sigs.updateInfo.Get(); up != nil {
							return appVersionTag + " → v" + strings.TrimPrefix(up.Version, "v")
						}
						return appVersionTag
					}).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				})
			})
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))

		// ── Dynamic body per updater state ──────────────────────────────────
		ui.Dynamic(func() {
			_ = a.sigs.lang.Get()
			status := a.sigs.updateStatus.Get()
			up := a.sigs.updateInfo.Get()

			switch status {
			case updateChecking:
				ui.Row().Style(s.Width(s.Fill), s.Padding(12, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Spinner()
					ui.Text(a.tr("update.dialog.checking")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.Button(a.tr("Close")).OnClick(a.closeUpdateDialog)
				})

			case updateUnavailable:
				ui.Text(a.tr("settings.updates.unavailable")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.PrimaryButton(a.tr("Close")).OnClick(a.closeUpdateDialog)
				})

			case updateUpToDate:
				ui.Row().Style(s.Width(s.Fill), s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(12, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(a.tr("update.dialog.upToDate")).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success))
				})
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.PrimaryButton(a.tr("Close")).OnClick(a.closeUpdateDialog)
				})

			case updateError:
				ui.Row().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Danger), s.Radius(10), s.Padding(12, 14)).Children(func() {
					ui.Text(a.sigs.updateErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxWidth(440))
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(a.tr("Close")).OnClick(a.closeUpdateDialog)
					ui.PrimaryButton(a.tr("Retry")).OnClick(func() {
						go a.runUpdateCheck(false)
					})
				})

			case updateAvailable:
				if up == nil {
					return
				}
				ui.Text(a.tr("update.dialog.available", map[string]any{"version": up.Version})).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				notes := strings.TrimSpace(up.Notes)
				if notes == "" {
					notes = a.tr("update.dialog.noNotes")
				}
				ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(12, 14), s.Gap(6)).Children(func() {
					ui.Text(a.tr("update.dialog.notes")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(200)).Children(func() {
						ui.Text(notes).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button(a.tr("update.dialog.skip")).OnClick(a.skipCurrentUpdate)
					ui.Spacer().Style(s.Grow(1))
					ui.Button(a.tr("update.dialog.later")).OnClick(a.closeUpdateDialog)
					ui.PrimaryButton(a.tr("update.dialog.install")).OnClick(a.startUpdateInstall)
				})

			case updateInstalling:
				ui.Text(a.tr("update.dialog.downloading")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.ProgressBar(func() float64 {
					total := a.sigs.updateTotal.Get()
					if total <= 0 {
						return -1
					}
					return float64(a.sigs.updateDownloaded.Get()) / float64(total)
				}).Style(s.Width(s.Fill))
				ui.Text(func() string {
					dl := a.sigs.updateDownloaded.Get()
					total := a.sigs.updateTotal.Get()
					if total > 0 {
						return formatBytes(dl) + " / " + formatBytes(total)
					}
					if dl > 0 {
						return formatBytes(dl)
					}
					return ""
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.Button(a.tr("Cancel")).OnClick(func() {
						if a.updateCancel != nil {
							a.updateCancel()
						}
					})
				})

			case updateInstalled:
				ui.Row().Style(s.Width(s.Fill), s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(12, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(a.tr("update.dialog.ready")).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success))
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(a.tr("update.dialog.later")).OnClick(a.closeUpdateDialog)
					ui.PrimaryButton(a.tr("update.dialog.relaunch")).OnClick(func() {
						mygo.App.Relaunch()
					})
				})
			}
		})
	})
}
