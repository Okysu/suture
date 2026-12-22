package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
)

// The shortcuts the settings change.
const (
	keyOpen   = "open"
	keyLock   = "lock"
	keyLocate = "locate"
)

type shortcutState struct {
	registered string // the accelerator of the open shortcut, while it works
	recording  string // the shortcut waiting for new keys, or ""
	focused    bool   // whether its button got the focus yet
	problem    string // why the last keys were not taken
}

// accelerator writes a shortcut the way the system-wide registration takes it.
func accelerator(keys string) string {
	parts := strings.Split(keys, "+")
	for i, p := range parts {
		switch p {
		case "mod":
			parts[i] = "CmdOrCtrl"
		case "meta":
			parts[i] = "Super"
		case "minus":
			parts[i] = "-"
		case "equal":
			parts[i] = "="
		case "comma":
			parts[i] = ","
		case "period":
			parts[i] = "."
		case "slash":
			parts[i] = "/"
		case "semicolon":
			parts[i] = ";"
		default:
			parts[i] = strings.ToUpper(p[:min(1, len(p))]) + p[min(1, len(p)):]
		}
	}
	return strings.Join(parts, "+")
}

// shortcutLabel names a shortcut in a sentence.
func shortcutLabel(keys string) string {
	return strings.NewReplacer("CmdOrCtrl", "Ctrl").Replace(accelerator(keys))
}

// registerOpenShortcut makes keys open the small window from any app. When
// they are taken, the ones before stay.
func (a *App) registerOpenShortcut(keys string) error {
	acc := accelerator(keys)
	if keys == "" || acc == a.keys.registered {
		return nil
	}
	if err := mygo.GlobalShortcut.Register(acc, a.toggleQuick); err != nil {
		return err
	}
	if a.keys.registered != "" {
		mygo.GlobalShortcut.Unregister(a.keys.registered)
	}
	a.keys.registered = acc
	return nil
}

func (a *App) startRecording(id string) {
	a.cancelRecording()
	a.keys.recording, a.keys.focused, a.keys.problem = id, false, ""
	// Neither may act on the keys pressed now.
	a.eng.SuspendLockKey(true)
	if a.keys.registered != "" {
		mygo.GlobalShortcut.Unregister(a.keys.registered)
		a.keys.registered = ""
	}
}

func (a *App) cancelRecording() {
	if a.keys.recording == "" {
		return
	}
	a.keys.recording = ""
	a.eng.SuspendLockKey(false)
	if a.inline {
		return
	}
	keys := a.eng.Config().OpenShortcut
	if err := a.registerOpenShortcut(keys); err != nil {
		a.queueToast(fmtMsg(a.tr().KeyInUse, shortcutLabel(keys)), feedback.ToastWarning)
	}
}

// lockKeyName names the pressed key as the engine's lock keys are, or "".
func lockKeyName(ev ui.InputEvent) string {
	switch ev.Code {
	case ui.CodeScrollLock:
		return "ScrollLock"
	case ui.CodePause:
		return "Pause"
	}
	if ev.Key >= ui.KeyF1 && ev.Key <= ui.KeyF12 {
		return fmt.Sprintf("F%d", ev.Key-ui.KeyF1+1)
	}
	return ""
}

func isModifier(code ui.KeyCode) bool {
	switch code {
	case ui.CodeShiftLeft, ui.CodeShiftRight, ui.CodeControlLeft, ui.CodeControlRight,
		ui.CodeAltLeft, ui.CodeAltRight, ui.CodeSuperLeft, ui.CodeSuperRight:
		return true
	}
	return false
}

// editing keys keep their meaning in the search box.
var reservedKeys = map[string]bool{"mod+c": true, "mod+v": true, "mod+x": true, "mod+a": true, "mod+z": true, "mod+f": true}

// record takes a key pressed while a shortcut waits for its new keys.
func (a *App) record(ev ui.InputEvent) {
	id, m := a.keys.recording, a.tr()
	if ev.Key == ui.KeyEscape {
		a.cancelRecording()
		return
	}
	if isModifier(ev.Code) || ev.Repeat {
		return
	}
	if id == keyLock {
		name := lockKeyName(ev)
		if _, ok := engine.LockKeys[name]; !ok {
			a.keys.problem = m.KeyLockOnly
			return
		}
		a.eng.SetUIPrefs(func(cfg *config.Config) { cfg.LockCursorKey = name })
		a.cancelRecording()
		return
	}
	keys, ok := display.FormatHotkey(ev.Mods, ev.Key, display.HotkeyAuto)
	if !ok {
		return
	}
	function := ev.Key >= ui.KeyF1 && ev.Key <= ui.KeyF12
	if ev.Mods&^ui.Shift == 0 && !function {
		a.keys.problem = m.KeyNeedsMod
		return
	}
	cfg := a.eng.Config()
	if function && ev.Mods == 0 && strings.EqualFold(keys, cfg.LockCursorKey) || reservedKeys[keys] ||
		id == keyOpen && keys == cfg.LocateShortcut || id == keyLocate && keys == cfg.OpenShortcut {
		a.keys.problem = m.KeyTaken
		return
	}
	if id == keyOpen && !a.inline {
		if err := a.registerOpenShortcut(keys); err != nil {
			a.keys.problem = m.KeyTaken
			return
		}
	}
	a.eng.SetUIPrefs(func(cfg *config.Config) {
		if id == keyOpen {
			cfg.OpenShortcut = keys
		} else {
			cfg.LocateShortcut = keys
		}
	})
	a.cancelRecording()
}

// shortcutButton shows a shortcut's keys; a click has it wait for new ones.
func (a *App) shortcutButton(c *ui.Context, tk *theme.Tokens, id, name, keys string) {
	b := ui.ButtonBase(c).Key("keys-" + id)
	waiting := a.keys.recording == id
	bg, border := tk.BgContainer, tk.Border
	switch {
	case waiting:
		bg, border = tk.PrimaryBg, tk.Primary
	case b.Hovered():
		bg = tk.FillTertiary
	}
	b.Label(name).Height(36).MinWidth(164).Padding(0, 12).Radius(9).Background(bg).Border(1, border).Center().
		Cursor(ui.CursorPointer).Transition(colorFade).FocusRing(!waiting).Children(func() {
		if waiting {
			ui.Text(c, a.tr().KeyPress).FontSize(13).TextColor(tk.PrimaryText)
			return
		}
		display.Hotkey(c, keys, display.HotkeyProps{})
	})
	if waiting {
		b.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || a.keys.recording != id {
				return ev.Kind == ui.InputKeyUp
			}
			a.record(ev)
			return true
		})
		switch {
		case b.Focused():
			a.keys.focused = true
		case a.keys.focused:
			a.cancelRecording() // the user went elsewhere
		default:
			b.Focus()
		}
	} else if b.Clicked() {
		a.startRecording(id)
	}
}
