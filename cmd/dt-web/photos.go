package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Public handles are generated here, never paths or thread IDs supplied by a client.
type photo struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	ImageID      int          `json:"imgid"`
	Width        int          `json:"width"`
	Height       int          `json:"height"`
	Thread       string       `json:"threadId,omitempty"`
	LastRun      *runSettings `json:"lastRun,omitempty"`
	Grades       []grade      `json:"grades"`
	CurrentGrade *int         `json:"currentGrade"` // null for a manual or interrupted edit
	CreatedAt    int64        `json:"createdAt"`
	UpdatedAt    int64        `json:"updatedAt,omitempty"`
}

var handle = regexp.MustCompile(`^[a-z2-7]{26,64}$`)
var extension = regexp.MustCompile(`(?i)^\.(jpe?g|png|tiff?|cr[23w]|dng|nef|nrw|arw|raf|orf|rw2|pef|srw|3fr|iiq|rwl|raw|heic|heif|webp|avif|jxl|exr)$`)

func (s *server) save(p photo) error {
	p.UpdatedAt = time.Now().UnixMilli()
	path := filepath.Join(s.state, p.ID+".json")
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := replaceFile(path, b); err != nil {
		return err
	}
	s.revision.Add(1)
	return nil
}

func (s *server) load(id string) (photo, bool) {
	var p photo
	if !handle.MatchString(id) {
		return p, false
	}
	b, err := os.ReadFile(filepath.Join(s.state, id+".json"))
	if err != nil || json.Unmarshal(b, &p) != nil || p.ID != id || p.ImageID < 0 || (p.ImageID == 0 && p.CreatedAt == 0) {
		return photo{}, false
	}
	if p.CreatedAt == 0 {
		if stat, err := os.Stat(filepath.Join(s.work, id, "source", "photo"+filepath.Ext(p.Name))); err == nil {
			p.CreatedAt = stat.ModTime().UnixMilli()
		}
	}
	return p, true
}

func (s *server) photos() ([]photo, error) {
	entries, err := os.ReadDir(s.state)
	if err != nil {
		return nil, err
	}
	photos := []photo{}
	for _, entry := range entries {
		if p, ok := s.load(strings.TrimSuffix(entry.Name(), ".json")); ok {
			photos = append(photos, p)
		}
	}
	return photos, nil
}

// Polling an unchanged library should not re-read every photo, transmit
// every prompt, or re-render the grid. A new process gets a new namespace.
var libraryEpoch = rand.Text()

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	tag := `W/"` + libraryEpoch + "-" + strconv.FormatUint(s.revision.Load(), 10) + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	photos, err := s.photos()
	if err != nil {
		fail(w, 500, err)
		return
	}
	rows := make([]libraryPhoto, 0, len(photos))
	for _, p := range photos {
		rows = append(rows, s.entry(p))
	}
	respond(w, 200, rows)
}

// Take the writer lock before reading metadata, so a concurrent request can
// never erase a just-finished grade by saving a stale copy of the list.
func (s *server) changePhoto(next func(http.ResponseWriter, *http.Request, photo)) http.HandlerFunc {
	handler := s.withPhoto(next)
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.change.TryLock() {
			fail(w, 409, "an edit is in progress")
			return
		}
		defer s.change.Unlock()
		if s.queue.active(r.PathValue("id")) {
			fail(w, 409, "This photo already has an active grade.")
			return
		}
		handler(w, r)
	}
}

func (s *server) withPhoto(next func(http.ResponseWriter, *http.Request, photo)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.load(r.PathValue("id"))
		if !ok {
			fail(w, 404, "unknown photo")
			return
		}
		next(w, r, p)
	}
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		fail(w, 400, "send a multipart file field")
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" {
		fail(w, 400, "expected file")
		return
	}
	name := part.FileName()
	ext := filepath.Ext(name)
	if !extension.MatchString(ext) {
		fail(w, 415, "choose a supported photo format")
		return
	}
	p := photo{ID: strings.ToLower(rand.Text()), Name: name, CreatedAt: time.Now().UnixMilli()}
	dir := filepath.Join(s.work, p.ID)
	if err = os.Mkdir(dir, 0700); err != nil {
		fail(w, 500, err)
		return
	}
	var keep bool
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	source := filepath.Join(dir, "source")
	if err = os.Mkdir(source, 0700); err != nil {
		fail(w, 500, err)
		return
	}
	path := filepath.Join(source, "photo"+ext)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0400)
	if err != nil {
		fail(w, 500, err)
		return
	}
	n, err := io.Copy(f, part)
	closeErr := f.Close()
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		fail(w, 413, "upload exceeds 256 MiB")
		return
	}
	if err != nil || n == 0 {
		fail(w, 400, "invalid or empty photo upload")
		return
	}
	if closeErr != nil {
		fail(w, 500, closeErr)
		return
	}
	if err = s.openUpload(r.Context(), &p); err != nil {
		fail(w, 422, err)
		return
	}
	keep = true
	respond(w, 201, p)
}

func (s *server) openUpload(ctx context.Context, p *photo) error {
	path := filepath.Join(s.work, p.ID, "source", "photo"+filepath.Ext(p.Name))
	out, err := s.c.tool(ctx, "dt_open", object{"path": path})
	if err != nil {
		return err
	}
	var info struct{ ImgID, Width, Height int }
	if json.Unmarshal(out.Structured, &info) != nil || info.ImgID < 1 {
		return errors.New("missing image ID")
	}
	p.ImageID, p.Width, p.Height = info.ImgID, info.Width, info.Height
	if err = s.snapshot(ctx, p, "", false); err != nil {
		return err
	}
	return s.save(*p)
}

func (s *server) info(w http.ResponseWriter, r *http.Request, p photo) { respond(w, 200, s.entry(p)) }

func (s *server) preview(w http.ResponseWriter, r *http.Request, p photo) {
	id, err := p.displayImage(r)
	if err != nil {
		fail(w, 400, err)
		return
	}
	size := 1600
	if v := r.URL.Query().Get("size"); v != "" {
		var err error
		size, err = strconv.Atoi(v)
		if err != nil || size < 64 || size > 4096 {
			fail(w, 400, "size must be 64 to 4096")
			return
		}
	}
	args := object{"imgid": id, "width": size, "height": size, "quality": 91}
	if v := r.URL.Query().Get("history_end"); v != "" {
		end, err := strconv.Atoi(v)
		if err != nil || end < 0 {
			fail(w, 400, "invalid history position")
			return
		}
		args["history_end"] = end
	}
	var jpeg []byte
	if size == 640 && r.URL.Query().Has("grade") && !r.URL.Query().Has("history_end") {
		jpeg, err = s.thumbnail(r.Context(), p.ID, id, args)
	} else {
		jpeg, err = s.previewJPEG(r.Context(), args)
	}
	if err != nil {
		fail(w, 502, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(jpeg)
}

func (s *server) previewJPEG(ctx context.Context, args object) ([]byte, error) {
	out, err := s.c.tool(ctx, "dt_preview", args)
	if err != nil {
		return nil, err
	}
	for _, part := range out.Content {
		if part.Type == "image" && part.MimeType == "image/jpeg" && len(part.Data) > 0 {
			return part.Data, nil
		}
	}
	return nil, errors.New("missing JPEG preview")
}

func (s *server) export(w http.ResponseWriter, r *http.Request, p photo) {
	id, err := p.displayImage(r)
	if err != nil {
		fail(w, 400, err)
		return
	}
	dir, err := os.MkdirTemp("", "dt-export-")
	if err != nil {
		fail(w, 500, err)
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "edit.jpg")
	_, err = s.c.tool(r.Context(), "dt_call", object{"imgid": id, "action": "export", "params": object{
		"path": path, "quality": 95, "profile": "srgb", "metadata": "none",
	}})
	if err != nil {
		fail(w, 502, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="edit.jpg"`)
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, path)
}

func (s *server) edit(w http.ResponseWriter, r *http.Request, p photo) {
	var input struct {
		Action string
		EV     *float64
		Grade  *int
	}
	if !decode(w, r, &input) {
		return
	}
	args := object{"imgid": p.ImageID, "action": input.Action}
	switch input.Action {
	case "undo", "redo":
	case "exposure":
		if input.EV == nil || *input.EV < -5 || *input.EV > 5 {
			fail(w, 400, "ev must be -5 to 5")
			return
		}
		args["action"] = "module_set"
		args["params"] = object{"operation": "exposure", "values": object{"exposure": *input.EV}}
	default:
		fail(w, 400, "expected undo, redo or exposure")
		return
	}
	if _, err := p.image(input.Grade); err != nil {
		fail(w, 400, err)
		return
	}
	if err := s.selectGrade(r.Context(), &p, input.Grade); err != nil {
		fail(w, 502, err)
		return
	}
	out, err := s.c.tool(r.Context(), "dt_call", args)
	if err != nil {
		fail(w, 422, err)
		return
	}
	p.CurrentGrade = nil
	if input.Action == "exposure" {
		err = s.snapshot(r.Context(), &p, "", false)
	}
	if saveErr := s.save(p); saveErr != nil {
		fail(w, 500, saveErr)
		return
	}
	if err != nil {
		fail(w, 502, err)
		return
	}
	respond(w, 200, out.Structured)
}
