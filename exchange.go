package main

import (
	"archive/zip"
	"crypto/sha1"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (w workspace) dataPath(id int) string {
	return w.path(fmt.Sprintf("data/%d.dtdata", id))
}

func (e *engine) styleExchange(r request) (object, error) {
	if r.action == "style_export" {
		return e.writeAction(r, ".dtstyle")
	}
	if err := inputPath(r.args, "path", ".dtstyle"); err != nil {
		return nil, err
	}
	f, err := os.Open(r.args["path"].(string))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var style struct {
		XMLName xml.Name `xml:"darktable_style"`
		Name    string   `xml:"info>name"`
		Items   []struct {
			Operation string `xml:"operation"`
		} `xml:"style>plugin"`
	}
	if err = xml.NewDecoder(f).Decode(&style); err != nil {
		return nil, fmt.Errorf("invalid darktable style: %w", err)
	}
	if len(style.Items) == 0 || style.Name == "" {
		return nil, errors.New("missing style name or modules")
	}
	for _, item := range style.Items {
		if len(item.Operation) == 0 || len(item.Operation) >= 20 {
			return nil, errors.New("invalid module in style")
		}
	}
	r.args["name"] = style.Name
	return e.call(r.action, r.args)
}

func validateXMP(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := xml.NewDecoder(f)
	history := false
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid XMP: %w", err)
		}
		if el, ok := t.(xml.StartElement); ok && el.Name.Space == "http://darktable.sf.net/" &&
			(el.Name.Local == "history" || el.Name.Local == "history_operation") {
			history = true
		}
	}
	if !history {
		return errors.New("no darktable history in sidecar")
	}
	return nil
}

func verifyData(path string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, part := range z.File {
		if strings.ContainsAny(part.Name, "/\\") || part.UncompressedSize64 > 1<<30 {
			return fmt.Errorf("invalid .dtdata entry %q", part.Name)
		}
		if !strings.HasSuffix(part.Name, ".png") {
			continue
		}
		rd, err := part.Open()
		if err != nil {
			return err
		}
		digest := sha1.New()
		_, err = io.Copy(digest, rd)
		rd.Close()
		if err != nil {
			return err
		}
		if !strings.HasSuffix(part.Name, fmt.Sprintf("-%x.png", digest.Sum(nil))) {
			return fmt.Errorf("checksum mismatch for %q", part.Name)
		}
	}
	return nil
}

func copyFileTo(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// Sidecars share a stem. Publish the XMP last and roll back the companion
// on failure. Never let importing a file replace the active branch.
func (w workspace) exchange(r request, e *engine) (object, error) {
	p := r.args
	path, _ := p["path"].(string)
	if !strings.EqualFold(filepath.Ext(path), ".xmp") {
		return nil, errors.New("supply path ending in .xmp")
	}
	companion := strings.TrimSuffix(path, filepath.Ext(path)) + ".dtdata"
	if r.action == "xmp_import" {
		if err := inputPath(p, "path", ".xmp"); err != nil {
			return nil, err
		}
		if err := validateXMP(p["path"].(string)); err != nil {
			return nil, err
		}
		if _, supplied := p["data"]; !supplied {
			if _, err := os.Stat(companion); err == nil {
				p["data"] = companion
			} else if !os.IsNotExist(err) {
				return nil, err
			}
		}
		if _, ok := p["data"]; ok {
			if err := inputPath(p, "data", ".dtdata"); err != nil {
				return nil, err
			}
			if err := verifyData(p["data"].(string)); err != nil {
				return nil, err
			}
		}
		out, err := e.call(r.action, p)
		if err == nil {
			w.checkAssets(e, out)
		}
		return out, err
	}
	target := "native"
	if t, ok := p["target"]; ok {
		switch t {
		case 5.6, "5.6", "5.6.2":
			target = "5.6"
		case "native":
		default:
			return nil, errors.New("XMP target must be native or 5.6")
		}
	}
	private := w.dataPath(r.id)
	var created string
	result, err := writeNew(p, []string{".xmp"}, func(file string) (object, error) {
		q := object{"path": file, "target": target}
		v, err := e.call(r.action, q)
		if err != nil {
			return nil, err
		}
		if err = validateXMP(file); err != nil {
			return nil, err
		}
		if _, err = os.Stat(private); target == "5.6" || os.IsNotExist(err) {
			if _, existing := os.Lstat(companion); !os.IsNotExist(existing) {
				return nil, fmt.Errorf("unrelated companion already present at %s", companion)
			}
			return v, nil
		} else if err != nil {
			return nil, err
		}
		out, err := writeNew(object{"path": companion}, []string{".dtdata"}, func(temp string) (object, error) {
			if err := copyFileTo(private, temp); err != nil {
				return nil, err
			}
			return object{}, verifyData(temp)
		})
		if err != nil {
			return nil, err
		}
		created = out["file"].(string)
		v["data"] = created
		return v, nil
	})
	if err != nil && created != "" {
		os.Remove(created)
	}
	if err == nil {
		w.checkAssets(e, result)
	}
	return result, err
}

// Resource reporting follows the write. Return the committed filename or
// copy id even when a dependency could not be inspected.
func (w workspace) checkAssets(e *engine, out object) {
	if id, ok := out["copy"]; ok {
		if _, err := e.call("session_open", object{"imgid": id}); err != nil {
			out["asset_error"] = err.Error()
			return
		}
	}
	check, err := w.assetList(request{action: "asset_list", args: object{}}, e)
	if err != nil {
		out["asset_error"] = err.Error()
		return
	}
	out["resources"], out["missing"] = check["resources"], check["missing"]
}
