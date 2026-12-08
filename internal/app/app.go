package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/config"
	"github.com/fazi-gondal/video-downloader-mygo/internal/models"
	"github.com/fazi-gondal/video-downloader-mygo/internal/services"
	"github.com/fazi-gondal/video-downloader-mygo/internal/tools"
	appui "github.com/fazi-gondal/video-downloader-mygo/internal/ui"
)

//go:embed assets/icon.png
var _trayIconPNG []byte

const (
	PageDashboard = "dashboard"
	PageDownloads = "downloads"
	PageConverter = "converter"
	PageHistory   = "history"
	PageSettings  = "settings"
	PageAbout     = "about"
	PageConfig    = "config"

	audioTracksNone   = "none"
	audioTracksAll    = "all"
	audioTracksCustom = "custom"

	subtitleModeNone    = "none"
	subtitleModeAll     = "all"
	subtitleModeCustom  = "custom"
	thumbnailCacheLimit = 256

	sidebarWidth    = 212
	pageInset       = 16
	heroInset       = 40
	topBarHeight    = 44
	contentMaxWidth = 720
	contentMinWidth = 320
)

type App struct {
	winMu                     sync.RWMutex
	win                       *mygo.Window
	pendingMu                 sync.Mutex
	pendingUpdates            []func()
	settingsRepo              *config.SettingsRepository
	settingsMu                sync.RWMutex
	settings                  config.AppSettings // worker-visible snapshot, protected by settingsMu
	settingsDraft             config.AppSettings // editable UI state, accessed on the main thread
	settingsDraftReady        bool
	settingsSlidersReady      bool
	maxConcurrentSlider       float64
	concurrentFragmentsSlider float64
	ffmpeg                    *services.FFmpegService
	ytdlp                     *services.YtDlpService
	manager                   *services.DownloadManager
	conv                      *services.ConversionService
	history                   *services.HistoryService
	resumeStore               *services.ResumeStore
	closePrompting            atomic.Bool
	closeApproved             atomic.Bool
	closeDialogOpen           bool
	closeDialogBusy           bool
	closeDialogErr            string
	closeDialogCount          int
	trayMu                    sync.Mutex
	tray                      *mygo.Tray
	updaterEnabled            bool
	autoCheckUpdates          bool
	autoDownloadUpdates       bool
	availableUpdateVer        string
	updateDialogOpen          bool
	updateStatus              updateDialogState
	updateInfo                *mygo.Update
	updateErr                 string
	updateDownloaded          int64
	updateTotal               int64
	updateCancel              context.CancelFunc

	page string

	urlInput           string
	analyzing          bool
	analyzeError       string
	analyzeUnsupported bool
	currentMedia       *models.MediaInfo
	currentPlaylist    *models.PlaylistInfo
	selectedEntries    map[int]bool

	extractOpen           bool
	extractProgress       float32
	heroContentHeight     float32
	extractInput          string
	extractBusy           bool
	extractError          string
	extractResult         *services.SiteExtractResult
	extractItems          []extractItem
	extractSelected       map[int]bool
	extractToken          uint64
	extractCancel         context.CancelFunc
	toolChecks            []tools.Check
	toolCheckToken        uint64
	appliedYtDlpPath      string
	appliedFFmpegPath     string
	setupDismissed        bool
	toolInstallRunning    bool
	toolInstallCancel     context.CancelFunc
	toolInstallStage      services.ToolInstallStage
	toolInstallName       string
	toolInstallDownloaded int64
	toolInstallTotal      int64
	toolInstallErr        string
	toolInstallSucceeded  bool
	lang                  string

	mode                models.DownloadMode
	maxHeight           int
	container           string
	preferredContainer  string
	audioFormat         string
	audioTracksMode     string
	selectedAudio       map[string]*bool
	subtitleMode        string
	selectedSubtitle    map[string]*bool
	selectedVideoFormat string
	selectedAudioFormat string
	selectedVideoLabel  string // shown in Select
	selectedAudioLabel  string
	formatsOpen         bool // Collapsible: advanced format IDs
	formatsLoading      bool

	videoFmtLabels []string
	videoFmtIDs    []string
	audioFmtLabels []string
	audioFmtIDs    []string

	playlistQueued, playlistDone, playlistFailed int
	playlistActive                               bool
	playlistBatchID                              uint64

	tasksMu sync.Mutex
	tasks   []models.DownloadTaskSnapshot

	convSource string
	convFormat string
	convKind   models.MediaKind
	// convAudioBitrateKbps is used for lossy audio conversion targets.
	convAudioBitrateKbps int
	convJobs             []models.ConversionJobSnapshot
	convJobsMu           sync.Mutex
	remuxMu              sync.Mutex
	remuxSource          string
	remuxTarget          string
	remuxChecking        bool
	remuxKnown           bool
	remuxResult          bool

	historyEntries []services.HistoryEntry
	historyLoaded  bool
	historyQuery   string
	historyFilter  string

	settingsHeaders       string
	settingsSubtitleLangs string
	settingsRateLimit     string

	sigs appSignals

	toastMsg    string
	toastUntil  time.Time
	sidebarOpen [2]bool

	thumbnailMu       sync.Mutex
	thumbnails        map[string]*ui.Bitmap
	thumbnailLoading  map[string]bool
	thumbnailFailures map[string]bool
	thumbnailOrder    []string
}

func cloneAppSettings(settings config.AppSettings) config.AppSettings {
	if settings.CustomHeaders != nil {
		headers := settings.CustomHeaders
		settings.CustomHeaders = make(map[string]string, len(headers))
		for key, value := range headers {
			settings.CustomHeaders[key] = value
		}
	}
	if settings.SubtitleLangs != nil {
		settings.SubtitleLangs = append([]string(nil), settings.SubtitleLangs...)
	}
	return settings
}

// settingsSnapshot returns an immutable copy for worker and background code.
func (a *App) settingsSnapshot() config.AppSettings {
	a.settingsMu.RLock()
	defer a.settingsMu.RUnlock()
	return cloneAppSettings(a.settings)
}

func (a *App) setSettings(settings config.AppSettings) {
	settings = cloneAppSettings(settings)
	a.settingsMu.Lock()
	a.settings = settings
	a.settingsMu.Unlock()
}

func (a *App) ensureSettingsDraft() {
	if a.settingsDraftReady {
		if !a.settingsSlidersReady {
			a.syncPerformanceSliders(a.settingsDraft)
		}
		return
	}
	a.settingsDraft = a.settingsSnapshot()
	a.settingsDraftReady = true
	a.syncPerformanceSliders(a.settingsDraft)
}

func (a *App) settingsDraftSnapshot() config.AppSettings {
	a.ensureSettingsDraft()
	return cloneAppSettings(a.settingsDraft)
}

func (a *App) publishSettingsDraft() {
	a.ensureSettingsDraft()
	a.setSettings(a.settingsDraft)
}

func (a *App) applySettings(settings config.AppSettings) (toolPathsChanged bool) {
	settings = cloneAppSettings(settings)
	toolPathsChanged = a.appliedYtDlpPath != settings.YtDlpPath || a.appliedFFmpegPath != settings.FFmpegPath
	tools.SetOverrides(settings.YtDlpPath, settings.FFmpegPath)
	services.SetAryPlusAPIKey(settings.ARYPlusAPIKey)
	a.appliedYtDlpPath = settings.YtDlpPath
	a.appliedFFmpegPath = settings.FFmpegPath
	a.setSettings(settings)
	a.settingsDraft = cloneAppSettings(settings)
	a.settingsDraftReady = true
	a.syncPerformanceSliders(settings)
	return toolPathsChanged
}

func (a *App) syncPerformanceSliders(settings config.AppSettings) {
	a.maxConcurrentSlider = float64(min(max(settings.MaxConcurrent, 1), 16))
	a.concurrentFragmentsSlider = float64(min(max(settings.ConcurrentFragments, 1), 32))
	a.settingsSlidersReady = true
}

func New() *App {
	repo := config.NewSettingsRepository()
	settings, err := repo.Load()
	if err != nil {
		log.Println("settings:", err)
	}
	tools.SetOverrides(settings.YtDlpPath, settings.FFmpegPath)
	tools.RecoverManagedTools(time.Now())
	services.SetAryPlusAPIKey(settings.ARYPlusAPIKey)
	ffmpeg := services.NewFFmpegService()
	a := &App{
		settingsRepo:         repo,
		settings:             cloneAppSettings(settings),
		settingsDraft:        cloneAppSettings(settings),
		settingsDraftReady:   true,
		appliedYtDlpPath:     settings.YtDlpPath,
		appliedFFmpegPath:    settings.FFmpegPath,
		ffmpeg:               ffmpeg,
		page:                 PageDashboard,
		mode:                 models.ModeVideoAudio,
		maxHeight:            1080,
		container:            "mp4",
		preferredContainer:   "mp4",
		audioFormat:          "mp3",
		audioTracksMode:      audioTracksNone,
		subtitleMode:         subtitleModeNone,
		convFormat:           "mp3",
		convKind:             models.KindAudio,
		convAudioBitrateKbps: 320,
		selectedEntries:      map[int]bool{},
		selectedAudio:        map[string]*bool{},
		selectedSubtitle:     map[string]*bool{},
		sidebarOpen:          [2]bool{true, true},
		formatsOpen:          false,
		selectedVideoLabel:   "Auto (best for resolution)",
		selectedAudioLabel:   "Auto (Opus / best)",
		historyFilter:        "all",
		settingsRateLimit:    strconv.Itoa(settings.RateLimitKbps),
		thumbnails:           map[string]*ui.Bitmap{},
		thumbnailLoading:     map[string]bool{},
		thumbnailFailures:    map[string]bool{},
	}
	a.syncPerformanceSliders(settings)
	var headerLines []string
	for key, value := range settings.CustomHeaders {
		headerLines = append(headerLines, key+": "+value)
	}
	sort.Strings(headerLines)
	a.settingsHeaders = strings.Join(headerLines, "\n")
	a.settingsSubtitleLangs = strings.Join(settings.SubtitleLangs, ", ")
	if settings.MultiAudio {
		a.audioTracksMode = audioTracksAll
	}
	if settings.WriteSubtitles {
		a.subtitleMode = subtitleModeFromSettings(settings)
		for _, lang := range settings.SubtitleLangs {
			if lang != "" && lang != "all" {
				a.selectedSubtitle[lang] = boolPtr(true)
			}
		}
	}
	a.ytdlp = services.NewYtDlpService(ffmpeg.Path(), a.settingsSnapshot)
	a.manager = services.NewDownloadManager(a.ytdlp, settings.MaxConcurrent)
	a.conv = services.NewConversionService(ffmpeg)
	hist, err := services.NewHistoryService()
	if err != nil {
		log.Println("history:", err)
	}
	a.history = hist
	resumeStore, err := services.NewResumeStore()
	if err != nil {
		log.Println("download recovery:", err)
		a.toastMsg = "Download recovery is unavailable: " + err.Error()
		a.toastUntil = time.Now().Add(5 * time.Second)
	} else {
		a.resumeStore = resumeStore
		if err := a.restoreResumableDownloads(); err != nil {
			log.Println("download recovery:", err)
			a.toastMsg = "Could not restore paused downloads: " + err.Error()
			a.toastUntil = time.Now().Add(5 * time.Second)
		}
	}
	if a.resumeStore != nil {
		go a.cleanupStaleStagingDirs()
	}
	a.refreshToolChecks()
	go a.pumpDownloadEvents()
	go a.pumpConversionEvents()
	return a
}

func (a *App) SetWindow(w *mygo.Window) {
	w.OnClose(a.handleWindowClose)
	a.winMu.Lock()
	a.win = w
	a.pendingMu.Lock()
	pending := append([]func(){}, a.pendingUpdates...)
	a.pendingUpdates = nil
	a.pendingMu.Unlock()
	a.winMu.Unlock()
	for _, fn := range pending {
		w.Update(fn)
	}
}

func (a *App) restoreResumableDownloads() error {
	snapshots, err := a.resumeStore.Load()
	if err != nil {
		return err
	}
	for _, snapshot := range snapshots {
		if snapshot.ID == "" || snapshot.Request.URL == "" {
			log.Printf("download recovery: skipping invalid task record %q", snapshot.ID)
			continue
		}
		task := models.RestorePausedDownloadTask(snapshot)
		if err := a.manager.RestorePausedTask(task); err != nil {
			log.Printf("download recovery: could not restore task %q: %v", snapshot.ID, err)
		}
	}
	a.tasksMu.Lock()
	a.tasks = a.manager.Snapshots()
	a.tasksMu.Unlock()
	return nil
}

// cleanupStaleStagingDirs removes old .mygo-download-* directories left by a
// crash. It only scans known output directories, never follows symlinks, and
// keeps every staging directory recorded by a paused task. Errors are logged;
// startup and downloads are never blocked.
func (a *App) cleanupStaleStagingDirs() {
	if a.resumeStore == nil {
		return
	}
	snapshots, err := a.resumeStore.Load()
	if err != nil {
		log.Printf("staging cleanup: cannot read paused downloads: %v", err)
		return
	}

	dirs := []string{a.settingsSnapshot().DownloadDir}
	keep := make(map[string]bool)
	addSnapshot := func(snapshot models.DownloadTaskSnapshot) {
		if snapshot.StagingDir != "" {
			keep[snapshot.StagingDir] = true
		}
		if snapshot.Request.OutputDir != "" {
			dirs = append(dirs, snapshot.Request.OutputDir)
		}
	}
	for _, snapshot := range snapshots {
		addSnapshot(snapshot)
	}
	if a.manager != nil {
		for _, snapshot := range a.manager.Snapshots() {
			addSnapshot(snapshot)
		}
	}
	if a.history != nil {
		entries, err := a.history.List(500)
		if err != nil {
			log.Printf("staging cleanup: read history: %v", err)
		}
		for _, entry := range entries {
			if entry.OutputDir != "" {
				dirs = append(dirs, entry.OutputDir)
			}
		}
	}

	result := services.CleanupStaleStagingDirs(dirs, keep, services.DefaultStaleStagingAge, time.Now())
	for _, path := range result.Removed {
		log.Printf("staging cleanup: removed %s", path)
	}
	for _, err := range result.Errors {
		log.Printf("staging cleanup: %v", err)
	}
}

func (a *App) persistResumableDownloads() error {
	if a.manager == nil {
		return nil
	}
	if a.resumeStore == nil {
		return fmt.Errorf("download recovery store is unavailable")
	}
	snapshots := a.manager.Snapshots()
	resumable := snapshots[:0]
	for _, snapshot := range snapshots {
		if !snapshot.State.IsTerminal() {
			resumable = append(resumable, snapshot)
		}
	}
	return a.resumeStore.Save(resumable)
}

func (a *App) handleWindowClose(e *mygo.CloseEvent) {
	if a.closeApproved.Load() || a.manager == nil || !a.hasUnfinishedDownloads() {
		return
	}
	e.PreventDefault()
	if !a.closePrompting.CompareAndSwap(false, true) {
		return
	}
	a.updateOnMain(a.openCloseDialog)
}

func (a *App) unfinishedDownloadsCount() int {
	if a.manager == nil {
		return 0
	}
	n := 0
	for _, snapshot := range a.manager.Snapshots() {
		if !snapshot.State.IsTerminal() {
			n++
		}
	}
	return n
}

func (a *App) hasUnfinishedDownloads() bool {
	return a.unfinishedDownloadsCount() > 0
}

func (a *App) openCloseDialog() {
	count := a.unfinishedDownloadsCount()
	a.closeDialogCount = count
	a.closeDialogErr = ""
	a.closeDialogBusy = false
	a.closeDialogOpen = true
	a.ensureSignals()
	a.sigs.closeDialogCount.Set(count)
	a.sigs.closeDialogErr.Set("")
	a.sigs.closeDialogBusy.Set(false)
	a.sigs.closeDialogOpen.Set(true)
}

func (a *App) dismissCloseDialog() {
	if a.closeDialogBusy {
		return
	}
	a.closeDialogErr = ""
	a.closeDialogOpen = false
	a.ensureSignals()
	a.sigs.closeDialogErr.Set("")
	a.sigs.closeDialogOpen.Set(false)
	a.closePrompting.Store(false)
}

func (a *App) closeMinimizeToTray() {
	if a.closeDialogBusy {
		return
	}
	a.closeDialogErr = ""
	a.closeDialogOpen = false
	a.ensureSignals()
	a.sigs.closeDialogErr.Set("")
	a.sigs.closeDialogOpen.Set(false)
	a.minimizeToTray() // resets closePrompting; does NOT set closeApproved
}

func (a *App) setCloseDialogError(msg string) {
	a.updateOnMain(func() {
		a.closeDialogBusy = false
		a.closeDialogErr = msg
		a.ensureSignals()
		a.sigs.closeDialogBusy.Set(false)
		a.sigs.closeDialogErr.Set(msg)
	})
}

func (a *App) finishApprovedClose() {
	a.closeApproved.Store(true)
	a.updateOnMain(func() {
		a.closeDialogBusy = false
		a.closeDialogOpen = false
		a.ensureSignals()
		a.sigs.closeDialogBusy.Set(false)
		a.sigs.closeDialogOpen.Set(false)
		if win := a.window(); win != nil {
			win.Close()
		}
	})
}

func (a *App) closePauseAndQuit() {
	if a.closeDialogBusy {
		return
	}
	a.closeDialogBusy = true
	a.closeDialogErr = ""
	a.ensureSignals()
	a.sigs.closeDialogBusy.Set(true)
	a.sigs.closeDialogErr.Set("")

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := a.manager.PauseAll(ctx); err != nil {
			a.setCloseDialogError(a.tr("close.dialog.errPause", map[string]any{"err": err.Error()}))
			return
		}
		if err := a.persistResumableDownloads(); err != nil {
			a.setCloseDialogError(a.tr("close.dialog.errSave", map[string]any{"err": err.Error()}))
			return
		}
		a.finishApprovedClose()
	}()
}

func (a *App) closeCancelAndQuit() {
	if a.closeDialogBusy {
		return
	}
	a.closeDialogBusy = true
	a.closeDialogErr = ""
	a.ensureSignals()
	a.sigs.closeDialogBusy.Set(true)
	a.sigs.closeDialogErr.Set("")

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		a.manager.CancelAll()
		if err := a.manager.WaitForTerminal(ctx); err != nil {
			a.setCloseDialogError(a.tr("close.dialog.errStop", map[string]any{"err": err.Error()}))
			return
		}
		if a.resumeStore != nil {
			if err := a.resumeStore.Save(nil); err != nil {
				a.setCloseDialogError(a.tr("close.dialog.errClear", map[string]any{"err": err.Error()}))
				return
			}
		}
		a.finishApprovedClose()
	}()
}

// closeConfirmDialog renders the close-with-active-downloads modal using the
// project's Nocturnal Studio typography, glass card surface, and button hierarchy.
func (a *App) closeConfirmDialog() {
	a.ensureSignals()
	ui.DialogBase(a.sigs.closeDialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.48)))
		panel.Style(
			style.Width(480),
			style.MaxWidth(520),
			style.BorderWidth(1),
			style.BorderColor(style.Palette.Border),
			style.Radius(16),
			style.Padding(24, 28),
			style.Gap(14),
		).Material(glass.Glass{Clarity: 0.25})

		// ── Header: icon badge + title + active count pill ──────────────────
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Box().Style(
				style.Width(44),
				style.Height(44),
				style.Background(style.Palette.Warning),
				style.Radius(12),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				ui.Icon(appui.IconDownload).Style(style.FontSize(22), style.TextColor(style.RGB(255, 255, 255)))
			})
			ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
				ui.Text(a.trFn("close.dialog.title")).Style(style.FontSize(18), style.FontWeight(style.Bold))
				ui.Row().Style(
					style.Background(style.Palette.SurfaceHover),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Border),
					style.Radius(999),
					style.Padding(3, 10),
					style.AlignSelf(style.Start),
				).Children(func() {
					ui.Text(func() string {
						_ = a.sigs.lang.Get()
						count := a.sigs.closeDialogCount.Get()
						if count > 0 {
							return a.tr("close.dialog.badge", map[string]any{"count": count})
						}
						return a.tr("close.dialog.badgeFallback")
					}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
				})
			})
		})

		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))

		// ── Body: prompt message + detail card + optional error/busy ────────
		ui.Text(a.trFn("close.dialog.message")).Style(style.FontSize(13), style.TextColor(style.Palette.Text))

		ui.Column().Style(
			style.Width(style.Fill),
			style.Background(style.Palette.SurfaceHover),
			style.BorderWidth(1),
			style.BorderColor(style.Palette.Border),
			style.Radius(10),
			style.Padding(12, 14),
			style.Gap(4),
		).Children(func() {
			ui.Text(a.trFn("close.dialog.detail")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})

		ui.Dynamic(func() {
			_ = a.sigs.lang.Get()
			errMsg := a.sigs.closeDialogErr.Get()
			busy := a.sigs.closeDialogBusy.Get()

			if errMsg != "" {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Background(style.Palette.Surface),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Danger),
					style.Radius(10),
					style.Padding(12, 14),
				).Children(func() {
					ui.Text(errMsg).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.MaxWidth(440))
				})
			}

			if busy {
				ui.Row().Style(style.Width(style.Fill), style.Padding(4, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text(a.tr("close.dialog.working")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
				})
			}

			ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					ui.Button(a.tr("close.dialog.cancelAll")).
						Disabled(busy).
						Style(style.Grow(1), style.TextColor(style.Palette.Danger)).
						OnClick(a.closeCancelAndQuit)
					ui.Button(a.tr("close.dialog.pauseAndClose")).
						Disabled(busy).
						Style(style.Grow(1)).
						OnClick(a.closePauseAndQuit)
				})
				ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					ui.Button(a.tr("close.dialog.keepDownloading")).
						Disabled(busy).
						Style(style.Grow(1)).
						OnClick(a.dismissCloseDialog)
					ui.PrimaryButton(a.tr("close.dialog.minimizeToTray")).
						Disabled(busy).
						Style(style.Grow(1)).
						OnClick(a.closeMinimizeToTray)
				})
			})
		})
	})
}

// minimizeToTray hides the window and shows a system-tray icon so downloads
// continue running in the background. The user can restore the window by
// clicking the tray icon, or quit cleanly from the tray menu.
func (a *App) minimizeToTray() {
	win := a.window()
	if win == nil {
		a.closePrompting.Store(false)
		return
	}

	items := []*mygo.MenuItem{
		{
			Label: "Show Video Downloader",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) { a.showFromTray() },
		},
	}
	if a.updaterEnabled {
		items = append(items, &mygo.MenuItem{
			Label: "Check for Updates…",
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				a.updateOnMain(func() {
					a.showFromTray()
					a.checkForUpdates()
				})
			},
		})
	}
	items = append(items, mygo.Separator(), &mygo.MenuItem{
		Label: "Quit",
		Click: func(_ *mygo.MenuItem, _ *mygo.Window) { a.quitFromTray() },
	})
	trayMenu := mygo.NewMenu(items)

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "vd-main",
		Icon:    _trayIconPNG,
		ToolTip: "Video Downloader — downloading in background",
		Menu:    trayMenu,
	})
	if err != nil {
		// Tray unavailable (e.g. Linux without libayatana); fall back to keeping the window open.
		log.Println("tray: could not create tray icon:", err)
		a.closePrompting.Store(false)
		return
	}
	tray.OnClick(func() { a.showFromTray() })

	a.trayMu.Lock()
	a.tray = tray
	a.trayMu.Unlock()

	win.SetSkipTaskbar(true) // remove from Windows taskbar while tray-only
	win.Hide()
	a.closePrompting.Store(false)
}

// showFromTray restores the main window and removes the tray icon.
func (a *App) showFromTray() {
	a.trayMu.Lock()
	t := a.tray
	a.tray = nil
	a.trayMu.Unlock()
	if t != nil {
		t.Destroy()
	}
	win := a.window()
	if win == nil {
		return
	}
	win.SetSkipTaskbar(false)
	win.Show()
	win.Focus()
}

// quitFromTray performs a clean shutdown initiated from the tray menu.
func (a *App) quitFromTray() {
	a.closeApproved.Store(true)
	win := a.window()
	if win == nil {
		mygo.App.Quit()
		return
	}
	win.Show() // must be visible for Close to fire the lifecycle hooks
	win.Close()
}

// ShowMainWindow brings the existing instance to the front when a second
// launch is handed over to this process.
func (a *App) ShowMainWindow() {
	if a.HasTray() {
		a.showFromTray()
		return
	}
	win := a.window()
	if win == nil {
		return
	}
	win.Show()
	if win.IsMinimized() {
		win.Restore()
	}
	win.Focus()
}

// HasTray reports whether a tray icon is currently shown (i.e. the app is
// running in the background). Used by main.go to guard OnWindowAllClosed.
func (a *App) HasTray() bool {
	a.trayMu.Lock()
	defer a.trayMu.Unlock()
	return a.tray != nil
}

// Shutdown stops media workers before the application event loop exits. Both
// services make this operation idempotent so it is safe to call from the
// window lifecycle hook and from main's deferred cleanup.
func (a *App) Shutdown() {
	if a.toolInstallCancel != nil {
		a.toolInstallCancel()
	}
	if a.manager != nil {
		a.manager.Shutdown()
	}
	if a.conv != nil {
		a.conv.Shutdown()
	}
}

func (a *App) window() *mygo.Window {
	a.winMu.RLock()
	defer a.winMu.RUnlock()
	return a.win
}

func (a *App) updateOnMain(fn func()) {
	a.winMu.Lock()
	if a.win != nil {
		win := a.win
		a.winMu.Unlock()
		win.Update(fn)
		return
	}
	a.pendingMu.Lock()
	a.pendingUpdates = append(a.pendingUpdates, fn)
	a.pendingMu.Unlock()
	a.winMu.Unlock()
}

func (a *App) invalidate() {
	a.syncSignals()
}

func (a *App) showToast(msg string) {
	a.toastMsg = msg
	a.toastUntil = time.Now().Add(3 * time.Second)
	a.syncSignals()
	deadline := a.toastUntil
	time.AfterFunc(3*time.Second, func() {
		a.updateOnMain(func() {
			if a.toastUntil.Equal(deadline) {
				a.toastMsg = ""
				a.syncSignals()
			}
		})
	})
}

func (a *App) recordPlaylistTask(task models.DownloadTaskSnapshot) bool {
	if !a.playlistActive || task.Request.PlaylistBatchID == 0 || task.Request.PlaylistBatchID != a.playlistBatchID {
		return false
	}
	if task.State == models.StateCompleted {
		a.playlistDone++
	} else {
		a.playlistFailed++
	}
	if a.playlistDone+a.playlistFailed >= a.playlistQueued {
		a.playlistActive = false
		return true
	}
	return false
}

func (a *App) pumpDownloadEvents() {
	for ev := range a.manager.Events() {
		if ev.Task == nil {
			continue
		}
		task := ev.Task.Snapshot()
		if ev.Kind == services.EventTaskQueued || ev.Kind == services.EventTaskState || ev.Kind == services.EventTaskFinished {
			if err := a.persistResumableDownloads(); err != nil {
				log.Println("download recovery:", err)
				a.updateOnMain(func() {
					a.showToast(a.tr("Could not save download recovery data"))
				})
			}
		}
		if ev.Kind == services.EventTaskFinished && a.history != nil {
			if err := a.history.Record(ev.Task); err != nil {
				log.Println("history:", err)
			}
		}
		a.updateOnMain(func() {
			a.tasksMu.Lock()
			a.tasks = a.manager.Snapshots()
			a.tasksMu.Unlock()
			if ev.Kind == services.EventTaskFinished {
				if a.history != nil {
					a.historyLoaded = false
				}
				if a.recordPlaylistTask(task) {
					a.showToast(a.tr("downloads.playlistDone", map[string]any{"ok": a.playlistDone, "failed": a.playlistFailed}))
				}
				if task.State == models.StateCancelled {
					a.showToast(a.tr("Download cancelled"))
				} else if ev.Error == nil {
					name := filepath.Base(task.OutputPath)
					if name == "." || name == "" {
						name = task.Request.Title
					}
					a.showToast(a.tr("Downloaded: ") + name)
				} else if !a.playlistActive {
					a.showToast(a.tr("Download failed"))
				}
			}
			a.invalidate()
		})
	}
}

func (a *App) pumpConversionEvents() {
	for ev := range a.conv.Events() {
		if ev.Job == nil {
			continue
		}
		job := ev.Job.Snapshot()
		a.updateOnMain(func() {
			a.convJobsMu.Lock()
			a.convJobs = a.conv.Snapshots()
			a.convJobsMu.Unlock()
			if ev.Kind == services.ConvEventFinished {
				if job.State == models.ConvCancelled {
					a.showToast(a.tr("Conversion cancelled"))
				} else if ev.Err == nil {
					a.showToast(a.tr("Converted: ") + filepath.Base(job.OutputPath))
				} else {
					a.showToast(a.tr("Conversion failed"))
				}
			}
			a.invalidate()
		})
	}
}

func (a *App) View() {
	c := ui.Current()
	a.ensureSettingsDraft()
	if locale := a.preferredLocale(); locale != a.lang {
		a.lang = locale
	}
	a.ensureSignals()
	ui.Effect(func() {
		mygo.App.SetLocale(a.sigs.lang.Get())
	})
	// Apply the reference app's palette without replacing mygo's native
	// controls.
	ui.Effect(func() {
		switch a.sigs.themeMode.Get() {
		case "dark":
			c.SetTheme(appui.NativeTheme(true))
		case "light":
			c.SetTheme(appui.NativeTheme(false))
		default:
			c.SetThemes(appui.NativeTheme(false), appui.NativeTheme(true))
		}
	})

	shortcutMod := ui.Super
	if runtime.GOOS != "darwin" {
		shortcutMod = ui.Ctrl
	}
	navShortcut := func(key ui.Key, target string) {
		ui.Shortcut(shortcutMod, key, func() {
			if !c.FocusTakesText() {
				a.page = target
				a.sigs.page.Set(target)
			}
		})
	}
	navShortcut(ui.Key1, PageDashboard)
	navShortcut(ui.Key2, PageDownloads)
	navShortcut(ui.Key3, PageHistory)
	navShortcut(ui.Key4, PageConverter)
	navShortcut(ui.KeyComma, PageSettings)

	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		// Left nav: sidebar sections (scrollable) anchored in fixed-width column.
		ui.Column().Style(style.Width(sidebarWidth), style.Height(style.Fill)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
			ui.Dynamic(func() {
				_ = a.sigs.lang.Get()
				ui.Sidebar(a.sigs.page, func() {
					ui.SidebarSection(a.tr("nav.library"), a.sigs.sidebarOpen[0], func() {
						ui.SidebarItem(PageDashboard, appui.IconHome, a.tr("nav.home"))
						ui.SidebarItem(PageDownloads, appui.IconDownload, a.tr("nav.downloads")).Children(func() {
							ui.Dynamic(func() {
								tasks := a.sigs.tasks.Get()
								activeDownloads, failedDownloads := 0, 0
								for _, task := range tasks {
									if task.State == models.StateError {
										failedDownloads++
									}
									if !task.State.IsTerminal() && task.State != models.StatePaused {
										activeDownloads++
									}
								}
								if failedDownloads > 0 {
									ui.Badge("!")
								} else if activeDownloads > 0 {
									ui.Badge(fmt.Sprintf("%d", activeDownloads))
								}
							})
						})
						ui.SidebarItem(PageHistory, appui.IconHistory, a.tr("nav.history"))
						ui.SidebarItem(PageConverter, appui.IconConverter, a.tr("nav.converter"))
					})
					ui.SidebarSection(a.tr("nav.app"), a.sigs.sidebarOpen[1], func() {
						ui.SidebarItem(PageSettings, appui.IconSettings, a.tr("nav.settings"))
						ui.SidebarItem(PageAbout, appui.IconAbout, a.tr("nav.about"))
					})
				}).Style(style.Grow(1))
			})
		})
		ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
			a.topBar()
			ui.Column().Style(style.Grow(1), style.Padding(16)).Children(func() {
				ui.Dynamic(func() {
					switch a.sigs.page.Get() {
					case PageDashboard:
						a.dashboardPage()
					case PageConfig:
						a.configPage()
					case PageDownloads:
						a.downloadsPage()
					case PageConverter:
						a.converterPage()
					case PageHistory:
						a.historyPage()
					case PageSettings:
						a.refinedSettingsPage()
					case PageAbout:
						a.refinedAboutPage()
					}
				})
			})
			a.toastBar()
		})
	})
	a.updateDialog()
	a.closeConfirmDialog()
}

func (a *App) topBar() {
	a.ensureSignals()
	ui.Row().Style(style.Height(topBarHeight), style.Width(style.Fill), style.Padding(0, 16), style.Align(style.Center)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
		ui.Text(func() string {
			_ = a.sigs.lang.Get()
			titles := map[string]string{
				PageDashboard: a.tr("nav.home"), PageDownloads: a.tr("nav.downloads"), PageConverter: a.tr("nav.converter"),
				PageHistory: a.tr("nav.history"), PageSettings: a.tr("nav.settings"), PageAbout: a.tr("nav.about"),
				PageConfig: a.tr("nav.downloadOptions"),
			}
			return titles[a.sigs.page.Get()]
		}).Style(style.FontSize(15), style.FontWeight(style.Bold))
		ui.Spacer().Style(style.Grow(1))
		ui.Show(a.sigs.playlistActive, func() {
			ui.Text(func() string {
				_ = a.sigs.lang.Get()
				done := a.sigs.playlistDone.Get() + a.sigs.playlistFailed.Get()
				return a.tr("downloads.playlistProgress", map[string]any{"done": done, "total": a.sigs.playlistQueued.Get()})
			}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.ProgressBar(func() float64 {
				done := a.sigs.playlistDone.Get() + a.sigs.playlistFailed.Get()
				return float64(done) / float64(maxInt(a.sigs.playlistQueued.Get(), 1))
			}).Style(style.Width(120))
		})
		ui.Show(func() bool {
			for _, task := range a.sigs.tasks.Get() {
				if !task.State.IsTerminal() && task.State != models.StatePaused {
					return true
				}
			}
			return false
		}, func() {
			ui.Text(func() string {
				_ = a.sigs.lang.Get()
				n := 0
				for _, task := range a.sigs.tasks.Get() {
					if !task.State.IsTerminal() && task.State != models.StatePaused {
						n++
					}
				}
				return a.tr("downloads.activeCount", map[string]any{"n": n})
			}).Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
		})
		a.themeToggleButton()
	})
}

// themeToggleButton switches between light and dark from the top bar.
func (a *App) themeToggleButton() {
	c := ui.Current()
	ui.Row().Key("topbar-theme").
		Style(style.Width(28), style.Height(28), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
		OnClick(func() {
			next := "dark"
			if c.Theme().Dark {
				next = "light"
			}
			a.settingsDraft.ThemeMode = next
			a.sigs.draftThemeMode.Set(next)
			a.sigs.themeMode.Set(next)
		}).
		Children(func() {
			ui.Dynamic(func() {
				_ = a.sigs.themeMode.Get()
				icon := appui.IconMoon
				if c.Theme().Dark {
					icon = appui.IconSun
				}
				ui.Icon(icon).Style(style.FontSize(16), style.TextColor(style.Palette.TextMuted))
			})
		})
}

func (a *App) toastBar() {
	ui.Show(func() bool {
		return a.sigs.toastMsg.Get() != ""
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(0, 0, 16, 0)).Children(func() {
			ui.Row().Material(glass.Glass{Clarity: 0.3}).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(8, 14), style.Radius(8)).Children(func() {
				ui.Text(a.sigs.toastMsg).Style(style.FontSize(13))
			})
		})
	})
}

func (a *App) dashboardPage() {
	a.ensureSignals()
	ui.ScrollView().Style(style.Grow(1), style.Gap(12)).Children(func() {
		isIdle := func() bool {
			return a.sigs.currentMedia.Get() == nil &&
				a.sigs.currentPlaylist.Get() == nil &&
				!a.sigs.analyzing.Get() &&
				a.sigs.analyzeError.Get() == ""
		}
		ui.Show(isIdle, func() {
			a.dashboardHero()
		}, func() {
			a.dashboardSearch()
			a.extractorCollapsible(pageContentWidth())
			ui.Show(func() bool {
				_ = a.sigs.setupDismissed.Get()
				_ = a.sigs.toolInstallRunning.Get()
				_ = a.sigs.toolChecks.Get()
				return a.setupVisible()
			}, func() {
				a.setupCard()
			})
			ui.Show(func() bool { return a.sigs.analyzeError.Get() != "" }, func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Danger), style.Radius(10), style.Padding(10, 12)).Children(func() {
					ui.Text(func() string {
						_ = a.sigs.lang.Get()
						return a.friendlyError(a.sigs.analyzeError.Get())
					}).Style(style.FontSize(13), style.TextColor(style.Palette.Danger), style.Grow(1))
					ui.Show(a.sigs.analyzeUnsupported, func() {
						ui.Button(a.trFn("extractor.try")).Key("dashboard-try-extractor").OnClick(func() {
							a.extractInput = strings.TrimSpace(a.sigs.urlInput.Peek())
							a.extractOpen = true
							a.page = PageDashboard
							a.invalidate()
						})
					})
				})
			})
			ui.Dynamic(func() {
				if a.sigs.currentMedia.Get() != nil {
					a.mediaCard()
					ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
						if a.isDirectHDMedia() {
							ui.PrimaryButton(a.trFn("Download HD")).OnClick(func() {
								a.startDirectHDDownload()
							})
						} else {
							ui.PrimaryButton(a.trFn("Continue to download options")).OnClick(func() {
								a.page = PageConfig
								a.sigs.page.Set(PageConfig)
							})
						}
					})
				} else if a.sigs.currentPlaylist.Get() != nil {
					a.playlistPanel()
				} else if a.sigs.analyzing.Get() {
					ui.Column().Style(style.Width(style.Fill), style.Padding(42, 0), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
						ui.Spinner()
						ui.Text(a.trFn("Analyzing media…")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
				}
			})
		})
	})
}

func (a *App) dashboardHero() {
	a.ensureSignals()
	c := ui.Current()
	ui.ScrollView().Style(style.Grow(1)).Children(func() {
		ui.Column().Style(
			style.Width(style.Fill),
			style.Align(style.Center),
			style.Padding(0, heroInset),
			style.PaddingTop(func() float32 {
				windowHeight := c.Size().Get().Height
				viewport := windowHeight - topBarHeight - 2*pageInset
				targetPad := float32(40)
				if !a.sigs.extractOpen.Get() {
					height := a.heroContentHeight
					if height <= 0 {
						height = 300
					}
					if centered := (viewport - height) / 2; centered > targetPad {
						targetPad = centered
					}
				}
				return targetPad
			}),
		).Children(func() {
			var content ui.Element
			ui.Column().Ref(&content).Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
					ui.Row().Style(style.Justify(style.Center), style.Gap(12)).Children(func() {
						ui.Text(a.trFn("Extract.")).Style(style.FontSize(30), style.FontWeight(style.Bold), style.LetterSpacing(0.5))
						ui.Text(a.trFn("Convert.")).Style(style.FontSize(30), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted), style.LetterSpacing(0.5))
						ui.Text(a.trFn("Master.")).Style(style.FontSize(30), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent), style.LetterSpacing(0.5))
					})
					ui.Text(a.trFn("Download, organize, and convert media from your favorite platforms.")).
						Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted), style.MaxWidth(520))
				})

				ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(16), style.Padding(32, 0, 0, 0)).Children(func() {
					a.dashboardSearch()
					a.extractorCollapsible(heroContentWidth())
					ui.Show(func() bool {
						_ = a.sigs.setupDismissed.Get()
						_ = a.sigs.toolInstallRunning.Get()
						_ = a.sigs.toolChecks.Get()
						return a.setupVisible()
					}, func() {
						ui.Column().Style(style.Width(style.Fill), style.Padding(8, 0, 0, 0)).Children(func() {
							a.setupCard()
						})
					})
				})

				ui.Column().Style(style.Align(style.Center), style.Gap(10), style.Padding(36, 0, 0, 0)).Children(func() {
					ui.Text(a.trFn("SUPPORTED SERVICES")).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
					ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center), style.Gap(20)).Children(func() {
						for i, service := range []string{"YouTube", "TikTok", "Instagram", "X", "ARY Plus"} {
							ui.Row().Style(style.Gap(6)).Children(func() {
								icon := appui.IconVideo
								if i == 1 {
									icon = appui.IconMusic
								}
								ui.Icon(icon).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
								ui.Text(service).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							})
						}
					})
				})
			})
			ui.Effect(func() {
				if !a.sigs.extractOpen.Get() && content.Valid() {
					if bounds := content.Bounds(); bounds.H > 0 {
						a.heroContentHeight = bounds.H
					}
				}
			})
		})
	})
}

func (a *App) dashboardSearch() {
	a.ensureSignals()
	ui.Row().Style(style.Width(style.Fill), style.MaxWidth(720), style.AlignSelf(style.Center), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(12), style.Padding(8, 10), style.Gap(8), style.Align(style.Center)).Material(glass.Glass{Clarity: 0.25}).Children(func() {
		ui.Icon(appui.IconLink).Style(style.FontSize(18), style.TextColor(style.Palette.TextMuted), style.Width(20))
		ui.TextInput(a.sigs.urlInput).Placeholder(a.trFn("Paste video or playlist URL…")).OnSubmit(func() {
			a.urlInput = a.sigs.urlInput.Peek()
			a.startAnalyze()
		}).Label(a.trFn("Video URL")).Style(style.Grow(1))
		ui.PrimaryButton(a.trFn("Analyze")).Disabled(a.sigs.analyzing).OnClick(func() {
			a.urlInput = a.sigs.urlInput.Peek()
			a.startAnalyze()
		})
	})
}

func (a *App) startAnalyze() {
	if a.analyzing {
		return
	}
	a.analyzing = true
	a.analyzeError = ""
	a.analyzeUnsupported = false
	a.resetMediaSelection()
	a.invalidate()
	go a.doAnalyze(strings.TrimSpace(a.urlInput))
}

// resetMediaSelection clears the per-media UI state shared by the normal
// analyze flow and the extractor flow.
func (a *App) resetMediaSelection() {
	a.currentMedia = nil
	a.currentPlaylist = nil
	a.selectedEntries = map[int]bool{}
	a.selectedAudio = map[string]*bool{}
	a.selectedSubtitle = map[string]*bool{}
	a.selectedVideoFormat = ""
	a.selectedAudioFormat = ""
	a.selectedVideoLabel = "Auto (best for resolution)"
	a.selectedAudioLabel = "Auto (Opus / best)"
	a.videoFmtLabels = nil
	a.videoFmtIDs = nil
	a.audioFmtLabels = nil
	a.audioFmtIDs = nil
	a.formatsOpen = false
}

func (a *App) thumbnailElement(url string, width, height float32, fallback *ui.SVG) ui.Element {
	a.ensureSignals()
	return ui.Box().Style(style.Width(width), style.Height(height)).Children(func() {
		ui.Dynamic(func() {
			_ = a.sigs.thumbVer.Get()
			if bitmap := a.thumbnail(url); bitmap != nil {
				ui.Image(bitmap).Fit(ui.Cover).Style(style.Width(width), style.Height(height), style.Radius(10))
				return
			}
			a.ensureThumbnail(url)
			ui.Box().Style(style.Width(width), style.Height(height), style.Background(style.Palette.SurfaceHover), style.Radius(10), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(fallback).Style(style.FontSize(22), style.TextColor(style.Palette.TextMuted))
			})
		})
	})
}

func (a *App) thumbnail(url string) *ui.Bitmap {
	if strings.TrimSpace(url) == "" {
		return nil
	}
	a.thumbnailMu.Lock()
	defer a.thumbnailMu.Unlock()
	return a.thumbnails[url]
}

func (a *App) ensureThumbnail(url string) {
	url = strings.TrimSpace(url)
	if url == "" {
		return
	}
	a.thumbnailMu.Lock()
	if a.thumbnails == nil {
		a.thumbnails = make(map[string]*ui.Bitmap)
	}
	if a.thumbnailLoading == nil {
		a.thumbnailLoading = make(map[string]bool)
	}
	if a.thumbnailFailures == nil {
		a.thumbnailFailures = make(map[string]bool)
	}
	if a.thumbnails[url] != nil || a.thumbnailLoading[url] || a.thumbnailFailures[url] {
		a.thumbnailMu.Unlock()
		return
	}
	a.thumbnailLoading[url] = true
	a.thumbnailMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		bitmap, err := fetchThumbnail(ctx, nil, url)
		a.thumbnailMu.Lock()
		delete(a.thumbnailLoading, url)
		if err != nil {
			a.thumbnailFailures[url] = true
		} else {
			a.thumbnails[url] = bitmap
			delete(a.thumbnailFailures, url)
		}
		a.rememberThumbnailLocked(url)
		a.thumbnailMu.Unlock()
		a.invalidate()
	}()
}

func (a *App) rememberThumbnailLocked(url string) {
	if a.thumbnails == nil {
		a.thumbnails = make(map[string]*ui.Bitmap)
	}
	if a.thumbnailFailures == nil {
		a.thumbnailFailures = make(map[string]bool)
	}
	known := false
	for _, candidate := range a.thumbnailOrder {
		if candidate == url {
			known = true
			break
		}
	}
	if !known {
		a.thumbnailOrder = append(a.thumbnailOrder, url)
	}
	for len(a.thumbnailOrder) > thumbnailCacheLimit {
		victimIndex := -1
		for i, candidate := range a.thumbnailOrder {
			if !a.thumbnailLoading[candidate] && candidate != url {
				victimIndex = i
				break
			}
		}
		if victimIndex < 0 {
			break
		}
		victim := a.thumbnailOrder[victimIndex]
		a.thumbnailOrder = append(a.thumbnailOrder[:victimIndex], a.thumbnailOrder[victimIndex+1:]...)
		delete(a.thumbnails, victim)
		delete(a.thumbnailFailures, victim)
	}
}

func (a *App) mediaCard() {
	m := a.sigs.currentMedia.Peek()
	if m == nil {
		m = a.currentMedia
	}
	if m == nil {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(14, 16), style.Radius(14), style.Gap(14), style.Align(style.Center)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
		a.thumbnailElement(m.Thumbnail, 152, 86, appui.IconVideo)
		ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
			ui.Text(m.Title).Style(style.FontSize(16), style.FontWeight(style.Bold), style.MaxWidth(720))
			meta := m.Uploader
			if m.Duration > 0 {
				meta += " · " + formatDuration(m.Duration)
			}
			if m.Extractor != "" {
				meta += " · " + m.Extractor
			}
			ui.Text(meta).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			if platform := services.DirectDownloadPlatform(mediaURL(m)); platform != "" {
				ui.Text(a.trFn("media.directSource", map[string]any{"platform": platform})).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
			}
		})
		ui.Column().Style(style.Gap(5), style.Align(style.End)).Children(func() {
			if count := len(highQualityOpusAudioTracks(m.AudioTracks)); count > 1 {
				ui.Text(a.trFn("media.audioTracks", map[string]any{"n": count})).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
			}
			if subCount := len(subtitleLanguages(m)); subCount > 0 {
				if subCount == 1 {
					ui.Text(a.trFn("1 subtitle language")).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
				} else {
					ui.Text(a.trFn("media.subtitleMany", map[string]any{"n": subCount})).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
				}
			}
		})
	})
}

func (a *App) formatPicker() {
	ui.Dynamic(func() {
		m := a.sigs.currentMedia.Get()
		if m == nil {
			return
		}
		if len(m.Formats) == 0 {
			ui.Collapsible(a.tr("Formats (optional)"), a.sigs.formatsOpen, func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Show(a.sigs.formatsLoading, func() {
						ui.Spinner()
						ui.Text(a.trFn("Loading formats…")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					}, func() {
						ui.Button(a.trFn("Load available formats")).OnClick(func() {
							a.fetchFormats()
						})
					})
				})
			})
			return
		}

		// Build dropdown option lists once per media change (labels stay stable while open).
		if len(a.videoFmtLabels) == 0 {
			a.rebuildFormatOptions()
		}

		ui.Collapsible(a.tr("Formats (optional)"), a.sigs.formatsOpen, func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.Padding(4, 0, 0, 0)).Children(func() {
				ui.Text(a.trFn("Leave Auto unless you need a specific stream. Video+Audio always merges audio.")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))

				ui.Text(a.trFn("Video stream")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Select(a.sigs.selectedVideoLabel, a.videoFmtLabels).OnChange(func() {
					chosen := a.sigs.selectedVideoLabel.Peek()
					a.selectedVideoLabel = chosen
					a.selectedVideoFormat = ""
					for i, lab := range a.videoFmtLabels {
						if lab == chosen {
							a.selectedVideoFormat = a.videoFmtIDs[i]
							break
						}
					}
					a.sigs.selectedVideoFormat.Set(a.selectedVideoFormat)
				})

				ui.Text(a.trFn("Audio stream")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Select(a.sigs.selectedAudioLabel, a.audioFmtLabels).OnChange(func() {
					chosen := a.sigs.selectedAudioLabel.Peek()
					a.selectedAudioLabel = chosen
					a.selectedAudioFormat = ""
					for i, lab := range a.audioFmtLabels {
						if lab == chosen {
							a.selectedAudioFormat = a.audioFmtIDs[i]
							break
						}
					}
					a.sigs.selectedAudioFormat.Set(a.selectedAudioFormat)
				})

				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Button(a.trFn("Reset to Auto")).OnClick(func() {
						a.selectedVideoFormat = ""
						a.selectedAudioFormat = ""
						a.selectedVideoLabel = "Auto (best for resolution)"
						a.selectedAudioLabel = "Auto (Opus / best)"
						a.invalidate()
					})
				})
			})
		})
	})
}

func (a *App) rebuildFormatOptions() {
	m := a.currentMedia
	a.videoFmtLabels = []string{"Auto (best for resolution)"}
	a.videoFmtIDs = []string{""}
	a.audioFmtLabels = []string{"Auto (Opus / best)"}
	a.audioFmtIDs = []string{""}
	if m == nil {
		return
	}
	type row struct {
		id, label string
		height    int
		tbr       float64
		video     bool
	}
	var videos, audios []row
	for _, f := range m.Formats {
		if !f.IsVideo && !f.IsAudio {
			continue
		}
		if m.Is360 && f.IsVideo && isMeshVideoFormat(f) {
			// YouTube's progressive "mesh" streams are packed for immersive
			// playback and can appear as two stacked layers in ordinary players.
			// Keep the equirectangular HLS streams available instead.
			continue
		}
		parts := []string{f.ID}
		if f.Resolution != "" {
			parts = append(parts, f.Resolution)
		}
		if f.FPS > 0 {
			parts = append(parts, fmt.Sprintf("%.0ffps", f.FPS))
		}
		if f.Ext != "" {
			parts = append(parts, f.Ext)
		}
		if f.VCodec != "" && f.VCodec != "none" {
			parts = append(parts, shortCodec(f.VCodec))
		}
		if f.ACodec != "" && f.ACodec != "none" {
			parts = append(parts, shortCodec(f.ACodec))
		}
		size := f.Filesize
		if size == 0 {
			size = f.FilesizeApprox
		}
		if size > 0 {
			parts = append(parts, formatBytes(size))
		}
		label := strings.Join(parts, " · ")
		if f.IsVideo {
			videos = append(videos, row{f.ID, label, f.Height, f.TBR, true})
		}
		if f.IsAudio && !f.IsVideo {
			audios = append(audios, row{f.ID, label, 0, f.TBR, false})
		}
	}
	sort.SliceStable(videos, func(i, j int) bool {
		if videos[i].height != videos[j].height {
			return videos[i].height > videos[j].height
		}
		return videos[i].tbr > videos[j].tbr
	})
	sort.SliceStable(audios, func(i, j int) bool {
		return audios[i].tbr > audios[j].tbr
	})
	if len(videos) > 50 {
		videos = videos[:50]
	}
	if len(audios) > 30 {
		audios = audios[:30]
	}
	for _, r := range videos {
		a.videoFmtLabels = append(a.videoFmtLabels, r.label)
		a.videoFmtIDs = append(a.videoFmtIDs, r.id)
	}
	for _, r := range audios {
		a.audioFmtLabels = append(a.audioFmtLabels, r.label)
		a.audioFmtIDs = append(a.audioFmtIDs, r.id)
	}
}

func isMeshVideoFormat(format models.FormatInfo) bool {
	return strings.Contains(strings.ToLower(format.Note), "mesh")
}

func (a *App) configPanel() {
	a.ensureSignals()
	ui.Dynamic(func() {
		_ = a.sigs.mode.Get()
		_ = a.sigs.container.Get()
		_ = a.sigs.maxHeight.Get()
		_ = a.sigs.audioFormat.Get()
		_ = a.sigs.audioTracksMode.Get()
		_ = a.sigs.subtitleMode.Get()
		_ = a.sigs.currentMedia.Get()
		_ = a.sigs.configSelVer.Get()
		_ = a.sigs.lang.Get()
		_ = a.sigs.draftPreferVP9Video.Get()

		a.syncContainerSelection()

		// ── Mode selector cards ───────────────────────────────────────────
		a.configSectionTitle(a.tr("Download mode"))
		ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
			a.modeBtn(models.ModeVideoAudio, appui.IconVideo, a.tr("Video + Audio"), a.tr("Best quality, merged streams"))
			a.modeBtn(models.ModeVideoOnly, appui.IconVideo, a.tr("Video only"), a.tr("No audio track muxed"))
			a.modeBtn(models.ModeAudioOnly, appui.IconMusic, a.tr("Audio only"), a.tr("Extract audio stream"))
		})

		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))

		if a.mode != models.ModeAudioOnly {
			// ── Bento: container/fps left | resolution right ──────────────
			a.configSectionTitle(a.tr("Video options"))
			containerLocked := a.containerSelectionLocked()
			ct := a.container
			ui.Row().Style(style.Width(style.Fill), style.Gap(20), style.Align(style.Start)).Children(func() {
				// left column: container
				ui.Column().Style(style.Gap(8), style.Grow(5)).Children(func() {
					ui.Text(a.tr("Container")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					a.chipGroup("container", []string{"mp4", "mkv", "webm"}, ct, containerLocked, func(opt string) {
						a.container = opt
						a.preferredContainer = opt
						a.invalidate()
					})
				})
				// right column: quality
				ui.Column().Style(style.Gap(8), style.Grow(7)).Children(func() {
					ui.Text(a.tr("Max quality")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					qLabels := []string{"Best", "2160p", "1440p", "1080p", "720p", "480p", "360p"}
					qVals := []int{0, 2160, 1440, 1080, 720, 480, 360}
					curIdx := 0
					for i, h := range qVals {
						if a.maxHeight == h {
							curIdx = i
							break
						}
					}
					a.chipGroup("quality", qLabels, qLabels[curIdx], false, func(opt string) {
						for i, lbl := range qLabels {
							if lbl == opt {
								a.maxHeight = qVals[i]
								a.selectedVideoFormat = ""
								a.selectedVideoLabel = "Auto (best for resolution)"
								a.invalidate()
								break
							}
						}
					})
				})
			})
			if containerLocked {
				ui.Text(a.tr("config.containerLocked")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			} else if ct == "mp4" && a.settingsDraft.PreferVP9Video {
				ui.Text(a.tr("config.mp4VP9Note")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			}
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		}

		if a.mode == models.ModeAudioOnly {
			// ── Audio format & quality chips ──────────────────────────────
			a.configSectionTitle(a.tr("Audio"))
			ui.Text(a.tr("Format")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			a.chipGroup("audioformat", []string{"mp3", "m4a", "opus", "flac", "wav"}, a.audioFormat, false, func(opt string) {
				a.audioFormat = opt
				a.invalidate()
			})
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		}

		if a.mode == models.ModeVideoAudio && a.currentMedia != nil {
			a.audioTracksControls()
		}
		if a.mode != models.ModeAudioOnly {
			if a.hasSubtitles() {
				a.subtitleControls()
			}
		}
		a.syncContainerSelection()
	})
}

// configSectionTitle renders a section heading label (matches ref headline_md).
func (a *App) configSectionTitle(text string) {
	ui.Text(text).Style(style.FontSize(14), style.FontWeight(style.Bold))
}

// chipBtn renders an exclusive selectable chip. When disabled, it is greyed out
// and not clickable (used for the container selector when locked to MKV).
func (a *App) chipBtn(key, label string, selected, disabled bool, onClick func()) {
	bg := style.Palette.Surface
	border := style.Palette.Border
	textColor := style.Palette.TextMuted
	if selected {
		bg = style.Palette.SurfaceHover
		border = style.Palette.Accent
		textColor = style.Palette.Accent
	}
	if disabled && !selected {
		textColor = style.Palette.TextMuted
	}
	btn := ui.Row().Key("chip-"+key).Style(style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Radius(8), style.Padding(7, 12), style.Grow(1), style.Justify(style.Center)).Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(style.Bold), style.TextColor(textColor))
	})
	if !disabled && !selected {
		btn.OnClick(onClick)
	}
}

// chipGroup renders a segmented chip-card selector inside a tonal track container,
// matching the reference ChipGroup component style.
// Each option gets an equal-width card; the selected one has an accent border and
// accent-coloured label; unselected cards are transparent.
func (a *App) chipGroup(groupKey string, options []string, selected string, disabled bool, onSelect func(string)) {
	ui.Row().Key("cg-"+groupKey).Style(style.Width(style.Fill), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(10), style.Padding(4), style.Gap(4)).Children(func() {
		for i, opt := range options {
			opt := opt
			isSelected := opt == selected
			isDisabled := disabled && !isSelected
			var bg, border style.Color
			var textColor style.Color
			if isSelected {
				bg = style.Palette.SurfacePressed
				border = style.Palette.Accent
				textColor = style.Palette.Accent
			} else if isDisabled {
				textColor = style.Palette.TextMuted
			} else {
				textColor = style.Palette.Text
			}
			card := ui.Column().Key(fmt.Sprintf("cg-%s-%d", groupKey, i)).Style(style.Grow(1), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Radius(8), style.Padding(8, 10), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(opt).Style(style.FontSize(13), style.FontWeight(style.Bold), style.TextColor(textColor))
			})
			if !isSelected && !isDisabled {
				card.OnClick(func() {
					onSelect(opt)
				})
			}
		}
	})
}

func (a *App) audioTracksControls() {
	if a.currentMedia == nil {
		return
	}
	tracks := highQualityOpusAudioTracks(a.currentMedia.AudioTracks)
	if len(tracks) <= 1 {
		return
	}

	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		a.configSectionTitle(a.tr("Audio tracks"))
		ui.Text(a.tr("Select which audio languages to include in the output file.")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			a.selectionModeBtn("audio-tracks", &a.audioTracksMode, audioTracksNone, "Default")
			a.selectionModeBtn("audio-tracks", &a.audioTracksMode, audioTracksAll, "All")
			a.selectionModeBtn("audio-tracks", &a.audioTracksMode, audioTracksCustom, "Custom")
		})
		if a.audioTracksMode == audioTracksCustom {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Padding(10)).Children(func() {
				ui.ScrollView().Style(style.Width(style.Fill), style.MinWidth(0), style.Height(168), style.Padding(4, 6)).Children(func() {
					ui.Box().Style(style.Width(style.Fill), style.MinWidth(0), style.Columns(style.Repeat(3, style.Fr(1))), style.GapX(14), style.GapY(8)).Children(func() {
						for _, tr := range tracks {
							id := tr.ID
							on := checkboxState(a.selectedAudio, id)
							label := a.audioTrackLanguage(tr)
							ui.Row().Key("aud-tile-"+id).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(6, 10), style.Align(style.Center), style.Background(style.Palette.
								Background), style.BorderWidth(1), style.BorderColor(style.Palette.
								Border), style.Radius(6)).Children(func() {
								sig := ui.NewSignal(*on)
								ui.Checkbox(sig, label).Key("aud-" + id).OnChange(func() {
									*on = sig.Peek()
									a.invalidate()
								})
							})
						}
					})
				})
			})
		}
	})
}

func highQualityOpusAudioTracks(tracks []models.AudioTrack) []models.AudioTrack {
	if len(tracks) == 0 {
		return nil
	}

	bestByLang := make(map[string]models.AudioTrack)
	for _, tr := range tracks {
		langKey := audioTrackLanguageKey(tr.Language)

		current, exists := bestByLang[langKey]
		if !exists {
			bestByLang[langKey] = tr
			continue
		}

		trOpus := strings.Contains(strings.ToLower(tr.Codec), "opus")
		curOpus := strings.Contains(strings.ToLower(current.Codec), "opus")

		if trOpus && !curOpus {
			// Prefer Opus for this language
			bestByLang[langKey] = tr
		} else if trOpus == curOpus {
			// Both Opus or both non-Opus: pick higher bitrate
			if tr.Bitrate > current.Bitrate {
				bestByLang[langKey] = tr
			} else if tr.Bitrate == current.Bitrate && tr.ID > current.ID {
				bestByLang[langKey] = tr
			}
		}
		// If current is Opus and tr is not Opus, keep current Opus track
	}

	result := make([]models.AudioTrack, 0, len(bestByLang))
	for _, tr := range bestByLang {
		result = append(result, tr)
	}

	sort.Slice(result, func(i, j int) bool {
		origI := result[i].IsOriginalTrack()
		origJ := result[j].IsOriginalTrack()
		if origI != origJ {
			return origI
		}
		nameI := languageDisplayName(result[i].Language)
		if nameI == "" {
			nameI = result[i].Language
		}
		nameJ := languageDisplayName(result[j].Language)
		if nameJ == "" {
			nameJ = result[j].Language
		}
		if nameI != nameJ {
			return strings.ToLower(nameI) < strings.ToLower(nameJ)
		}
		return result[i].ID < result[j].ID
	})

	return result
}

func audioTrackLanguageKey(language string) string {
	key := strings.ToLower(strings.TrimSpace(language))
	key = strings.ReplaceAll(key, "_", "-")
	if index := strings.IndexByte(key, '-'); index > 0 {
		key = key[:index]
	}
	if key == "und" || key == "unknown" || key == "none" {
		return ""
	}
	return key
}

func (a *App) audioTrackLanguage(track models.AudioTrack) string {
	lang := languageDisplayName(track.Language)
	if lang == "" {
		clean := strings.ToLower(strings.TrimSpace(track.Language))
		if clean != "" && clean != "und" && clean != "unknown" && clean != "none" {
			lang = track.Language
		} else if track.Note != "" {
			lang = track.Note
		} else {
			lang = "Audio track " + track.ID
		}
	}
	if track.IsOriginalTrack() && !strings.Contains(strings.ToLower(lang), "original") {
		lang += " (Original)"
	}
	return lang
}

func (a *App) hasSubtitles() bool {
	if a.currentMedia == nil {
		return false
	}
	return len(subtitleLanguages(a.currentMedia)) > 0
}

func (a *App) subtitleControls() {
	if !a.hasSubtitles() {
		return
	}

	langs := subtitleLanguages(a.currentMedia)
	if len(langs) == 0 {
		return
	}
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		a.configSectionTitle(a.tr("Subtitles"))
		ui.Text(a.tr("Embed subtitle tracks into the output file (requires MKV for multiple).")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			a.selectionModeBtn("subtitles", &a.subtitleMode, subtitleModeNone, "None")
			a.selectionModeBtn("subtitles", &a.subtitleMode, subtitleModeAll, "All")
			a.selectionModeBtn("subtitles", &a.subtitleMode, subtitleModeCustom, "Custom")
		})
		if a.subtitleMode == subtitleModeCustom {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Padding(10)).Children(func() {
				ui.ScrollView().Style(style.Width(style.Fill), style.MinWidth(0), style.Height(168), style.Padding(4, 6)).Children(func() {
					ui.Box().Style(style.Width(style.Fill), style.MinWidth(0), style.Columns(style.Repeat(3, style.Fr(1))), style.GapX(14), style.GapY(8)).Children(func() {
						for _, lang := range langs {
							on := checkboxState(a.selectedSubtitle, lang)
							label := languageDisplayName(lang)
							if label == "" {
								label = lang
							}
							ui.Row().Key("sub-tile-"+lang).Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(6, 10), style.Align(style.Center), style.Background(style.Palette.
								Background), style.BorderWidth(1), style.BorderColor(style.Palette.
								Border), style.Radius(6)).Children(func() {
								sig := ui.NewSignal(*on)
								ui.Checkbox(sig, label).Key("sub-" + lang).OnChange(func() {
									*on = sig.Peek()
									a.invalidate()
								})
							})
						}
					})
				})
			})
		}
	})
}

func (a *App) selectionModeBtn(key string, selected *string, value, label string) {
	a.chipBtn(key+"-"+value, label, *selected == value, false, func() {
		*selected = value
		a.invalidate()
	})
}

func (a *App) modeBtn(mode models.DownloadMode, icon *ui.SVG, label, desc string) {
	selected := a.mode == mode
	bg := style.Palette.Surface
	border := style.Palette.Border
	iconColor := style.Palette.TextMuted
	labelColor := style.Palette.Text
	if selected {
		bg = style.Palette.SurfaceHover
		border = style.Palette.Accent
		iconColor = style.Palette.Accent
	}
	btn := ui.Column().Key("mode-"+string(mode)).Style(style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Radius(10), style.Padding(16, 12), style.Gap(6), style.Grow(1), style.Align(style.Center)).Children(func() {
		ui.Icon(icon).Style(style.FontSize(26), style.TextColor(iconColor))
		ui.Text(label).Style(style.FontSize(14), style.FontWeight(style.Bold), style.TextColor(labelColor))
		ui.Text(desc).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	})
	if !selected {
		btn.OnClick(func() {
			a.mode = mode
			a.invalidate()
		})
	}
}

// toggleBtn renders a PrimaryButton when selected, otherwise a normal Button.
func (a *App) toggleBtn(key, label string, selected bool, onClick func()) {
	if selected {
		ui.PrimaryButton(label).Key(key + "-on")
		return
	}
	ui.Button(label).Key(key).OnClick(func() {
		onClick()
	})
}

func (a *App) playlistPanel() {
	a.ensureSignals()
	p := a.sigs.currentPlaylist.Peek()
	if p == nil {
		p = a.currentPlaylist
	}
	if p == nil {
		return
	}
	ui.Column().Style(style.Grow(1), style.Gap(10)).Children(func() {
		ui.Text(p.Title).Style(style.FontSize(15), style.FontWeight(style.Bold))
		ui.Text(a.trFn("playlist.summary", map[string]any{"n": len(p.Entries), "uploader": p.Uploader})).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Button(a.trFn("Select all")).OnClick(func() {
				if a.selectedEntries == nil {
					a.selectedEntries = map[int]bool{}
				}
				for i := range p.Entries {
					a.selectedEntries[i] = true
				}
				a.invalidate()
			})
			ui.Button(a.trFn("Select none")).OnClick(func() {
				a.selectedEntries = map[int]bool{}
				a.invalidate()
			})
			ui.Text(func() string {
				_ = a.sigs.playlistSelVer.Get()
				_ = a.sigs.lang.Get()
				n := 0
				for _, v := range a.selectedEntries {
					if v {
						n++
					}
				}
				return a.tr("common.selected", map[string]any{"n": n})
			}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.Spacer().Style(style.Grow(1))
			ui.Show(a.sigs.playlistActive, func() {
				ui.ProgressBar(func() float64 {
					return float64(a.sigs.playlistDone.Get()+a.sigs.playlistFailed.Get()) / float64(maxInt(a.sigs.playlistQueued.Get(), 1))
				}).Style(style.Width(160))
			})
		})
		type indexedEntry struct {
			idx int
			ent models.PlaylistEntry
		}
		ui.List(func() []indexedEntry {
			pl := a.sigs.currentPlaylist.Get()
			if pl == nil {
				return nil
			}
			out := make([]indexedEntry, len(pl.Entries))
			for i, ent := range pl.Entries {
				out[i] = indexedEntry{idx: i, ent: ent}
			}
			return out
		}, func(item indexedEntry) string {
			return fmt.Sprintf("%d:%s", item.idx, item.ent.URL)
		}, func(item indexedEntry, r ui.ListRow) {
			ui.Row().Style(style.Width(style.Fill), style.Padding(4, 6), style.Gap(8), style.Align(style.Center)).Children(func() {
				a.playlistEntryCheckbox(item.idx)
				ui.Column().Style(style.Grow(1)).Children(func() {
					ui.Text(item.ent.Title).Style(style.FontSize(13))
					if item.ent.Duration > 0 {
						ui.Text(formatDuration(item.ent.Duration)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					}
				})
			})
		}).Style(style.Grow(1))
		ui.PrimaryButton(a.trFn("Download selected")).OnClick(func() {
			a.page = PageConfig
			a.sigs.page.Set(PageConfig)
		})
	})
}

func (a *App) playlistEntryCheckbox(index int) {
	a.ensureSignals()
	sig := ui.NewSignal(a.selectedEntries[index])
	ui.Watch(func() bool {
		_ = a.sigs.playlistSelVer.Get()
		return a.selectedEntries[index]
	}, func(v, _ bool) {
		sig.Set(v)
	})
	ui.Checkbox(sig, "").Key(fmt.Sprintf("pe-%d-check", index)).Label(fmt.Sprintf("playlist-entry-%d", index)).OnChange(func() {
		if a.selectedEntries == nil {
			a.selectedEntries = map[int]bool{}
		}
		a.selectedEntries[index] = sig.Peek()
		a.sigs.playlistSelVer.Set(a.sigs.playlistSelVer.Peek() + 1)
	})
}

func (a *App) configPage() {
	a.ensureSignals()
	// outer column: header + scrollable body + fixed bottom bar
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Gap(0)).Children(func() {
		// ── fixed header ──────────────────────────────────────────────
		ui.Row().Style(style.Width(style.Fill), style.Padding(0, 0, 10, 0), style.Align(style.Center), style.Gap(10)).Children(func() {
			ui.Row().Key("config-back").
				Style(
					style.Width(36),
					style.Height(36),
					style.Background(style.Palette.Surface),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Border),
					style.Radius(8),
					style.Align(style.Center),
					style.Justify(style.Center),
				).
				OnClick(func() {
					a.page = PageDashboard
					a.sigs.page.Set(PageDashboard)
				}).
				Children(func() {
					ui.Icon(appui.IconArrowLeft).Style(style.FontSize(16), style.TextColor(style.Palette.Text))
				})
			ui.Column().Style(style.Gap(2), style.Grow(1)).Children(func() {
				ui.Dynamic(func() {
					if m := a.sigs.currentMedia.Get(); m != nil {
						ui.Text(m.Title).Style(style.FontSize(15), style.FontWeight(style.Bold), style.Ellipsis("…"))
					} else if pl := a.sigs.currentPlaylist.Get(); pl != nil {
						_ = a.sigs.playlistSelVer.Get()
						_ = a.sigs.lang.Get()
						n := 0
						for _, v := range a.selectedEntries {
							if v {
								n++
							}
						}
						ui.Text(a.tr("config.playlistSelected", map[string]any{"n": n, "title": pl.Title})).Style(style.FontSize(15), style.FontWeight(style.Bold), style.Ellipsis("…"))
					}
				})
			})
			ui.Dynamic(func() {
				if m := a.sigs.currentMedia.Get(); m != nil && m.Thumbnail != "" {
					a.thumbnailElement(m.Thumbnail, 85, 48, appui.IconVideo)
				}
			})
		})

		// ── scrollable body ───────────────────────────────────────────
		ui.ScrollView().Style(style.Grow(1), style.Gap(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(20)).Children(func() {
				a.configPanel()
				a.formatPicker()
			})
		})

		// ── fixed bottom action bar ───────────────────────────────────
		ui.Row().Style(style.Width(style.Fill), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(10), style.Padding(12, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Dynamic(func() {
				_ = a.sigs.mode.Get()
				_ = a.sigs.container.Get()
				_ = a.sigs.maxHeight.Get()
				_ = a.sigs.audioFormat.Get()
				_ = a.sigs.lang.Get()
				if a.mode == models.ModeAudioOnly {
					a.configSummaryChip(strings.ToUpper(a.audioFormat))
				} else {
					a.configSummaryChip(strings.ToUpper(a.container))
					if a.maxHeight > 0 {
						a.configSummaryChip(fmt.Sprintf("%dp", a.maxHeight))
					} else {
						a.configSummaryChip(a.tr("Best"))
					}
				}
			})
			ui.Spacer().Style(style.Grow(1))
			ui.Dynamic(func() {
				_ = a.sigs.mode.Get()
				_ = a.sigs.container.Get()
				_ = a.sigs.maxHeight.Get()
				_ = a.sigs.audioFormat.Get()
				_ = a.sigs.audioTracksMode.Get()
				_ = a.sigs.subtitleMode.Get()
				_ = a.sigs.selectedVideoFormat.Get()
				_ = a.sigs.selectedAudioFormat.Get()
				_ = a.sigs.configSelVer.Get()
				_ = a.sigs.playlistSelVer.Get()
				_ = a.sigs.currentMedia.Get()
				_ = a.sigs.currentPlaylist.Get()
				if est := a.estimatedSizeText(); est != "" {
					ui.Row().Style(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Padding(5, 10), style.Gap(5), style.Align(style.Center)).Children(func() {
						ui.Text(est).Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
					})
				}
			})
			ui.PrimaryButton(func() string {
				_ = a.sigs.playlistSelVer.Get()
				_ = a.sigs.currentPlaylist.Get()
				_ = a.sigs.lang.Get()
				label := a.tr("Start download")
				if a.currentPlaylist != nil {
					n := 0
					for _, v := range a.selectedEntries {
						if v {
							n++
						}
					}
					if n > 1 {
						label = a.tr("config.downloadCount", map[string]any{"n": n})
					}
				}
				return label
			}).OnClick(func() {
				if a.currentMedia != nil {
					a.startDownload()
				} else if a.currentPlaylist != nil {
					a.startPlaylistDownloads()
				}
			})
		})
	})
}

// configSummaryChip renders a small label pill in the bottom bar.
func (a *App) configSummaryChip(text string) {
	ui.Row().Style(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Padding(4, 10)).Children(func() {
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(style.Bold))
	})
}

// friendlyError maps common yt-dlp failures to a short, localized sentence.
// The original text stays visible underneath so nothing is lost.
func (a *App) friendlyError(message string) string {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "ffmpeg not found"), strings.Contains(lower, "ffmpeg is not installed"),
		strings.Contains(lower, "dyld"), strings.Contains(lower, "library not loaded"),
		strings.Contains(lower, "image not found"):
		return a.tr("errors.ffmpegMissing")
	case strings.Contains(lower, "yt-dlp") && (strings.Contains(lower, "not found") ||
		strings.Contains(lower, "executable file not found")):
		return a.tr("errors.ytdlpMissing")
	case strings.Contains(lower, "ary plus api key") || strings.Contains(lower, "aryplus_api_key"):
		return a.tr("errors.aryPlusKey")
	case strings.Contains(lower, "without reporting a single final media file"):
		return a.tr("errors.outputAmbiguous")
	case strings.Contains(lower, "unsupported url"):
		return a.tr("errors.unsupported")
	case strings.Contains(lower, "http error 403"), strings.Contains(lower, "403: forbidden"):
		return a.tr("errors.forbidden")
	case strings.Contains(lower, "http error 429"), strings.Contains(lower, "http 429"), strings.Contains(lower, "too many requests"):
		return a.tr("errors.rateLimited")
	case strings.Contains(lower, "no space left"):
		return a.tr("errors.disk")
	case strings.Contains(lower, "network"), strings.Contains(lower, "timed out"), strings.Contains(lower, "connection"),
		strings.Contains(lower, "load page: request failed"):
		return a.tr("errors.network")
	}
	return message
}

func (a *App) doAnalyze(url string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	result, err := a.ytdlp.Analyze(ctx, url)
	if err != nil {
		a.updateOnMain(func() {
			a.analyzing = false
			a.analyzeError = err.Error()
			a.analyzeUnsupported = errors.Is(err, services.ErrUnsupportedURL)
			a.invalidate()
		})
		return
	}
	a.updateOnMain(func() {
		switch v := result.(type) {
		case *models.MediaInfo:
			a.currentMedia = v
		case *models.PlaylistInfo:
			a.currentPlaylist = v
		}
		a.analyzing = false
		a.invalidate()
	})
}

func (a *App) fetchFormats() {
	if a.currentMedia == nil || a.formatsLoading {
		return
	}
	a.formatsLoading = true
	a.invalidate()
	url := a.currentMedia.WebpageURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		full, err := a.ytdlp.FetchFormats(ctx, url)
		a.updateOnMain(func() {
			if err != nil {
				a.analyzeError = err.Error()
			} else if a.currentMedia != nil && a.currentMedia.WebpageURL == url {
				a.currentMedia.Formats = full.Formats
				a.currentMedia.Subtitles = full.Subtitles
				a.currentMedia.AudioTracks = full.AudioTracks
				a.rebuildFormatOptions()
			}
			a.formatsLoading = false
			a.invalidate()
		})
	}()
}

func (a *App) startDownload() {
	if a.currentMedia == nil {
		return
	}
	if !a.requireTools(true, false) {
		return
	}
	req := a.buildRequest(mediaURL(a.currentMedia), a.currentMedia.Title, a.currentMedia.Thumbnail, "", 0)
	req.SourcePageURL = a.currentMedia.SourcePageURL
	req.SourceIndex = a.currentMedia.SourceIndex
	a.page = PageDownloads
	a.showToast(a.tr("Queueing: ") + a.currentMedia.Title)
	go func() {
		_, err := a.manager.EnqueueContext(context.Background(), req)
		a.updateOnMain(func() {
			if err != nil {
				a.showToast(a.tr("Could not queue download: ") + err.Error())
				return
			}
			a.showToast(a.tr("Queued: ") + req.Title)
		})
	}()
}

func (a *App) isDirectHDMedia() bool {
	return a.currentMedia != nil && services.IsOneClickDownloadURL(mediaURL(a.currentMedia))
}

func (a *App) startDirectHDDownload() {
	if !a.isDirectHDMedia() {
		return
	}
	if !a.requireTools(true, false) {
		return
	}
	req := a.buildDirectHDRequest()
	a.page = PageDownloads
	a.showToast(a.tr("Queueing HD download: ") + req.Title)
	go func() {
		_, err := a.manager.EnqueueContext(context.Background(), req)
		a.updateOnMain(func() {
			if err != nil {
				a.showToast(a.tr("Could not queue download: ") + err.Error())
				return
			}
			a.showToast(a.tr("Queued HD download: ") + req.Title)
		})
	}()
}

func (a *App) buildDirectHDRequest() models.DownloadRequest {
	if a.currentMedia == nil {
		return models.DownloadRequest{}
	}
	settings := a.settingsDraftSnapshot()
	return models.DownloadRequest{
		URL:            mediaURL(a.currentMedia),
		Title:          a.currentMedia.Title,
		Mode:           models.ModeVideoAudio,
		OutputDir:      settings.DownloadDir,
		Container:      "mp4",
		NoCookies:      true,
		ThumbnailURL:   a.currentMedia.Thumbnail,
		EmbedThumbnail: false,
		EmbedMetadata:  false,
	}
}

func mediaURL(media *models.MediaInfo) string {
	if media == nil {
		return ""
	}
	if value := strings.TrimSpace(media.WebpageURL); value != "" {
		return value
	}
	return strings.TrimSpace(media.OriginalURL)
}

func (a *App) startPlaylistDownloads() {
	if a.currentPlaylist == nil {
		return
	}
	if !a.requireTools(true, false) {
		return
	}
	requests := make([]models.DownloadRequest, 0, len(a.currentPlaylist.Entries))
	for i, ent := range a.currentPlaylist.Entries {
		if !a.selectedEntries[i] || ent.URL == "" {
			continue
		}
		req := a.buildRequest(ent.URL, ent.Title, ent.Thumbnail, a.currentPlaylist.Title, ent.Index)
		req.SourcePageURL = ent.SourcePageURL
		req.SourceIndex = ent.SourceIndex
		requests = append(requests, req)
	}
	if len(requests) == 0 {
		a.showToast(a.tr("No videos selected"))
		return
	}
	a.playlistBatchID++
	if a.playlistBatchID == 0 {
		a.playlistBatchID++
	}
	batchID := a.playlistBatchID
	for i := range requests {
		requests[i].PlaylistBatchID = batchID
	}
	a.playlistQueued = len(requests)
	a.playlistDone = 0
	a.playlistFailed = 0
	a.playlistActive = true
	a.page = PageDownloads
	a.showToast(a.tr("downloads.queueingMany", map[string]any{"n": len(requests)}))
	go func() {
		for _, req := range requests {
			_, err := a.manager.EnqueueContext(context.Background(), req)
			if err != nil {
				a.updateOnMain(func() {
					if a.playlistActive && a.playlistBatchID == batchID {
						a.playlistFailed++
						if a.playlistDone+a.playlistFailed >= a.playlistQueued {
							a.playlistActive = false
						}
					}
					a.showToast(a.tr("Could not queue playlist item: ") + err.Error())
				})
			}
		}
		a.updateOnMain(func() {
			if a.playlistBatchID != batchID {
				return
			}
			if a.playlistDone+a.playlistFailed >= a.playlistQueued {
				a.playlistActive = false
			} else {
				a.showToast(a.tr("downloads.queuedMany", map[string]any{"n": a.playlistQueued - a.playlistFailed}))
			}
		})
	}()
}

func (a *App) containerSelectionLocked() bool {
	// Audio-track selection only affects video+audio downloads. The zero mode
	// is treated as video+audio for older callers.
	if a.mode == models.ModeVideoAudio || a.mode == "" {
		if a.audioTracksMode == audioTracksAll {
			return true
		}
		if a.audioTracksMode == audioTracksCustom && countSelected(a.selectedAudio) > 1 {
			return true
		}
	}
	if a.mode == models.ModeAudioOnly {
		return false
	}
	if a.subtitleMode == subtitleModeAll {
		return true
	}
	return a.subtitleMode == subtitleModeCustom && countSelected(a.selectedSubtitle) > 0
}

func (a *App) syncContainerSelection() {
	if a.preferredContainer == "" {
		a.preferredContainer = a.container
		if a.preferredContainer == "" {
			a.preferredContainer = "mp4"
		}
	}
	if a.containerSelectionLocked() {
		a.container = "mkv"
		return
	}
	if a.container == "mkv" && a.preferredContainer != "mkv" {
		a.container = a.preferredContainer
	}
}

func countSelected(states map[string]*bool) int {
	n := 0
	for _, state := range states {
		if state != nil && *state {
			n++
		}
	}
	return n
}

func (a *App) estimatedSizeText() string {
	if a.currentMedia == nil {
		return ""
	}
	size, approximate := a.estimatedFinalSize()
	if size <= 0 {
		return ""
	}
	marker := ""
	if approximate {
		marker = "~"
	}
	return a.tr("Estimated final size: ") + marker + formatBytes(size)
}

func (a *App) estimatedFinalSize() (int64, bool) {
	m := a.currentMedia
	if m == nil {
		return 0, false
	}
	settings := a.settingsDraftSnapshot()
	var total int64
	approximate := false
	seenFormats := make(map[string]bool)
	addFormat := func(format *models.FormatInfo) {
		if format == nil {
			return
		}
		if format.ID != "" && seenFormats[format.ID] {
			return
		}
		if format.ID != "" {
			seenFormats[format.ID] = true
		}
		size, estimated := estimateFormatSize(*format, m.Duration)
		total += size
		approximate = approximate || estimated
	}
	addAudioTrack := func(track models.AudioTrack) {
		if format := findFormat(m.Formats, track.ID); format != nil {
			addFormat(format)
			return
		}
		if track.Bitrate > 0 && m.Duration > 0 {
			total += int64(track.Bitrate * 1000 / 8 * m.Duration)
			approximate = true
		}
	}

	if a.mode != models.ModeAudioOnly {
		video := findFormat(m.Formats, a.selectedVideoFormat)
		if video == nil {
			video = bestVideoFormatForRequest(m.Formats, a.maxHeight, a.container, settings.PreferVP9Video)
		}
		addFormat(video)
		if a.mode == models.ModeVideoOnly {
			return total, markFinalSizeApproximate(a, approximate)
		}

		// An automatic muxed fallback already contains audio. Do not add the
		// default audio stream a second time. Explicit format choices are
		// different: yt-dlp intentionally appends the selected audio stream.
		useEmbeddedAudio := a.selectedVideoFormat == "" && formatIsMuxed(video) &&
			a.audioTracksMode == audioTracksNone && a.selectedAudioFormat == ""
		if !useEmbeddedAudio {
			switch a.audioTracksMode {
			case audioTracksAll:
				for _, track := range m.AudioTracks {
					addAudioTrack(track)
				}
			case audioTracksCustom:
				selected := 0
				for id, on := range a.selectedAudio {
					if on == nil || !*on {
						continue
					}
					selected++
					if track := findAudioTrack(m.AudioTracks, id); track != nil {
						addAudioTrack(*track)
					} else if format := findFormat(m.Formats, id); format != nil {
						addFormat(format)
					}
				}
				if selected == 0 {
					addFormat(bestAudioFormatForRequest(m.Formats, a.container))
				}
			default:
				format := findFormat(m.Formats, a.selectedAudioFormat)
				if format == nil {
					format = bestAudioFormatForRequest(m.Formats, a.container)
				}
				addFormat(format)
			}
		}
	}
	if a.mode == models.ModeAudioOnly {
		format := findFormat(m.Formats, a.selectedAudioFormat)
		if format == nil {
			format = bestAudioFormatForRequest(m.Formats, a.container)
		}
		addFormat(format)
	}
	return total, markFinalSizeApproximate(a, approximate)
}

func markFinalSizeApproximate(a *App, approximate bool) bool {
	settings := a.settingsDraftSnapshot()
	if a.mode == models.ModeVideoAudio || a.subtitleMode != subtitleModeNone ||
		settings.EmbedMetadata || settings.EmbedThumbnail {
		return true
	}
	return approximate
}

func findFormat(formats []models.FormatInfo, id string) *models.FormatInfo {
	if id == "" {
		return nil
	}
	for i := range formats {
		if formats[i].ID == id {
			return &formats[i]
		}
	}
	return nil
}

func findAudioTrack(tracks []models.AudioTrack, id string) *models.AudioTrack {
	for i := range tracks {
		if tracks[i].ID == id {
			return &tracks[i]
		}
	}
	return nil
}

func bestVideoFormatForRequest(formats []models.FormatInfo, maxHeight int, container string, preferVP9 bool) *models.FormatInfo {
	candidates := make([]*models.FormatInfo, 0, len(formats))
	for i := range formats {
		format := &formats[i]
		if !format.IsVideo {
			continue
		}
		height := formatHeight(*format)
		if maxHeight > 0 && height > maxHeight {
			continue
		}
		candidates = append(candidates, format)
	}
	if len(candidates) == 0 {
		return nil
	}

	// Prefer a video-only stream whenever it exists. A muxed format is a
	// fallback, not an independent video payload whose audio can be counted
	// again below.
	videoOnly := filterFormats(candidates, func(format *models.FormatInfo) bool {
		return !formatIsMuxed(format)
	})
	if len(videoOnly) > 0 {
		candidates = videoOnly
	}

	container = models.NormalizeContainer(container)
	vp9Preferred := models.PreferVP9ForContainer(container, preferVP9)
	switch container {
	case "mp4":
		mp4 := filterFormats(candidates, func(format *models.FormatInfo) bool {
			return strings.EqualFold(format.Ext, "mp4")
		})
		if len(mp4) > 0 {
			candidates = mp4
		}
	case "webm":
		webm := filterFormats(candidates, func(format *models.FormatInfo) bool {
			return strings.EqualFold(format.Ext, "webm")
		})
		if len(webm) > 0 {
			candidates = webm
		}
	}

	// Mirror the download's res-first --format-sort. Filtering to VP9 here
	// would estimate a 1080p VP9 stream while yt-dlp downloads a 2160p H.264
	// or AV1 stream; VP9 is only a tie-breaker at equal resolution and FPS.
	best := candidates[0]
	for _, format := range candidates[1:] {
		bestHeight, formatHeightValue := formatHeight(*best), formatHeight(*format)
		switch {
		case formatHeightValue > bestHeight:
			best = format
		case formatHeightValue < bestHeight:
			continue
		case format.FPS > best.FPS:
			best = format
		case format.FPS < best.FPS:
			continue
		case vp9Preferred && isVP9Format(*format) != isVP9Format(*best):
			if isVP9Format(*format) {
				best = format
			}
		case format.TBR > best.TBR:
			best = format
		}
	}
	return best
}

func isVP9Format(format models.FormatInfo) bool {
	return strings.Contains(strings.ToLower(format.VCodec), "vp9")
}

func filterFormats(formats []*models.FormatInfo, keep func(*models.FormatInfo) bool) []*models.FormatInfo {
	filtered := make([]*models.FormatInfo, 0, len(formats))
	for _, format := range formats {
		if keep(format) {
			filtered = append(filtered, format)
		}
	}
	return filtered
}

func formatIsMuxed(format *models.FormatInfo) bool {
	return format != nil && format.IsVideo && format.IsAudio
}

func formatIsAudioOnly(format *models.FormatInfo) bool {
	return format != nil && format.IsAudio && !format.IsVideo
}

func formatIsVideoOnly(format *models.FormatInfo) bool {
	return format != nil && format.IsVideo && !format.IsAudio
}

func bestAudioFormatForRequest(formats []models.FormatInfo, container string) *models.FormatInfo {
	candidates := make([]*models.FormatInfo, 0, len(formats))
	for i := range formats {
		if formatIsAudioOnly(&formats[i]) {
			candidates = append(candidates, &formats[i])
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	container = models.NormalizeContainer(container)
	preferredExt := ""
	preferredCodec := ""
	if container == "mp4" {
		preferredExt = "m4a"
	} else {
		preferredCodec = "opus"
	}
	if preferredExt != "" || preferredCodec != "" {
		preferred := filterFormats(candidates, func(format *models.FormatInfo) bool {
			return (preferredExt != "" && strings.EqualFold(format.Ext, preferredExt)) ||
				(preferredCodec != "" && strings.Contains(strings.ToLower(format.ACodec), preferredCodec))
		})
		if len(preferred) > 0 {
			candidates = preferred
		}
	}

	best := candidates[0]
	for _, format := range candidates[1:] {
		if audioBitrate(*format) > audioBitrate(*best) {
			best = format
		}
	}
	return best
}

func estimateFormatSize(format models.FormatInfo, duration float64) (int64, bool) {
	if format.Filesize > 0 {
		return format.Filesize, false
	}
	if format.FilesizeApprox > 0 {
		return format.FilesizeApprox, true
	}
	if duration <= 0 {
		return 0, true
	}
	bitrate := format.TBR
	if formatIsVideoOnly(&format) && format.VBR > 0 {
		bitrate = format.VBR
	}
	if formatIsAudioOnly(&format) && format.ABR > 0 {
		bitrate = format.ABR
	}
	if formatIsMuxed(&format) && bitrate <= 0 {
		bitrate = format.VBR + format.ABR
	}
	if bitrate <= 0 {
		bitrate = format.VBR + format.ABR
	}
	if bitrate <= 0 {
		return 0, true
	}
	return int64(bitrate * 1000 / 8 * duration), true
}

func audioBitrate(format models.FormatInfo) float64 {
	if format.ABR > 0 {
		return format.ABR
	}
	if format.TBR > 0 {
		return format.TBR
	}
	return format.VBR
}

func formatHeight(format models.FormatInfo) int {
	if format.Height > 0 {
		return format.Height
	}
	resolution := strings.ToLower(strings.TrimSpace(format.Resolution))
	if idx := strings.LastIndex(resolution, "x"); idx >= 0 {
		if height, err := strconv.Atoi(strings.TrimSpace(resolution[idx+1:])); err == nil {
			return height
		}
	}
	if idx := strings.Index(resolution, "p"); idx > 0 {
		if height, err := strconv.Atoi(strings.TrimSpace(resolution[:idx])); err == nil {
			return height
		}
	}
	return 0
}

func (a *App) buildRequest(url, title, thumb, playlistTitle string, index int) models.DownloadRequest {
	a.syncContainerSelection()
	settings := a.settingsDraftSnapshot()
	a.publishSettingsDraft()
	expectedSize, expectedSizeApproximate := a.estimatedFinalSize()
	req := models.DownloadRequest{
		URL: url, Title: title, Mode: a.mode, OutputDir: settings.DownloadDir,
		Container: a.container, MaxHeight: a.maxHeight, AudioFormat: a.audioFormat,
		AudioBitrateKbps: 0, // 0 = best available (yt-dlp ba* / opus preferred)
		EmbedThumbnail:   settings.EmbedThumbnail, EmbedMetadata: settings.EmbedMetadata,
		PreferVP9: settings.PreferVP9Video, Is360: a.currentMedia != nil && a.currentMedia.Is360, ThumbnailURL: thumb,
		ExpectedSizeBytes: expectedSize, ExpectedSizeIsApproximate: expectedSizeApproximate,
		PlaylistTitle: playlistTitle, PlaylistIndex: index,
		VideoFormatID: a.selectedVideoFormat, AudioFormatID: a.selectedAudioFormat,
		AudioSelectionMode:    models.AudioSelectionMode(a.audioTracksMode),
		AudioSelection:        models.AudioSelectionMode(a.audioTracksMode),
		SubtitleSelectionMode: models.SubtitleSelectionMode(a.subtitleMode),
		SubtitleSelection:     models.SubtitleSelectionMode(a.subtitleMode),
	}
	switch a.audioTracksMode {
	case audioTracksAll:
		req.MultiAudio = true
	case audioTracksCustom:
		var selectedIDs []string
		for id, on := range a.selectedAudio {
			if on != nil && *on {
				selectedIDs = append(selectedIDs, id)
			}
		}
		req.SelectedAudioTrackIDs = a.sortSelectedAudioTrackIDs(selectedIDs)
	}
	switch a.subtitleMode {
	case subtitleModeAll:
		req.WriteSubtitles = true
		req.SubtitleLangs = []string{"all"}
	case subtitleModeCustom:
		req.WriteSubtitles = true
		var selectedLangs []string
		for lang, on := range a.selectedSubtitle {
			if on != nil && *on {
				selectedLangs = append(selectedLangs, lang)
			}
		}
		req.SubtitleLangs = sortSelectedSubtitleLangs(selectedLangs)
	}
	return req
}

func (a *App) sortSelectedAudioTrackIDs(selectedIDs []string) []string {
	if len(selectedIDs) <= 1 {
		return selectedIDs
	}
	var tracks []models.AudioTrack
	if a.currentMedia != nil {
		tracks = a.currentMedia.AudioTracks
	}
	result := append([]string(nil), selectedIDs...)
	sort.Slice(result, func(i, j int) bool {
		trI := findAudioTrack(tracks, result[i])
		trJ := findAudioTrack(tracks, result[j])
		origI := trI != nil && trI.IsOriginalTrack()
		origJ := trJ != nil && trJ.IsOriginalTrack()
		if origI != origJ {
			return origI
		}
		nameI := ""
		if trI != nil {
			nameI = a.audioTrackLanguage(*trI)
		}
		if nameI == "" {
			nameI = result[i]
		}
		nameJ := ""
		if trJ != nil {
			nameJ = a.audioTrackLanguage(*trJ)
		}
		if nameJ == "" {
			nameJ = result[j]
		}
		if !strings.EqualFold(nameI, nameJ) {
			return strings.ToLower(nameI) < strings.ToLower(nameJ)
		}
		return result[i] < result[j]
	})
	return result
}

func isEnglishSubtitle(lang string) bool {
	clean := strings.ToLower(strings.TrimSpace(lang))
	if clean == "en" || clean == "eng" || strings.HasPrefix(clean, "en-") || strings.HasPrefix(clean, "en_") {
		return true
	}
	return strings.EqualFold(languageDisplayName(clean), "English")
}

func sortSelectedSubtitleLangs(langs []string) []string {
	if len(langs) <= 1 {
		return langs
	}
	result := append([]string(nil), langs...)
	sort.Slice(result, func(i, j int) bool {
		enI := isEnglishSubtitle(result[i])
		enJ := isEnglishSubtitle(result[j])
		if enI != enJ {
			return enI
		}
		nameI := languageDisplayName(result[i])
		if nameI == "" {
			nameI = result[i]
		}
		nameJ := languageDisplayName(result[j])
		if nameJ == "" {
			nameJ = result[j]
		}
		if !strings.EqualFold(nameI, nameJ) {
			return strings.ToLower(nameI) < strings.ToLower(nameJ)
		}
		return result[i] < result[j]
	})
	return result
}

func (a *App) downloadsPage() {
	a.ensureSignals()
	sortedTasks := func() []models.DownloadTaskSnapshot {
		raw := a.sigs.tasks.Get()
		tasks := append([]models.DownloadTaskSnapshot(nil), raw...)
		sort.Slice(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
		return tasks
	}

	ui.Show(func() bool { return len(a.sigs.tasks.Get()) == 0 }, func() {
		emptyStateAction(appui.IconDownload, a.tr("downloads.empty.title"), a.tr("downloads.empty.detail"), a.tr("downloads.empty.action"), func() {
			a.page = PageDashboard
			a.sigs.page.Set(PageDashboard)
		})
	}, func() {
		ui.Column().Style(style.Grow(1), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(func() string {
					_ = a.sigs.lang.Get()
					active, queued, paused, finished := 0, 0, 0, 0
					for _, task := range a.sigs.tasks.Get() {
						switch task.State {
						case models.StatePending:
							queued++
						case models.StatePaused:
							paused++
						case models.StateCompleted, models.StateError, models.StateCancelled:
							finished++
						default:
							active++
						}
					}
					return a.tr("downloads.stats", map[string]any{"active": active, "queued": queued, "paused": paused, "finished": finished})
				}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Spacer().Style(style.Grow(1))
				ui.Show(func() bool {
					for _, task := range a.sigs.tasks.Get() {
						if task.State == models.StateCompleted || task.State == models.StateError || task.State == models.StateCancelled {
							return true
						}
					}
					return false
				}, func() {
					ui.Button(a.trFn("Clear finished")).OnClick(func() {
						a.manager.ClearFinished()
						a.tasksMu.Lock()
						a.tasks = a.manager.Snapshots()
						a.tasksMu.Unlock()
						a.invalidate()
					})
				})
			})
			ui.List(sortedTasks, func(task models.DownloadTaskSnapshot) string { return task.ID }, func(task models.DownloadTaskSnapshot, r ui.ListRow) {
				ui.Row().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(10, 12), style.Radius(12), style.Gap(12), style.Align(style.Center)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
					a.thumbnailElement(task.Request.ThumbnailURL, 112, 63, downloadFallbackIcon(task.Request.Mode))
					ui.Column().Style(style.Grow(1), style.Gap(5)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
							ui.Text(task.Request.Title).Style(style.FontSize(13), style.FontWeight(style.Bold), style.Grow(1), style.MaxWidth(680))
							statusPill(task.State)
						})
						if task.State == models.StatePreparing || task.State == models.StateDownloading || task.State == models.StateProcessing || task.State == models.StatePaused {
							pct := float64(-1)
							if fraction, ok := taskProgressFraction(task.State, task.Progress); ok {
								pct = fraction
							}
							ui.ProgressBar(pct)
							ui.Row().Style(style.Width(style.Fill)).Children(func() {
								ui.Text(a.downloadMetrics(task.Progress)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
								ui.Spacer().Style(style.Grow(1))
							})
						}
						if task.State == models.StateError && task.Error != "" {
							friendly := a.friendlyError(task.Error)
							ui.Text(friendly).Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.MaxWidth(720))
							if friendly != task.Error {
								ui.Text(task.Error).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.MaxWidth(720))
							}
						}
						if task.ErrorDetail != "" {
							ui.Text(task.ErrorDetail).Style(style.FontSize(11), style.TextColor(style.Palette.Warning), style.MaxWidth(720))
						}
						ui.Row().Style(style.Gap(6)).Children(func() {
							if task.State == models.StatePreparing || task.State == models.StateDownloading || task.State == models.StateProcessing {
								ui.Button("Pause").Key("pause-" + task.ID).OnClick(func() {
									a.manager.Pause(task.ID)
								})
							}
							if task.State == models.StatePaused {
								ui.Button("Resume").Key("resume-" + task.ID).OnClick(func() {
									if a.requireTools(true, false) {
										a.manager.Resume(task.ID)
									}
								})
							}
							if !task.State.IsTerminal() {
								ui.Button("Cancel").Key("cancel-" + task.ID).OnClick(func() {
									a.manager.Cancel(task.ID)
								})
							}
							if task.State == models.StateError || task.State == models.StateCancelled {
								ui.Button("Retry").Key("retry-" + task.ID).OnClick(func() {
									if a.requireTools(true, false) {
										a.manager.Retry(task.ID)
									}
								})
							}
							if task.State == models.StateCompleted && task.OutputPath != "" {
								ui.Text(filepath.Base(task.OutputPath)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1))
								path := task.OutputPath
								ui.Button("Show in folder").Key("show-" + task.ID).OnClick(func() {
									go mygo.Shell.ShowItemInFolder(path)
								})
							}
						})
					})
				})
			}).Style(style.Grow(1), style.Gap(8))
		})
	})
}

func stateColor(s models.DownloadState) style.Color {
	switch s {
	case models.StateCompleted:
		return style.Palette.Success
	case models.StateError:
		return style.Palette.Danger
	case models.StateDownloading:
		return style.Palette.Accent
	case models.StateProcessing:
		return appui.ColorTeal
	case models.StatePreparing:
		return style.Palette.Warning
	case models.StatePaused:
		return style.Palette.Warning
	default:
		return style.Palette.TextMuted
	}
}

func statusPill(state models.DownloadState) {
	label := strings.Title(string(state))
	color := stateColor(state)
	ui.Row().Style(style.Background(color.Alpha(0.13)), style.BorderWidth(1), style.BorderColor(color.Alpha(0.33)), style.Radius(999), style.Padding(3, 8)).Children(func() {
		ui.Text(label).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(color))
	})
}

// emptyStateAction is emptyState with the one action that gets the user out
// of the empty screen.
func emptyStateAction(icon *ui.SVG, title, detail, action string, onClick func()) {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
		ui.Box().Material(glass.Glass{Clarity: 0.3}).Style(style.Width(56), style.Height(56), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(18), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(24), style.TextColor(style.Palette.Accent))
		})
		ui.Text(title).Style(style.FontSize(16), style.FontWeight(style.Bold))
		ui.Text(detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxWidth(360))
		ui.PrimaryButton(action).OnClick(func() {
			onClick()
		})
	})
}

func emptyState(icon *ui.SVG, title, detail string) {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
		ui.Box().Material(glass.Glass{Clarity: 0.3}).Style(style.Width(56), style.Height(56), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(18), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(24), style.TextColor(style.Palette.Accent))
		})
		ui.Text(title).Style(style.FontSize(16), style.FontWeight(style.Bold))
		ui.Text(detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxWidth(360))
	})
}

func downloadFallbackIcon(mode models.DownloadMode) *ui.SVG {
	if mode == models.ModeAudioOnly {
		return appui.IconMusic
	}
	return appui.IconVideo
}

func conversionDownloadState(state models.ConversionState) models.DownloadState {
	switch state {
	case models.ConvCompleted:
		return models.StateCompleted
	case models.ConvError:
		return models.StateError
	case models.ConvCancelled:
		return models.StateCancelled
	case models.ConvRunning:
		return models.StateProcessing
	default:
		return models.StatePending
	}
}

func historyDownloadState(state string) models.DownloadState {
	switch state {
	case string(models.StateCompleted):
		return models.StateCompleted
	case string(models.StateError):
		return models.StateError
	case string(models.StateCancelled):
		return models.StateCancelled
	default:
		return models.StatePending
	}
}

func historyMode(mode string) models.DownloadMode {
	if mode == string(models.ModeAudioOnly) {
		return models.ModeAudioOnly
	}
	if mode == string(models.ModeVideoOnly) {
		return models.ModeVideoOnly
	}
	return models.ModeVideoAudio
}

func historyDownloadRequest(entry services.HistoryEntry, outputDir string) models.DownloadRequest {
	return models.DownloadRequest{
		URL: entry.URL, Title: entry.Title, Mode: historyMode(entry.Mode), OutputDir: outputDir,
		Container: entry.Container, MaxHeight: entry.MaxHeight, MaxFPS: entry.MaxFPS,
		VideoFormatID: entry.VideoFormatID, AudioFormatID: entry.AudioFormatID,
		AudioFormat: entry.AudioFmt, SourcePageURL: entry.SourcePageURL, SourceIndex: entry.SourceIndex,
	}
}

func restoreHistoryVideoQuality(req *models.DownloadRequest, entry services.HistoryEntry, ffmpeg *services.FFmpegService) error {
	if req.Mode == models.ModeAudioOnly || req.MaxHeight > 0 || req.VideoFormatID != "" {
		return nil
	}
	if entry.OutputPath == "" {
		return fmt.Errorf("original downloaded file is unavailable")
	}
	if ffmpeg == nil {
		return fmt.Errorf("ffprobe is unavailable")
	}
	height, err := ffmpeg.ProbeVideoHeight(context.Background(), entry.OutputPath)
	if err != nil {
		return err
	}
	req.MaxHeight = height
	return nil
}

func progressFraction(p models.ProgressInfo) (float64, bool) {
	if p.TotalBytes > 0 && p.DownloadedBytes >= 0 {
		return clampProgress(float64(p.DownloadedBytes) / float64(p.TotalBytes)), true
	}
	if p.Percent > 0 {
		return clampProgress(p.Percent / 100), true
	}
	return 0, false
}

func taskProgressFraction(state models.DownloadState, p models.ProgressInfo) (float64, bool) {
	if state == models.StateProcessing {
		return 0, false
	}
	return progressFraction(p)
}

func progressPercent(p models.ProgressInfo) float64 {
	if fraction, ok := progressFraction(p); ok {
		return fraction * 100
	}
	return 0
}

func clampProgress(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func (a *App) downloadMetrics(p models.ProgressInfo) string {
	parts := make([]string, 0, 4)
	if _, ok := progressFraction(p); ok {
		parts = append(parts, fmt.Sprintf("%.1f%%", progressPercent(p)))
	}
	if p.TotalBytes > 0 {
		total := formatBytes(p.TotalBytes)
		if p.TotalIsEstimate {
			total = "~" + total
		}
		parts = append(parts, formatBytes(p.DownloadedBytes)+" / "+total)
	} else {
		parts = append(parts, formatBytes(p.DownloadedBytes)+" / "+a.tr("size unknown"))
	}
	if p.SpeedBps > 0 {
		parts = append(parts, formatSpeed(p.SpeedBps))
	} else {
		parts = append(parts, a.tr("speed calculating"))
	}
	if p.ETA > 0 {
		parts = append(parts, a.tr("ETA")+" "+formatDuration(p.ETA.Seconds()))
	} else {
		parts = append(parts, a.tr("ETA calculating"))
	}
	return strings.Join(parts, " · ")
}

func (a *App) converterPage() {
	a.ensureSignals()
	ui.Column().Style(style.Grow(1), style.Gap(12)).Children(func() {
		ui.Text(a.trFn("Remux or re-encode your local media with FFmpeg.")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Dynamic(func() {
			_ = a.sigs.toolChecks.Get()
			if !a.ffmpeg.Available() {
				ui.Row().Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Danger), style.Radius(12), style.Padding(12)).Children(func() {
					ui.Text(a.trFn("converter.ffmpegMissing")).Style(style.FontSize(13), style.TextColor(style.Palette.Danger))
				})
				return
			}
			dragOver := ui.NewSignal(false)
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Stretch)).Children(func() {
				ui.Column().Style(style.Grow(7), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(14), style.Radius(14), style.Gap(10)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
					ui.Column().Style(
						style.Width(style.Fill),
						style.Padding(16),
						style.Radius(8),
						style.BorderWidth(func() float32 {
							if dragOver.Get() {
								return 2
							}
							return 1
						}),
						style.BorderColor(func() style.Color {
							if dragOver.Get() {
								return style.Palette.Accent
							}
							return style.Palette.Border
						}),
						style.Align(style.Center),
						style.Gap(6),
					).OnFileDragOver(func(over bool) {
						dragOver.Set(over)
					}).OnFileDrop(func(files []string) {
						dragOver.Set(false)
						if len(files) > 0 {
							a.convSource = files[0]
							a.sigs.convSource.Set(files[0])
						}
					}).Children(func() {
						ui.Text(a.trFn("Drop a media file here")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
						ui.Text(a.trFn("or use Browse")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					})
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(a.trFn("Source")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(90))
						ui.TextInput(a.sigs.convSource).Placeholder(a.trFn("/path/to/file.mp4")).Style(style.Grow(1))
						ui.Button(a.trFn("Browse…")).OnClick(func() {
							go a.pickConvertFile()
						})
					})
					ui.Dynamic(func() {
						kind := a.sigs.convKind.Get()
						format := a.sigs.convFormat.Get()
						bitrateKbps := a.sigs.convAudioBitrateKbps.Get()
						_ = a.sigs.lang.Get()
						ui.Row().Style(style.Gap(8)).Children(func() {
							ui.Text(a.tr("Kind")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(90))
							a.toggleBtn("ck-a", "Audio", kind == models.KindAudio, func() {
								a.convKind = models.KindAudio
								a.convFormat = "mp3"
								a.convAudioBitrateKbps = 320
								a.invalidate()
							})
							a.toggleBtn("ck-v", "Video", kind == models.KindVideo, func() {
								a.convKind = models.KindVideo
								a.convFormat = "mp4"
								a.invalidate()
							})
						})
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(a.tr("Target")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(90))
							formats := []string{"mp3", "m4a", "aac", "opus", "flac", "wav"}
							if kind == models.KindVideo {
								formats = []string{"mp4", "mkv", "webm", "avi", "mov", "ts"}
							}
							for _, f := range formats {
								f := f
								a.toggleBtn("cf-"+f, f, format == f, func() {
									a.convFormat = f
									a.invalidate()
								})
							}
						})
						if kind == models.KindAudio {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Text(a.tr("Audio bitrate")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(90))
								for _, bitrate := range []int{128, 192, 256, 320} {
									bitrate := bitrate
									a.toggleBtn(fmt.Sprintf("conv-bitrate-%d", bitrate), fmt.Sprintf("%d kbps", bitrate), bitrateKbps == bitrate, func() {
										a.convAudioBitrateKbps = bitrate
										a.invalidate()
									})
								}
							})
							if format == "flac" || format == "wav" {
								ui.Text(a.tr("Lossless output ignores bitrate selection.")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
						}
					})
					ui.Dynamic(func() {
						src := strings.TrimSpace(a.sigs.convSource.Get())
						kind := a.sigs.convKind.Get()
						format := a.sigs.convFormat.Get()
						_ = a.sigs.remuxVer.Get()
						_ = a.sigs.lang.Get()
						if src != "" && kind == models.KindVideo {
							remux, checking, known := a.remuxDecision(src, format)
							label, color := "Checking compatibility…", style.Palette.TextMuted
							if known && remux {
								label, color = "Lossless remux", style.Palette.Success
							} else if known && !remux {
								label, color = a.tr("Re-encode"), style.Palette.Warning
							} else if !checking {
								label, color = a.tr("Re-encode"), style.Palette.Warning
							}
							ui.Row().Style(style.Gap(6)).Children(func() {
								ui.Text(label).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(color))
								ui.Text(a.tr("for this source/target")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							})
						}
					})
					ui.PrimaryButton(a.trFn("Convert")).OnClick(func() {
						src := strings.TrimSpace(a.sigs.convSource.Peek())
						a.convSource = src
						if src == "" {
							a.showToast(a.tr("Enter a source path"))
							return
						}
						if !a.requireTools(false, true) {
							return
						}
						mode := models.ConversionReencode
						if a.convKind == models.KindVideo {
							remux, checking, known := a.remuxDecision(src, a.convFormat)
							if checking || !known {
								a.showToast(a.tr("Still checking source compatibility"))
								return
							}
							if remux {
								mode = models.ConversionRemux
							}
						}
						settings := a.settingsDraftSnapshot()
						req := models.ConversionRequest{Source: src, TargetFormat: a.convFormat, Kind: a.convKind, Mode: mode, AudioBitrateKbps: a.convAudioBitrateKbps, KeepOriginal: settings.KeepOriginals}
						go func() {
							_, err := a.conv.EnqueueContext(context.Background(), req)
							a.updateOnMain(func() {
								if err != nil {
									a.showToast(a.tr("Could not queue conversion: ") + err.Error())
									return
								}
								a.showToast(a.tr("Queued conversion: ") + filepath.Base(req.Source))
							})
						}()
					})
				})
				ui.Column().Style(style.Grow(5), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(14), style.Radius(14), style.Gap(8)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
					ui.Text(a.trFn("Conversion queue")).Style(style.FontSize(14), style.FontWeight(style.Bold))
					sortedJobs := func() []models.ConversionJobSnapshot {
						jobs := append([]models.ConversionJobSnapshot(nil), a.sigs.convJobs.Get()...)
						sort.Slice(jobs, func(i, j int) bool { return jobs[i].CreatedAt.After(jobs[j].CreatedAt) })
						return jobs
					}
					ui.Show(func() bool { return len(a.sigs.convJobs.Get()) == 0 }, func() {
						emptyState(appui.IconConverter, a.tr("No conversion jobs"), a.tr("Converted files will appear here."))
					}, func() {
						ui.List(sortedJobs, func(j models.ConversionJobSnapshot) string { return j.ID }, func(j models.ConversionJobSnapshot, r ui.ListRow) {
							ui.Column().Style(style.Width(style.Fill), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(9), style.Radius(10), style.Gap(4)).Children(func() {
								ui.Row().Style(style.Width(style.Fill)).Children(func() {
									ui.Text(filepath.Base(j.Request.Source)).Style(style.FontSize(12), style.FontWeight(style.Bold), style.Grow(1))
									statusPill(conversionDownloadState(j.State))
								})
								if j.State == models.ConvRunning {
									ui.ProgressBar(j.Percent / 100)
								}
								if j.State == models.ConvError {
									ui.Text(j.Error).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
								}
								if j.State == models.ConvCompleted {
									ui.Text(filepath.Base(j.OutputPath)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									path := j.OutputPath
									ui.Button("Show in folder").Key("conv-show-" + j.ID).OnClick(func() {
										go mygo.Shell.ShowItemInFolder(path)
									})
								}
								if !j.State.IsTerminal() {
									ui.Button("Cancel").Key("cc-" + j.ID).OnClick(func() {
										a.conv.Cancel(j.ID)
									})
								}
							})
						}).Style(style.Grow(1), style.Gap(6))
					})
				})
			})
		})
	})
}

func (a *App) remuxDecision(source, target string) (result, checking, known bool) {
	source = strings.TrimSpace(source)
	target = strings.TrimSpace(target)
	if source == "" || target == "" || a.ffmpeg == nil {
		return false, false, false
	}
	a.remuxMu.Lock()
	if a.remuxSource == source && a.remuxTarget == target {
		result, checking, known = a.remuxResult, a.remuxChecking, a.remuxKnown
		a.remuxMu.Unlock()
		return result, checking, known
	}
	a.remuxSource = source
	a.remuxTarget = target
	a.remuxChecking = true
	a.remuxKnown = false
	a.remuxMu.Unlock()

	go func() {
		result := a.ffmpeg.CanRemux(source, target)
		a.updateOnMain(func() {
			a.remuxMu.Lock()
			if a.remuxSource == source && a.remuxTarget == target {
				a.remuxResult = result
				a.remuxChecking = false
				a.remuxKnown = true
			}
			a.remuxMu.Unlock()
			a.invalidate()
		})
	}()
	return false, true, false
}

func (a *App) historyPage() {
	a.ensureSignals()
	if a.history == nil {
		ui.Text(a.trFn("History unavailable")).Style(style.TextColor(style.Palette.Danger))
		return
	}
	loadHistory := func(syncSigs bool) string {
		entries, err := a.history.List(200)
		if err != nil {
			return err.Error()
		}
		a.historyEntries = entries
		a.historyLoaded = true
		if syncSigs {
			a.sigs.historyEntries.Set(slices.Clone(entries))
			a.sigs.historyLoaded.Set(true)
		} else {
			cloned := slices.Clone(entries)
			a.updateOnMain(func() {
				a.sigs.historyEntries.Set(cloned)
				a.sigs.historyLoaded.Set(true)
			})
		}
		return ""
	}
	initialErr := ""
	if !a.historyLoaded {
		initialErr = loadHistory(false)
	}
	historyErr := ui.NewSignal(initialErr)

	ui.Show(func() bool { return historyErr.Get() != "" }, func() {
		ui.Text(historyErr).Style(style.TextColor(style.Palette.Danger))
	}, func() {
		filteredEntries := func() []services.HistoryEntry {
			entries := a.sigs.historyEntries.Get()
			filter := a.sigs.historyFilter.Get()
			query := strings.ToLower(strings.TrimSpace(a.sigs.historyQuery.Get()))
			filtered := make([]services.HistoryEntry, 0, len(entries))
			for _, entry := range entries {
				if filter == "video" && strings.EqualFold(entry.Mode, string(models.ModeAudioOnly)) {
					continue
				}
				if filter == "audio" && !strings.EqualFold(entry.Mode, string(models.ModeAudioOnly)) {
					continue
				}
				if filter == "error" && !strings.EqualFold(entry.State, string(models.StateError)) {
					continue
				}
				if query != "" && !strings.Contains(strings.ToLower(entry.Title+" "+entry.URL), query) {
					continue
				}
				filtered = append(filtered, entry)
			}
			return filtered
		}

		ui.Column().Style(style.Grow(1), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(func() string {
					_ = a.sigs.lang.Get()
					return a.tr("history.count", map[string]any{"n": len(a.sigs.historyEntries.Get())})
				}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Spacer().Style(style.Grow(1))
				ui.Button(a.trFn("Refresh")).OnClick(func() {
					if msg := loadHistory(true); msg != "" {
						historyErr.Set(msg)
					} else {
						historyErr.Set("")
					}
				})
				ui.Button(a.trFn("Clear all")).OnClick(func() {
					if err := a.history.Clear(); err != nil {
						a.showToast(a.tr("Could not clear history: ") + err.Error())
					} else {
						a.historyEntries = nil
						a.historyLoaded = true
						a.sigs.historyEntries.Set(nil)
					}
				})
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.TextInput(a.sigs.historyQuery).Placeholder(a.trFn("Search title or URL…")).Style(style.Grow(1))
				ui.Dynamic(func() {
					curFilter := a.sigs.historyFilter.Get()
					for _, filter := range []string{"all", "video", "audio", "error"} {
						filter := filter
						label := strings.Title(filter)
						a.toggleBtn("history-"+filter, label, curFilter == filter || (curFilter == "" && filter == "all"), func() {
							a.historyFilter = filter
							a.sigs.historyFilter.Set(filter)
						})
					}
				})
			})
			ui.Show(func() bool { return len(a.sigs.historyEntries.Get()) == 0 }, func() {
				emptyStateAction(appui.IconHistory, a.tr("history.empty.title"), a.tr("history.empty.detail"), a.tr("history.empty.action"), func() {
					a.page = PageDashboard
					a.sigs.page.Set(PageDashboard)
				})
			}, func() {
				ui.Show(func() bool { return len(filteredEntries()) == 0 }, func() {
					emptyState(appui.IconHistory, a.tr("No matches"), a.tr("Try another search or filter."))
				}, func() {
					ui.List(filteredEntries, func(e services.HistoryEntry) string { return e.ID }, func(e services.HistoryEntry, r ui.ListRow) {
						ui.Row().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Padding(10, 12), style.Radius(12), style.Gap(10), style.Align(style.Center)).Material(glass.Glass{Clarity: 0.2}).Children(func() {
							ui.Box().Style(style.Width(40), style.Height(40), style.Background(style.Palette.SurfaceHover), style.Radius(10), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								if e.Mode == string(models.ModeAudioOnly) {
									ui.Icon(appui.IconMusic).Style(style.FontSize(19), style.TextColor(style.Palette.Accent))
								} else {
									ui.Icon(appui.IconVideo).Style(style.FontSize(19), style.TextColor(style.Palette.Accent))
								}
							})
							ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
								ui.Row().Style(style.Width(style.Fill)).Children(func() {
									ui.Text(e.Title).Style(style.FontSize(13), style.FontWeight(style.Bold), style.Grow(1))
									statusPill(historyDownloadState(e.State))
								})
								ui.Text(e.URL).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxWidth(700))
								if e.OutputPath != "" {
									ui.Text(filepath.Base(e.OutputPath)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
								}
								if e.Error != "" {
									ui.Text(e.Error).Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.MaxWidth(700))
								}
							})
							if e.OutputPath != "" {
								path := e.OutputPath
								ui.Row().Key("hist-show-"+e.ID).
									Style(style.Width(32), style.Height(32), style.Background(style.Transparent), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
									OnClick(func() {
										go mygo.Shell.ShowItemInFolder(path)
									}).
									Children(func() {
										ui.Icon(appui.IconFolder).Style(style.FontSize(16), style.TextColor(style.Palette.TextMuted))
									})
							}
							if e.URL != "" {
								ui.Row().Key("hist-redo-"+e.ID).
									Style(style.Width(32), style.Height(32), style.Background(style.Transparent), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
									OnClick(func() {
										if !a.requireTools(true, false) {
											return
										}
										settings := a.settingsDraftSnapshot()
										req := historyDownloadRequest(e, settings.DownloadDir)
										a.page = PageDownloads
										a.sigs.page.Set(PageDownloads)
										a.showToast(a.tr("Queueing: ") + e.Title)
										if e.SourcePageURL != "" {
											go a.requeueHistorySource(e, req)
										} else {
											go func() {
												if err := restoreHistoryVideoQuality(&req, e, a.ffmpeg); err != nil {
													log.Printf("history: could not restore previous video quality for %q: %v", e.OutputPath, err)
													a.updateOnMain(func() {
														a.showToast(a.tr("Cannot restore previous quality: ") + err.Error())
													})
													return
												}
												_, err := a.manager.EnqueueContext(context.Background(), req)
												a.updateOnMain(func() {
													if err != nil {
														a.showToast(a.tr("Could not queue download: ") + err.Error())
														return
													}
													a.showToast(a.tr("Queued: ") + req.Title)
												})
											}()
										}
									}).
									Children(func() {
										ui.Icon(appui.IconDownload).Style(style.FontSize(16), style.TextColor(style.Palette.TextMuted))
									})
							}
							ui.Row().Key("hist-delete-"+e.ID).
								Style(style.Width(32), style.Height(32), style.Background(style.Transparent), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
								OnClick(func() {
									if err := a.history.Delete(e.ID); err != nil {
										a.showToast(a.tr("Could not delete history entry: ") + err.Error())
									} else {
										loadHistory(true)
									}
								}).
								Children(func() {
									ui.Icon(appui.IconDelete).Style(style.FontSize(16), style.TextColor(style.Palette.Danger))
								})
						})
					}).Style(style.Grow(1), style.Gap(8))
				})
			})
		})
	})
}

// requeueHistorySource re-resolves an extracted stream before retrying it,
// because the direct m3u8 URL stored at download time carries an auth key
// that expires.
func (a *App) requeueHistorySource(entry services.HistoryEntry, req models.DownloadRequest) {
	// The click handler already checked the tools on the UI thread; this
	// function runs in a worker and must not read UI state or change pages.
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	res, err := services.ExtractSiteMedia(ctx, entry.SourcePageURL)
	if err != nil {
		a.updateOnMain(func() {
			a.extractInput = entry.SourcePageURL
			a.extractOpen = true
			a.page = PageDashboard
			a.showToast(a.tr("history.requeueExpired"))
			a.invalidate()
		})
		return
	}
	mediaURL := ""
	if title := strings.TrimSpace(entry.Title); title != "" {
		for _, video := range res.Videos {
			if strings.EqualFold(strings.TrimSpace(video.Title), title) {
				mediaURL = video.MediaURL
				break
			}
		}
	}
	if mediaURL == "" && entry.SourceIndex >= 0 && entry.SourceIndex < len(res.Videos) {
		mediaURL = res.Videos[entry.SourceIndex].MediaURL
	}
	if mediaURL == "" && len(res.Videos) == 1 {
		mediaURL = res.Videos[0].MediaURL
	}
	if mediaURL == "" {
		a.updateOnMain(func() {
			a.extractInput = entry.SourcePageURL
			a.extractOpen = true
			a.page = PageDashboard
			a.showToast(a.tr("history.requeueExpired"))
			a.invalidate()
		})
		return
	}
	req.URL = mediaURL
	if err := restoreHistoryVideoQuality(&req, entry, a.ffmpeg); err != nil {
		log.Printf("history: could not restore previous video quality for %q: %v", entry.OutputPath, err)
	}
	_, err = a.manager.EnqueueContext(context.Background(), req)
	a.updateOnMain(func() {
		if err != nil {
			a.showToast(a.tr("Could not queue download: ") + err.Error())
			return
		}
		a.showToast(a.tr("Queued: ") + req.Title)
	})
}

func (a *App) exportSettings(settings config.AppSettings) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.window(), Title: "Export settings", DefaultPath: "video_downloader_settings.json", Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}})
	if err != nil || path == "" {
		return
	}
	data, err := json.MarshalIndent(exportableSettings(settings), "", "  ")
	if err != nil {
		a.updateOnMain(func() { a.showToast(a.tr("Could not export settings: ") + err.Error()) })
		return
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		a.updateOnMain(func() { a.showToast(a.tr("Could not export settings: ") + err.Error()) })
		return
	}
	a.updateOnMain(func() { a.showToast(a.tr("Settings exported")) })
}

// exportableSettings removes local credentials before writing a settings file.
func exportableSettings(settings config.AppSettings) config.AppSettings {
	settings.ARYPlusAPIKey = ""
	return settings
}

// importedSettings preserves the locally stored ARY Plus key when an imported
// file does not carry one; exported files intentionally omit it.
func importedSettings(imported, existing config.AppSettings) config.AppSettings {
	if strings.TrimSpace(imported.ARYPlusAPIKey) == "" {
		imported.ARYPlusAPIKey = existing.ARYPlusAPIKey
	}
	return imported
}

func (a *App) importSettings() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.window(), Title: "Import settings", Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}})
	if err != nil || len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		a.updateOnMain(func() { a.showToast(a.tr("Could not read settings: ") + err.Error()) })
		return
	}
	var settings config.AppSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		a.updateOnMain(func() { a.showToast(a.tr("Invalid settings file")) })
		return
	}
	// Exported settings never contain the ARY Plus key. Keep the user's local
	// key when importing a file that omits it.
	settings = importedSettings(settings, a.settingsSnapshot())
	var headerLines []string
	for key, value := range settings.CustomHeaders {
		headerLines = append(headerLines, key+": "+value)
	}
	sort.Strings(headerLines)
	validated, err := validateSettingsDraft(refinedSettingsDraft{
		settings:       settings,
		maxConcurrent:  strconv.Itoa(settings.MaxConcurrent),
		concurrentFrag: strconv.Itoa(settings.ConcurrentFragments),
		rateLimit:      strconv.Itoa(settings.RateLimitKbps),
		headers:        strings.Join(headerLines, "\n"),
		subtitleLangs:  strings.Join(settings.SubtitleLangs, ", "),
	})
	if err != nil {
		a.updateOnMain(func() { a.showToast(a.tr("Invalid settings: ") + err.Error()) })
		return
	}
	a.updateOnMain(func() {
		if validated.CustomHeaders == nil {
			validated.CustomHeaders = map[string]string{}
		}
		if a.applySettings(validated) {
			a.refreshToolChecks()
		}
		a.settingsHeaders = ""
		for key, value := range validated.CustomHeaders {
			a.settingsHeaders += key + ": " + value + "\n"
		}
		a.settingsSubtitleLangs = strings.Join(validated.SubtitleLangs, ", ")
		a.settingsRateLimit = strconv.Itoa(validated.RateLimitKbps)
		if err := a.settingsRepo.Save(validated); err != nil {
			a.showToast(a.tr("Could not save imported settings: ") + err.Error())
			return
		}
		if a.manager != nil {
			a.manager.SetMaxWorkers(validated.MaxConcurrent)
		}
		a.invalidate()
		a.showToast(a.tr("Settings imported"))
	})
}

func (a *App) pickConvertFile() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.window(),
		Title:  a.tr("Choose media file"),
		Filters: []mygo.FileFilter{
			{Name: "Media", Extensions: []string{"mp4", "mkv", "webm", "avi", "mov", "flv", "ts", "m4v", "m4a", "mp3", "flac", "wav", "opus", "aac", "ogg", "wma"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		mygo.Dialog.Error("Open failed", err.Error())
		return
	}
	if len(paths) == 0 {
		return // canceled
	}
	a.updateOnMain(func() {
		a.convSource = paths[0]
		a.invalidate()
	})
}

func (a *App) pickDownloadDir() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    a.window(),
		Title:     a.tr("Choose download folder"),
		Directory: true,
	})
	if err != nil {
		mygo.Dialog.Error("Open failed", err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	a.updateOnMain(func() {
		a.ensureSettingsDraft()
		a.settingsDraft.DownloadDir = paths[0]
		a.publishSettingsDraft()
		a.invalidate()
	})
}

func formatDuration(sec float64) string {
	s := int(sec)
	h := s / 3600
	m := (s % 3600) / 60
	s = s % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatSpeed(bps float64) string {
	switch {
	case bps < 1024:
		return fmt.Sprintf("%.0f B/s", bps)
	case bps < 1024*1024:
		return fmt.Sprintf("%.1f KB/s", bps/1024)
	default:
		return fmt.Sprintf("%.1f MB/s", bps/(1024*1024))
	}
}

func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	}
}

func shortCodec(c string) string {
	c = strings.ToLower(c)
	for _, p := range []string{"avc1", "h264", "hev1", "hvc1", "vp09", "vp9", "av01", "av1", "mp4a", "opus"} {
		if strings.Contains(c, p) {
			return p
		}
	}
	if len(c) > 12 {
		return c[:12]
	}
	return c
}

func boolPtr(value bool) *bool {
	return &value
}

// checkboxState returns a stable pointer for ui.Checkbox. The checkbox mutates
// the pointed-to value after the click event, so using a local bool here would
// lose the selection before the next render.
func checkboxState(states map[string]*bool, key string) *bool {
	if state, ok := states[key]; ok && state != nil {
		return state
	}
	state := boolPtr(false)
	states[key] = state
	return state
}

// languageNames is presentation-only. Subtitle selections continue to use
// the original yt-dlp language code as their map key and request value.
var languageNames = map[string]string{
	"af": "Afrikaans", "am": "Amharic", "ar": "Arabic", "az": "Azerbaijani",
	"be": "Belarusian", "bg": "Bulgarian", "bn": "Bengali", "bs": "Bosnian",
	"ca": "Catalan", "cs": "Czech", "cy": "Welsh", "da": "Danish",
	"de": "German", "el": "Greek", "en": "English", "eo": "Esperanto",
	"es": "Spanish", "et": "Estonian", "eu": "Basque", "fa": "Persian",
	"fi": "Finnish", "fil": "Filipino", "fr": "French", "ga": "Irish",
	"gl": "Galician", "gu": "Gujarati", "he": "Hebrew", "hi": "Hindi",
	"hr": "Croatian", "hu": "Hungarian", "hy": "Armenian", "id": "Indonesian",
	"is": "Icelandic", "it": "Italian", "ja": "Japanese", "jv": "Javanese",
	"ka": "Georgian", "kk": "Kazakh", "km": "Khmer", "kn": "Kannada",
	"ko": "Korean", "ky": "Kyrgyz", "lo": "Lao", "lt": "Lithuanian",
	"lv": "Latvian", "mk": "Macedonian", "ml": "Malayalam", "mn": "Mongolian",
	"mr": "Marathi", "ms": "Malay", "my": "Burmese", "nb": "Norwegian Bokmål",
	"ne": "Nepali", "nl": "Dutch", "nn": "Norwegian Nynorsk", "no": "Norwegian",
	"pa": "Punjabi", "pl": "Polish", "ps": "Pashto", "pt": "Portuguese",
	"ro": "Romanian", "ru": "Russian", "si": "Sinhala", "sk": "Slovak",
	"sl": "Slovenian", "sq": "Albanian", "sr": "Serbian", "sv": "Swedish",
	"sw": "Swahili", "ta": "Tamil", "te": "Telugu", "tg": "Tajik",
	"th": "Thai", "tk": "Turkmen", "tl": "Tagalog", "tr": "Turkish",
	"uk": "Ukrainian", "ur": "Urdu", "uz": "Uzbek", "vi": "Vietnamese",
	"zh": "Chinese", "zu": "Zulu",
	// yt-dlp and older metadata sometimes use these legacy ISO 639 aliases.
	"in": "Indonesian", "iw": "Hebrew", "jw": "Javanese",
	// Common 3-letter ISO 639-2/3 codes used by yt-dlp and media extractors.
	"ara": "Arabic", "ben": "Bengali", "ces": "Czech", "chi": "Chinese",
	"cze": "Czech", "dan": "Danish", "deu": "German", "dut": "Dutch",
	"ell": "Greek", "eng": "English", "fas": "Persian", "fin": "Finnish",
	"fra": "French", "fre": "French", "ger": "German", "gre": "Greek",
	"heb": "Hebrew", "hin": "Hindi", "ind": "Indonesian", "ita": "Italian",
	"jpn": "Japanese", "kor": "Korean", "nld": "Dutch", "nor": "Norwegian",
	"per": "Persian", "pol": "Polish", "por": "Portuguese", "ron": "Romanian",
	"rum": "Romanian", "rus": "Russian", "spa": "Spanish", "swe": "Swedish",
	"tha": "Thai", "tur": "Turkish", "ukr": "Ukrainian", "urd": "Urdu",
	"vie": "Vietnamese", "zho": "Chinese",
}

func languageDisplayName(language string) string {
	if language == "" {
		return ""
	}
	parts := strings.FieldsFunc(language, func(r rune) bool {
		return r == '-' || r == '_'
	})
	if len(parts) == 0 {
		return ""
	}
	base := strings.ToLower(parts[0])
	if base == "und" || base == "unknown" || base == "none" {
		return ""
	}
	if name, ok := languageNames[base]; ok {
		return name
	}
	return ""
}

func subtitleModeFromSettings(settings config.AppSettings) string {
	if len(settings.SubtitleLangs) == 0 {
		return subtitleModeNone
	}
	for _, lang := range settings.SubtitleLangs {
		if lang == "all" {
			return subtitleModeAll
		}
	}
	return subtitleModeCustom
}

func subtitleLanguages(m *models.MediaInfo) []string {
	if m == nil {
		return nil
	}
	// Return codes, not display labels: the codes are used unchanged when the
	// download request is converted to --sub-langs. Only creator-provided
	// subtitles are eligible; automatic captions are intentionally excluded.
	seen := make(map[string]bool, len(m.Subtitles))
	addAvailable := func(source map[string][]models.SubtitleTrack) {
		for lang, tracks := range source {
			lang = strings.TrimSpace(lang)
			cleanLower := strings.ToLower(lang)
			if lang == "" || cleanLower == "und" || cleanLower == "unknown" || cleanLower == "none" || strings.EqualFold(lang, "live_chat") || len(tracks) == 0 {
				continue
			}
			displayName := languageDisplayName(lang)
			if displayName == "" || displayName == "Unknown language" {
				continue
			}
			seen[lang] = true
		}
	}
	addAvailable(m.Subtitles)
	langs := make([]string, 0, len(seen))
	for lang := range seen {
		langs = append(langs, lang)
	}
	return sortSelectedSubtitleLangs(langs)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
