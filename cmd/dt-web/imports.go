package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	chunkSize    = 8 << 20
	maxPhotoSize = 256 << 20
)

type uploadSpec struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Prompt string `json:"prompt"`
}

// Sync the data before publishing the new name, including the directory
// entry. A queued response is a promise that the browser can leave.
func replaceFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func (s *server) beginImport(w http.ResponseWriter, r *http.Request) {
	var spec uploadSpec
	if !decode(w, r, &spec) {
		return
	}
	if spec.Size < 1 || spec.Size > maxPhotoSize {
		fail(w, 413, "Choose a photo up to 256 MiB.")
		return
	}
	if len(spec.Name) > 255 || strings.ContainsAny(spec.Name, "/\\\r\n\x00") || !extension.MatchString(filepath.Ext(spec.Name)) {
		fail(w, 415, "Choose a RAW, JPEG, PNG, TIFF or other supported photo.")
		return
	}
	id := strings.ToLower(rand.Text())
	staging := filepath.Join(s.work, ".incoming", id)
	if err := os.Mkdir(staging, 0700); err != nil {
		fail(w, 500, "Could not start this upload.")
		return
	}
	b, _ := json.Marshal(spec)
	if err := replaceFile(filepath.Join(staging, "request.json"), b); err != nil {
		os.RemoveAll(staging)
		fail(w, 500, "Could not start this upload.")
		return
	}
	respond(w, 201, object{"id": id, "chunkSize": chunkSize})
}

// The same (upload, offset) may be retried after a lost response. Only
// append at the committed offset. Never accept a path from the browser.
func (s *server) chunk(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !handle.MatchString(id) {
		fail(w, 404, "Unknown upload.")
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 || offset >= maxPhotoSize {
		fail(w, 400, "Invalid upload offset.")
		return
	}
	if r.ContentLength > chunkSize {
		fail(w, 413, "Upload part is too large.")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chunkSize))
	if err != nil || len(b) == 0 {
		fail(w, 400, "Incomplete upload part.")
		return
	}
	// Network transfers can overlap. Only the local append and commit are
	// serialized, and they never wait for a RAW render or a model turn.
	q := s.queue
	q.uploadMu.Lock()
	defer q.uploadMu.Unlock()
	if _, ok := s.load(id); ok && q.job(id) != nil {
		respond(w, 200, object{"id": id, "accepted": true})
		return
	}
	staging := filepath.Join(s.work, ".incoming", id)
	data, err := os.ReadFile(filepath.Join(staging, "request.json"))
	var spec uploadSpec
	if err != nil || json.Unmarshal(data, &spec) != nil || !extension.MatchString(filepath.Ext(spec.Name)) {
		fail(w, 404, "Upload expired. Select the photo again.")
		return
	}
	if offset+int64(len(b)) > spec.Size {
		fail(w, 400, "Upload exceeds the file size.")
		return
	}
	part := filepath.Join(staging, "image.part")
	source := filepath.Join(s.work, id, "source")
	path := filepath.Join(source, "photo"+filepath.Ext(spec.Name))
	storageError := func(err error) {
		log.Print("Upload storage failed")
		fail(w, 507, "Could not save the upload. Check free disk space.")
	}
	if _, err = os.Stat(path); os.IsNotExist(err) {
		f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			storageError(err)
			return
		}
		pos, err := f.Seek(0, io.SeekEnd)
		if err == nil && offset == pos {
			_, err = f.Write(b)
			if err != nil {
				_ = f.Truncate(pos)
			} else {
				pos += int64(len(b))
			}
		}
		if pos == spec.Size {
			err = errors.Join(err, f.Sync())
		}
		if err = errors.Join(err, f.Close()); err != nil {
			storageError(err)
			return
		}
		if pos != spec.Size {
			respond(w, 200, object{"offset": pos})
			return
		}
		if err = os.MkdirAll(source, 0700); err != nil {
			storageError(err)
			return
		}
		if err = os.Chmod(part, 0400); err != nil {
			storageError(err)
			return
		}
		if err = os.Rename(part, path); err != nil {
			_ = os.Chmod(part, 0600)
			storageError(err)
			return
		}
		if err = errors.Join(syncDir(source), syncDir(filepath.Dir(source)), syncDir(s.work)); err != nil {
			storageError(err)
			return
		}
	} else if err != nil {
		storageError(err)
		return
	}
	p := photo{ID: id, Name: spec.Name, CreatedAt: time.Now().UnixMilli(), Grades: []grade{}}
	if err = s.save(p); err != nil {
		storageError(err)
		return
	}
	if _, err = q.add(p, spec.Prompt, nil); err != nil {
		storageError(err)
		return
	}
	os.RemoveAll(staging)
	respond(w, 201, object{"id": id, "accepted": true})
}

const thumbnailSize = 640

// Thumbnails refer only to immutable grades. A cold library loads each
// at most once, including when multiple tabs open the same photo.
func (s *server) thumbnail(ctx context.Context, pid string, imgid int) ([]byte, error) {
	dir := filepath.Join(s.state, "thumbs")
	path := filepath.Join(dir, pid+"-"+strconv.Itoa(imgid)+".jpg")
	res := s.renders.DoChan(path, func() (any, error) {
		if b, err := os.ReadFile(path); err == nil {
			return b, nil
		}
		render, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
		defer cancel()
		b, err := s.previewJPEG(render, object{"imgid": imgid, "width": thumbnailSize, "height": thumbnailSize, "quality": 91})
		if err == nil && os.MkdirAll(dir, 0700) == nil {
			_ = replaceFile(path, b)
		}
		return b, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case got := <-res:
		if got.Err != nil {
			return nil, got.Err
		}
		return got.Val.([]byte), nil
	}
}
