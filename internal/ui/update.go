package ui

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/updater"
	"github.com/okysu/suture/internal/version"
)

type updatePhase int

const (
	updateNone        updatePhase = iota
	updateFound                   // a newer version exists
	updateDownloading             // it is being downloaded and installed
	updateReady                   // it runs from the next launch on
)

// updateState is guarded by App.mu.
type updateState struct {
	can     bool // this build, where it is installed, can replace itself
	phase   updatePhase
	info    *updater.ReleaseInfo
	pkg     *mygo.Update // what to install; nil when it cannot be
	open    bool         // the dialog
	percent int
}

const updateEvery = 6 * time.Hour

// watchUpdates looks for new versions as long as the app runs.
func (a *App) watchUpdates() {
	can := mygo.Updater.Enabled()
	a.mu.Lock()
	a.update.can = can
	a.mu.Unlock()
	for {
		a.checkForUpdates(false)
		time.Sleep(updateEvery)
	}
}

func (a *App) checkForUpdates(manual bool) {
	a.mu.Lock()
	can, phase := a.update.can, a.update.phase
	if phase >= updateDownloading {
		a.update.open = a.update.open || manual
		a.mu.Unlock()
		a.Invalidate()
		return
	}
	a.mu.Unlock()

	info, pkg, err := findUpdate(can)
	if err != nil {
		log.Printf("[suture] checking for updates: %v", err)
		if manual {
			a.queueToast(fmtMsg(a.tr().ToastUpdateErr, err.Error()), feedback.ToastError)
		}
		return
	}
	if info == nil {
		if manual {
			a.queueToast(fmtMsg(a.tr().ToastUpToDate, version.Version), feedback.ToastSuccess)
		}
		return
	}
	a.mu.Lock()
	if a.update.phase >= updateDownloading { // another check was faster
		a.mu.Unlock()
		return
	}
	a.update.phase, a.update.info, a.update.pkg = updateFound, info, pkg
	a.update.open = a.update.open || manual
	a.mu.Unlock()
	a.Invalidate()
	if pkg != nil && !manual && a.eng.Config().AutoUpdate {
		a.installUpdate(false)
	}
}

// findUpdate returns the newer version, or nil. Its package is nil when this
// copy of the app cannot replace itself.
func findUpdate(can bool) (*updater.ReleaseInfo, *mygo.Update, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if can {
		pkg, err := mygo.Updater.Check(ctx)
		if err == nil && pkg == nil {
			return nil, nil, nil
		}
		if err == nil {
			tag := "v" + strings.TrimPrefix(pkg.Version, "v")
			return &updater.ReleaseInfo{
				TagName: tag, Body: pkg.Notes, HasUpdate: true, HTMLURL: version.RepoURL + "/releases/tag/" + tag,
			}, pkg, nil
		}
		// A release without update files can still be pointed at.
		log.Printf("[suture] update feed: %v", err)
	}
	info, err := updater.CheckLatest(ctx)
	if err != nil || !info.HasUpdate {
		return nil, nil, err
	}
	return info, nil, nil
}

// installUpdate downloads the version found and puts it in place of this one,
// which goes on running. The signature is checked against the key this build
// has.
func (a *App) installUpdate(manual bool) {
	a.mu.Lock()
	pkg := a.update.pkg
	if pkg == nil || a.update.phase != updateFound {
		a.mu.Unlock()
		return
	}
	a.update.phase, a.update.percent = updateDownloading, 0
	a.mu.Unlock()
	a.Invalidate()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	err := pkg.Install(ctx, func(done, total int64) {
		if total <= 0 {
			return
		}
		percent := int(done * 100 / total)
		a.mu.Lock()
		changed := percent != a.update.percent
		a.update.percent = percent
		a.mu.Unlock()
		if changed {
			a.Invalidate()
		}
	})
	a.mu.Lock()
	if err != nil {
		a.update.phase = updateFound
	} else {
		a.update.phase = updateReady
	}
	a.mu.Unlock()
	if err != nil {
		log.Printf("[suture] installing the update: %v", err)
		if manual {
			if errors.Is(err, context.DeadlineExceeded) {
				err = errors.New(a.tr().ErrConnection)
			}
			a.queueToast(fmtMsg(a.tr().UpdateFailed, err.Error()), feedback.ToastError)
		}
	}
	a.Invalidate()
}

// buildUpdateButton shows in the header that there is a new version.
func (a *App) buildUpdateButton(c *ui.Context) {
	a.mu.Lock()
	u := a.update
	a.mu.Unlock()
	m := a.tr()
	var label string
	switch u.phase {
	case updateNone:
		return
	case updateFound:
		label = fmtMsg(m.UpdateNew, u.info.TagName)
	case updateDownloading:
		label = fmtMsg(m.UpdateProgress, u.info.TagName, u.percent)
	case updateReady:
		label = fmtMsg(m.UpdateReady, u.info.TagName)
	}
	if action.Button(c, label, action.ButtonProps{Variant: action.Link, Size: theme.Small}).Shrink(0).Clicked() {
		a.mu.Lock()
		a.update.open = true
		a.mu.Unlock()
	}
}

func (a *App) buildUpdateModal(c *ui.Context, tk *theme.Tokens) {
	a.mu.Lock()
	u := a.update
	a.mu.Unlock()
	if u.info == nil {
		return
	}
	m, open := a.tr(), u.open
	okText, cancelText, hint := m.UpdateDownload, m.UpdateLater, fmtMsg(m.UpdateSubtitle, version.Version)
	switch {
	case u.phase == updateReady:
		okText, cancelText, hint = m.UpdateRestart, m.UpdateNextLaunch, m.UpdateReadyHint
	case u.phase == updateDownloading:
		okText, cancelText, hint = m.UpdateBackground, m.TransferClose, m.UpdateDownloading
	case u.pkg != nil:
		okText = m.UpdateInstall
	}
	ok := feedback.Modal(c, &open, feedback.ModalProps{
		Title: fmtMsg(m.UpdateTitle, u.info.TagName), OkText: okText, CancelText: cancelText,
	}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			ui.Text(c, hint).FontSize(13).LineHeight(1.6).TextColor(tk.TextSecondary)
			if u.phase == updateDownloading {
				feedback.Progress(c, float32(u.percent), feedback.ProgressProps{Size: theme.Small, ShowInfo: true}).FillWidth()
			}
			body := strings.TrimSpace(u.info.Body)
			if body == "" {
				body = u.info.Name
			}
			ui.Scroll(c).FillWidth().Height(260).Radius(8).Background(tk.BgLayout).Padding(14).Children(func() {
				ui.Text(c, body).FontSize(13).LineHeight(1.6).TextColor(tk.Text)
			})
		})
	})
	if ok {
		switch {
		case u.phase == updateReady:
			open = false
			mygo.App.Relaunch()
		case u.phase == updateDownloading:
			open = false
		case u.pkg != nil:
			go a.installUpdate(true) // the dialog goes on to show it
		default:
			open = false
			target := u.info.HTMLURL
			if target == "" {
				target = version.RepoURL + "/releases"
			}
			openURL(target)
		}
	}
	a.mu.Lock()
	a.update.open = open
	a.mu.Unlock()
}
