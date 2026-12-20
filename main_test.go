package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The installed Go command resolves its own executable before running the
// uninstaller. The original PREFIX may include a symlink (e.g. macOS /tmp).
func TestUninstallThroughPrefixAlias(t *testing.T) {
	for _, managed := range []bool{true, false} {
		t.Run(fmt.Sprintf("managed=%t", managed), func(t *testing.T) {
			root := t.TempDir()
			prefix := filepath.Join(root, "real")
			alias := filepath.Join(root, "alias")
			dest := filepath.Join(prefix, "lib", "dt-agent")
			link := filepath.Join(prefix, "bin", "dt")
			for _, path := range []string{filepath.Dir(link), filepath.Join(dest, "bin")} {
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(prefix, alias); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dest, ".dt-managed"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dest, "bin", "dt"), []byte("#!/bin/sh\n[ \"$1\" = stop ]\n"), 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(alias, "lib", "dt-agent", "bin", "dt")
			if !managed {
				target = filepath.Join(root, "other")
				if err := os.WriteFile(target, nil, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PREFIX", prefix)
			t.Setenv("DT_HOME", filepath.Join(root, "catalog"))
			if err := exec.Command("scripts/uninstall").Run(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(dest); !os.IsNotExist(err) {
				t.Fatal("managed runtime remained")
			}
			if managed {
				if _, err := os.Lstat(link); !os.IsNotExist(err) {
					t.Fatal("managed link remained")
				}
			} else if got, err := os.Readlink(link); err != nil || got != target {
				t.Fatal("unrelated link changed")
			}
		})
	}
}

func TestCLI(t *testing.T) {
	r, err := parse([]string{"--id", "9", "set", "exposure:2", "exposure=-0.25", "mode=manual"})
	want := object{"operation": "exposure", "instance": 2, "values": object{"exposure": -.25, "mode": "manual"}}
	if err != nil || r.id != 9 || r.action != "module_set" || !reflect.DeepEqual(r.args, want) {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range [][]string{{"set", "film:bad", "x=5"}, {"set", "exposure"}, {"get", "exposure", "garbage"}, {"get", "exposure", "instance=1"}, {"open"}, {"mask_add", "shape={oops"}, {"set", "exposure", "x=1", "x=2"}, {"--id", "-1", "undo"}} {
		if _, err := parse(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
func TestOutputArguments(t *testing.T) {
	for _, args := range [][]string{{"open", "path=img.CR3"}, {"preview", "path=img.jpg", "width=512"}, {"preview", "width=512", "path=img.jpg"}, {"restore", "img.dng", "task=rawdenoise"}, {"export", "path=img.jpg", "quality=98"}} {
		r, err := parse(args)
		if err != nil || !strings.HasPrefix(fmt.Sprint(r.args["path"]), "img.") {
			t.Fatal(args, r, err)
		}
	}
}

func TestPublicDirectory(t *testing.T) {
	list, _ := describe("")
	for action, m := range methods {
		help, err := describe(action)
		scope := photoScope
		if m.scope == catalog {
			scope = catalogScope
		} else if m.scope == videoOnly {
			scope = "video imgid"
		}
		if err != nil || !strings.Contains(help, scope) || !strings.Contains(list, strings.TrimSpace(action+" "+m.keys)) {
			t.Errorf("missing help for %s", action)
		}
	}
	// dt_preview returns the JPEG inline. All other preview controls
	// should reach the shared worker exactly as they do in the CLI.
	keys := strings.Fields(methods["preview"].keys)
	typ := reflect.TypeOf(previewInput{})
	fields := map[string]bool{"path": true}
	for i := 0; i < typ.NumField(); i++ {
		tag, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		fields[tag] = true
	}
	for _, key := range keys {
		if !fields[key] {
			t.Errorf("MCP preview lacks %s", key)
		}
	}
}

func TestGradingScope(t *testing.T) {
	for _, args := range [][]string{{"mcp", "--grade"}, {"mcp", "--grade", "0"}, {"mcp", "--grade", "-1"}, {"mcp", "--grade", "text"}, {"mcp", "--grade", fmt.Sprint(videoIDBase)}} {
		if run(args) == nil {
			t.Fatal("invalid grading mode was accepted")
		}
	}
	ctx := t.Context()
	sc, cc := mcp.NewInMemoryTransports()
	server, err := photoServer(workspace{t.TempDir()}, 7).Connect(ctx, sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "grade-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, cc, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 3 {
		t.Fatal("expected three grading tools", err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "dt_open" {
			t.Error("unexpected file access")
		}
	}
	for _, tc := range []struct {
		name  string
		input object
	}{
		{"dt_call", object{"imgid": 8, "action": "module_list"}},
		{"dt_call", object{"imgid": 7, "action": "image_info"}},
		{"dt_call", object{"imgid": 7, "action": "export"}},
		{"dt_call", object{"imgid": 7, "action": "video_grade"}},
		{"dt_call", object{"imgid": 7, "action": "video_status"}},
		{"dt_call", object{"imgid": 7, "action": "images_list"}},
		{"dt_preview", object{"imgid": 8}},
	} {
		reply, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.input})
		if err != nil || !reply.IsError || !strings.Contains(reply.Content[0].(*mcp.TextContent).Text, "assigned image") {
			t.Errorf("expected grading scope check for %s: %v", tc.name, err)
		}
	}
	for name, m := range methods {
		if gradingAction(name) && (m.scope == catalog || strings.Contains(" "+m.keys+" ", " path ")) {
			t.Errorf("review scope of %s", name)
		}
	}
}

func TestMCPColorGradeDiscovery(t *testing.T) {
	ctx := t.Context()
	serverConn, clientConn := mcp.NewInMemoryTransports()
	server, err := newMCPServer(workspace{t.TempDir()}).Connect(ctx, serverConn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "dt-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientConn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	init := session.InitializeResult()
	for _, term := range []string{"color grade", "dt_open", "dt_preview", "dt_call"} {
		if !strings.Contains(init.Instructions, term) {
			t.Errorf("server instructions missing %q", term)
		}
	}
	// Some clients search only the tool descriptions, without server instructions.
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "dt_open" && strings.Contains(tool.Description, "color grade") {
			return
		}
	}
	t.Error("tools/list does not identify dt_open for a color grade request")
}

func TestEditNode(t *testing.T) {
	e := new(engine) // raw space requires no engine call
	n := object{"corner": []any{.5, .5}, "ctrl1": []any{.375, .25}, "ctrl2": []any{.625, .75}}
	err := e.moveNode(n, object{"corner": []any{.25, .75}, "ctrl1": []any{.1, .6}}, "raw")
	if err != nil || n["corner"] != (point{.25, .75}) || n["ctrl1"] != (point{.1, .6}) || n["ctrl2"] != (point{.375, 1}) {
		t.Fatal(n, err)
	}
	if err = e.moveNode(object{"corner": "bad"}, object{}, "image"); err == nil {
		t.Fatal("malformed node")
	}
}
func TestGuardrails(t *testing.T) {
	w := workspace{t.TempDir()}
	for _, r := range []request{{action: "shutdown", mcp: true}, {action: "stop", mcp: true}, {action: "module_set", mcp: true}, {action: "undo", args: object{"wrong": 1}}} {
		if _, err := w.run(t.Context(), r); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	e := new(engine)
	out := w.path("existing.jpg")
	if err := os.WriteFile(out, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"preview", "export"} {
		if _, err := e.render(request{action: action, args: object{"path": out}}); err == nil {
			t.Fatal("would overwrite", out)
		}
	}
}

func TestRAW(t *testing.T) {
	src := os.Getenv("DT_TEST_RAW")
	if src == "" {
		t.Skip("set DT_TEST_RAW to run the local CLI and MCP end-to-end test")
	}
	dir, err := os.MkdirTemp("", "dt-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("DT_HOME", filepath.Join(dir, "catalog"))
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, filepath.Base(src))
	if err = os.WriteFile(copyPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	bin := os.Getenv("DT_TEST_BIN")
	if bin == "" {
		bin = "./dt"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cli := func(args ...string) object {
		t.Helper()
		b, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("dt %v: %s %s", args, err, b)
		}
		var res object
		if err = json.Unmarshal(b, &res); err != nil {
			t.Fatalf("%s %s", err, b)
		}
		return res
	}
	defer func() { _ = exec.Command(bin, "stop").Run() }()
	opened := cli("open", copyPath)
	id := opened["imgid"]
	if id != cli("open", copyPath)["imgid"] || id == nil {
		t.Fatal("open instability")
	}
	dup := cli("image_duplicate", "key=alternate")
	if dup["image"].(object)["version_name"] != "alternate" || dup["imgid"] == id || dup["source_imgid"] != id || dup["imgid"] != dup["image"].(object)["id"] {
		t.Fatalf("bad duplicate IDs: %v", dup)
	}
	if cli("image_duplicate", "key=alternate")["imgid"] != dup["imgid"] {
		t.Fatal("duplicate key not idempotent")
	}
	geo := cli("geometry_get")
	client := mcp.NewClient(&mcp.Implementation{Name: "dt-test", Version: "1"}, nil)
	s, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, bin, "mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tools, err := s.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 4 {
		t.Fatal(tools, err)
	}
	tool := func(name string, args object) *mcp.CallToolResult {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s: %v", name, res.Content[0])
		}
		return res
	}
	call := func(action string, p object) object {
		t.Helper()
		res := tool("dt_call", object{"action": action, "imgid": id, "params": p})
		var obj object
		if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	tool("dt_help", object{"action": "mask_node"})
	for _, scope := range []string{"catalog", "photo"} {
		got := tool("dt_help", object{"scope": scope}).Content[0].(*mcp.TextContent).Text
		if strings.Contains(got, "images_list ") != (scope == "catalog") || strings.Contains(got, "mask_node ") != (scope == "photo") {
			t.Fatalf("incorrect dt_help filter for %s", scope)
		}
	}
	tool("dt_open", object{"path": copyPath})
	instance := call("module_add", object{"operation": "exposure", "key": "test"})["instance"]
	op := func() object { return object{"operation": "exposure", "instance": instance} }
	p := op()
	p["values"] = object{"exposure": 0.35}
	call("module_set", p)
	p = op()
	p["shape"] = object{"type": "path", "points": [][]float64{{.25, .3}, {.65, .28}, {.7, .7}, {.3, .73}}, "border": .03}
	form := call("mask_add", p)["formid"]
	nodes := func() []any {
		t.Helper()
		args := op()
		args["space"] = "raw"
		shape := findShape(call("mask_list", args)["shapes"], form.(float64))
		return shape["points"].([]any)
	}
	before := nodes()
	p = op()
	p["formid"] = form
	p["index"] = 2
	p["dx"] = 12
	p["dy"] = -7
	p["border"] = .04
	call("mask_node", p)
	after := nodes()
	for i := range before {
		if reflect.DeepEqual(before[i], after[i]) == (i == 2) {
			t.Fatalf("unexpected edit at node %d", i)
		}
	}
	a, b := before[2].(object), after[2].(object)
	mapped := call("coords", object{"from": "raw", "to": "image", "points": []any{a["corner"], b["corner"]}})["points"].([]any)
	x, _ := pair(mapped[0])
	y, _ := pair(mapped[1])
	dx, dy := (y[0]-x[0])*geo["width"].(float64), (y[1]-x[1])*geo["height"].(float64)
	if math.Abs(dx-12) > .1 || math.Abs(dy+7) > .1 {
		t.Fatalf("nudge moved %.3f,%.3f", dx, dy)
	}
	overlay := tool("dt_preview", object{"imgid": id, "show_mask": op(), "width": 512, "height": 512, "quality": 92})
	jpg, ok := overlay.Content[1].(*mcp.ImageContent)
	if !ok || jpg.MIMEType != "image/jpeg" {
		t.Fatal("missing JPEG")
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg.Data)); err != nil {
		t.Fatal(err)
	}
	// Preview scale must never become the coordinate system for later edits.
	for _, size := range []int{480, 1200} {
		tool("dt_preview", object{"imgid": id, "width": size, "height": size})
		display := findShape(call("mask_list", op())["shapes"], form.(float64))
		pixel, err := pair(display["points"].([]any)[2].(object)["corner"])
		if err != nil || math.Abs(pixel[0]-y[0])*geo["width"].(float64) > .02 ||
			math.Abs(pixel[1]-y[1])*geo["height"].(float64) > .02 {
			t.Fatalf("preview %d changed point %v to %v: %v", size, y, pixel, err)
		}
	}
	testSamplePixel(t, call, op())
	cli("undo")
	if !reflect.DeepEqual(nodes(), before) {
		t.Fatal("failed to undo")
	}
	cli("redo")
	cli("stop")
	if !reflect.DeepEqual(nodes(), after) {
		t.Fatal("redo or persistence failed")
	}
	out := filepath.Join(dir, "edit.jpg")
	if cli("export", out, "max_width=640", "max_height=640")["written"] != true {
		t.Fatal("missing export")
	}
	// A separate tool only has to supply this white-on-black PNG. Check
	// preservation of holes and native point editability after tracing.

	img, err := jpeg.DecodeConfig(bytes.NewReader(jpg.Data))
	if err != nil {
		t.Fatal(err)
	}
	w, h := img.Width, img.Height
	matte := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(matte, image.Rect(w/4, h/4, 3*w/4, 3*h/4), image.White, image.Point{}, draw.Src)
	draw.Draw(matte, image.Rect(2*w/5, 2*h/5, 3*w/5, 3*h/5), image.Black, image.Point{}, draw.Src)
	mask := filepath.Join(dir, "selection.png")
	f, err := os.Create(mask)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, matte); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	p = op()
	p["path"] = mask
	p["key"] = "ring"
	traced := call("mask_trace", p)
	if traced["paths"] != float64(2) {
		t.Fatal("missing shapes", traced)
	}
	if err = os.Remove(mask); err != nil {
		t.Fatal(err)
	}
	group := findShape(call("mask_list", op())["shapes"], traced["formid"].(float64))
	path := group
	for path["type"] == "group" {
		children, ok := path["members"].([]any)
		if !ok || len(children) == 0 {
			t.Fatalf("empty traced group: %v", group)
		}
		path = children[0].(object)
	}
	if path["type"] != "path" {
		t.Fatalf("expected editable path, got %v", path)
	}
	p = op()
	p["formid"] = path["formid"]
	p["index"] = 0
	p["ctrl1"] = []float64{0.35, 0.28}
	call("mask_node", p)
	cli("stop")
	updated := findShape(call("mask_list", op())["shapes"], p["formid"].(float64))
	ctrl, err := pair(updated["points"].([]any)[0].(object)["ctrl1"])
	if err != nil || math.Abs(ctrl[0]-.35) > .001 || math.Abs(ctrl[1]-.28) > .001 {
		t.Fatalf("handle after restart: %v, %v", ctrl, err)
	}
	// The CPU lattice must start empty even when allocator pages have
	// already been used for an earlier image. Compare pixels, not metadata.
	branch := fmt.Sprint(cli("image_duplicate", "virgin=true")["imgid"])
	cli("--id", branch, "set", "bilateral", "radius=27", "red=0.07", "green=0.07", "blue=0.07")
	var previous image.Image
	for i := range 3 {
		path := filepath.Join(t.TempDir(), "repeat.png")
		cli("--id", branch, "export", path, "bpp=8", "max_width=640", "max_height=640", "high_quality=true")
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		pixels, err := png.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && !reflect.DeepEqual(previous, pixels) {
			t.Fatalf("surface blur changed on export %d", i+1)
		}
		previous = pixels
	}
	raw, err := os.ReadFile(copyPath)
	if err != nil || !bytes.Equal(data, raw) {
		t.Fatal("source changed")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 3 {
		t.Fatalf("unexpected files (possibly sidecars): %v", files)
	}
	if renderer := os.Getenv("DT_TEST_RENDERER"); renderer != "" {
		testComposite(t, ctx, cli, copyPath, renderer)
	}
	testCalibrationChart(t, cli)
}

// Convert the module's D50 Lab references to an independent sRGB test
// chart. This exercises the patch sampler, fit and saved chart placement.
func testCalibrationChart(t *testing.T, cli func(...string) object) {
	t.Helper()
	run := func(verb string, options object) object {
		data, err := json.Marshal(options)
		if err != nil {
			t.Fatal(err)
		}
		return cli("module_action", "operation=channelmixerrgb", "action="+verb, "options="+string(data))
	}
	chart := run("charts", object{"chart": "xrite_2014"})
	patches := chart["patches"].([]any)
	if len(patches) != 24 {
		t.Fatal("missing chart patches")
	}
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 24}), image.Point{}, draw.Src)
	inverse := func(v float64) float64 {
		if v > 6.0/29 {
			return v * v * v
		}
		return 108.0 / 841 * (v - 4.0/29)
	}
	encode := func(v float64) uint8 {
		if v <= .0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - .055
		}
		return uint8(255*max(0, min(1, v)) + .5)
	}
	for _, entry := range patches {
		patch := entry.(object)
		lab := patch["reference_lab"].([]any)
		l := (lab[0].(float64) + 16) / 116
		x, y, z := .96422*inverse(l+lab[1].(float64)/500), inverse(l), .82521*inverse(l-lab[2].(float64)/200)
		rgb := color.RGBA{
			R: encode(3.1338561*x - 1.6168667*y - .4906146*z),
			G: encode(-.9787684*x + 1.9161415*y + .033454*z),
			B: encode(.0719453*x - .2289914*y + 1.4052427*z), A: 255,
		}
		center := patch["center"].([]any)
		col, row := int(1200*center[0].(float64)), int(800*center[1].(float64))
		draw.Draw(img, image.Rect(col-66, row-66, col+66, row+66), image.NewUniform(rgb), image.Point{}, draw.Src)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "chart.png")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	cli("open", path)
	quad := [][]int{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	for _, name := range chart["optimizers"].([]any) {
		fit := run("profile", object{"quad": quad, "optimize": name})
		if fit["applied"] != false || fit["delta_e"] == nil {
			t.Fatalf("invalid measurement using %v", name)
		}
	}
	fit := run("profile", object{"quad": quad, "apply": true, "patches": true})
	if fit["applied"] != true || len(fit["patches"].([]any)) != 24 {
		t.Fatal("chart fit was not applied")
	}
	cli("stop")
	result := run("validate_chart", object{})
	mean := result["delta_e"].(object)["output"].(object)["mean"].(float64)
	if math.IsNaN(mean) || mean > 1 {
		t.Fatalf("mean ΔE after restart was %.4f", mean)
	}
	t.Logf("24-patch chart, mean ΔE after restart %.4f", mean)
}

// The same feathered edge must be measured in the preview, in full-size
// image coordinates and in a single-pixel box on the saved 16-bit plane.
func testSamplePixel(t *testing.T, call func(string, object) object, op object) {
	t.Helper()
	const size = 480
	file := filepath.Join(t.TempDir(), "edge.png")
	request := object{"operation": op["operation"], "instance": op["instance"], "width": size, "height": size, "path": file}
	call("mask_render", request)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	plane, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < plane.Bounds().Dy(); y++ {
		for x := 0; x < plane.Bounds().Dx(); x++ {
			r, _, _, _ := plane.At(x, y).RGBA()
			want := float64(r) / 65535
			if want < .2 || want > .8 {
				continue
			}
			for _, space := range []string{"preview", "pixels", "image"} {
				args := object{"space": space, "points": [][]int{{x, y}}, "width": size, "height": size, "radius": 0, "blend_of": op}
				if space == "preview" {
					args["boxes"] = []object{{"left": x, "top": y, "right": x + 1, "bottom": y + 1}}
				} else {
					args["points"] = call("coords", object{"from": "preview", "to": space, "points": args["points"], "width": size, "height": size})["points"]
				}
				got := call("sample", args)
				for _, key := range []string{"points", "boxes"} {
					if args[key] == nil {
						continue
					}
					row := got[key].([]any)[0].(object)
					alpha := row["blend"].(object)["alpha"].(float64)
					if row["pixels"] != float64(1) || math.Abs(alpha-want) > 1./65535 {
						t.Fatalf("measured %s %s at %d,%d: %g, PNG %g", space, key, x, y, alpha, want)
					}
				}
			}
			return
		}
	}
	t.Fatal("no feathered edge on the mask")
}

// Exercise multiple interacting operations at native size. The second
// process gets the original and the XMP, with no access to the edit DB.
func testComposite(t *testing.T, ctx context.Context, cli func(...string) object, photo, renderer string) {
	t.Helper()
	dir := t.TempDir()
	id := fmt.Sprint(cli("image_duplicate", "virgin=true")["imgid"])
	run := func(args ...string) object {
		t.Helper()
		return cli(append([]string{"--id", id}, args...)...)
	}
	run("set", "lens", "scale=1.065")
	run("geometry_set", "angle=1.75")
	frame := run("geometry_set", `crop={"left":0.044,"top":0.058,"right":0.918,"bottom":0.944}`)
	run("retouch_add", "space=image", `spots=[{"algorithm":"clone","x":0.41,"y":0.51,"sx":0.51,"sy":0.39,"r":0.025,"opacity":0.91}]`)
	inst := fmt.Sprint(run("module_add", "operation=exposure", "key=local")["instance"])
	run("set", "exposure:"+inst, "exposure=0.7EV")
	local := func(action string, args ...string) object {
		t.Helper()
		return run(append([]string{action, "operation=exposure", "instance=" + inst}, args...)...)
	}
	form := local("mask_add", `shape={"type":"path","points":[[0.1,0.22],[0.41,0.2],[0.63,0.37],[0.53,0.7],[0.17,0.5]],"border":0.013,"corners":"sharp"}`)
	fid := "formid=" + fmt.Sprint(form["formid"])
	local("mask_node", fid, "index=2", "ctrl1=[0.59,0.28]", "ctrl2=[0.67,0.46]")
	local("mask_node", fid, "index=2", "dx=1", "dy=-1")
	local("mask_add", `shape={"type":"circle","x":0.42,"y":0.41,"r":0.061,"border":0.012}`, "combine=difference")
	local("blend_set", `values={"opacity":82,"blur_radius":1.3}`)
	run("set", "colorbalancergb", "chroma_global=13%", "global_H=80deg", "global_C=0.013")
	run("mask_add", "operation=colorbalancergb", "inverted=true",
		`shape={"type":"raster","raster_source":{"operation":"exposure","instance":`+inst+`}}`)
	run("set", "borders", "size=2%", "aspect=constant")
	xmp, actual, reference := filepath.Join(dir, "edit.xmp"), filepath.Join(dir, "direct.png"), filepath.Join(dir, "from-xmp.png")
	run("xmp_export", "path="+xmp)
	run("export", actual, "bpp=16", "metadata=none", "high_quality=true")
	cli("stop")
	cmd := exec.CommandContext(ctx, renderer, photo, xmp, reference, "--hq", "1", "--core",
		"--configdir", filepath.Join(dir, "conf"), "--cachedir", filepath.Join(dir, "cache"), "--library", ":memory:",
		"--disable-opencl", "--conf", "write_sidecar_files=never", "--conf", "plugins/imageio/format/png/bpp=16")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+filepath.Join(dir, "data"), "XDG_CONFIG_HOME="+filepath.Join(dir, "conf"), "XDG_CACHE_HOME="+filepath.Join(dir, "cache"), "DT_AGENT_DATA_DIR="+filepath.Join(dir, "resources"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reference: %v\n%s", err, out)
	}
	read := func(path string) *image.RGBA64 {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		v, ok := img.(*image.RGBA64)
		if !ok {
			t.Fatalf("expected a 16-bit RGB PNG, got %T", img)
		}
		return v
	}
	a, b := read(actual), read(reference)
	if a.Rect != b.Rect || a.Rect.Dx() < int(frame["width"].(float64)) || a.Rect.Dy() < int(frame["height"].(float64)) {
		t.Fatalf("unexpected dimensions %v and %v at full size", a.Rect, b.Rect)
	}
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("full-size 16-bit RGB differs after XMP handoff")
	}
	t.Logf("full-size %dx%d, exact 16-bit match", a.Rect.Dx(), a.Rect.Dy())
}

func TestLocalMaskUnits(t *testing.T) {
	// Skew and mirroring are important. An independent derivative in each
	// direction gives a different short axis after a round trip.
	for _, m := range []metric{
		{x: point{0, 1}, y: point{-1, 0}},
		{x: point{.84, .23}, y: point{.42, 1.6}},
		{x: point{-.44, 1.27}, y: point{1.11, .75}},
	} {
		for _, gradient := range []bool{false, true} {
			for angle := 0.; angle < 360; angle += 13.5 {
				raw, a, b, c := m.axes(angle, gradient, true)
				view, x, y, z := m.axes(raw, gradient, false)
				if math.Abs(math.Remainder(view-angle, 360)) > 1e-9 || math.Abs(a*x-1)+math.Abs(b*y-1)+math.Abs(c*z-1) > 1e-9 {
					t.Fatalf("mapping=%v gradient=%t %.4f degrees -> %.4f -> %.4f, scales %g %g %g", m, gradient, angle, raw, view, a*x, b*y, c*z)
				}
			}
		}
	}
}
