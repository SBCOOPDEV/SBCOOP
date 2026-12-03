package main

// Patch notes shown on the Home screen: the notes of the GitHub releases of
// SBCOOPDEV/SBCOOP (read with the public GitHub API, once per hour at most),
// kept on disk for offline use, with built-in notes until the first release.

import (
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"sbcoop/launcher/internal/update"
)

const (
	releasesAPI  = "https://api.github.com/repos/SBCOOPDEV/SBCOOP/releases?per_page=10"
	releasesPage = "https://github.com/SBCOOPDEV/SBCOOP/releases"
	notesMaxAge  = time.Hour
)

//go:embed notes_builtin.md
var builtinNotes string

const builtinNotesVersion = "0.0.2"

type ghRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
	HTMLURL     string `json:"html_url"`
}

type notesCache struct {
	Fetched  time.Time   `json:"fetched"`
	Releases []ghRelease `json:"releases"`
}

type newsView struct {
	Title    string `json:"title"`
	Version  string `json:"version"`
	Markdown string `json:"markdown"`
	Date     string `json:"date"`
	Source   string `json:"source"` // github, builtin
	URL      string `json:"url"`
}

type notesStore struct {
	mu       sync.Mutex
	path     string
	cache    notesCache
	fetching bool
	fetch    func() ([]ghRelease, error)
}

func newNotesStore(dataDir string) *notesStore {
	s := &notesStore{path: filepath.Join(dataDir, "cache", "releases.json"), fetch: fetchReleases}
	if data, err := os.ReadFile(s.path); err == nil {
		json.Unmarshal(data, &s.cache)
	}
	return s
}

func fetchReleases() ([]ghRelease, error) {
	data, err := update.Get(releasesAPI, 2<<20)
	if err != nil {
		return nil, err
	}
	var rel []ghRelease
	if err := json.Unmarshal(data, &rel); err != nil {
		return nil, err
	}
	return rel, nil
}

// Refresh reads the releases again if the copy is older than maxAge (in the
// background when wait is false).
func (s *notesStore) refresh(maxAge time.Duration, wait bool) {
	s.mu.Lock()
	if s.fetching || time.Since(s.cache.Fetched) < maxAge {
		s.mu.Unlock()
		return
	}
	s.fetching = true
	s.mu.Unlock()
	do := func() {
		rel, err := s.fetch()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.fetching = false
		if err != nil {
			return
		}
		s.cache = notesCache{Fetched: time.Now(), Releases: rel}
		if data, err := json.Marshal(s.cache); err == nil {
			os.MkdirAll(filepath.Dir(s.path), 0o755)
			os.WriteFile(s.path, data, 0o644)
		}
	}
	if wait {
		do()
	} else {
		go do()
	}
}

// News for a channel: the newest release (stable: not a pre-release).
func (s *notesStore) news(channel string) newsView {
	s.mu.Lock()
	rels := append([]ghRelease(nil), s.cache.Releases...)
	s.mu.Unlock()
	for _, r := range rels {
		if r.Draft || (r.Prerelease && channel != "beta") {
			continue
		}
		title := r.Name
		if title == "" {
			title = r.TagName
		}
		date := ""
		if t, err := time.Parse(time.RFC3339, r.PublishedAt); err == nil {
			date = t.Local().Format("2 Jan 2006")
		}
		url := r.HTMLURL
		if len(url) < len(releasesPage) || url[:len(releasesPage)] != releasesPage {
			url = releasesPage
		}
		return newsView{Title: title, Version: r.TagName, Markdown: r.Body, Date: date, Source: "github", URL: url}
	}
	return newsView{Title: "SB COOP " + builtinNotesVersion, Version: builtinNotesVersion, Markdown: builtinNotes,
		Source: "builtin", URL: releasesPage}
}
