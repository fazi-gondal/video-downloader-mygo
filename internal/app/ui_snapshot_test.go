package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fazi-gondal/video-downloader-mygo/internal/config"
	"github.com/fazi-gondal/video-downloader-mygo/internal/tools"
	appui "github.com/fazi-gondal/video-downloader-mygo/internal/ui"
)

func saveSnapshot(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	dir := os.Getenv("UI_SNAPSHOT_DIR")
	if dir == "" {
		t.Skip("set UI_SNAPSHOT_DIR to write render snapshots")
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode snapshot: %v", err)
	}
	t.Logf("snapshot: %s", path)
}

func TestTopBarSnapshot(t *testing.T) {
	a := &App{page: PageDashboard, lang: "zh-Hans"}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(appui.NativeTheme(true))
		ui.Column().Style(s.Grow(1)).Children(func() {
			a.topBar()
		})
	}, 900, 80)
	tt.Frame()
	saveSnapshot(t, "topbar.png", tt)
}

func TestSettingsSnapshot(t *testing.T) {
	a := &App{lang: "zh-Hans", settingsDraft: config.DefaultSettings()}
	a.settingsDraft.Language = "zh-Hans"
	a.maxConcurrentSlider = 4
	a.concurrentFragmentsSlider = 1
	a.toolChecks = []tools.Check{
		{
			Name: "yt-dlp", Path: "/opt/homebrew/bin/yt-dlp", Version: "2026.11.23", OK: true,
			BuiltinPath:    "/Applications/Video Downloader.app/Contents/Resources/bin/yt-dlp",
			BuiltinVersion: "2026.08.19", Source: "system",
		},
		{Name: "ffmpeg", Path: "/opt/homebrew/bin/ffmpeg", Version: "7.1.1", OK: true, Source: "system"},
		{Name: "ffprobe", Path: "/opt/homebrew/bin/ffprobe", Version: "7.1.1", OK: true, Source: "system"},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(appui.NativeTheme(true))
		ui.Column().Style(s.Grow(1), s.Padding(16)).Children(func() {
			a.refinedSettingsPage()
		})
	}, 980, 1400)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "settings.png", tt)
}

func TestToolsCardSnapshot(t *testing.T) {
	a := &App{lang: "zh-Hans", settingsDraft: config.DefaultSettings()}
	a.toolChecks = []tools.Check{
		{
			Name: "yt-dlp", Path: "/opt/homebrew/bin/yt-dlp", Version: "2026.11.23", OK: true,
			BuiltinPath:    "/Applications/Video Downloader.app/Contents/Resources/bin/yt-dlp",
			BuiltinVersion: "2026.08.19", Source: "system",
		},
		{Name: "ffmpeg", Path: "/opt/homebrew/bin/ffmpeg", OK: false, Source: "system"},
		{
			Name: "ffprobe", Path: "", OK: false, TimedOut: true,
			OverridePath: "/Users/me/bin/ffprobe", OverrideOK: false,
		},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(appui.NativeTheme(true))
		ui.Column().Style(s.Grow(1), s.Padding(16)).Children(func() {
			settingsCard(appui.IconAbout, a.tr("settings.tools.title"), a.tr("settings.tools.desc"), func() {
				a.toolsCardContent()
			})
		})
	}, 900, 470)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "tools.png", tt)
}

func heroShell(a *App, dark bool) func() {
	return func() {
		c := ui.Current()
		a.ensureSignals()
		c.SetTheme(appui.NativeTheme(dark))
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(212), s.Height(s.Fill))
			ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Padding(16)).Children(func() {
				a.dashboardHero()
			})
		})
	}
}

func TestHeroSnapshot(t *testing.T) {
	a := &App{lang: "zh-Hans"}
	tt := ui.NewTester(heroShell(a, false), 1120, 680)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "hero.png", tt)
}

func TestHeroWithExtractorSnapshot(t *testing.T) {
	a := sampleExtractApp()
	a.lang = "zh-Hans"
	a.extractOpen = true
	tt := ui.NewTester(heroShell(a, false), 1120, 680)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "hero-open.png", tt)
}

func TestHeroNarrowSnapshot(t *testing.T) {
	a := sampleExtractApp()
	a.lang = "zh-Hans"
	a.extractOpen = true
	tt := ui.NewTester(heroShell(a, false), 800, 560)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "hero-narrow.png", tt)
}

func TestHeroDarkSnapshot(t *testing.T) {
	a := &App{lang: "zh-Hans"}
	tt := ui.NewTester(heroShell(a, true), 1120, 680)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "hero-dark.png", tt)
}

func TestSetupCardSnapshot(t *testing.T) {
	a := &App{lang: "zh-Hans", settingsDraft: config.DefaultSettings()}
	a.toolChecks = []tools.Check{
		{
			Name: "yt-dlp", Path: "/Applications/Video Downloader.app/Contents/Resources/bin/yt-dlp",
			Version: "2026.11.23", OK: true, Source: tools.SourceBuiltin,
		},
		{Name: "ffmpeg", OK: false},
		{Name: "ffprobe", OK: false},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(appui.NativeTheme(true))
		ui.Column().Style(s.Grow(1), s.Padding(16)).Children(func() {
			a.setupCard()
		})
	}, 900, 560)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "setup.png", tt)
}

func TestHeroSetupSnapshot(t *testing.T) {
	a := &App{lang: "zh-Hans"}
	a.toolChecks = []tools.Check{
		{Name: "yt-dlp", Path: "/Applications/Video Downloader.app/Contents/Resources/bin/yt-dlp", Version: "2026.11.23", OK: true, Source: tools.SourceBuiltin},
		{Name: "ffmpeg", OK: false},
		{Name: "ffprobe", OK: false},
	}
	tt := ui.NewTester(heroShell(a, false), 1120, 760)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveSnapshot(t, "hero-setup.png", tt)
}

func TestUpdateDialogSnapshot(t *testing.T) {
	a := &App{
		lang:             "en",
		updateDialogOpen: true,
		updateStatus:     updateAvailable,
		updateInfo: &mygo.Update{
			Version: "3.5.0",
			Notes:   "- In-app auto-updates\n- Nocturnal Studio update dialog",
		},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(appui.NativeTheme(true))
		a.updateDialog()
	}, 900, 620)
	tt.Frame()
	saveSnapshot(t, "update-dialog.png", tt)
}

func TestCloseDialogSnapshot(t *testing.T) {
	a := &App{
		lang:             "en",
		closeDialogOpen:  true,
		closeDialogCount: 2,
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(appui.NativeTheme(true))
		a.closeConfirmDialog()
	}, 900, 620)
	tt.Frame()
	saveSnapshot(t, "close-dialog.png", tt)
}
