package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/history"
	snet "github.com/okysu/suture/internal/net"
	"github.com/okysu/suture/internal/topology"
	"github.com/okysu/suture/internal/updater"
)

// testApp is an app with three devices and a few days of copies, which never
// reaches the network, the clipboard or the user's own files.
func testApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	for _, env := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(env, dir)
	}
	cfg := config.DefaultConfig()
	cfg.Language, cfg.StagingDir = "zh-Hans", filepath.Join(dir, "staging")
	cfg.DeviceName, cfg.DeviceID = "WINDOWS-3K", "here"
	eng, err := engine.New(cfg, filepath.Join(dir, "config.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	a := newApp(eng)
	a.inline = true
	a.snapshot = func() engine.Snapshot {
		s := eng.Snapshot()
		s.Running, s.ActiveScreenID = true, "here"
		s.LocalIPs = []string{"192.168.1.8"}
		s.Peers = []engine.PeerStatus{
			{DeviceID: "mac", DeviceName: "MacBook Pro", OS: "darwin"},
			{DeviceID: "linux", DeviceName: "Linux 工作站", OS: "linux"},
		}
		s.KnownPeers = []config.KnownPeer{{DeviceID: "old", DeviceName: "旧笔记本", OS: "windows", AutoConnect: true}}
		s.Discovered = []snet.DiscoveredPeer{{DeviceID: "new", DeviceName: "Mac mini", OS: "darwin", Port: 9000, Address: "192.168.1.31"}}
		s.Screens = []topology.Screen{
			{DeviceID: "here", DeviceName: "WINDOWS-3K", Width: 3072, Height: 1728, IsLocal: true, Online: true},
			{DeviceID: "mac", DeviceName: "MacBook Pro", Width: 1728, Height: 1117, X: -1728, Y: 300, Online: true},
			{DeviceID: "linux", DeviceName: "Linux 工作站", Width: 2560, Height: 1440, X: 3072, Y: 100, Online: true},
		}
		return s
	}

	now := time.Now()
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
	add := func(id string, ago time.Duration, from, text string) {
		e := history.Entry{ID: id, Time: noon.Add(-ago).UnixMilli(), Local: from == "", SourceName: from, Kind: history.ClassifyText(text), Text: text, MIME: "text/plain"}
		eng.History().Add(e, []byte(text))
	}
	const day = 24 * time.Hour
	for i := 40; i > 0; i-- {
		add("old"+string(rune('a'+i%26))+string(rune('a'+i/26)), 2*day+time.Duration(i)*7*time.Minute, "MacBook Pro", strings.Repeat("较早的一段记录 ", i%5+1))
	}
	add("url", day+9*time.Minute, "", "https://console.example.com/projects/42/login")
	add("account", day+8*time.Minute, "", "测试环境账号：okysu-admin")
	add("password", day+7*time.Minute, "", "k9$Vt!2mQz#81x")
	add("after", day+6*time.Minute, "Linux 工作站", "docker compose up -d --build")
	add("note", 3*time.Hour, "MacBook Pro", "下午三点前把 v0.1.4 的更新说明发给大家看一下，重点写剪贴板历史和搜索定位")
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := range 400 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{uint8(200 - y/4), uint8(100 + x/8), uint8(120 + y/4), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	eng.History().Add(history.Entry{ID: "image", Time: noon.Add(-2 * time.Hour).UnixMilli(), Local: true, Kind: history.KindImage, MIME: "image/png"}, buf.Bytes())
	eng.History().Add(history.Entry{ID: "files", Time: noon.Add(-time.Hour).UnixMilli(), SourceName: "Linux 工作站", Kind: history.KindFiles, Files: []string{"季度汇总.xlsx", "附件.pdf"}, Size: 1843200}, nil)
	add("last", 10*time.Minute, "", "go test ./...")
	return a
}

// shot saves what the window shows when SUTURE_SHOTS names a folder.
func shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("SUTURE_SHOTS")
	if dir == "" {
		return
	}
	tt.Advance(time.Second)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func has(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	for _, s := range want {
		if !tt.HasText(s) {
			t.Errorf("%q is not shown; texts: %q", s, tt.Texts())
		}
	}
}

func hasNot(t *testing.T, tt *ui.Tester, not ...string) {
	t.Helper()
	for _, s := range not {
		if tt.HasText(s) {
			t.Errorf("%q is shown", s)
		}
	}
}

// Searching for the account and locating it shows the password copied next.
func TestSearchThenLocate(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	has(t, tt, "go test ./...", "今天", "昨天")
	hasNot(t, tt, "k9$Vt!2mQz#81x")
	shot(t, tt, "main")

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("账号")
	if a.timeline.query != "账号" || a.timeline.set.hits != 1 {
		t.Fatalf("query %q finds %d", a.timeline.query, a.timeline.set.hits)
	}
	hasNot(t, tt, "docker compose up -d --build")
	shot(t, tt, "search")

	tt.Click("定位")
	if a.timeline.located != "account" {
		t.Fatalf("located %q", a.timeline.located)
	}
	has(t, tt, "测试环境账号：okysu-admin", "docker compose up -d --build", "••••••••••", "返回搜索结果")
	shot(t, tt, "located")

	tt.Click("显示")
	has(t, tt, "k9$Vt!2mQz#81x")

	tt.Key(0, ui.KeyEscape)
	if a.timeline.located != "" || a.timeline.query != "账号" {
		t.Fatal("Escape does not return to the results")
	}
	tt.Key(0, ui.KeyEscape)
	if a.timeline.query != "" {
		t.Fatal("Escape does not clear the search")
	}
}

func TestKeysAndFilters(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	if a.timeline.chosen != "files" {
		t.Fatalf("chosen %q", a.timeline.chosen)
	}
	tt.Click("链接")
	has(t, tt, "https://console.example.com/projects/42/login")
	hasNot(t, tt, "go test ./...")
	tt.Click("中转站")
	has(t, tt, a.tr().HubEmpty)
	shot(t, tt, "shelf")
	a.eng.SuperHub().AddLocalSnippet("text", "", "text/plain", []byte("会议室密码在前台"))
	tt.Frame()
	has(t, tt, "会议室密码在前台")
}

func TestNarrowWindow(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.buildRoot, 860, 600)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("e")
	shot(t, tt, "narrow")
	a.setQuery("")
	a.page = pageDevices
	tt.Frame()
	shot(t, tt, "narrow-devices")
	a.page = pageHistory
	a.eng.History().Clear()
	tt.Frame()
	has(t, tt, a.tr().EmptyTitle)
	shot(t, tt, "narrow-empty")
}

func TestDevicesPage(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	tt.Click(a.tr().ManageDevices)
	has(t, tt, "MacBook Pro", "Mac mini", "旧笔记本", a.tr().ScreenLayout)
	shot(t, tt, "devices")
	tt.Key(0, ui.KeyEscape)
	if a.page != pageHistory {
		t.Fatal("Escape does not go back")
	}
}

func TestSettings(t *testing.T) {
	a := testApp(t)
	m := a.tr()
	a.page = pageSettings
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	shot(t, tt, "settings-keys")

	a.startRecording(keyLocate)
	tt.Frame()
	has(t, tt, m.KeyPress)
	shot(t, tt, "settings-recording")
	tt.Key(0, ui.KeyJ)
	has(t, tt, m.KeyNeedsMod)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	if got := a.eng.Config().LocateShortcut; got != "mod+shift+j" || a.keys.recording != "" {
		t.Fatalf("shortcut %q, still recording %q", got, a.keys.recording)
	}

	a.startRecording(keyLock)
	tt.Frame()
	tt.Key(0, ui.KeyA)
	has(t, tt, m.KeyLockOnly)
	tt.CodeDown(0, ui.CodePause)
	if got := a.eng.Config().LockCursorKey; got != "Pause" {
		t.Fatalf("lock key %q", got)
	}

	a.startRecording(keyOpen)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.keys.recording != "" || a.page != pageSettings {
		t.Fatal("Escape does not only end the recording")
	}

	tt.Click(m.CatClipboard)
	shot(t, tt, "settings-clipboard")
	tt.Click(m.ClearAction)
	tt.Advance(time.Second)
	shot(t, tt, "settings-clear")
	if entries, _ := a.eng.History().All(); len(entries) == 0 {
		t.Fatal("cleared without asking")
	}
	tt.Click(m.Cancel)
	tt.Advance(time.Second)
	if a.settings.confirmClear {
		t.Fatal("Cancel does not close the dialog")
	}
	for name, label := range map[string]string{"connection": m.CatConnection, "general": m.CatGeneral, "about": m.CatAbout} {
		tt.Click(label)
		shot(t, tt, "settings-"+name)
	}
}

func TestQuickWindow(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.buildQuick, 720, 520)
	if a.quick.chosen != "last" {
		t.Fatalf("chosen %q", a.quick.chosen)
	}
	a.quick.input.Focus()
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	if a.quick.chosen != "files" {
		t.Fatalf("Down chooses %q", a.quick.chosen)
	}
	shot(t, tt, "quick")
	tt.Type("okysu")
	if a.quick.chosen != "account" {
		t.Fatalf("search chooses %q", a.quick.chosen)
	}
	shot(t, tt, "quick-search")
	tt.Key(ui.Cmd, ui.KeyL)
	if a.timeline.located != "account" || a.timeline.query != "okysu" {
		t.Fatal("the shortcut does not locate the entry")
	}
}

func TestDark(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	tt.SetDark(true)
	shot(t, tt, "dark-main")
	a.timeline.query = "账号"
	a.locate("account")
	tt.Frame()
	shot(t, tt, "dark-located")
	a.page = pageDevices
	tt.Frame()
	shot(t, tt, "dark-devices")
	a.page = pageSettings
	tt.Frame()
	shot(t, tt, "dark-settings")
	q := ui.NewTester(a.buildQuick, 720, 520)
	q.SetDark(true)
	shot(t, q, "dark-quick")
}

func TestAccelerator(t *testing.T) {
	for keys, want := range map[string]string{
		"alt+shift+v": "Alt+Shift+V", "mod+l": "CmdOrCtrl+L", "mod+minus": "CmdOrCtrl+-", "f7": "F7", "mod+pageup": "CmdOrCtrl+Pageup",
	} {
		if got := accelerator(keys); got != want {
			t.Errorf("accelerator(%q) = %q, want %q", keys, got, want)
		}
	}
}

func TestExcerptShowsMatch(t *testing.T) {
	e := &history.Entry{Kind: history.KindText, Text: strings.Repeat("前文 ", 300) + "Needle 在这里"}
	if got := excerpt(e, "", history.Terms("needle")); !strings.Contains(got, "Needle") {
		t.Errorf("excerpt %q", got)
	}
}

func TestEnglish(t *testing.T) {
	a := testApp(t)
	a.langChoice = "en"
	tt := ui.NewTester(a.buildRoot, 860, 600)
	has(t, tt, "Today", "Yesterday")
	shot(t, tt, "en-main")
	a.page = pageSettings
	for i, label := range []string{a.tr().CatShortcuts, a.tr().CatClipboard, a.tr().CatConnection} {
		tt.Frame()
		tt.Click(label)
		shot(t, tt, "en-settings-"+string(rune('1'+i)))
	}
}

func TestTransfers(t *testing.T) {
	a := testApp(t)
	snap, now := a.snapshot, time.Now()
	list := []clipboard.TransferState{
		{ID: "1", OfferID: "files", Name: "素材.zip", Peer: "linux", Files: 1, BytesDone: 1300 << 20, TotalBytes: 3400 << 20, Speed: 98 << 20, StartedAt: now.Add(-13 * time.Second), Pasting: true},
		{ID: "2", Name: "录屏.mp4", Peer: "mac", Sending: true, Files: 1, BytesDone: 80 << 20, TotalBytes: 700 << 20, Speed: 40 << 20, StartedAt: now.Add(-2 * time.Second)},
		{ID: "3", Name: "刚开始", BytesDone: 0, TotalBytes: 10, StartedAt: now.Add(time.Hour)},
	}
	a.snapshot = func() engine.Snapshot {
		s := snap()
		s.Transfers = list
		return s
	}
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	has(t, tt, "正在取回 素材.zip", "1.3 GB / 3.3 GB · 98.0 MB/s · 还要 22 秒", "正在把 录屏.mp4 发给 MacBook Pro")
	hasNot(t, tt, "正在取回 刚开始")
	shot(t, tt, "transfers")

	p := ui.NewTester(a.buildPaste, pasteWidth, pasteHeight)
	has(t, p, a.tr().PasteReceiving, "素材.zip")
	shot(t, p, "paste-receiving")
	list[0].EndedAt, list[0].Completed, list[0].PasteReady = now, true, true
	p.Frame()
	has(t, p, a.tr().PasteReady)
	shot(t, p, "paste-ready")
	list[0].Completed, list[0].PasteReady, list[0].Error = false, false, "connection lost"
	p.Frame()
	has(t, p, a.tr().PasteFailed, a.tr().TransferRetry)
	shot(t, p, "paste-failed")
}

func TestUpdate(t *testing.T) {
	a := testApp(t)
	info := &updater.ReleaseInfo{TagName: "v9.0.0", Body: "### 新增\n- 自动更新", HasUpdate: true}
	a.update = updateState{can: true, phase: updateFound, info: info, pkg: &mygo.Update{}, open: true}
	tt := ui.NewTester(a.buildRoot, 1120, 760)
	has(t, tt, "新版本 v9.0.0", a.tr().UpdateInstall)
	a.update.phase, a.update.percent = updateDownloading, 42
	tt.Frame()
	has(t, tt, "正在更新到 v9.0.0 · 42%", a.tr().UpdateDownloading)
	shot(t, tt, "update-downloading")
	a.update.phase = updateReady
	tt.Frame()
	has(t, tt, "重启以使用 v9.0.0", a.tr().UpdateRestart, a.tr().UpdateNextLaunch)
	shot(t, tt, "update-ready")
	a.update.phase, a.update.pkg = updateFound, nil
	tt.Frame()
	has(t, tt, a.tr().UpdateDownload)
	hasNot(t, tt, a.tr().UpdateInstall)
}

// Input methods, translators and screen readers read a window through the
// accessibility API at any time, also between a change and the next frame.
func TestAccessibilityBetweenFrames(t *testing.T) {
	a := testApp(t)
	quick := ui.NewTester(a.buildQuick, 720, 520)
	quick.AccessAll()
	a.resetQuick() // as the shortcut does before the window shows
	quick.AccessAll()
	quick.Frame()
	a.quick.query = "账号"
	quick.Frame()
	a.resetQuick()
	quick.AccessAll()

	// Copied after the clock was set back by a day.
	a.eng.History().Add(history.Entry{ID: "back", Time: time.Now().Add(-24 * time.Hour).UnixMilli(), Local: true, Kind: history.KindText, Text: "back", MIME: "text/plain"}, []byte("back"))
	main := ui.NewTester(a.buildRoot, 1120, 760)
	for name, change := range map[string]func(){
		"search":  func() { a.setQuery("账号") },
		"clear":   func() { a.setQuery("") },
		"locate":  func() { a.locate("account") },
		"locate2": func() { a.locate("last") },
		"leave":   a.leaveLocated,
	} {
		t.Log(name)
		change()
		main.AccessAll()
		main.Frame()
		main.AccessAll()
	}
}
