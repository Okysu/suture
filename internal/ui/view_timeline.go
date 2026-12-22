package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/overlay"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/history"
)

type filterID int

const (
	filterAll filterID = iota
	filterText
	filterLink
	filterImage
	filterFiles
	filterHub
)

func (f filterID) shows(e *history.Entry) bool {
	switch f {
	case filterText:
		return e.Kind == history.KindText
	case filterLink:
		return e.Kind == history.KindLink
	case filterImage:
		return e.Kind == history.KindImage
	case filterFiles:
		return e.Kind == history.KindFiles
	}
	return true
}

// timelineRow is a day's heading or a copy.
type timelineRow struct {
	day   string
	entry *history.Entry
}

// rowSet is the rows of one list, built again only when they may differ.
type rowSet struct {
	key  string
	rows []timelineRow
	hits int
}

type timelineState struct {
	query  string
	filter filterID
	search ui.Handle

	chosen string // the entry the arrow keys are on
	list   ui.ListState
	set    rowSet

	// Locating shows an entry in the whole timeline, among what was copied
	// around it, and keeps the search to go back to.
	located     string
	locatedList ui.ListState
	locatedSet  rowSet
	scroll      bool // to the located entry, once it is laid out

	revealed map[string]bool // likely passwords being shown
	copied   string          // the entry just copied, until copiedTo
	copiedTo time.Time
	thumbs   map[string]*ui.Bitmap // nil while loading, or when there is none
}

func newTimelineState() timelineState {
	return timelineState{revealed: map[string]bool{}, thumbs: map[string]*ui.Bitmap{}}
}

// fill brings the set up to date with the history.
func (s *rowSet) fill(a *App, query string, filter filterID, days bool) {
	now := time.Now()
	key := fmt.Sprint(a.eng.History().Version(), filter, days, a.isChinese(), now.YearDay(), query)
	if key == s.key {
		return
	}
	entries, _ := a.eng.History().All()
	terms := history.Terms(query)
	s.key, s.rows, s.hits = key, nil, 0
	last := ""
	for _, e := range entries {
		if !filter.shows(e) || len(terms) > 0 && !e.Matches(terms) {
			continue
		}
		if days {
			if d := a.dayLabel(time.UnixMilli(e.Time), now); d != last {
				last = d
				s.rows = append(s.rows, timelineRow{day: d})
			}
		}
		s.rows = append(s.rows, timelineRow{entry: e})
		s.hits++
	}
}

func (s *rowSet) index(id string) int {
	for i, r := range s.rows {
		if r.entry != nil && r.entry.ID == id {
			return i
		}
	}
	return -1
}

// step returns the entry delta entries away from id, or the first.
func (s *rowSet) step(id string, delta int) (string, int) {
	i := s.index(id)
	if i < 0 {
		i, delta = -1, 1
	}
	for j := i + delta; j >= 0 && j < len(s.rows); j += delta {
		if e := s.rows[j].entry; e != nil {
			return e.ID, j
		}
	}
	return id, max(i, 0)
}

func (s *rowSet) bind(list *ui.ListState) {
	list.Key = func(i int) any {
		if e := s.rows[i].entry; e != nil {
			return e.ID
		}
		return "day " + s.rows[i].day
	}
	list.Header = func(i int) bool { return s.rows[i].entry == nil }
}

func (a *App) setQuery(q string) {
	t := &a.timeline
	t.query = q
	t.located, t.chosen = "", ""
	t.list = ui.ListState{}
	if t.filter == filterHub {
		t.filter = filterAll
	}
}

// locate shows an entry among what was copied before and after it.
func (a *App) locate(id string) {
	t := &a.timeline
	if a.eng.History().Get(id) == nil {
		return
	}
	a.page = pageHistory
	t.located, t.chosen = id, id
	t.locatedList = ui.ListState{}
	t.scroll = true
}

func (a *App) leaveLocated() {
	a.timeline.located = ""
	if a.timeline.query == "" {
		a.timeline.chosen = ""
		a.timeline.list = ui.ListState{}
	}
}

// searchBox is the look shared by the header's search and the shelf's input.
func searchBox(c *ui.Context, tk *theme.Tokens, icon *ui.SVG, value *string, handle *ui.Handle, placeholder string, after func()) ui.Element {
	box := ui.Row(c).FillWidth().Height(36).Padding(0, 6, 0, 12).Gap(9).Radius(9).AlignItems(ui.Center).
		Background(tk.BgElevated).Transition(colorFade)
	var input ui.Element
	box.Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(tk.TextTertiary)
		input = ui.TextInputBase(c, value).Grow(1).FocusRing(false).FontSize(14).TextColor(tk.Text).
			Placeholder(placeholder).PlaceholderColor(tk.TextTertiary).Label(placeholder)
		if handle != nil {
			input.Bind(handle)
		}
		if after != nil {
			after()
		}
	})
	if input.Focused() {
		box.Border(1, tk.Primary).Shadow(0, 0, 0, 3, tk.PrimaryBg)
	} else {
		box.Border(1, tk.Border)
	}
	return input
}

func (a *App) buildSearchBox(c *ui.Context, tk *theme.Tokens) {
	t, m := &a.timeline, a.tr()
	q := t.query
	input := searchBox(c, tk, lucide.Search(), &q, &t.search, m.Search, func() {
		if t.query != "" {
			if quietButton(c, tk, m.Clear, false, false).Clicked() {
				a.setQuery("")
				q = ""
				t.search.Focus()
			}
		} else {
			display.Hotkey(c, "mod+f", display.HotkeyProps{Size: theme.Small}).Margin(0, 6, 0, 0)
		}
	})
	if input.Changed() && q != t.query {
		a.setQuery(q)
	}
	if input.Submitted() {
		if id := a.currentEntry(); id != "" {
			a.copyEntry(id)
		}
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyF, func() {
		t.search.Focus()
		t.search.SelectAll()
	})
}

// currentEntry is the one the keys act on: the chosen, or the first result.
func (a *App) currentEntry() string {
	t := &a.timeline
	if t.chosen != "" {
		return t.chosen
	}
	if t.query != "" {
		id, _ := t.set.step("", 1)
		return id
	}
	return ""
}

func (a *App) buildTimeline(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot, cfg *config.Config) {
	t, m := &a.timeline, a.tr()
	if t.located != "" && a.eng.History().Get(t.located) == nil {
		a.leaveLocated()
	}
	set, list := &t.set, &t.list
	if t.located != "" {
		set, list = &t.locatedSet, &t.locatedList
		set.fill(a, "", filterAll, true)
	} else if t.filter != filterHub {
		set.fill(a, t.query, t.filter, true)
	}

	move := func(delta int) {
		id, row := set.step(t.chosen, delta)
		t.chosen = id
		list.ScrollIntoView(row)
	}
	if t.filter != filterHub || t.located != "" {
		c.OnWindowShortcut(0, ui.KeyDown, func() { move(1) })
		c.OnWindowShortcut(0, ui.KeyUp, func() { move(-1) })
	}
	if !t.search.Focused(c) && t.chosen != "" { // the search box takes Enter itself
		c.OnWindowShortcut(0, ui.KeyEnter, func() { a.copyEntry(t.chosen) })
	}
	if mods, key, ok := display.HotkeyBinding(cfg.LocateShortcut, display.HotkeyAuto); ok {
		c.OnWindowShortcut(mods, key, func() {
			if id := a.currentEntry(); id != "" {
				a.locate(id)
			}
		})
	}
	if t.located != "" || t.query != "" {
		c.OnWindowShortcut(0, ui.KeyEscape, func() {
			if t.located != "" {
				a.leaveLocated()
			} else {
				a.setQuery("")
			}
		})
	}

	ui.Row(c).FillWidth().Height(54).Shrink(0).Padding(0, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		if t.located != "" {
			label := m.BackToResults
			if t.query == "" {
				label = m.BackToTop
			}
			if iconButton(c, tk, lucide.ArrowLeft(), label).Clicked() {
				a.leaveLocated()
			}
			ui.Text(c, m.Located).FontSize(13).TextColor(tk.TextSecondary).SingleLine()
			return
		}
		ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			labels := []string{m.FilterAll, m.FilterText, m.FilterLink, m.FilterImage, m.FilterFiles, m.FilterHub}
			for i, label := range labels {
				f := filterID(i)
				if f == filterHub {
					ui.Box(c).Size(1, 16).Background(tk.Border).Margin(0, 8)
					if n := len(snap.HubItems); n > 0 {
						label = fmt.Sprintf("%s %d", label, n)
					}
				}
				if tab(c, tk, label, nil, t.filter == f).Clicked() {
					if f == filterHub && t.query != "" {
						a.setQuery("")
					}
					t.filter, t.chosen = f, ""
					t.list = ui.ListState{}
				}
			}
		})
		if t.query != "" && set.hits > 0 {
			ui.Text(c, fmtMsg(m.FoundCount, set.hits)).FontSize(12).TextColor(tk.TextSecondary).
				Grow(1).MinWidth(0).TextAlign(ui.End).SingleLine()
		}
	})

	if t.filter == filterHub && t.located == "" {
		a.buildShelf(c, tk, snap)
		return
	}

	if len(set.rows) == 0 {
		switch {
		case t.query != "":
			empty(c, tk, lucide.Search(), m.NoMatch, m.NoMatchHint)
		case t.filter != filterAll:
			empty(c, tk, lucide.Clipboard(), m.EmptyKind, "")
		default:
			empty(c, tk, lucide.Clipboard(), m.EmptyTitle, m.EmptyHint)
		}
	} else {
		set.bind(list)
		terms := history.Terms(t.query)
		if t.located != "" {
			terms = nil
			if t.scroll {
				t.scroll = false
				list.ScrollTo(set.index(t.located), ui.Center)
			}
		}
		ui.List(c, list, len(set.rows), func(i int) {
			if i >= len(set.rows) {
				return
			}
			row := set.rows[i]
			if row.entry == nil {
				ui.Row(c).FillWidth().Height(32).Padding(0, 12).AlignItems(ui.Center).Background(tk.BgContainer).Children(func() {
					ui.Text(c, row.day).FontSize(12).FontWeight(600).TextColor(tk.TextSecondary)
				})
				return
			}
			a.entryRow(c, tk, cfg, row.entry, terms)
		}).FillWidth().Grow(1).MinHeight(0).Padding(0, 12, 12, 12)
	}
	a.buildTransfers(c, tk, snap)
}

// entryRow shows a copy and what can be done with it.
func (a *App) entryRow(c *ui.Context, tk *theme.Tokens, cfg *config.Config, e *history.Entry, terms []string) {
	t, m := &a.timeline, a.tr()
	row := ui.Row(c).FillWidth().Padding(8, 10, 8, 12).Gap(14).Radius(10).AlignItems(ui.Center).Transition(colorFade)
	hover := row.Hovered()
	chosen := t.chosen == e.ID
	switch {
	case t.located == e.ID:
		row.Background(tk.PrimaryBg).Border(1, tk.Primary)
	case chosen:
		row.Background(tk.FillSecondary).Border(1, tk.Border)
	case hover:
		row.Background(tk.FillTertiary).Border(1, ui.Transparent)
	default:
		row.Border(1, ui.Transparent)
	}

	hidden := e.Secret && cfg.MaskSecrets && !t.revealed[e.ID]
	row.Children(func() {
		ui.Text(c, time.UnixMilli(e.Time).Format("15:04")).Width(38).Shrink(0).
			FontSize(12).FontFeatures("tnum").TextColor(tk.TextTertiary)
		a.entryMark(c, tk, e, 36)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			title := a.entryTitle(e)
			switch {
			case hidden:
				ui.Text(c, "••••••••••").FontSize(14).TextColor(tk.TextSecondary).SingleLine()
			case len(terms) > 0:
				ui.RichText(c, highlight(excerpt(e, title, terms), terms, tk)...).FontSize(14).TextColor(tk.Text).SingleLine()
			default:
				ui.Text(c, title).FontSize(14).TextColor(tk.Text).SingleLine()
			}
			ui.Text(c, a.entryMeta(e, hidden)).FontSize(12).TextColor(tk.TextSecondary).SingleLine()
		})

		ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
			if e.Secret && cfg.MaskSecrets {
				label := m.Show
				if !hidden {
					label = m.Hide
				}
				if quietButton(c, tk, label, hover || chosen, false).Clicked() {
					t.revealed[e.ID] = hidden
				}
			}
			label := m.Copy
			if t.copied == e.ID && time.Now().Before(t.copiedTo) {
				label = m.Copied
				c.After(time.Until(t.copiedTo) + 10*time.Millisecond)
			}
			if quietButton(c, tk, label, hover || chosen, false).Clicked() {
				a.copyEntry(e.ID)
			}
			if len(terms) > 0 {
				if quietButton(c, tk, m.Locate, true, true).Clicked() {
					a.locate(e.ID)
				}
			}
		})
	})

	items := []overlay.MenuItem{{Key: "copy", Label: m.Copy, Icon: lucide.Copy()}}
	if t.located != e.ID {
		items = append(items, overlay.MenuItem{Key: "locate", Label: m.Locate, Icon: lucide.LocateFixed(), Hotkey: cfg.LocateShortcut})
	}
	if e.Kind == history.KindLink {
		items = append(items, overlay.MenuItem{Key: "open", Label: m.OpenLink, Icon: lucide.Link()})
	}
	if e.Kind == history.KindFiles && len(e.Paths) > 0 {
		items = append(items, overlay.MenuItem{Key: "folder", Label: m.OpenFolder, Icon: lucide.FolderOpen()})
	}
	items = append(items,
		overlay.MenuItem{Key: "pin", Label: m.PinHub, Icon: lucide.Layers()},
		overlay.MenuItem{Divider: true},
		overlay.MenuItem{Key: "delete", Label: m.Delete, Icon: lucide.Trash2(), Danger: true})
	switch overlay.ContextMenu(c, row, overlay.DropdownMenuProps{Items: items}) {
	case "copy":
		a.copyEntry(e.ID)
	case "locate":
		a.locate(e.ID)
	case "open":
		openURL(strings.TrimSpace(e.Text))
	case "folder":
		openFolder(filepath.Dir(e.Paths[0]))
	case "pin":
		a.background(func() error { return a.eng.PinFromHistory(e.ID) }, func(err error) {
			if err != nil {
				a.queueToast(a.entryError(e, err), feedback.ToastError)
				return
			}
			a.queueToast(m.ToastPinned, feedback.ToastSuccess)
		})
	case "delete":
		a.eng.History().Delete(e.ID)
	}
	if row.Clicked() {
		t.chosen = e.ID
	}
	if row.DoubleClicked() {
		a.copyEntry(e.ID)
	}
}

// entryMark is an image's thumbnail, or the icon of the kind.
func (a *App) entryMark(c *ui.Context, tk *theme.Tokens, e *history.Entry, size float32) {
	box := ui.Box(c).Size(size, size).Radius(8).Shrink(0).Background(tk.FillTertiary).Center().Clip()
	if e.HasThumb {
		if b := a.thumb(e.ID); b != nil {
			box.Children(func() { ui.Image(c, b).Size(size, size).Fit(ui.Cover) })
			return
		}
	}
	icon := lucide.Type()
	switch {
	case e.Secret:
		icon = lucide.KeyRound()
	case e.Kind == history.KindLink:
		icon = lucide.Link()
	case e.Kind == history.KindImage:
		icon = lucide.Image()
	case e.Kind == history.KindFiles:
		icon = lucide.File()
		if len(e.Files) > 1 {
			icon = lucide.Files()
		}
	}
	box.Children(func() { ui.Icon(c, icon).FontSize(size * 0.42).TextColor(tk.TextTertiary) })
}

func (a *App) thumb(id string) *ui.Bitmap {
	t := &a.timeline
	if b, ok := t.thumbs[id]; ok {
		return b
	}
	if len(t.thumbs) > 400 {
		clear(t.thumbs)
	}
	t.thumbs[id] = nil
	var b *ui.Bitmap
	a.background(func() error {
		data, err := a.eng.History().Thumb(id)
		if err == nil {
			b, err = ui.DecodeBitmapScaled(data, 192)
		}
		return err
	}, func(err error) {
		if err == nil {
			t.thumbs[id] = b
		}
	})
	return t.thumbs[id]
}

func (a *App) entryTitle(e *history.Entry) string {
	m := a.tr()
	switch e.Kind {
	case history.KindImage:
		if e.Width == 0 {
			return m.ImageUnsized
		}
		return fmtMsg(m.ImageTitle, e.Width, e.Height)
	case history.KindFiles:
		switch len(e.Files) {
		case 0:
			return m.FilterFiles
		case 1:
			return e.Files[0]
		}
		return fmtMsg(m.FilesTitle, e.Files[0], len(e.Files))
	}
	return oneLine(e.Text, 600)
}

func (a *App) entryMeta(e *history.Entry, hidden bool) string {
	m := a.tr()
	from := m.FromHere
	if !e.Local {
		from = fmtMsg(m.FromDevice, e.SourceName)
	}
	if hidden {
		return m.SecretMeta + " · " + from
	}
	kind := m.FilterText
	switch e.Kind {
	case history.KindLink:
		kind = strings.TrimSuffix(m.FilterLink, "s")
	case history.KindImage:
		kind = strings.TrimSuffix(m.FilterImage, "s")
	case history.KindFiles:
		kind = m.FilterFiles
	}
	if e.Size > 0 && (e.Kind == history.KindImage || e.Kind == history.KindFiles) {
		kind += " · " + formatSize(e.Size)
	}
	return kind + " · " + from
}

func (a *App) entryError(e *history.Entry, err error) string {
	m := a.tr()
	switch {
	case errors.Is(err, engine.ErrSourceOffline):
		return fmtMsg(m.ErrOffline, e.SourceName)
	case errors.Is(err, history.ErrNoData):
		return m.ErrGone
	}
	return fmtMsg(m.ToastFail, err.Error())
}

func (a *App) copyEntry(id string) {
	e := a.eng.History().Get(id)
	if e == nil {
		return
	}
	a.background(func() error { return a.eng.CopyFromHistory(id) }, func(err error) {
		if err != nil {
			a.queueToast(a.entryError(e, err), feedback.ToastError)
			return
		}
		a.timeline.copied, a.timeline.copiedTo = id, time.Now().Add(1200*time.Millisecond)
	})
}

// buildTransfers shows content on its way from other devices.
func (a *App) buildTransfers(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	for _, tr := range snap.Transfers {
		if tr.Completed || tr.Error != "" || time.Since(tr.StartedAt) > 10*time.Minute {
			continue
		}
		name := tr.FileName
		if name == "" {
			name = a.tr().FetchingItem
		}
		ui.Row(c).Key(tr.RequestID).FillWidth().Height(40).Shrink(0).Padding(0, 20).Gap(14).AlignItems(ui.Center).
			Background(tk.BgLayout).BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderSecondary).Children(func() {
			ui.Text(c, fmtMsg(a.tr().Fetching, name)).FontSize(12).TextColor(tk.TextSecondary).SingleLine().MaxWidth(320)
			ui.Box(c).Grow(1).Children(func() {
				percent := float32(0)
				if tr.TotalBytes > 0 {
					percent = float32(tr.BytesDone) / float32(tr.TotalBytes) * 100
				}
				feedback.Progress(c, percent, feedback.ProgressProps{Size: theme.Small}).FillWidth()
			})
			ui.Text(c, formatSize(tr.BytesDone)).FontSize(12).FontFeatures("tnum").TextColor(tk.TextTertiary)
		})
	}
}

// oneLine puts a text on one line, from its start to about limit bytes.
func oneLine(s string, limit int) string {
	if len(s) > limit {
		s = strings.ToValidUTF8(s[:limit], "")
	}
	return strings.Join(strings.Fields(s), " ")
}

// excerpt returns the part of a long text where a search term is.
func excerpt(e *history.Entry, title string, terms []string) string {
	if e.Kind != history.KindText && e.Kind != history.KindLink {
		return title
	}
	const lead, length = 24, 240
	runes := []rune(oneLine(e.Text, len(e.Text)))
	at := -1
	for _, term := range terms {
		if i := indexFold(runes, []rune(term), 0); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	start := 0
	if at > 48 {
		start = at - lead
	}
	out := string(runes[start:min(len(runes), start+length)])
	if start > 0 {
		out = "…" + out
	}
	return out
}

func indexFold(s, lower []rune, from int) int {
	for i := from; i+len(lower) <= len(s); i++ {
		j := 0
		for j < len(lower) && unicode.ToLower(s[i+j]) == lower[j] {
			j++
		}
		if j == len(lower) {
			return i
		}
	}
	return -1
}

// highlight marks the search terms in a text.
func highlight(text string, terms []string, tk *theme.Tokens) []ui.Span {
	// An amber marker, translucent so that it suits light and dark.
	marker := ui.Hex("#f0a030").Alpha(0.42)
	runes := []rune(text)
	marked := make([]bool, len(runes))
	for _, term := range terms {
		word := []rune(term)
		for i := indexFold(runes, word, 0); i >= 0; i = indexFold(runes, word, i+len(word)) {
			for j := range word {
				marked[i+j] = true
			}
		}
	}
	var spans []ui.Span
	for i := 0; i < len(runes); {
		j := i
		for j < len(runes) && marked[j] == marked[i] {
			j++
		}
		s := ui.Span{Text: string(runes[i:j])}
		if marked[i] {
			s.Background, s.Radius, s.Weight = marker, 3, 600
		}
		spans = append(spans, s)
		i = j
	}
	if spans == nil {
		spans = []ui.Span{{Text: ""}}
	}
	return spans
}
