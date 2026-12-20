package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const usage = `dt · local darktable editing for agents

  dt open FILE                            import in place and select
  dt preview FILE.jpg [width=1200]         see the current edit
  dt preview FILE.jpg time=2 compare=true  compare source and grade at 2 seconds
  dt video_grade warmth=8 exposure=0.2     set clip-wide adjustments
  dt export FILE.mov | FILE.mp4 | FILE.cube  ProRes, H.264 or a Resolve LUT
  dt get MODULE[:INSTANCE]                 inspect fields, ranges and enums
  dt set MODULE[:INSTANCE] FIELD=VALUE ... apply absolute settings
  dt module_list all=true                  list modules in processing order
  dt mask_import operation=exposure path=selection.png
  dt mask_render operation=exposure         measure actual mask coverage
  dt preview FILE.jpg mask=exposure:1      show mask in yellow
  dt export FILE.jpg [quality=94]          full size unless constrained
  dt xmp_export path=edit.xmp              save an editable copy of history
  dt undo | redo | history_list            navigate history
  dt gui                                   hand off to the matching desktop build
  dt stop                                  release catalog now (automatic on idle)
  dt uninstall                             remove the installation, keep edits
  dt mcp                                   serve MCP on stdio

  dt help [ACTION | video | photo | catalog]  action list or argument guide
  dt [--id N] ACTION [KEY=VALUE ... | JSON | @file.json | -]

Example
  dt module_add operation=exposure key=sky
  dt set exposure:1 exposure=-0.4
  dt mask_add operation=exposure instance=1 shape='{"type":"path","points":[[0,0],[1,0],[1,0.3],[0,0.3]],"border":0.02}'
  dt mask_node operation=exposure instance=1 formid=123 index=2 dy=-5
  dt preview sky.jpg mask=exposure:1 zoom=1 center_x=0.5 center_y=0.3

Use the instance and formid returned by the adds. Edits autosave to the
private catalog. Positions default to normalized visible image coordinates.
Use space=pixels for full-resolution placement. mask_import preserves soft
values and mask_trace converts a PNG to editable paths. dt get MODULE lists
native actions and diagnostics. Use picker_list for point and area tools.
DT_HOME selects an isolated workspace. Use --id for concurrent callers.`

func params(args []string) (object, error) {
	p := object{}
	if len(args) == 1 && (strings.HasPrefix(args[0], "{") || strings.HasPrefix(args[0], "@") || args[0] == "-") {
		var err error
		b := []byte(args[0])
		if args[0] == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else if args[0][0] == '@' {
			b, err = os.ReadFile(args[0][1:])
		}
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &p); err != nil {
			return nil, err
		}
		if p == nil {
			return nil, errors.New("expected a JSON object")
		}
		return p, nil
	}
	for _, arg := range args {
		k, v, ok := strings.Cut(arg, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("expected key=value or JSON, got %q", arg)
		}
		if _, ok = p[k]; ok {
			return nil, fmt.Errorf("duplicate argument %q", k)
		}
		var value any
		if err := json.Unmarshal([]byte(v), &value); err != nil {
			if strings.HasPrefix(v, "[") || strings.HasPrefix(v, "{") || strings.HasPrefix(v, "\"") {
				return nil, fmt.Errorf("%s needs valid JSON: %w", k, err)
			}
			value = v
		}
		p[k] = value
	}
	return p, nil
}
func module(spec string) (object, error) {
	name, index, has := strings.Cut(spec, ":")
	if name == "" {
		return nil, errors.New("module name required")
	}
	p := object{"operation": name}
	if has {
		n, err := strconv.Atoi(index)
		if err != nil || n < 0 {
			return nil, errors.New("expected MODULE:INSTANCE")
		}
		p["instance"] = n
	}
	return p, nil
}
func parse(args []string) (request, error) {
	r := request{}
	if len(args) > 0 && args[0] == "--id" {
		if len(args) < 3 {
			return r, errors.New("expected --id N ACTION")
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n <= 0 {
			return r, errors.New("invalid image id")
		}
		r.id = n
		args = args[2:]
	}
	if len(args) == 0 {
		return r, errors.New("missing action")
	}
	r.action, args = args[0], args[1:]
	var first string
	structured := len(args) == 1 && (args[0] == "-" || strings.HasPrefix(args[0], "{") || strings.HasPrefix(args[0], "@"))
	switch r.action {
	case "get", "set", "open", "preview", "export", "restore":
		if len(args) == 0 {
			return r, fmt.Errorf("%s needs a module or path. See dt --help", r.action)
		}
		if k, _, ok := strings.Cut(args[0], "="); ok && (slices.Contains(strings.Fields(methods[r.action].keys), k) || r.action == "preview" && k == "mask") {
			structured = true
		}
		if !structured || r.action == "get" || r.action == "set" {
			first, args = args[0], args[1:]
		}
	}
	p, err := params(args)
	if err != nil {
		return r, err
	}
	switch r.action {
	case "get", "set":
		m, err := module(first)
		if err != nil {
			return r, err
		}
		if r.action == "set" {
			if len(p) == 0 {
				return r, errors.New("set requires at least one field")
			}
			m["values"] = p
		} else {
			if err := checkKeys(p, "raw fields"); err != nil {
				return r, err
			}
			for k, v := range p {
				m[k] = v
			}
		}
		r.action = "module_" + r.action
		p = m
	case "open", "preview", "export", "restore":
		if !structured {
			if _, exists := p["path"]; exists {
				return r, errors.New("provide path only once")
			}
			p["path"] = first
		}
		if v, ok := p["mask"]; ok && r.action == "preview" {
			m, err := module(fmt.Sprint(v))
			if err != nil {
				return r, err
			}
			p["show_mask"] = m
			delete(p, "mask")
		}
	}
	r.args = p
	return r, nil
}
func uninstall() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return err
	}
	root := filepath.Dir(filepath.Dir(self))
	if filepath.Base(root) != "dt-agent" || filepath.Base(filepath.Dir(root)) != "lib" {
		return errors.New("use make uninstall from the source tree")
	}
	if _, err = os.Stat(filepath.Join(root, ".dt-managed")); err != nil {
		return err
	}
	script := filepath.Join(root, "bin", "uninstall")
	prefix := filepath.Dir(filepath.Dir(root))
	if err = os.Setenv("PREFIX", prefix); err != nil {
		return err
	}
	return syscall.Exec(script, []string{script}, os.Environ())
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(usage)
		return nil
	}
	if args[0] == "help" {
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		s, err := describe(name)
		if err == nil {
			fmt.Println(s)
		}
		return err
	}
	if len(args) == 1 && args[0] == "uninstall" {
		return uninstall()
	}
	w, err := local()
	if err != nil {
		return err
	}
	ctx := context.Background()
	if args[0] == "mcp" {
		id := 0
		if len(args) != 1 {
			if len(args) != 3 || args[1] != "--grade" {
				return errors.New("usage: dt mcp [--grade IMAGE_ID]")
			}
			id, err = strconv.Atoi(args[2])
			if err != nil || id < 1 || id >= videoIDBase {
				return errors.New("invalid grading image ID")
			}
		}
		return serve(ctx, w, id)
	}
	r, err := parse(args)
	if err != nil {
		return err
	}
	res, err := w.run(ctx, r)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(res.data)
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		json.NewEncoder(os.Stderr).Encode(object{"error": err.Error()})
		os.Exit(1)
	}
}
