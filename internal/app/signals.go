package app

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/models"
	"github.com/fazi-gondal/video-downloader-mygo/internal/services"
	"github.com/fazi-gondal/video-downloader-mygo/internal/tools"
)

// appSignals holds the MyGo 1.0 reactive signals mirroring App's UI state.
// Keeping plain fields on App alongside these signals preserves existing logic
// and unit-test struct literals (&App{...}), while ensureSignals/syncSignals
// drives retained UI updates.
type appSignals struct {
	ready bool

	page        *ui.Signal[string]
	sidebarOpen [2]*ui.Signal[bool]
	toastMsg    *ui.Signal[string]
	toastUntil  *ui.Signal[int64] // UnixNano, 0 when hidden
	lang        *ui.Signal[string]
	themeMode   *ui.Signal[string]

	urlInput           *ui.Signal[string]
	analyzing          *ui.Signal[bool]
	analyzeError       *ui.Signal[string]
	analyzeUnsupported *ui.Signal[bool]
	currentMedia       *ui.Signal[*models.MediaInfo]
	currentPlaylist    *ui.Signal[*models.PlaylistInfo]
	playlistSelVer     *ui.Signal[uint64]

	extractOpen     *ui.Signal[bool]
	extractInput    *ui.Signal[string]
	extractBusy     *ui.Signal[bool]
	extractError    *ui.Signal[string]
	extractResult   *ui.Signal[*services.SiteExtractResult]
	extractItems    *ui.Signal[[]extractItem]
	extractSelVer   *ui.Signal[uint64]

	toolChecks            *ui.Signal[[]tools.Check]
	setupDismissed        *ui.Signal[bool]
	toolInstallRunning    *ui.Signal[bool]
	toolInstallStage      *ui.Signal[services.ToolInstallStage]
	toolInstallName       *ui.Signal[string]
	toolInstallDownloaded *ui.Signal[int64]
	toolInstallTotal      *ui.Signal[int64]
	toolInstallErr        *ui.Signal[string]
	toolInstallSucceeded  *ui.Signal[bool]
	appliedYtDlpPath      *ui.Signal[string]
	appliedFFmpegPath     *ui.Signal[string]

	mode                *ui.Signal[models.DownloadMode]
	maxHeight           *ui.Signal[int]
	container           *ui.Signal[string]
	audioFormat         *ui.Signal[string]
	audioTracksMode     *ui.Signal[string]
	subtitleMode        *ui.Signal[string]
	selectedVideoFormat *ui.Signal[string]
	selectedAudioFormat *ui.Signal[string]
	selectedVideoLabel  *ui.Signal[string]
	selectedAudioLabel  *ui.Signal[string]
	formatsOpen         *ui.Signal[bool]
	formatsLoading      *ui.Signal[bool]
	videoFmtLabels      *ui.Signal[[]string]
	audioFmtLabels      *ui.Signal[[]string]
	configSelVer        *ui.Signal[uint64]

	tasks                *ui.Signal[[]models.DownloadTaskSnapshot]
	playlistQueued       *ui.Signal[int]
	playlistDone         *ui.Signal[int]
	playlistFailed       *ui.Signal[int]
	playlistActive       *ui.Signal[bool]
	convSource           *ui.Signal[string]
	convFormat           *ui.Signal[string]
	convKind             *ui.Signal[models.MediaKind]
	convAudioBitrateKbps *ui.Signal[int]
	convJobs             *ui.Signal[[]models.ConversionJobSnapshot]
	remuxVer             *ui.Signal[uint64]
	historyEntries       *ui.Signal[[]services.HistoryEntry]
	historyLoaded        *ui.Signal[bool]
	historyQuery         *ui.Signal[string]
	historyFilter        *ui.Signal[string]
	thumbVer             *ui.Signal[uint64]

	// Settings draft signals (synced to/from a.settingsDraft)
	draftDownloadDir         *ui.Signal[string]
	draftProxy               *ui.Signal[string]
	draftCookiesBrowser      *ui.Signal[string]
	draftKeepOriginals       *ui.Signal[bool]
	draftWriteSubtitles      *ui.Signal[bool]
	draftMultiAudio          *ui.Signal[bool]
	draftEmbedThumbnail      *ui.Signal[bool]
	draftEmbedMetadata       *ui.Signal[bool]
	draftPreferVP9Video      *ui.Signal[bool]
	draftThemeMode           *ui.Signal[string]
	draftLanguage            *ui.Signal[string]
	draftYtDlpPath           *ui.Signal[string]
	draftFFmpegPath          *ui.Signal[string]
	draftYtDlpManifestURL    *ui.Signal[string]
	draftARYPlusAPIKey       *ui.Signal[string]
	maxConcurrentSlider      *ui.Signal[float64]
	concurrentFragmentsSlider *ui.Signal[float64]
	settingsHeaders          *ui.Signal[string]
	settingsSubtitleLangs    *ui.Signal[string]
	settingsRateLimit        *ui.Signal[string]

	autoCheckUpdates    *ui.Signal[bool]
	autoDownloadUpdates *ui.Signal[bool]
	availableUpdateVer  *ui.Signal[string]
	updateDialogOpen    *ui.Signal[bool]
	updateStatus        *ui.Signal[updateDialogState]
	updateInfo          *ui.Signal[*mygo.Update]
	updateErr           *ui.Signal[string]
	updateDownloaded    *ui.Signal[int64]
	updateTotal         *ui.Signal[int64]
	closeDialogOpen     *ui.Signal[bool]
	closeDialogBusy     *ui.Signal[bool]
	closeDialogErr      *ui.Signal[string]
	closeDialogCount    *ui.Signal[int]
}

func (a *App) ensureSignals() {
	if a.sigs.ready {
		return
	}
	a.sigs.ready = true

	a.sigs.page = ui.NewSignal(a.page)
	a.sigs.sidebarOpen[0] = ui.NewSignal(a.sidebarOpen[0])
	a.sigs.sidebarOpen[1] = ui.NewSignal(a.sidebarOpen[1])
	a.sigs.toastMsg = ui.NewSignal(a.toastMsg)
	a.sigs.toastUntil = ui.NewSignal(a.toastUntil.UnixNano())
	a.sigs.lang = ui.NewSignal(a.lang)
	a.sigs.themeMode = ui.NewSignal(a.settingsDraft.ThemeMode)

	a.sigs.urlInput = ui.NewSignal(a.urlInput)
	a.sigs.analyzing = ui.NewSignal(a.analyzing)
	a.sigs.analyzeError = ui.NewSignal(a.analyzeError)
	a.sigs.analyzeUnsupported = ui.NewSignal(a.analyzeUnsupported)
	a.sigs.currentMedia = ui.NewSignal(a.currentMedia)
	a.sigs.currentPlaylist = ui.NewSignal(a.currentPlaylist)
	a.sigs.playlistSelVer = ui.NewSignal[uint64](0)

	a.sigs.extractOpen = ui.NewSignal(a.extractOpen)
	a.sigs.extractInput = ui.NewSignal(a.extractInput)
	a.sigs.extractBusy = ui.NewSignal(a.extractBusy)
	a.sigs.extractError = ui.NewSignal(a.extractError)
	a.sigs.extractResult = ui.NewSignal(a.extractResult)
	a.sigs.extractItems = ui.NewSignalFunc(slices.Clone(a.extractItems), slices.Equal)
	a.sigs.extractSelVer = ui.NewSignal[uint64](0)

	a.sigs.toolChecks = ui.NewSignalFunc(slices.Clone(a.toolChecks), slices.Equal)
	a.sigs.setupDismissed = ui.NewSignal(a.setupDismissed)
	a.sigs.toolInstallRunning = ui.NewSignal(a.toolInstallRunning)
	a.sigs.toolInstallStage = ui.NewSignal(a.toolInstallStage)
	a.sigs.toolInstallName = ui.NewSignal(a.toolInstallName)
	a.sigs.toolInstallDownloaded = ui.NewSignal(a.toolInstallDownloaded)
	a.sigs.toolInstallTotal = ui.NewSignal(a.toolInstallTotal)
	a.sigs.toolInstallErr = ui.NewSignal(a.toolInstallErr)
	a.sigs.toolInstallSucceeded = ui.NewSignal(a.toolInstallSucceeded)
	a.sigs.appliedYtDlpPath = ui.NewSignal(a.appliedYtDlpPath)
	a.sigs.appliedFFmpegPath = ui.NewSignal(a.appliedFFmpegPath)

	a.sigs.mode = ui.NewSignal(a.mode)
	a.sigs.maxHeight = ui.NewSignal(a.maxHeight)
	a.sigs.container = ui.NewSignal(a.container)
	a.sigs.audioFormat = ui.NewSignal(a.audioFormat)
	a.sigs.audioTracksMode = ui.NewSignal(a.audioTracksMode)
	a.sigs.subtitleMode = ui.NewSignal(a.subtitleMode)
	a.sigs.selectedVideoFormat = ui.NewSignal(a.selectedVideoFormat)
	a.sigs.selectedAudioFormat = ui.NewSignal(a.selectedAudioFormat)
	a.sigs.selectedVideoLabel = ui.NewSignal(a.selectedVideoLabel)
	a.sigs.selectedAudioLabel = ui.NewSignal(a.selectedAudioLabel)
	a.sigs.formatsOpen = ui.NewSignal(a.formatsOpen)
	a.sigs.formatsLoading = ui.NewSignal(a.formatsLoading)
	a.sigs.videoFmtLabels = ui.NewSignalFunc(slices.Clone(a.videoFmtLabels), slices.Equal)
	a.sigs.audioFmtLabels = ui.NewSignalFunc(slices.Clone(a.audioFmtLabels), slices.Equal)
	a.sigs.configSelVer = ui.NewSignal[uint64](0)

	a.tasksMu.Lock()
	tasksCopy := slices.Clone(a.tasks)
	a.tasksMu.Unlock()
	a.sigs.tasks = ui.NewSignalFunc(tasksCopy, func(x, y []models.DownloadTaskSnapshot) bool {
		return reflect.DeepEqual(x, y)
	})
	a.sigs.playlistQueued = ui.NewSignal(a.playlistQueued)
	a.sigs.playlistDone = ui.NewSignal(a.playlistDone)
	a.sigs.playlistFailed = ui.NewSignal(a.playlistFailed)
	a.sigs.playlistActive = ui.NewSignal(a.playlistActive)

	a.sigs.convSource = ui.NewSignal(a.convSource)
	a.sigs.convFormat = ui.NewSignal(a.convFormat)
	a.sigs.convKind = ui.NewSignal(a.convKind)
	a.sigs.convAudioBitrateKbps = ui.NewSignal(a.convAudioBitrateKbps)
	a.convJobsMu.Lock()
	convCopy := slices.Clone(a.convJobs)
	a.convJobsMu.Unlock()
	a.sigs.convJobs = ui.NewSignalFunc(convCopy, func(x, y []models.ConversionJobSnapshot) bool {
		return reflect.DeepEqual(x, y)
	})
	a.sigs.remuxVer = ui.NewSignal[uint64](0)

	a.sigs.historyEntries = ui.NewSignalFunc(slices.Clone(a.historyEntries), func(x, y []services.HistoryEntry) bool {
		return reflect.DeepEqual(x, y)
	})
	a.sigs.historyLoaded = ui.NewSignal(a.historyLoaded)
	a.sigs.historyQuery = ui.NewSignal(a.historyQuery)
	a.sigs.historyFilter = ui.NewSignal(a.historyFilter)
	a.sigs.thumbVer = ui.NewSignal[uint64](0)

	a.sigs.draftDownloadDir = ui.NewSignal(a.settingsDraft.DownloadDir)
	a.sigs.draftProxy = ui.NewSignal(a.settingsDraft.Proxy)
	a.sigs.draftCookiesBrowser = ui.NewSignal(a.settingsDraft.CookiesBrowser)
	a.sigs.draftKeepOriginals = ui.NewSignal(a.settingsDraft.KeepOriginals)
	a.sigs.draftWriteSubtitles = ui.NewSignal(a.settingsDraft.WriteSubtitles)
	a.sigs.draftMultiAudio = ui.NewSignal(a.settingsDraft.MultiAudio)
	a.sigs.draftEmbedThumbnail = ui.NewSignal(a.settingsDraft.EmbedThumbnail)
	a.sigs.draftEmbedMetadata = ui.NewSignal(a.settingsDraft.EmbedMetadata)
	a.sigs.draftPreferVP9Video = ui.NewSignal(a.settingsDraft.PreferVP9Video)
	a.sigs.draftThemeMode = ui.NewSignal(a.settingsDraft.ThemeMode)
	a.sigs.draftLanguage = ui.NewSignal(a.settingsDraft.Language)
	a.sigs.draftYtDlpPath = ui.NewSignal(a.settingsDraft.YtDlpPath)
	a.sigs.draftFFmpegPath = ui.NewSignal(a.settingsDraft.FFmpegPath)
	a.sigs.draftYtDlpManifestURL = ui.NewSignal(a.settingsDraft.YtDlpManifestURL)
	a.sigs.draftARYPlusAPIKey = ui.NewSignal(a.settingsDraft.ARYPlusAPIKey)
	a.sigs.maxConcurrentSlider = ui.NewSignal(a.maxConcurrentSlider)
	a.sigs.concurrentFragmentsSlider = ui.NewSignal(a.concurrentFragmentsSlider)
	a.sigs.settingsHeaders = ui.NewSignal(a.settingsHeaders)
	a.sigs.settingsSubtitleLangs = ui.NewSignal(a.settingsSubtitleLangs)
	a.sigs.settingsRateLimit = ui.NewSignal(a.settingsRateLimit)

	a.sigs.autoCheckUpdates = ui.NewSignal(a.autoCheckUpdates)
	a.sigs.autoDownloadUpdates = ui.NewSignal(a.autoDownloadUpdates)
	a.sigs.availableUpdateVer = ui.NewSignal(a.availableUpdateVer)
	a.sigs.updateDialogOpen = ui.NewSignal(a.updateDialogOpen)
	a.sigs.updateStatus = ui.NewSignal(a.updateStatus)
	a.sigs.updateInfo = ui.NewSignal(a.updateInfo)
	a.sigs.updateErr = ui.NewSignal(a.updateErr)
	a.sigs.updateDownloaded = ui.NewSignal(a.updateDownloaded)
	a.sigs.updateTotal = ui.NewSignal(a.updateTotal)
	a.sigs.closeDialogOpen = ui.NewSignal(a.closeDialogOpen)
	a.sigs.closeDialogBusy = ui.NewSignal(a.closeDialogBusy)
	a.sigs.closeDialogErr = ui.NewSignal(a.closeDialogErr)
	a.sigs.closeDialogCount = ui.NewSignal(a.closeDialogCount)
}

// syncSignals pushes App's plain-field state into reactive signals.
// Must be called on the main thread (from handlers or updateOnMain), never inside a view/effect body.
func (a *App) syncSignals() {
	if !a.sigs.ready {
		return
	}
	a.sigs.page.Set(a.page)
	a.sigs.sidebarOpen[0].Set(a.sidebarOpen[0])
	a.sigs.sidebarOpen[1].Set(a.sidebarOpen[1])
	a.sigs.toastMsg.Set(a.toastMsg)
	if a.toastUntil.IsZero() {
		a.sigs.toastUntil.Set(0)
	} else {
		a.sigs.toastUntil.Set(a.toastUntil.UnixNano())
	}
	a.sigs.lang.Set(a.lang)
	a.sigs.themeMode.Set(a.settingsDraft.ThemeMode)

	a.sigs.urlInput.Set(a.urlInput)
	a.sigs.analyzing.Set(a.analyzing)
	a.sigs.analyzeError.Set(a.analyzeError)
	a.sigs.analyzeUnsupported.Set(a.analyzeUnsupported)
	a.sigs.currentMedia.Set(a.currentMedia)
	a.sigs.currentPlaylist.Set(a.currentPlaylist)
	a.sigs.playlistSelVer.Set(a.sigs.playlistSelVer.Peek() + 1)

	a.sigs.extractOpen.Set(a.extractOpen)
	a.sigs.extractInput.Set(a.extractInput)
	a.sigs.extractBusy.Set(a.extractBusy)
	a.sigs.extractError.Set(a.extractError)
	a.sigs.extractResult.Set(a.extractResult)
	a.sigs.extractItems.Set(slices.Clone(a.extractItems))
	a.sigs.extractSelVer.Set(a.sigs.extractSelVer.Peek() + 1)

	a.sigs.toolChecks.Set(slices.Clone(a.toolChecks))
	a.sigs.setupDismissed.Set(a.setupDismissed)
	a.sigs.toolInstallRunning.Set(a.toolInstallRunning)
	a.sigs.toolInstallStage.Set(a.toolInstallStage)
	a.sigs.toolInstallName.Set(a.toolInstallName)
	a.sigs.toolInstallDownloaded.Set(a.toolInstallDownloaded)
	a.sigs.toolInstallTotal.Set(a.toolInstallTotal)
	a.sigs.toolInstallErr.Set(a.toolInstallErr)
	a.sigs.toolInstallSucceeded.Set(a.toolInstallSucceeded)
	a.sigs.appliedYtDlpPath.Set(a.appliedYtDlpPath)
	a.sigs.appliedFFmpegPath.Set(a.appliedFFmpegPath)

	a.sigs.mode.Set(a.mode)
	a.sigs.maxHeight.Set(a.maxHeight)
	a.sigs.container.Set(a.container)
	a.sigs.audioFormat.Set(a.audioFormat)
	a.sigs.audioTracksMode.Set(a.audioTracksMode)
	a.sigs.subtitleMode.Set(a.subtitleMode)
	a.sigs.selectedVideoFormat.Set(a.selectedVideoFormat)
	a.sigs.selectedAudioFormat.Set(a.selectedAudioFormat)
	a.sigs.selectedVideoLabel.Set(a.selectedVideoLabel)
	a.sigs.selectedAudioLabel.Set(a.selectedAudioLabel)
	a.sigs.formatsOpen.Set(a.formatsOpen)
	a.sigs.formatsLoading.Set(a.formatsLoading)
	a.sigs.videoFmtLabels.Set(slices.Clone(a.videoFmtLabels))
	a.sigs.audioFmtLabels.Set(slices.Clone(a.audioFmtLabels))
	a.sigs.configSelVer.Set(a.sigs.configSelVer.Peek() + 1)

	a.tasksMu.Lock()
	tasksCopy := slices.Clone(a.tasks)
	a.tasksMu.Unlock()
	a.sigs.tasks.Set(tasksCopy)
	a.sigs.playlistQueued.Set(a.playlistQueued)
	a.sigs.playlistDone.Set(a.playlistDone)
	a.sigs.playlistFailed.Set(a.playlistFailed)
	a.sigs.playlistActive.Set(a.playlistActive)

	a.sigs.convSource.Set(a.convSource)
	a.sigs.convFormat.Set(a.convFormat)
	a.sigs.convKind.Set(a.convKind)
	a.sigs.convAudioBitrateKbps.Set(a.convAudioBitrateKbps)
	a.convJobsMu.Lock()
	convCopy := slices.Clone(a.convJobs)
	a.convJobsMu.Unlock()
	a.sigs.convJobs.Set(convCopy)
	a.sigs.remuxVer.Set(a.sigs.remuxVer.Peek() + 1)

	a.sigs.historyEntries.Set(slices.Clone(a.historyEntries))
	a.sigs.historyLoaded.Set(a.historyLoaded)
	a.sigs.historyQuery.Set(a.historyQuery)
	a.sigs.historyFilter.Set(a.historyFilter)
	a.sigs.thumbVer.Set(a.sigs.thumbVer.Peek() + 1)

	a.syncSettingsDraftToSignals()
}

func (a *App) syncSettingsDraftToSignals() {
	if !a.sigs.ready {
		return
	}
	a.sigs.draftDownloadDir.Set(a.settingsDraft.DownloadDir)
	a.sigs.draftProxy.Set(a.settingsDraft.Proxy)
	a.sigs.draftCookiesBrowser.Set(a.settingsDraft.CookiesBrowser)
	a.sigs.draftKeepOriginals.Set(a.settingsDraft.KeepOriginals)
	a.sigs.draftWriteSubtitles.Set(a.settingsDraft.WriteSubtitles)
	a.sigs.draftMultiAudio.Set(a.settingsDraft.MultiAudio)
	a.sigs.draftEmbedThumbnail.Set(a.settingsDraft.EmbedThumbnail)
	a.sigs.draftEmbedMetadata.Set(a.settingsDraft.EmbedMetadata)
	a.sigs.draftPreferVP9Video.Set(a.settingsDraft.PreferVP9Video)
	a.sigs.draftThemeMode.Set(a.settingsDraft.ThemeMode)
	a.sigs.draftLanguage.Set(a.settingsDraft.Language)
	a.sigs.draftYtDlpPath.Set(a.settingsDraft.YtDlpPath)
	a.sigs.draftFFmpegPath.Set(a.settingsDraft.FFmpegPath)
	a.sigs.draftYtDlpManifestURL.Set(a.settingsDraft.YtDlpManifestURL)
	a.sigs.draftARYPlusAPIKey.Set(a.settingsDraft.ARYPlusAPIKey)
	a.sigs.maxConcurrentSlider.Set(a.maxConcurrentSlider)
	a.sigs.concurrentFragmentsSlider.Set(a.concurrentFragmentsSlider)
	a.sigs.settingsHeaders.Set(a.settingsHeaders)
	a.sigs.settingsSubtitleLangs.Set(a.settingsSubtitleLangs)
	a.sigs.settingsRateLimit.Set(a.settingsRateLimit)
	a.sigs.autoCheckUpdates.Set(a.autoCheckUpdates)
	a.sigs.autoDownloadUpdates.Set(a.autoDownloadUpdates)
	a.sigs.availableUpdateVer.Set(a.availableUpdateVer)
	a.sigs.updateDialogOpen.Set(a.updateDialogOpen)
	a.sigs.updateStatus.Set(a.updateStatus)
	a.sigs.updateInfo.Set(a.updateInfo)
	a.sigs.updateErr.Set(a.updateErr)
	a.sigs.updateDownloaded.Set(a.updateDownloaded)
	a.sigs.updateTotal.Set(a.updateTotal)
	a.sigs.closeDialogOpen.Set(a.closeDialogOpen)
	a.sigs.closeDialogBusy.Set(a.closeDialogBusy)
	a.sigs.closeDialogErr.Set(a.closeDialogErr)
	a.sigs.closeDialogCount.Set(a.closeDialogCount)
}

func (a *App) syncSignalsToSettingsDraft() {
	if !a.sigs.ready {
		return
	}
	a.settingsDraft.DownloadDir = a.sigs.draftDownloadDir.Peek()
	a.settingsDraft.Proxy = a.sigs.draftProxy.Peek()
	a.settingsDraft.CookiesBrowser = a.sigs.draftCookiesBrowser.Peek()
	a.settingsDraft.KeepOriginals = a.sigs.draftKeepOriginals.Peek()
	a.settingsDraft.WriteSubtitles = a.sigs.draftWriteSubtitles.Peek()
	a.settingsDraft.MultiAudio = a.sigs.draftMultiAudio.Peek()
	a.settingsDraft.EmbedThumbnail = a.sigs.draftEmbedThumbnail.Peek()
	a.settingsDraft.EmbedMetadata = a.sigs.draftEmbedMetadata.Peek()
	a.settingsDraft.PreferVP9Video = a.sigs.draftPreferVP9Video.Peek()
	a.settingsDraft.ThemeMode = a.sigs.draftThemeMode.Peek()
	a.settingsDraft.Language = a.sigs.draftLanguage.Peek()
	a.settingsDraft.YtDlpPath = a.sigs.draftYtDlpPath.Peek()
	a.settingsDraft.FFmpegPath = a.sigs.draftFFmpegPath.Peek()
	a.settingsDraft.YtDlpManifestURL = a.sigs.draftYtDlpManifestURL.Peek()
	a.settingsDraft.ARYPlusAPIKey = a.sigs.draftARYPlusAPIKey.Peek()
	a.maxConcurrentSlider = a.sigs.maxConcurrentSlider.Peek()
	a.concurrentFragmentsSlider = a.sigs.concurrentFragmentsSlider.Peek()
	a.settingsHeaders = a.sigs.settingsHeaders.Peek()
	a.settingsSubtitleLangs = a.sigs.settingsSubtitleLangs.Peek()
	a.settingsRateLimit = a.sigs.settingsRateLimit.Peek()
}

// trFn returns a reactive string getter for use in ui.Text(...) so text updates
// automatically whenever a.sigs.lang changes.
func (a *App) trFn(key string, args ...map[string]any) func() string {
	return func() string {
		if a.sigs.ready {
			_ = a.sigs.lang.Get()
		}
		return a.tr(key, args...)
	}
}
