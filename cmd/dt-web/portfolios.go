package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"dt/internal/portfolio"
)

// A selection pins an immutable grade, never a mutable working image. Only
// the owner receives these identifiers. Public URLs use independent names.
type selection struct {
	PhotoID string `json:"photoId"`
	Grade   int    `json:"grade"`
}

type portfolioItem struct {
	selection
	Width  int    `json:"width"`
	Height int    `json:"height"`
	File   string `json:"file,omitempty"`
}

type collection struct {
	Slug      string          `json:"slug"`
	Title     string          `json:"title"`
	Revision  string          `json:"revision"`
	Published bool            `json:"published"`
	Items     []portfolioItem `json:"items"`
}

func (s *server) portfolioDir() string { return filepath.Join(s.state, "portfolios") }

func (s *server) collection(slug string) (collection, error) {
	if !portfolio.ValidSlug(slug) {
		return collection{}, os.ErrNotExist
	}
	data, err := os.ReadFile(filepath.Join(s.portfolioDir(), slug+".json"))
	if err != nil {
		return collection{}, err
	}
	var c collection
	if json.Unmarshal(data, &c) != nil || c.Slug != slug || c.Revision == "" {
		return collection{}, errors.New("invalid portfolio")
	}
	return c, nil
}

func (s *server) listPortfolios(w http.ResponseWriter, r *http.Request) {
	items := []collection{}
	files, err := os.ReadDir(s.portfolioDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(w, 500, "Could not open portfolios.")
		return
	}
	for _, file := range files {
		name, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !portfolio.ValidSlug(name) {
			continue
		}
		c, err := s.collection(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			fail(w, 500, "Could not read a portfolio.")
			return
		}
		items = append(items, c)
	}
	respond(w, 200, items)
}

// Public reads never call darktable. Hard links keep published JPEGs alive
// if the disposable cache is cleared, without storing a second copy.
func (s *server) savePortfolio(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action, Slug, Title, Revision string
		Published                     bool
		Items                         []struct {
			PhotoID string `json:"photoId"`
			Grade   *int   `json:"grade"`
		}
	}
	if !decode(w, r, &input) {
		return
	}
	if !portfolio.ValidSlug(input.Slug) {
		fail(w, 400, "Choose an available path with lowercase letters, numbers and single hyphens.")
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	switch input.Action {
	case "save":
		if input.Title == "" || utf8.RuneCountInString(input.Title) > 100 || strings.IndexFunc(input.Title, unicode.IsControl) >= 0 {
			fail(w, 400, "Enter a title of up to 100 characters.")
			return
		}
		if len(input.Items) > 500 || (input.Published && len(input.Items) == 0) {
			fail(w, 400, "Choose between 1 and 500 photos to publish.")
			return
		}
	case "delete", "unpublish":
		if input.Revision == "" {
			fail(w, 400, "Select an existing portfolio.")
			return
		}
	default:
		fail(w, 400, "Unknown portfolio action.")
		return
	}
	// Serialize owner writes only. Readers keep seeing the previous manifest
	// during preparation. An old tab may never overwrite a newer selection.
	s.portfolioWrite.Lock()
	defer s.portfolioWrite.Unlock()
	old, err := s.collection(input.Slug)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(w, 500, "Could not read the portfolio.")
		return
	}
	if old.Revision != input.Revision {
		if input.Revision == "" {
			fail(w, 409, "That portfolio URL is taken. Choose another path.")
		} else {
			fail(w, 409, "This portfolio changed. Reopen it before saving.")
		}
		return
	}
	dir := s.portfolioDir()
	manifest := filepath.Join(dir, input.Slug+".json")
	retained := make(map[string]bool)
	removeOld := func() {
		for _, item := range old.Items {
			if item.File != "" && !retained[item.File] {
				_ = os.Remove(filepath.Join(dir, item.File))
			}
		}
	}
	if input.Action == "delete" {
		if os.Remove(manifest) != nil {
			fail(w, 500, "Could not delete the portfolio.")
			return
		}
		removeOld()
		respond(w, 200, object{})
		return
	}
	c := collection{Slug: input.Slug, Title: input.Title, Revision: rand.Text(), Published: input.Published, Items: []portfolioItem{}}
	// Discard links created during a failed save. The old manifest and its
	// images stay live until the replacement is committed.
	var created []string
	defer func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}()
	if input.Action == "unpublish" {
		c.Title, c.Published = old.Title, false
		for _, item := range old.Items {
			item.File = ""
			c.Items = append(c.Items, item)
		}
	} else {
		if err := os.MkdirAll(dir, 0700); err != nil {
			fail(w, 500, "Could not open portfolio storage.")
			return
		}
		previous := make(map[selection]portfolioItem)
		for _, item := range old.Items {
			previous[item.selection] = item
		}
		seen := map[string]bool{}
		for _, in := range input.Items {
			p, ok := s.load(in.PhotoID)
			id, err := p.image(in.Grade)
			if !ok || err != nil || in.Grade == nil || seen[in.PhotoID] {
				fail(w, 400, "Choose one saved version of each photo.")
				return
			}
			seen[in.PhotoID] = true
			ref := selection{in.PhotoID, *in.Grade}
			if item, ok := previous[ref]; ok && c.Published && item.File != "" {
				if _, err := os.Stat(filepath.Join(dir, item.File)); err == nil {
					retained[item.File] = true
					c.Items = append(c.Items, item)
					continue
				}
			}
			path, err := s.savedJPEG(r.Context(), p.ID, id)
			if err != nil {
				fail(w, 502, "Could not prepare a full-size JPEG. Please retry.")
				return
			}
			dim, err := jpegSize(path)
			if err != nil {
				fail(w, 500, "A full-size JPEG is unavailable.")
				return
			}
			item := portfolioItem{selection: ref, Width: dim.Width, Height: dim.Height}
			if c.Published {
				item.File = strings.ToLower(rand.Text()) + ".jpg"
				dst := filepath.Join(dir, item.File)
				if err := os.Link(path, dst); err != nil {
					fail(w, 500, "Could not store a published JPEG.")
					return
				}
				created = append(created, dst)
			}
			c.Items = append(c.Items, item)
		}
	}
	b, err := json.Marshal(c)
	if err != nil || replaceFile(manifest, b) != nil {
		fail(w, 500, "Could not save the portfolio.")
		return
	}
	created = nil
	removeOld()
	respond(w, 200, c)
}

func jpegSize(path string) (image.Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return image.Config{}, err
	}
	defer f.Close()
	return jpeg.DecodeConfig(f)
}

//go:embed static/portfolio.html
var portfolioHTML string
var galleryPage = template.Must(template.New("gallery").Funcs(template.FuncMap{"ordinal": func(i int) int { return i + 1 }}).Parse(portfolioHTML))

type galleryImage struct {
	URL           string
	Width, Height int
}

func (s *server) previewPortfolio(w http.ResponseWriter, r *http.Request) {
	c, err := s.collection(r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeGallery(w, c, true)
}

func (s *server) publicPortfolio(w http.ResponseWriter, r *http.Request, slug, file string) {
	c, err := s.collection(slug)
	if err != nil || !c.Published || len(c.Items) == 0 {
		http.NotFound(w, r)
		return
	}
	if file == "" {
		writeGallery(w, c, false)
		return
	}
	for _, item := range c.Items {
		if item.File != file {
			continue
		}
		f, err := os.Open(filepath.Join(s.portfolioDir(), file))
		if err != nil {
			break
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil {
			break
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Disposition", `inline; filename="`+slug+`.jpg"`)
		http.ServeContent(w, r, file, stat.ModTime(), f)
		return
	}
	http.NotFound(w, r)
}

func writeGallery(w http.ResponseWriter, c collection, private bool) {
	model := struct {
		Title, Nonce string
		Images       []galleryImage
	}{Title: c.Title, Nonce: rand.Text()}
	for _, item := range c.Items {
		src := "/" + c.Slug + "/images/" + item.File
		if private {
			src = "/api/photos/" + item.PhotoID + "/preview?grade=" + strconv.Itoa(item.Grade)
		}
		model.Images = append(model.Images, galleryImage{src, item.Width, item.Height})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; img-src 'self' data:; style-src 'nonce-%[1]s'; script-src 'nonce-%[1]s'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'", model.Nonce))
	_ = galleryPage.Execute(w, model)
}
