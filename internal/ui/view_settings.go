package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/choice"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/version"
)

func (a *App) buildSettingsView(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr(c)
	cfg := a.eng.Config()

	// 1. Device Identity
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Text(c, m.SetSectionIdentity).Bold().FontSize(14).TextColor(tk.Text)

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelDeviceName).FontSize(13).TextColor(tk.Text).Width(155)
			field.Input(c, &a.deviceNameInput, field.InputProps{Placeholder: m.SetPlaceholderName}).Grow(1)
			if action.Button(c, m.SetBtnSaveName, action.ButtonProps{Variant: action.Primary}).Clicked() {
				name := strings.TrimSpace(a.deviceNameInput)
				if name != "" {
					a.eng.UpdateDeviceName(name)
					a.queueToast(fmtMsg(m.SetToastRenamed, name), feedback.ToastSuccess)
				}
			}
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelDeviceID).FontSize(13).TextColor(tk.Text).Width(155)
			ui.Text(c, snap.DeviceID).FontSize(12).TextColor(tk.TextSecondary)
		})
	})

	// 2. Network, Security & KVM Settings
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Text(c, m.SetSectionNetwork).Bold().FontSize(14).TextColor(tk.Text)

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelListenPort).FontSize(13).TextColor(tk.Text).Width(155)
			field.Input(c, &a.portInput, field.InputProps{}).Width(140)
			if action.Button(c, m.SetBtnApplyPort, action.ButtonProps{Variant: action.Filled}).Clicked() {
				if p, err := strconv.Atoi(strings.TrimSpace(a.portInput)); err == nil && p > 0 && p < 65536 {
					a.eng.UpdateNetworkSettings(cfg.Role, p, cfg.HostAddress)
					a.queueToast(m.SetToastPortUpdated, feedback.ToastSuccess)
				} else {
					a.queueToast(m.SetToastInvalidPort, feedback.ToastError)
				}
			}
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelPairingPIN).FontSize(13).TextColor(tk.Text).Width(155)
			field.Input(c, &a.pinInput, field.InputProps{Placeholder: m.SetPlaceholderPIN}).Width(240)
			if action.Button(c, m.SetBtnApplyPIN, action.ButtonProps{Variant: action.Filled}).Clicked() {
				a.eng.UpdatePairingPIN(strings.TrimSpace(a.pinInput))
				a.queueToast(m.SetToastPINUpdated, feedback.ToastSuccess)
			}
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelDeadzone).FontSize(13).TextColor(tk.Text).Width(155)
			field.Input(c, &a.deadzoneInput, field.InputProps{}).Width(140)
			if action.Button(c, m.SetBtnApply, action.ButtonProps{Variant: action.Filled}).Clicked() {
				if px, err := strconv.Atoi(strings.TrimSpace(a.deadzoneInput)); err == nil && px >= 0 {
					a.eng.UpdateCornerDeadzone(px)
					a.queueToast(m.SetToastDeadzone, feedback.ToastSuccess)
				}
			}
			ui.Text(c, m.SetHintDeadzone).FontSize(11).TextColor(tk.TextTertiary)
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelSwitchDelay).FontSize(13).TextColor(tk.Text).Width(155)
			field.Input(c, &a.switchDelayInput, field.InputProps{}).Width(140)
			if action.Button(c, m.SetBtnApply, action.ButtonProps{Variant: action.Filled}).Clicked() {
				if ms, err := strconv.Atoi(strings.TrimSpace(a.switchDelayInput)); err == nil && ms >= 0 {
					a.eng.UpdateSwitchDelay(ms)
					a.queueToast(m.SetToastSwitchDelay, feedback.ToastSuccess)
				}
			}
			ui.Text(c, m.SetHintSwitchDelay).FontSize(11).TextColor(tk.TextTertiary)
		})

		unifiedKbd := cfg.UnifiedKeyboard
		prevUnified := unifiedKbd
		a.buildSwitchRow(c, tk, &unifiedKbd, m.SetSwitchUnifiedKbd)
		if unifiedKbd != prevUnified {
			a.eng.SetUnifiedKeyboard(unifiedKbd)
		}
	})

	// 3. Clipboard & Staging Directory
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Text(c, m.SetSectionClipboard).Bold().FontSize(14).TextColor(tk.Text)

		clipEnabled := cfg.EnableClipboard
		prevClip := clipEnabled
		a.buildSwitchRow(c, tk, &clipEnabled, m.SetSwitchEnableClip)
		if clipEnabled != prevClip {
			a.eng.UpdateClipboardSettings(clipEnabled, cfg.LazyTransfer, cfg.StagingDir)
		}

		lazyEnabled := cfg.LazyTransfer
		prevLazy := lazyEnabled
		a.buildSwitchRow(c, tk, &lazyEnabled, m.SetSwitchLazyTransfer)
		if lazyEnabled != prevLazy {
			a.eng.UpdateClipboardSettings(cfg.EnableClipboard, lazyEnabled, cfg.StagingDir)
		}

		autoClean := cfg.AutoCleanStaging
		prevClean := autoClean
		a.buildSwitchRow(c, tk, &autoClean, m.SetSwitchAutoClean)
		if autoClean != prevClean {
			a.eng.SetAutoCleanStaging(autoClean)
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelStagingDir).FontSize(13).TextColor(tk.Text).Width(155)
			field.Input(c, &a.stagingDirInput, field.InputProps{}).Grow(1)
			if action.Button(c, m.SetBtnSavePath, action.ButtonProps{Variant: action.Filled}).Clicked() {
				dir := strings.TrimSpace(a.stagingDirInput)
				if dir != "" {
					a.eng.UpdateClipboardSettings(cfg.EnableClipboard, cfg.LazyTransfer, dir)
					a.queueToast(m.SetToastStagingSaved, feedback.ToastSuccess)
				}
			}
			if action.Button(c, m.SetBtnClearCache, action.ButtonProps{Variant: action.Default}).Clicked() {
				_ = a.eng.ClearStagingCache()
				a.queueToast(m.SetToastCacheCleared, feedback.ToastSuccess)
			}
		})
	})

	// 4. Appearance, Tray & Language
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Text(c, m.SetSectionAppearance).Bold().FontSize(14).TextColor(tk.Text)

		dark := mygo.Theme.IsDark()
		prevDark := dark
		a.buildSwitchRow(c, tk, &dark, m.SetSwitchDarkMode)
		if dark != prevDark {
			if dark {
				mygo.Theme.SetSource(mygo.ThemeDark)
			} else {
				mygo.Theme.SetSource(mygo.ThemeLight)
			}
			a.eng.SetDarkTheme(dark)
		}

		minTray := cfg.MinimizeToTray
		prevTray := minTray
		a.buildSwitchRow(c, tk, &minTray, m.SetSwitchMinimizeToTray)
		if minTray != prevTray {
			a.eng.SetMinimizeToTray(minTray)
		}

		autoLogin := a.eng.AutoStartOnLogin()
		prevLogin := autoLogin
		a.buildSwitchRow(c, tk, &autoLogin, m.SetSwitchAutoStartLogin)
		if autoLogin != prevLogin {
			if err := a.eng.SetAutoStartOnLogin(autoLogin); err != nil {
				a.queueToast(fmtMsg(m.SetToastAutoStartFail, err.Error()), feedback.ToastError)
			}
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelLanguage).FontSize(13).TextColor(tk.Text).Width(155)

			autoVar := action.Default
			zhVar := action.Default
			enVar := action.Default
			switch a.langChoice {
			case "":
				autoVar = action.Primary
			case "zh-Hans":
				zhVar = action.Primary
			case "en":
				enVar = action.Primary
			}
			if action.Button(c, m.SetLangAuto, action.ButtonProps{Variant: autoVar, Size: theme.Small}).Clicked() {
				a.setLanguage("")
			}
			if action.Button(c, m.SetLangZh, action.ButtonProps{Variant: zhVar, Size: theme.Small}).Clicked() {
				a.setLanguage("zh-Hans")
			}
			if action.Button(c, m.SetLangEn, action.ButtonProps{Variant: enVar, Size: theme.Small}).Clicked() {
				a.setLanguage("en")
			}
		})
	})

	// 5. About & Version Updates
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Text(c, m.SetSectionAbout).Bold().FontSize(14).TextColor(tk.Text)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.SetLabelVersion).FontSize(13).TextColor(tk.Text).Width(155)
			ui.Text(c, version.Version).Bold().FontSize(13).TextColor(tk.Text)
			ui.Spacer(c)
			if action.Button(c, m.SetBtnCheckUpdate, action.ButtonProps{Variant: action.Primary, Size: theme.Small}).Clicked() {
				go a.checkForUpdates(true)
			}
			if action.Button(c, m.SetBtnOpenRepo, action.ButtonProps{Variant: action.Default, Size: theme.Small}).Clicked() {
				openURL(version.RepoURL)
			}
		})
	})
}

func (a *App) buildSwitchRow(c *ui.Context, tk *theme.Tokens, val *bool, label string) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		choice.Switch(c, val, choice.SwitchProps{Size: theme.Middle})
		ui.Text(c, label).FontSize(13).TextColor(tk.Text)
	})
}
