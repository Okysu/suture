package history

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var key = bytes.Repeat([]byte{7}, KeySize)

func text(id, s string) (Entry, []byte) {
	return Entry{ID: id, Kind: KindText, SourceName: "PC", Local: true}, []byte(s)
}

func pngBytes(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func TestLooksSecret(t *testing.T) {
	for _, s := range []string{"Demo-Pass-1234", "hunter2!x9", "ghp_abcdefghijklmnop1234", "aB3dE5fG7h"} {
		if !LooksSecret(s) {
			t.Errorf("%q should be masked", s)
		}
	}
	for _, s := range []string{"demo-admin@example.com", "https://example.com/A1b2", "203.0.113.24", "sudo systemctl restart nginx",
		"550e8400-e29b-41d4-a716-446655440000", "SF0000000000", "README-v2.md", "会议改到周四下午3点A", `C:\Users\Me1`, "npm-run-build2", "short1A"} {
		if LooksSecret(s) {
			t.Errorf("%q should stay readable", s)
		}
	}
}

func TestSearchKeepsTimelineAround(t *testing.T) {
	s := New(0, nil)
	for i, v := range []string{"login page", "Admin@example.com", "Demo-Pass-1234"} {
		s.Add(text(string(rune('a'+i)), v))
	}
	all, _ := s.All()
	hit := -1
	for i, e := range all {
		if e.Matches(Terms("ADMIN@")) {
			hit = i
		}
	}
	if hit != 1 || all[0].Text != "Demo-Pass-1234" || !all[0].Secret {
		t.Fatalf("hit %d in %d entries", hit, len(all))
	}
}

func TestPersistEncrypted(t *testing.T) {
	dir := t.TempDir()
	s := New(0, nil)
	s.Add(text("early", "copied before Open"))
	if err := s.Open(dir, key); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("长文本 ", 20000)
	s.Add(text("long", long))
	img := pngBytes(600, 300)
	s.Add(Entry{ID: "img", Kind: KindImage, MIME: "image/png"}, img)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if bytes.Contains(b, []byte("copied before")) || bytes.Contains(b, []byte("长文本")) || bytes.Contains(b, []byte("PNG")) {
			t.Errorf("%s holds plain content", f)
		}
	}

	r := New(0, nil)
	if err := r.Open(dir, key); err != nil {
		t.Fatal(err)
	}
	if all, _ := r.All(); len(all) != 3 || all[2].Text != "copied before Open" {
		t.Fatalf("got %d entries", len(all))
	}
	if b, err := r.Data("long"); err != nil || string(b) != long {
		t.Errorf("long text: %d bytes, %v", len(b), err)
	}
	if b, err := r.Data("img"); err != nil || !bytes.Equal(b, img) {
		t.Errorf("image: %v", err)
	}
	if e := r.Get("img"); e.Width != 600 || !e.HasThumb {
		t.Errorf("image entry %+v", e)
	}
	r.Delete("img")
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "img*")); len(left) != 0 {
		t.Errorf("deleted image left %v", left)
	}
	if err := r.Clear(); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.blob")); len(left) != 0 {
		t.Errorf("clear left %v", left)
	}
}

func TestWrongKeyKeepsFile(t *testing.T) {
	dir := t.TempDir()
	s := New(0, nil)
	_ = s.Open(dir, key)
	s.Add(text("a", "hello"))
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	other := New(0, nil)
	if err := other.Open(dir, bytes.Repeat([]byte{9}, KeySize)); err != nil {
		t.Fatal(err)
	}
	if kept, _ := filepath.Glob(filepath.Join(dir, "*.unreadable-*")); len(kept) != 1 {
		t.Errorf("unreadable history was not kept: %v", kept)
	}
}

func TestRetention(t *testing.T) {
	s := New(24*time.Hour, nil)
	old, d := text("old", "old")
	old.Time = time.Now().Add(-48 * time.Hour).UnixMilli()
	s.Add(old, d)
	s.Add(text("new", "new"))
	if all, _ := s.All(); len(all) != 1 || all[0].ID != "new" {
		t.Errorf("kept %d entries", len(all))
	}
}

func TestDetachDeletesFiles(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(other, []byte("mine"), 0o600)
	s := New(0, nil)
	_ = s.Open(dir, key)
	s.Add(text("a", "hello"))
	_ = s.Flush()
	if err := s.Detach(); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 1 || left[0] != other {
		t.Errorf("left %v", left)
	}
	if s.Get("a") == nil || s.Persistent() {
		t.Error("the running timeline should stay in memory")
	}
}

func TestFillRemote(t *testing.T) {
	s := New(0, nil)
	s.Add(Entry{ID: "r", Kind: KindText, Text: "start...", Partial: true}, nil)
	if _, err := s.Data("r"); err == nil {
		t.Error("a partial text has no data")
	}
	s.Fill("r", []byte("start and end"), nil)
	if b, err := s.Data("r"); err != nil || string(b) != "start and end" {
		t.Errorf("%q, %v", b, err)
	}
}
