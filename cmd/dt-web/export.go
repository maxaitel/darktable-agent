package main

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Viewing, copying and downloading a grade all use the very same JPEG.
// Explicit limits prevent a saved desktop export preference from shrinking it.
func (s *server) renderJPEG(ctx context.Context, id int, path string) error {
	_, err := s.c.tool(ctx, "dt_call", object{"imgid": id, "action": "export", "params": object{
		"path": path, "quality": 95, "profile": "srgb", "metadata": "none",
		"max_width": 0, "max_height": 0, "upscale": false, "high_quality": true,
	}})
	return err
}

type gradeImage struct {
	photoID string
	imgid   int
}

func (s *server) jpegPath(pid string, id int) string {
	return filepath.Join(s.state, "fullsize", pid+"-"+strconv.Itoa(id)+".jpg")
}

func (q *queue) rendering(p photo) bool {
	if q == nil || p.CurrentGrade == nil {
		return false
	}
	id, err := p.image(p.CurrentGrade)
	if err != nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.warming[gradeImage{p.ID, id}]
}

func (q *queue) enqueueJPEG(p photo) {
	if p.CurrentGrade == nil || *p.CurrentGrade == 0 {
		return
	}
	id, err := p.image(p.CurrentGrade)
	if err != nil {
		return
	}
	if _, err := os.Stat(q.s.jpegPath(p.ID, id)); err == nil {
		return
	}
	key := gradeImage{p.ID, id}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.warming[key] {
		return
	}
	q.warming[key] = true
	q.pendingJPEGs = append(q.pendingJPEGs, key)
	q.s.revision.Add(1)
	select {
	case q.warm <- struct{}{}:
	default:
	}
}

// Submit one background export at a time to the shared darktable engine.
// Never hold a grading slot or lock during rendering. An early viewer or
// download joins the same render, and a failed warm-up can retry on demand.
func (q *queue) warmJPEGs(ctx context.Context) {
	for ctx.Err() == nil {
		q.mu.Lock()
		if len(q.pendingJPEGs) == 0 {
			q.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-q.warm:
			}
			continue
		}
		key := q.pendingJPEGs[0]
		q.pendingJPEGs = q.pendingJPEGs[1:]
		q.mu.Unlock()

		// Give the grid its small image before starting the slower export.
		_, _ = q.s.thumbnail(ctx, key.photoID, key.imgid)
		if ctx.Err() != nil {
			return
		}
		if _, err := q.s.savedJPEG(ctx, key.photoID, key.imgid); err != nil && ctx.Err() == nil {
			log.Print("Could not cache a full-size grade. Opening it will retry.")
		}
		q.mu.Lock()
		delete(q.warming, key)
		q.s.revision.Add(1)
		q.mu.Unlock()
	}
}

// Only immutable snapshots (including Base) have stable pixels. dt publishes
// the completed file atomically. A disconnected tab can rejoin a slow render.
func (s *server) savedJPEG(ctx context.Context, pid string, id int) (string, error) {
	path := s.jpegPath(pid, id)
	result := s.renders.DoChan(path, func() (any, error) {
		if _, err := os.Stat(path); err == nil {
			return nil, nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		render, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
		defer cancel()
		return nil, s.renderJPEG(render, id, path)
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-result:
		return path, res.Err
	}
}

func (s *server) serveJPEG(w http.ResponseWriter, r *http.Request, p photo, id int, download bool) {
	var path string
	var err error
	if r.URL.Query().Has("grade") {
		path, err = s.savedJPEG(r.Context(), p.ID, id)
	} else {
		dir, makeErr := os.MkdirTemp("", "dt-export-")
		if makeErr != nil {
			fail(w, 500, makeErr)
			return
		}
		defer os.RemoveAll(dir)
		path = filepath.Join(dir, "edit.jpg")
		err = s.renderJPEG(r.Context(), id, path)
	}
	if err != nil {
		fail(w, 502, err)
		return
	}
	if download {
		w.Header().Set("Content-Disposition", `attachment; filename="edit.jpg"`)
	} else {
		w.Header().Set("Content-Disposition", `inline; filename="edit.jpg"`)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, path)
}

// The camera file stays byte-for-byte intact. darktable discovers history
// and pixel masks by appending .xmp and .dtdata to the entire image filename.
func (s *server) exportOriginal(w http.ResponseWriter, r *http.Request, p photo) {
	id, err := p.displayImage(r)
	if err != nil {
		fail(w, 400, err)
		return
	}
	ext := filepath.Ext(p.Name)
	if !extension.MatchString(ext) {
		fail(w, 500, "unknown original format")
		return
	}
	name := p.Name
	if len(name) > 240 || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:\x00\r\n") {
		name = "photo" + ext
	}
	source, err := os.OpenInRoot(s.work, filepath.Join(p.ID, "source", "photo"+ext))
	if err != nil {
		fail(w, 500, "original photo is unavailable")
		return
	}
	defer source.Close()
	dir, err := os.MkdirTemp("", "dt-original-")
	if err != nil {
		fail(w, 500, err)
		return
	}
	defer os.RemoveAll(dir)
	_, err = s.c.tool(r.Context(), "dt_call", object{"imgid": id, "action": "xmp_export", "params": object{
		"path": filepath.Join(dir, "edit.xmp"), "target": "native",
	}})
	if err != nil {
		fail(w, 502, err)
		return
	}
	// Finish the archive on disk before sending headers, so a missing
	// sidecar or a failed copy never looks like a successful download.
	path := filepath.Join(dir, "edit.zip")
	file, err := os.Create(path)
	if err != nil {
		fail(w, 500, err)
		return
	}
	err = originalArchive(file, name, source, dir)
	if err = errors.Join(err, file.Close()); err != nil {
		fail(w, 500, "could not package the original and its edits")
		return
	}
	filename := strings.TrimSuffix(name, ext) + "-edit.zip"
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	w.Header().Set("Content-Type", "application/zip")
	http.ServeFile(w, r, path)
}

func originalArchive(dst io.Writer, name string, source io.Reader, dir string) error {
	z := zip.NewWriter(dst)
	modified := time.Now().UTC()
	add := func(suffix string, method uint16, src io.Reader) error {
		entry, err := z.CreateHeader(&zip.FileHeader{Name: name + suffix, Method: method, Modified: modified})
		if err != nil {
			return err
		}
		_, err = io.Copy(entry, src)
		return err
	}
	if err := add("", zip.Store, source); err != nil {
		return err
	}
	xmp, err := os.OpenInRoot(dir, "edit.xmp")
	if err != nil {
		return err
	}
	defer xmp.Close()
	if err := add(".xmp", zip.Deflate, xmp); err != nil {
		return err
	}
	data, err := os.OpenInRoot(dir, "edit.dtdata")
	if err == nil {
		defer data.Close()
		if err := add(".dtdata", zip.Store, data); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return z.Close()
}
