package clipboard

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/okysu/suture/internal/protocol"
)

func TestLazyClipboardImageAndFiles(t *testing.T) {
	tmpA := t.TempDir()
	tmpB := t.TempDir()

	// Create a sample file on Device A
	samplePath := filepath.Join(tmpA, "design-spec.pdf")
	sampleContent := bytes.Repeat([]byte("SUTURE-PDF-DATA-"), 20000) // ~320 KiB (> 1 chunk)
	if err := os.WriteFile(samplePath, sampleContent, 0o644); err != nil {
		t.Fatal(err)
	}

	var mgrA, mgrB *Manager

	mgrA = NewManager("dev-A", "Linux-Host", tmpA, 1024, true, TransportHooks{
		BroadcastOffer: func(offer protocol.ClipOffer) {
			mgrB.HandleRemoteOffer(offer)
		},
		SendChunk: func(_ string, chunk protocol.ClipChunk) error {
			mgrB.HandleChunk(chunk)
			return nil
		},
		SendError: func(_ string, clipErr protocol.ClipError) error {
			mgrB.HandleError(clipErr)
			return nil
		},
	})

	mgrB = NewManager("dev-B", "Win-Client", tmpB, 1024, true, TransportHooks{
		SendRequest: func(_ string, req protocol.ClipRequest) error {
			go mgrA.HandleRequest("dev-B", req)
			return nil
		},
	})

	// 1. Test Lazy Transfer for a large PNG image (should NOT be inlined in offer)
	fakePNG := bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A}, 50000) // 300 KiB
	offer, ok := mgrA.PublishLocalData(map[string][]byte{"image/png": fakePNG}, nil)
	if !ok {
		t.Fatalf("PublishLocalData failed")
	}
	if len(offer.InlineData) != 0 {
		t.Fatalf("expected image to use lazy transfer (no InlineData)")
	}

	// Device B pastes -> triggers Lazy Transfer
	gotPNG, err := mgrB.FetchFormat(offer.OfferID, "image/png")
	if err != nil {
		t.Fatalf("FetchFormat(image/png): %v", err)
	}
	if !bytes.Equal(gotPNG, fakePNG) {
		t.Fatalf("fetched PNG bytes mismatch (got %d want %d)", len(gotPNG), len(fakePNG))
	}

	// 2. Test Lazy Transfer for a file -> staged to Device B's temp staging dir
	fileOffer, ok := mgrA.PublishLocalData(nil, []string{samplePath})
	if !ok {
		t.Fatalf("PublishLocalData(file) failed")
	}
	stagedPaths, err := mgrB.FetchFiles(fileOffer.OfferID)
	if err != nil {
		t.Fatalf("FetchFiles: %v", err)
	}
	if len(stagedPaths) != 1 {
		t.Fatalf("expected 1 staged path, got %d", len(stagedPaths))
	}
	gotFile, err := os.ReadFile(stagedPaths[0])
	if err != nil {
		t.Fatalf("ReadFile staged: %v", err)
	}
	if !bytes.Equal(gotFile, sampleContent) {
		t.Fatalf("staged file content mismatch")
	}

	// 3. Test Lazy Transfer for a recursive folder with nested files
	folderRoot := filepath.Join(tmpA, "project-bundle")
	subDir := filepath.Join(folderRoot, "assets", "icons")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nestedFile := filepath.Join(subDir, "logo.txt")
	if err := os.WriteFile(nestedFile, []byte("suture-logo"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirOffer, ok := mgrA.PublishLocalData(nil, []string{folderRoot})
	if !ok {
		t.Fatalf("PublishLocalData(folder) failed")
	}
	stagedFolders, err := mgrB.FetchFiles(dirOffer.OfferID)
	if err != nil {
		t.Fatalf("FetchFiles(folder): %v", err)
	}
	if len(stagedFolders) != 1 || filepath.Base(stagedFolders[0]) != "project-bundle" {
		t.Fatalf("unexpected staged top folder: %v", stagedFolders)
	}
	gotNested, err := os.ReadFile(filepath.Join(stagedFolders[0], "assets", "icons", "logo.txt"))
	if err != nil || string(gotNested) != "suture-logo" {
		t.Fatalf("nested file mismatch: %q err=%v", string(gotNested), err)
	}
}
