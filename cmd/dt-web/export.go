package main

import (
	"archive/zip"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
