package gateway

// Gateway side of the gift art copies written by the Telegram worker
// (services/tg-ingest/falcn_tg_ingest/media_mirror.py). The directory holds
// files named by Telegram document id and small JSON indexes by gift id.

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	mediaCredit      = "Gift artwork © Telegram and gift issuers."
	mediaPerSecond   = 50
	mediaBurst       = 300
	mediaCacheHeader = "public, max-age=86400"
)

var (
	mediaFileName = regexp.MustCompile(`^([0-9]{1,20})\.(tgs|json|webp|png|jpg)$`)
	mediaDigits   = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// MediaURLs are paths under the API address.
type MediaURLs struct {
	TGS   string  `json:"tgs_url"`
	JSON  string  `json:"json_url"`
	Image *string `json:"image_url"`
}

// OriginalGiftMedia is a plain (not collectible) gift and its sticker.
type OriginalGiftMedia struct {
	GiftID  string    `json:"gift_id"`
	Title   string    `json:"title"`
	Stars   string    `json:"stars"`
	Limited bool      `json:"limited"`
	SoldOut bool      `json:"sold_out"`
	Media   MediaURLs `json:"media"`
}

type mediaEntry struct {
	Name    string `json:"name"`
	GiftID  string `json:"gift_id"`
	Title   string `json:"title"`
	Stars   string `json:"stars"`
	Limited bool   `json:"limited"`
	SoldOut bool   `json:"sold_out"`
	File    string `json:"file"`
	Image   string `json:"image"`
}

type mediaIndex struct {
	ObservedAt string       `json:"observed_at"`
	Gifts      []mediaEntry `json:"gifts"`
	Model      []mediaEntry `json:"model"`
	Pattern    []mediaEntry `json:"pattern"`
}

type cachedMediaIndex struct {
	modified time.Time
	size     int64
	index    mediaIndex
}

type mediaLibrary struct {
	dir    string
	mu     sync.Mutex
	cache  map[string]cachedMediaIndex
	bucket tokenBucket
}

func newMediaLibrary(dir string) *mediaLibrary {
	return &mediaLibrary{dir: dir, cache: map[string]cachedMediaIndex{}}
}

// index reads index/<name>.json, keeping it until the file changes. A missing
// file is an empty index: that art has not been copied yet.
func (l *mediaLibrary) index(name string) (mediaIndex, error) {
	path := filepath.Join(l.dir, "index", name+".json")
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return mediaIndex{}, nil
	}
	if err != nil {
		return mediaIndex{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if hit, ok := l.cache[name]; ok && hit.modified.Equal(info.ModTime()) && hit.size == info.Size() {
		return hit.index, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return mediaIndex{}, err
	}
	var index mediaIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return mediaIndex{}, err
	}
	l.cache[name] = cachedMediaIndex{info.ModTime(), info.Size(), index}
	return index, nil
}

// blocked applies the takedown list: one document id a line.
func (l *mediaLibrary) blocked() []string {
	data, err := os.ReadFile(filepath.Join(l.dir, "blocked.txt"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(data))
}

func (e mediaEntry) usable(blocked []string) bool {
	return mediaDigits.MatchString(e.File) && !slices.Contains(blocked, e.File)
}

func (e mediaEntry) urls() MediaURLs {
	base := "/v1/media/files/" + e.File + "."
	urls := MediaURLs{TGS: base + "tgs", JSON: base + "json"}
	if e.Image == "webp" || e.Image == "png" || e.Image == "jpg" {
		image := base + e.Image
		urls.Image = &image
	}
	return urls
}

// traitMedia maps model and pattern names to their copied art.
func (l *mediaLibrary) traitMedia(giftID string) map[[2]string]MediaURLs {
	found := map[[2]string]MediaURLs{}
	if !mediaDigits.MatchString(giftID) {
		return found
	}
	index, err := l.index(giftID)
	if err != nil {
		return found
	}
	blocked := l.blocked()
	for kind, entries := range map[string][]mediaEntry{"model": index.Model, "pattern": index.Pattern} {
		for _, entry := range entries {
			if entry.usable(blocked) {
				found[[2]string{kind, entry.Name}] = entry.urls()
			}
		}
	}
	return found
}

// publicMedia is the art itself, readable without a key so that pages and
// players can load it. Lists of art still need one.
func publicMedia(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	path := r.URL.Path
	return strings.HasPrefix(path, "/v1/media/files/") || strings.HasPrefix(path, "/v1/media/traits/") || strings.HasPrefix(path, "/v1/media/gifts/")
}

func (s *Server) allowMedia(w http.ResponseWriter) bool {
	s.limitMu.Lock()
	allowed, _ := s.media.bucket.take(1, mediaPerSecond, mediaBurst, s.options.Now())
	s.limitMu.Unlock()
	if !allowed {
		w.Header().Set("Retry-After", "1")
		s.problem(w, 429, "RATE_LIMITED", "Too many media requests. Try again shortly.")
	}
	return allowed
}

func (s *Server) mediaGifts(w http.ResponseWriter, _ *http.Request) {
	if s.media.dir == "" {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Media copies are not set up.")
		return
	}
	index, err := s.media.index("gifts")
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Media index is unavailable.")
		return
	}
	blocked := s.media.blocked()
	gifts := []OriginalGiftMedia{}
	for _, entry := range index.Gifts {
		if entry.usable(blocked) {
			gifts = append(gifts, OriginalGiftMedia{entry.GiftID, entry.Title, entry.Stars, entry.Limited, entry.SoldOut, entry.urls()})
		}
	}
	var observed *string
	if index.ObservedAt != "" {
		observed = &index.ObservedAt
	}
	s.json(w, 200, map[string]any{"gifts": gifts, "observed_at": observed, "credit": mediaCredit})
}

func (s *Server) mediaFile(w http.ResponseWriter, r *http.Request) {
	match := mediaFileName.FindStringSubmatch(r.PathValue("file"))
	if match == nil {
		s.mediaMissing(w)
		return
	}
	s.serveArt(w, r, match[1], match[2])
}

// mediaGift and mediaTrait find a file by what it shows rather than by id.
func (s *Server) mediaGift(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("gift_id")
	index, err := s.media.index("gifts")
	if err == nil {
		for _, entry := range index.Gifts {
			if entry.GiftID == id {
				s.serveEntry(w, r, entry)
				return
			}
		}
	}
	s.mediaMissing(w)
}

func (s *Server) mediaTrait(w http.ResponseWriter, r *http.Request) {
	id, kind, name := r.PathValue("gift_id"), r.PathValue("kind"), r.PathValue("name")
	if mediaDigits.MatchString(id) {
		if index, err := s.media.index(id); err == nil {
			entries := map[string][]mediaEntry{"model": index.Model, "pattern": index.Pattern}[kind]
			for _, entry := range entries {
				if entry.Name == name {
					s.serveEntry(w, r, entry)
					return
				}
			}
		}
	}
	s.mediaMissing(w)
}

func (s *Server) serveEntry(w http.ResponseWriter, r *http.Request, entry mediaEntry) {
	format := r.PathValue("format")
	if format == "image" {
		format = entry.Image
	}
	switch format {
	case "tgs", "json", "webp", "png", "jpg":
		s.serveArt(w, r, entry.File, format)
	default:
		s.mediaMissing(w)
	}
}

func (s *Server) mediaMissing(w http.ResponseWriter) {
	s.problem(w, 404, "MEDIA_NOT_FOUND", "No copy of that artwork.")
}

// serveArt sends one stored file. The .json form is the stored gzip animation
// read as Lottie JSON.
func (s *Server) serveArt(w http.ResponseWriter, r *http.Request, id, format string) {
	if s.media.dir == "" || !mediaDigits.MatchString(id) || slices.Contains(s.media.blocked(), id) {
		s.mediaMissing(w)
		return
	}
	stored := format
	if format == "json" {
		stored = "tgs"
	}
	file, err := os.Open(filepath.Join(s.media.dir, "files", id+"."+stored))
	if err != nil {
		s.mediaMissing(w)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		s.mediaMissing(w)
		return
	}
	header := w.Header()
	header.Set("Content-Type", map[string]string{"tgs": "application/x-tgsticker", "json": "application/json", "webp": "image/webp", "png": "image/png", "jpg": "image/jpeg"}[format])
	header.Set("Cache-Control", mediaCacheHeader)
	header.Set("ETag", `"`+id+"-"+format+`"`)
	if format == "json" {
		header.Set("Vary", "Accept-Encoding")
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			reader, err := gzip.NewReader(file)
			if err != nil {
				s.mediaMissing(w)
				return
			}
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = io.Copy(w, io.LimitReader(reader, 32<<20))
			}
			return
		}
		header.Set("Content-Encoding", "gzip")
	}
	http.ServeContent(w, r, "", info.ModTime(), file)
}
