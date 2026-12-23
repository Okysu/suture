package ui

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/choice"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/version"
)

type settingsState struct {
	category     int
	drafts       map[string]*draft
	confirmClear bool
	confirmDisk  bool
}

// draft is a text setting while it is edited: Enter, or leaving the field,
// saves it.
type draft struct {
	text    string
	focused bool
}

const (
	catShortcuts = iota
	catClipboard
	catConnection
	catGeneral
	catAbout
)

func (a *App) buildSettingsPage(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot, cfg *config.Config) {
	m, s := a.tr(), &a.settings
	names := []string{m.CatShortcuts, m.CatClipboard, m.CatConnection, m.CatGeneral, m.CatAbout}
	icons := []*ui.SVG{lucide.Keyboard(), lucide.Clipboard(), lucide.Wifi(), lucide.SlidersHorizontal(), lucide.Info()}

	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Width(196).Shrink(0).FillHeight().Padding(20, 12).Gap(3).Children(func() {
			for i, name := range names {
				if tab(c, tk, name, icons[i], s.category == i).FillWidth().Height(36).Clicked() {
					a.cancelRecording()
					s.category = i
				}
			}
		})
		ui.Scroll(c).Key(s.category).Grow(1).MinWidth(0).FillHeight().Children(func() {
			ui.Column(c).FillWidth().MaxWidth(740).Padding(22, 28, 32, 16).Gap(16).Children(func() {
				desc := ""
				switch s.category {
				case catShortcuts:
					desc = m.DescShortcuts
				case catClipboard:
					desc = m.DescClipboardSaved
					if cfg.HistoryDays == engine.HistoryMemoryOnly {
						desc = m.DescClipboardMemory
					} else if snap.HistoryError != "" {
						desc = fmtMsg(m.DescClipboardFailed, snap.HistoryError)
					}
				}
				ui.Column(c).FillWidth().Gap(5).Padding(0, 4).Children(func() {
					ui.Text(c, names[s.category]).FontSize(18).FontWeight(650).TextColor(tk.Text)
					if desc != "" {
						ui.Text(c, desc).FontSize(13).LineHeight(1.5).TextColor(tk.TextSecondary)
					}
				})
				switch s.category {
				case catShortcuts:
					a.shortcutSettings(c, tk, cfg)
				case catClipboard:
					a.clipboardSettings(c, tk, cfg)
				case catConnection:
					a.connectionSettings(c, tk, cfg)
				case catGeneral:
					a.generalSettings(c, tk, cfg)
				case catAbout:
					a.aboutSettings(c, tk, snap)
				}
			})
		})
	})
	a.buildSettingsDialogs(c, tk, cfg)
}

// settingRow is a setting with its control at the end.
func settingRow(c *ui.Context, tk *theme.Tokens, first bool, name, hint string, control func()) {
	row := ui.Row(c).Key(name).FillWidth().MinHeight(62).Padding(10, 16).Gap(20).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderSecondary)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, name).FontSize(14).TextColor(tk.Text)
			if hint != "" {
				ui.Text(c, hint).FontSize(12).LineHeight(1.45).TextColor(tk.TextSecondary)
			}
		})
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(control)
	})
}

func switchRow(c *ui.Context, tk *theme.Tokens, first bool, name, hint string, value bool, set func(bool)) {
	settingRow(c, tk, first, name, hint, func() {
		v := value
		choice.Switch(c, &v, choice.SwitchProps{}).Label(name)
		if v != value {
			set(v)
		}
	})
}

// textField edits a setting. apply returns why a text cannot be used, or "".
func (a *App) textField(c *ui.Context, key, name, current, placeholder string, width float32, apply func(string) string) {
	d := a.settings.drafts[key]
	if d == nil {
		d = &draft{text: current}
		a.settings.drafts[key] = d
	}
	ui.Column(c).Width(width).Children(func() {
		input := field.Input(c, &d.text, field.InputProps{Placeholder: placeholder})
		input.Label(name)
		focused := input.Focused()
		if input.Submitted() || d.focused && !focused {
			if text := strings.TrimSpace(d.text); text != current {
				if problem := apply(text); problem != "" {
					a.queueToast(problem, feedback.ToastError)
					d.text = current
				} else {
					a.queueToast(a.tr().ToastSaved, feedback.ToastSuccess)
				}
			}
		} else if !focused {
			d.text = current
		}
		d.focused = focused
	})
}

func (a *App) numberField(c *ui.Context, key, name string, current int, set func(int)) {
	a.textField(c, key, name, strconv.Itoa(current), "", 110, func(text string) string {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 {
			return fmtMsg(a.tr().ToastFail, text)
		}
		set(n)
		return ""
	})
}

func (a *App) shortcutSettings(c *ui.Context, tk *theme.Tokens, cfg *config.Config) {
	m := a.tr()
	row := func(first bool, id, name, hint, keys string) {
		if a.keys.recording == id && a.keys.problem != "" {
			hint = a.keys.problem
		}
		settingRow(c, tk, first, name, hint, func() { a.shortcutButton(c, tk, id, name, keys) })
	}
	card(c, tk, func() {
		row(true, keyOpen, m.KeyOpen, m.KeyOpenHint, cfg.OpenShortcut)
		row(false, keyLock, m.KeyLock, m.KeyLockHint, cfg.LockCursorKey)
		row(false, keyLocate, m.KeyLocate, m.KeyLocateHint, cfg.LocateShortcut)
	})
}

func (a *App) setHistoryDays(days int) {
	a.background(func() error { return a.eng.SetHistoryDays(days) }, func(err error) {
		if err != nil {
			a.queueToast(fmtMsg(a.tr().ToastFail, err.Error()), feedback.ToastError)
		}
	})
}

func (a *App) clipboardSettings(c *ui.Context, tk *theme.Tokens, cfg *config.Config) {
	m := a.tr()
	card(c, tk, func() {
		settingRow(c, tk, true, m.Retention, m.RetentionHint, func() {
			days := strconv.Itoa(cfg.HistoryDays)
			options := []field.SelectOption{{Value: strconv.Itoa(engine.HistoryMemoryOnly), Label: m.RetentionSession}}
			known := false
			for _, d := range []int{7, 30, 90, 0} {
				label := fmtMsg(m.RetentionDays, d)
				if d == 0 {
					label = m.RetentionForever
				}
				options = append(options, field.SelectOption{Value: strconv.Itoa(d), Label: label})
				known = known || d == cfg.HistoryDays
			}
			if !known && cfg.HistoryDays > 0 {
				options = append(options, field.SelectOption{Value: days, Label: fmtMsg(m.RetentionDays, cfg.HistoryDays)})
			}
			v := days
			field.Select(c, &v, field.SelectProps{Options: options}).Width(164).Label(m.Retention)
			if v != days {
				n, _ := strconv.Atoi(v)
				if n == engine.HistoryMemoryOnly {
					a.settings.confirmDisk = true
				} else {
					a.setHistoryDays(n)
				}
			}
		})
		switchRow(c, tk, false, m.MaskSecrets, m.MaskSecretsHint, cfg.MaskSecrets, func(v bool) {
			a.eng.SetUIPrefs(func(cfg *config.Config) { cfg.MaskSecrets = v })
		})
		settingRow(c, tk, false, m.ClearHistory, m.ClearHistoryHint, func() {
			if quietButton(c, tk, m.ClearAction, true, false).Clicked() {
				a.settings.confirmClear = true
			}
		})
	})
	card(c, tk, func() {
		switchRow(c, tk, true, m.SyncClipboard, m.SyncClipboardHint, cfg.EnableClipboard, func(v bool) {
			a.eng.UpdateClipboardSettings(v, cfg.LazyTransfer, cfg.StagingDir)
		})
		switchRow(c, tk, false, m.LazyTransfer, m.LazyTransferHint, cfg.LazyTransfer, func(v bool) {
			a.eng.UpdateClipboardSettings(cfg.EnableClipboard, v, cfg.StagingDir)
		})
		settingRow(c, tk, false, m.StagingDir, m.StagingDirHint, func() {
			a.textField(c, "staging", m.StagingDir, cfg.StagingDir, "", 300, func(dir string) string {
				if dir == "" {
					return fmtMsg(m.ToastFail, m.StagingDir)
				}
				a.eng.UpdateClipboardSettings(cfg.EnableClipboard, cfg.LazyTransfer, dir)
				return ""
			})
		})
		settingRow(c, tk, false, m.AutoClean, m.AutoCleanHint, func() {
			if quietButton(c, tk, m.ClearCache, true, false).Clicked() {
				a.background(a.eng.ClearStagingCache, a.done(m.ToastCacheCleared))
			}
			v := cfg.AutoCleanStaging
			choice.Switch(c, &v, choice.SwitchProps{}).Label(m.AutoClean)
			if v != cfg.AutoCleanStaging {
				a.eng.SetAutoCleanStaging(v)
			}
		})
	})
}

func (a *App) connectionSettings(c *ui.Context, tk *theme.Tokens, cfg *config.Config) {
	m := a.tr()
	card(c, tk, func() {
		settingRow(c, tk, true, m.DeviceName, m.DeviceNameHint, func() {
			a.textField(c, "name", m.DeviceName, cfg.DeviceName, "", 240, func(name string) string {
				if name == "" {
					return fmtMsg(m.ToastFail, m.DeviceName)
				}
				a.eng.UpdateDeviceName(name)
				return ""
			})
		})
		settingRow(c, tk, false, m.PairingPIN, m.PairingPINHint, func() {
			a.textField(c, "pin", m.PairingPIN, cfg.PairingPIN, m.NotSet, 240, func(pin string) string {
				a.eng.UpdatePairingPIN(pin)
				return ""
			})
		})
		settingRow(c, tk, false, m.ListenPort, m.ListenPortHint, func() {
			a.textField(c, "port", m.ListenPort, strconv.Itoa(cfg.ListenPort), "", 110, func(text string) string {
				port, err := strconv.Atoi(text)
				if err != nil || port < 1 || port > 65535 {
					return m.ToastBadPort
				}
				a.eng.UpdateNetworkSettings(cfg.Role, port, cfg.HostAddress)
				return ""
			})
		})
	})
	card(c, tk, func() {
		settingRow(c, tk, true, m.SwitchDelay, m.SwitchDelayHint, func() {
			a.numberField(c, "delay", m.SwitchDelay, cfg.SwitchDelayMs, a.eng.UpdateSwitchDelay)
		})
		settingRow(c, tk, false, m.Deadzone, m.DeadzoneHint, func() {
			a.numberField(c, "corner", m.Deadzone, cfg.CornerDeadzone, a.eng.UpdateCornerDeadzone)
		})
		switchRow(c, tk, false, m.UnifiedKeyboard, m.UnifiedKeyboardHint, cfg.UnifiedKeyboard, a.eng.SetUnifiedKeyboard)
	})
}

func (a *App) generalSettings(c *ui.Context, tk *theme.Tokens, cfg *config.Config) {
	m := a.tr()
	card(c, tk, func() {
		settingRow(c, tk, true, m.Appearance, "", func() {
			values := []string{"system", "light", "dark"}
			now := 0
			for i, v := range values {
				if v == themeChoice(cfg) {
					now = i
				}
			}
			i := now
			action.Segmented(c, &i, []string{m.ThemeSystem, m.ThemeLight, m.ThemeDark}, action.SegmentedProps{})
			if i != now {
				applyTheme(values[i])
				a.eng.SetUIPrefs(func(cfg *config.Config) {
					cfg.Theme, cfg.DarkTheme = values[i], values[i] == "dark"
				})
			}
		})
		settingRow(c, tk, false, m.Language, "", func() {
			v := a.langChoice
			if v == "" {
				v = "auto"
			}
			before := v
			field.Select(c, &v, field.SelectProps{Options: []field.SelectOption{
				{Value: "auto", Label: m.LangAuto}, {Value: "zh-Hans", Label: "简体中文"}, {Value: "en", Label: "English"},
			}}).Width(164).Label(m.Language)
			if v != before {
				if v == "auto" {
					v = ""
				}
				a.langChoice = v
				a.eng.SetLanguage(v)
			}
		})
		switchRow(c, tk, false, m.LoginStart, "", a.eng.AutoStartOnLogin(), func(v bool) {
			if err := a.eng.SetAutoStartOnLogin(v); err != nil {
				a.queueToast(fmtMsg(m.ToastLoginFail, err.Error()), feedback.ToastError)
			}
		})
		switchRow(c, tk, false, m.CloseToTray, m.CloseToTrayHint, cfg.MinimizeToTray, a.eng.SetMinimizeToTray)
	})
}

func (a *App) aboutSettings(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m, cfg := a.tr(), a.eng.Config()
	card(c, tk, func() {
		settingRow(c, tk, true, m.Version, version.Version, func() {
			if quietButton(c, tk, m.CheckUpdate, true, false).Clicked() {
				a.queueToast(m.ToastChecking, feedback.ToastInfo)
				go a.checkForUpdates(true)
			}
		})
		a.mu.Lock()
		can := a.update.can
		a.mu.Unlock()
		if can {
			hint := m.AutoUpdateHint
			if runtime.GOOS == "darwin" {
				hint = m.AutoUpdateMacHint
			}
			switchRow(c, tk, false, m.AutoUpdate, hint, cfg.AutoUpdate, func(v bool) {
				a.eng.SetUIPrefs(func(cfg *config.Config) { cfg.AutoUpdate = v })
				if v {
					go a.checkForUpdates(false)
				}
			})
		} else {
			settingRow(c, tk, false, m.AutoUpdate, m.AutoUpdateCannot, func() {})
		}
		settingRow(c, tk, false, m.Source, strings.TrimPrefix(version.RepoURL, "https://"), func() {
			if quietButton(c, tk, m.OpenRepo, true, false).Clicked() {
				openURL(version.RepoURL)
			}
		})
		settingRow(c, tk, false, m.DeviceID, snap.DeviceID, func() {})
		settingRow(c, tk, false, m.Fingerprint, snap.Fingerprint, func() {})
	})
}

func (a *App) buildSettingsDialogs(c *ui.Context, tk *theme.Tokens, cfg *config.Config) {
	m, s := a.tr(), &a.settings
	count := 0
	if s.confirmClear {
		entries, _ := a.eng.History().All()
		count = len(entries)
	}
	if feedback.Modal(c, &s.confirmClear, feedback.ModalProps{
		Title: m.ClearConfirmTitle, OkText: m.ClearAction, CancelText: m.Cancel, Width: 420,
	}, func() {
		ui.Text(c, fmtMsg(m.ClearConfirmText, count)).FontSize(14).LineHeight(1.6).TextColor(tk.TextSecondary)
	}) {
		s.confirmClear = false
		a.background(a.eng.History().Clear, a.done(m.ToastCleared))
	}
	if feedback.Modal(c, &s.confirmDisk, feedback.ModalProps{
		Title: m.RetentionConfirmTitle, OkText: m.RetentionSession, CancelText: m.Cancel, Width: 420,
	}, func() {
		ui.Text(c, m.RetentionConfirmText).FontSize(14).LineHeight(1.6).TextColor(tk.TextSecondary)
	}) {
		s.confirmDisk = false
		a.setHistoryDays(engine.HistoryMemoryOnly)
	}
}
