package clipboard

import (
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"github.com/okysu/suture/internal/protocol"
)

// MyGoBridge connects Suture's Lazy Transfer Manager directly to MyGo's native
// OS clipboard watcher (mygo.Clipboard.OnChanged) and native delayed-rendering
// clipboard writer (mygo.Clipboard.Write + transfer.Lazy).
type MyGoBridge struct {
	mgr   *Manager
	unsub func()
}

// NewMyGoBridge creates a bridge bound to mgr. Call Start() after mygo.App.WhenReady.
func NewMyGoBridge(mgr *Manager) *MyGoBridge {
	return &MyGoBridge{mgr: mgr}
}

// Start registers the native OS clipboard change listener.
func (b *MyGoBridge) Start() {
	b.unsub = mygo.Clipboard.OnChanged(func() {
		if b.mgr.IsSuppressed() {
			return
		}
		go b.captureLocalClipboard()
	})
}

// Stop unsubscribes from OS clipboard notifications.
func (b *MyGoBridge) Stop() {
	if b.unsub != nil {
		b.unsub()
		b.unsub = nil
	}
}

func (b *MyGoBridge) captureLocalClipboard() {
	data, err := mygo.Clipboard.Read()
	if err != nil {
		return
	}
	concealed := isConcealed(mygo.Clipboard.AvailableFormats())
	formats := make(map[string][]byte)
	var filePaths []string
	seenPath := make(map[string]bool)

	for _, f := range data.Formats() {
		raw, err := data.Read(f)
		if err != nil || len(raw) == 0 {
			continue
		}
		// Handle both MyGo's cross-OS FileList (Windows CF_HDROP / macOS NSFilenames)
		// and standard Linux text/uri-list.
		if f == transfer.FileList || f == transfer.URIList {
			for _, p := range URIListToPaths(raw) {
				if !seenPath[p] {
					seenPath[p] = true
					filePaths = append(filePaths, p)
				}
			}
			continue
		}
		formats[string(f)] = raw
	}

	if concealed {
		b.mgr.PublishUnrecorded(formats, filePaths)
		return
	}
	b.mgr.PublishLocalData(formats, filePaths)
}

// isConcealed reports whether an app, such as a password manager, marked the
// clipboard as content that clipboard histories must not keep.
func isConcealed(formats []string) bool {
	for _, f := range formats {
		switch strings.ToLower(f) {
		case "excludeclipboardcontentfrommonitorprocessing", "org.nspasteboard.concealedtype", "x-kde-passwordmanagerhint":
			return true
		}
	}
	return false
}

// WriteAgain puts content of the history back on the system clipboard and
// offers it to peers, without recording it a second time.
func (b *MyGoBridge) WriteAgain(formats map[string][]byte, paths []string) error {
	var data transfer.Data
	if len(paths) > 0 {
		d, err := transfer.FileData(paths...)
		if err != nil {
			return err
		}
		data = d
	} else {
		var reps []transfer.Representation
		for f, raw := range formats {
			reps = append(reps, transfer.Bytes(transfer.Format(f), raw))
		}
		if len(reps) == 0 {
			return errors.New("clipboard: nothing to copy")
		}
		data = transfer.New(transfer.NewItem(reps...))
	}
	b.mgr.SuppressLocalCapture(800 * time.Millisecond)
	if err := mygo.Clipboard.Write(data); err != nil {
		return err
	}
	b.mgr.PublishUnrecorded(formats, paths)
	return nil
}

// ApplyRemoteOffer writes a peer's ClipOffer to the local OS clipboard using
// MyGo's native transfer.Lazy providers. Zero image/file bytes cross the network
// until the user actually presses Ctrl+V on this machine!
func (b *MyGoBridge) ApplyRemoteOffer(offer protocol.ClipOffer) error {
	var reps []transfer.Representation
	seenFmt := make(map[transfer.Format]bool)
	offerID := offer.OfferID

	addLazy := func(f transfer.Format, reqFmt string) {
		if seenFmt[f] {
			return
		}
		seenFmt[f] = true
		reps = append(reps, transfer.Lazy(f, func() ([]byte, error) {
			return b.mgr.FetchFormat(offerID, reqFmt)
		}))
	}

	for _, mime := range offer.Formats {
		// File offers: expose as transfer.FileList so MyGo registers BOTH Windows
		// CF_HDROP and Linux text/uri-list with delayed rendering!
		if mime == string(transfer.URIList) || mime == string(transfer.FileList) {
			addLazy(transfer.FileList, "text/uri-list")
			continue
		}

		f := transfer.Format(mime)
		if seenFmt[f] {
			continue
		}
		seenFmt[f] = true

		if offer.InlineFormat == mime && len(offer.InlineData) > 0 {
			inlineCopy := append([]byte(nil), offer.InlineData...)
			reps = append(reps, transfer.Bytes(f, inlineCopy))
			continue
		}

		m := mime
		reps = append(reps, transfer.Lazy(f, func() ([]byte, error) {
			return b.mgr.FetchFormat(offerID, m)
		}))
	}

	if len(reps) == 0 {
		return nil
	}

	b.mgr.SuppressLocalCapture(800 * time.Millisecond)
	return mygo.Clipboard.Write(transfer.New(transfer.NewItem(reps...)))
}

// CopyHubItem places a SuperHub item onto the local OS clipboard (fetching lazily if needed).
func (b *MyGoBridge) CopyHubItem(item *HubItem) error {
	b.mgr.SuppressLocalCapture(800 * time.Millisecond)
	if item.Meta.Kind == "files" && len(item.LocalPaths) > 0 {
		d, err := transfer.FileData(item.LocalPaths...)
		if err != nil {
			return err
		}
		return mygo.Clipboard.Write(d)
	}
	if len(item.LocalBytes) > 0 {
		return mygo.Clipboard.Write(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Format(item.Meta.MIME), item.LocalBytes),
		)))
	}
	itemID := item.Meta.ItemID
	mime := item.Meta.MIME
	f := transfer.Format(mime)
	if mime == string(transfer.URIList) {
		f = transfer.FileList
	}
	return mygo.Clipboard.Write(transfer.New(transfer.NewItem(
		transfer.Lazy(f, func() ([]byte, error) {
			return b.mgr.FetchFormat(itemID, mime)
		}),
	)))
}
