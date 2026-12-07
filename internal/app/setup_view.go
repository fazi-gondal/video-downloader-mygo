package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/services"
	"github.com/fazi-gondal/video-downloader-mygo/internal/tools"
	appui "github.com/fazi-gondal/video-downloader-mygo/internal/ui"
)

// setupVisible reports whether the first-run setup card should be shown.
func (a *App) setupVisible() bool {
	if a.sigs.ready {
		if a.sigs.setupDismissed.Get() {
			return false
		}
		if a.sigs.toolInstallRunning.Get() {
			return true
		}
		for _, check := range a.sigs.toolChecks.Get() {
			if !check.OK {
				return true
			}
		}
		return false
	}
	if a.setupDismissed {
		return false
	}
	if a.toolInstallRunning {
		return true
	}
	for _, check := range a.toolChecks {
		if !check.OK {
			return true
		}
	}
	return false
}

// setupCard is the focused first-run card on Home. It is the same card opened
// by a blocked download or conversion.
func (a *App) setupCard() {
	a.ensureSignals()
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(720), s.AlignSelf(s.Center)).Children(func() {
		settingsCard(appui.IconDownload, a.trFn("setup.title"), a.trFn("setup.desc"), func() {
			ui.Show(func() bool { return len(a.sigs.toolChecks.Get()) == 0 }, func() {
				ui.Text(a.trFn("setup.checking")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}, func() {
				ui.For(a.sigs.toolChecks, func(c tools.Check) string { return c.Name }, func(check tools.Check) {
					a.setupToolRow(check)
				})
				a.setupActions()
			})
		})
	})
}

func (a *App) setupToolRow(check tools.Check) {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(check.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.Width(70))
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			version := check.Version
			if version == "" {
				version = "—"
			}
			label := version
			if source := a.toolSourceLabel(check.Source); source != "" {
				label = a.tr("settings.tools.versionSource", map[string]any{"version": version, "source": source})
			}
			ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Ellipsis("…"))
			if check.Path != "" {
				ui.Text(check.Path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Ellipsis("…"))
			}
		})
		status, color := a.toolStatusLabel(check, t)
		ui.Row().Style(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(999), s.Padding(4, 10)).Children(func() {
			ui.Text(status).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(color))
		})
		ui.Show(func() bool { return !a.sigs.toolInstallRunning.Get() }, func() {
			ui.Button(a.trFn("setup.choose")).OnClick(func() {
				tool := check.Name
				if tool == "ffprobe" {
					tool = "ffmpeg"
				}
				go a.pickToolPath(tool)
			})
		})
	})
}

func (a *App) toolInstallStatusBlock() {
	ui.Show(a.sigs.toolInstallRunning, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Spinner()
			ui.Text(func() string {
				_ = a.sigs.toolInstallStage.Get()
				_ = a.sigs.toolInstallName.Get()
				_ = a.sigs.lang.Get()
				return a.toolInstallStageText()
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Show(func() bool { return a.sigs.toolInstallTotal.Get() > 0 }, func() {
				ui.ProgressBar(func() float64 {
					total := a.sigs.toolInstallTotal.Get()
					if total <= 0 {
						return 0
					}
					return float64(a.sigs.toolInstallDownloaded.Get()) / float64(total)
				}).Style(s.Width(140))
			})
			ui.Button(a.trFn("setup.cancel")).OnClick(func() {
				a.cancelToolInstall()
			})
		})
		ui.Show(func() bool { return a.sigs.toolInstallErr.Get() != "" }, func() {
			ui.Text(a.sigs.toolInstallErr).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxWidth(680))
		})
	}, func() {
		ui.Show(func() bool { return a.sigs.toolInstallErr.Get() != "" }, func() {
			ui.Text(a.sigs.toolInstallErr).Style(s.FontSize(11), s.TextColor(s.Palette.Danger), s.MaxWidth(680))
		})
	})
}

func (a *App) setupActions() {
	a.toolInstallStatusBlock()
	ui.Show(func() bool { return !a.sigs.toolInstallRunning.Get() }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			brew := services.HomebrewPath()
			_, staticAvailable := services.StaticToolSource()
			ui.Show(func() bool {
				_ = a.sigs.toolChecks.Get()
				return a.setupFFmpegMissing() && !a.sigs.toolInstallSucceeded.Get() && (brew != "" || staticAvailable)
			}, func() {
				label := a.trFn("setup.download")
				if brew != "" {
					label = a.trFn("setup.installBrew")
				}
				ui.PrimaryButton(label).OnClick(func() {
					a.startToolInstall(false)
				})
			})
			ui.Show(func() bool {
				return a.sigs.toolInstallErr.Get() != "" && brew != "" && staticAvailable && !a.sigs.toolInstallSucceeded.Get()
			}, func() {
				ui.Button(a.trFn("setup.download")).OnClick(func() {
					a.startToolInstall(true)
				})
			})
			ui.Button(a.trFn("settings.tools.updateYtDlp")).OnClick(func() {
				a.startYtDlpUpdate(a.settingsSnapshot().YtDlpManifestURL)
			})
			ui.Button(a.trFn("setup.later")).OnClick(func() {
				a.setupDismissed = true
				a.invalidate()
			})
			ui.Button(a.trFn("settings.tools.recheck")).OnClick(func() {
				a.refreshToolChecks()
				a.invalidate()
			})
		})
		ui.Dynamic(func() {
			_ = a.sigs.toolChecks.Get()
			_ = a.sigs.lang.Get()
			if a.setupFFmpegMissing() && a.sigs.toolInstallSucceeded.Get() {
				ui.Text(a.tr("settings.tools.checking")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			} else if a.setupFFmpegMissing() {
				switch {
				case services.HomebrewPath() != "":
					ui.Text(a.tr("setup.brewDetected")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				default:
					if _, ok := services.StaticToolSource(); ok {
						ui.Text(a.tr("setup.staticFallback")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					} else {
						ui.Text(a.tr("setup.installUnavailable")).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
					}
				}
			}
		})
	})
}

func (a *App) setupFFmpegMissing() bool {
	for _, check := range a.toolChecks {
		if (check.Name == "ffmpeg" || check.Name == "ffprobe") && !check.OK {
			return true
		}
	}
	return false
}

func (a *App) setToolCheck(check tools.Check) {
	if check.Name == "ffmpeg" || check.Name == "ffprobe" {
		a.toolInstallSucceeded = false
	}
	for i := range a.toolChecks {
		if a.toolChecks[i].Name == check.Name {
			a.toolChecks[i] = check
			return
		}
	}
	a.toolChecks = append(a.toolChecks, check)
	order := map[string]int{"yt-dlp": 0, "ffmpeg": 1, "ffprobe": 2}
	sort.SliceStable(a.toolChecks, func(i, j int) bool {
		return order[a.toolChecks[i].Name] < order[a.toolChecks[j].Name]
	})
}

func (a *App) toolSourceLabel(source string) string {
	switch source {
	case tools.SourceBuiltin:
		return a.tr("settings.tools.source.builtin")
	case tools.SourceManaged:
		return a.tr("settings.tools.source.managed")
	case tools.SourceSystem:
		return a.tr("settings.tools.source.system")
	case tools.SourceCustom:
		return a.tr("settings.tools.source.custom")
	}
	return ""
}

func (a *App) toolStatusLabel(check tools.Check, t *ui.Theme) (string, s.Color) {
	switch {
	case check.OK:
		return a.tr("settings.tools.available"), t.Success
	case check.TimedOut:
		return a.tr("settings.tools.timedOut"), t.Accent
	case check.Path != "":
		return a.tr("settings.tools.unavailable"), t.Danger
	default:
		return a.tr("settings.tools.missing"), t.Danger
	}
}

func (a *App) toolInstallStageText() string {
	name := a.toolInstallName
	switch a.toolInstallStage {
	case services.ToolStageChecking:
		return a.tr("setup.stage.checking")
	case services.ToolStageDownloading:
		return a.tr("setup.stage.downloading", map[string]any{"name": name})
	case services.ToolStageVerifying:
		return a.tr("setup.stage.verifying", map[string]any{"name": name})
	case services.ToolStageInstalling:
		return a.tr("setup.stage.installing")
	case services.ToolStageSelfCheck:
		return a.tr("setup.stage.selfCheck", map[string]any{"name": name})
	case services.ToolStageHomebrew:
		return a.tr("setup.stage.homebrew")
	default:
		return a.tr("setup.stage.preparing")
	}
}

func (a *App) toolStageLabel(stage services.ToolInstallStage) string {
	switch stage {
	case services.ToolStageChecking:
		return a.tr("setup.stageLabel.checking")
	case services.ToolStageDownloading:
		return a.tr("setup.stageLabel.downloading")
	case services.ToolStageVerifying:
		return a.tr("setup.stageLabel.verifying")
	case services.ToolStageInstalling:
		return a.tr("setup.stageLabel.installing")
	case services.ToolStageSelfCheck:
		return a.tr("setup.stageLabel.selfCheck")
	case services.ToolStageHomebrew:
		return a.tr("setup.stageLabel.homebrew")
	default:
		return a.tr("setup.stageLabel.preparing")
	}
}

func (a *App) toolInstallErrorText(err error) string {
	var installErr *services.ToolInstallError
	if errors.As(err, &installErr) {
		return a.tr("setup.failedStage", map[string]any{
			"stage": a.toolStageLabel(installErr.Stage),
			"err":   installErr.Err.Error(),
		})
	}
	if errors.Is(err, services.ErrToolInstallUnsupported) {
		return a.tr("setup.installUnavailable")
	}
	return a.tr("setup.failed", map[string]any{"err": err.Error()})
}

func (a *App) startToolInstall(useStatic bool) {
	if a.toolInstallRunning || a.toolInstallSucceeded {
		return
	}
	brew := services.HomebrewPath()
	source, staticAvailable := services.StaticToolSource()
	if useStatic {
		brew = ""
	}
	if brew == "" && !staticAvailable {
		a.toolInstallErr = a.tr("setup.installUnavailable")
		a.invalidate()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.toolInstallRunning = true
	a.toolInstallSucceeded = false
	a.toolInstallCancel = cancel
	a.toolInstallStage = services.ToolStagePreparing
	a.toolInstallName = ""
	a.toolInstallDownloaded = 0
	a.toolInstallTotal = 0
	a.toolInstallErr = ""
	a.invalidate()

	go func() {
		defer cancel()
		var lastReport time.Time
		err := services.InstallFFmpeg(ctx, services.ToolInstallOptions{
			ManagedDir: tools.ManagedDir(),
			Homebrew:   brew,
			Source:     source,
		}, func(progress services.ToolInstallProgress) {
			if progress.Stage == services.ToolStageDownloading &&
				!lastReport.IsZero() && time.Since(lastReport) < 200*time.Millisecond &&
				(progress.Total <= 0 || progress.Downloaded < progress.Total) {
				return
			}
			lastReport = time.Now()
			a.updateOnMain(func() {
				a.toolInstallStage = progress.Stage
				a.toolInstallName = progress.Name
				a.toolInstallDownloaded = progress.Downloaded
				a.toolInstallTotal = progress.Total
				a.invalidate()
			})
		})
		a.updateOnMain(func() {
			a.toolInstallRunning = false
			a.toolInstallCancel = nil
			switch {
			case err == nil:
				a.toolInstallErr = ""
				a.toolInstallSucceeded = true
				a.showToast(a.tr("setup.installed"))
				a.refreshToolChecks()
			case errors.Is(err, context.Canceled):
				a.toolInstallErr = a.tr("setup.cancelled")
			default:
				a.toolInstallErr = a.toolInstallErrorText(err)
			}
			a.invalidate()
		})
	}()
}

func (a *App) cancelToolInstall() {
	if a.toolInstallCancel != nil {
		a.toolInstallErr = a.tr("setup.cancelling")
		a.toolInstallCancel()
		a.invalidate()
	}
}

func (a *App) currentYtDlpVersion() string {
	for _, check := range a.toolChecks {
		if check.Name == "yt-dlp" {
			return check.Version
		}
	}
	return ""
}

func (a *App) ytDlpUpdateErrorText(err error) string {
	switch {
	case errors.Is(err, services.ErrYtDlpManifestSignature), errors.Is(err, services.ErrYtDlpManifestFormat):
		return a.tr("setup.manifestInvalid")
	case errors.Is(err, services.ErrYtDlpManifestUnavailable):
		return a.tr("setup.manifestUnavailable")
	default:
		return a.toolInstallErrorText(err)
	}
}

func (a *App) startYtDlpUpdate(manifestURL string) {
	if a.toolInstallRunning {
		return
	}
	currentVersion := a.currentYtDlpVersion()
	ctx, cancel := context.WithCancel(context.Background())
	a.toolInstallRunning = true
	a.toolInstallCancel = cancel
	a.toolInstallStage = services.ToolStageChecking
	a.toolInstallName = "yt-dlp"
	a.toolInstallDownloaded = 0
	a.toolInstallTotal = 0
	a.toolInstallErr = ""
	a.invalidate()

	go func() {
		defer cancel()
		finish := func(err error, version string) {
			a.updateOnMain(func() {
				a.toolInstallRunning = false
				a.toolInstallCancel = nil
				switch {
				case err == nil:
					a.toolInstallErr = ""
					if version != "" {
						a.showToast(a.tr("setup.ytdlpUpdated", map[string]any{"version": version}))
					} else {
						a.showToast(a.tr("setup.ytdlpUpToDate", map[string]any{"version": currentVersion}))
					}
					if version != "" {
						a.refreshToolChecks()
					}
				case errors.Is(err, context.Canceled):
					a.toolInstallErr = a.tr("setup.cancelled")
				default:
					a.toolInstallErr = a.ytDlpUpdateErrorText(err)
				}
				a.invalidate()
			})
		}

		update, err := services.CheckYtDlpUpdate(ctx, manifestURL, services.YtDlpManifestPublicKey())
		if err != nil {
			finish(err, "")
			return
		}
		if currentVersion != "" && services.CompareYtDlpVersions(update.Version, currentVersion) <= 0 {
			finish(nil, "")
			return
		}

		var lastReport time.Time
		err = services.InstallYtDlpUpdate(ctx, update, services.YtDlpInstallOptions{ManagedDir: tools.ManagedDir()}, func(progress services.ToolInstallProgress) {
			if progress.Stage == services.ToolStageDownloading &&
				!lastReport.IsZero() && time.Since(lastReport) < 200*time.Millisecond &&
				(progress.Total <= 0 || progress.Downloaded < progress.Total) {
				return
			}
			lastReport = time.Now()
			a.updateOnMain(func() {
				a.toolInstallStage = progress.Stage
				a.toolInstallName = progress.Name
				a.toolInstallDownloaded = progress.Downloaded
				a.toolInstallTotal = progress.Total
				a.invalidate()
			})
		})
		if err != nil {
			finish(err, "")
			return
		}
		finish(nil, update.Version)
	}()
}

func (a *App) pickToolPath(tool string) {
	title := a.tr("setup.chooseTitleYtDlp")
	if tool == "ffmpeg" {
		title = a.tr("setup.chooseTitleFFmpeg")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.window(), Title: title})
	if err != nil || len(paths) == 0 {
		return
	}
	path := paths[0]
	a.updateOnMain(func() {
		if tool == "ffmpeg" {
			if !strings.HasPrefix(strings.ToLower(filepath.Base(path)), "ffmpeg") {
				a.showToast(a.tr("setup.chooseFFmpegInvalid"))
				return
			}
			ffprobeName := "ffprobe"
			if runtime.GOOS == "windows" {
				ffprobeName = "ffprobe.exe"
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), ffprobeName)); err != nil {
				a.showToast(a.tr("setup.needsFFprobe"))
				return
			}
		}
		settings := a.settingsSnapshot()
		if tool == "yt-dlp" {
			settings.YtDlpPath = path
		} else {
			settings.FFmpegPath = path
		}
		if a.settingsRepo != nil {
			if err := a.settingsRepo.Save(settings); err != nil {
				a.showToast(a.tr("Could not save settings: ") + err.Error())
				return
			}
		}
		a.applySettings(settings)
		a.refreshToolChecks()
		a.invalidate()
	})
}

// toolReady uses the latest probe result; before the first probe completes it
// falls back to the fast startup path.
func (a *App) toolReady(name string) bool {
	for _, check := range a.toolChecks {
		if check.Name == name {
			// A timed-out probe is not proof that the binary is missing; the
			// resolver keeps using it too. The card still shows the timeout.
			return check.OK || check.TimedOut
		}
	}
	if a.ffmpeg == nil {
		return name == "yt-dlp" && a.ytdlp != nil
	}
	switch name {
	case "yt-dlp":
		return a.ytdlp != nil
	case "ffmpeg":
		return a.ffmpeg.Available()
	case "ffprobe":
		return a.ffmpeg.HasFFprobe()
	}
	return false
}

// requireTools blocks an action before it reaches yt-dlp or FFmpeg and opens
// the same setup card on Home. needProbe is set for conversion, which uses
// ffprobe for duration and codec checks.
func (a *App) requireTools(needYtDlp, needProbe bool) bool {
	if (!needYtDlp || a.toolReady("yt-dlp")) && a.toolReady("ffmpeg") && (!needProbe || a.toolReady("ffprobe")) {
		return true
	}
	a.setupDismissed = false
	a.page = PageDashboard
	a.invalidate()
	a.showToast(a.tr("setup.blocked"))
	return false
}
