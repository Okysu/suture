// Package history keeps the clipboard timeline: what was copied, when, and on
// which device. It is searchable and, with a key, stored encrypted on disk.
package history

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Kind is what an entry holds.
type Kind string

const (
	KindText  Kind = "text"
	KindLink  Kind = "link"
	KindImage Kind = "image"
	KindFiles Kind = "files"
)

// maxInlineText is the longest text kept in the index; longer texts keep their
// start there, for the list and search, and the whole in a blob.
const maxInlineText = 32 * 1024

// Entry is one copy. Entries handed out by a Store are read-only.
type Entry struct {
	ID         string   `json:"id"` // the clipboard offer's ID
	Time       int64    `json:"t"`  // Unix milliseconds, by this device's clock
	SourceID   string   `json:"src"`
	SourceName string   `json:"name"`
	Local      bool     `json:"local,omitempty"`
	Kind       Kind     `json:"kind"`
	Text       string   `json:"text,omitempty"`
	Partial    bool     `json:"partial,omitempty"` // Text is not the whole text
	MIME       string   `json:"mime,omitempty"`    // of the blob, or of a remote image
	Width      int      `json:"w,omitempty"`
	Height     int      `json:"h,omitempty"`
	Files      []string `json:"files,omitempty"` // names of the copied files and folders
	Paths      []string `json:"paths,omitempty"` // where they are on this device
	Size       int64    `json:"size,omitempty"`
	Secret     bool     `json:"secret,omitempty"` // looks like a password or token
	BlobSize   int64    `json:"blob,omitempty"`   // 0 when the data is not kept here
	HasThumb   bool     `json:"thumb,omitempty"`

	lower string // what Search looks in
}

func (e *Entry) index() {
	e.lower = strings.ToLower(e.Text + "\n" + strings.Join(e.Files, "\n") + "\n" + e.SourceName)
}

// Matches reports whether every word of the query is in the entry. The query
// must be lower case, as Terms returns it.
func (e *Entry) Matches(terms []string) bool {
	for _, t := range terms {
		if !strings.Contains(e.lower, t) {
			return false
		}
	}
	return len(terms) > 0
}

// Terms splits a search query into the words Matches takes.
func Terms(query string) []string { return strings.Fields(strings.ToLower(query)) }

// ClassifyText tells a link from other text.
func ClassifyText(s string) Kind {
	s = strings.TrimSpace(s)
	if len(s) > 2048 || strings.ContainsAny(s, " \t\r\n") {
		return KindText
	}
	u, err := url.Parse(s)
	if err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ftp") {
		return KindLink
	}
	return KindText
}

var (
	tokenPrefix = regexp.MustCompile(`^(sk-|pk-|ghp_|gho_|ghs_|github_pat_|glpat-|xox[abprs]-|AKIA|AIza|eyJ)[\w.\-]{12,}$`)
	uuidLike    = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	emailLike   = regexp.MustCompile(`^[\w.+\-]+@[\w\-]+(\.[\w\-]+)+$`)
	// ident.Ident, file.ext, pkg/path: names rather than passwords.
	dottedName = regexp.MustCompile(`^[\w\-]+(\.[A-Za-z][\w\-]*)+$`)
)

// LooksSecret guesses whether a text is a password or access token. It only
// decides what the list masks, so it favors plain words staying readable.
func LooksSecret(s string) bool {
	s = strings.TrimSpace(s)
	if tokenPrefix.MatchString(s) {
		return true
	}
	n := len([]rune(s))
	if n < 8 || n > 64 || strings.ContainsAny(s, " \t\r\n") || strings.Contains(s, "://") ||
		strings.Contains(s, "()") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "~/") ||
		filepath.VolumeName(s) != "" || strings.Contains(s, `:\`) ||
		uuidLike.MatchString(s) || emailLike.MatchString(s) || dottedName.MatchString(s) {
		return false
	}
	var lower, upper, digit, strong bool
	for _, r := range s {
		switch {
		case r > unicode.MaxASCII:
			return false // passwords are typed in ASCII; prose in other scripts is not one
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		case strings.ContainsRune("!@#$%^&*+=?~", r):
			strong = true
		}
	}
	return digit && (lower && upper || (lower || upper) && strong)
}
