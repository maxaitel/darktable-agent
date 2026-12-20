package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	cubeSize   = 65
	gridWidth  = 5 * cubeSize
	gridHeight = 13 * cubeSize
)

func linearVideo(x float64, input string) float64 {
	switch input {
	case "clog3", "clog3_2020", "clog3_cinema":
		// Canon Log 3, full-range code value to reflectance (18% grey).
		// Canon, Description of the Canon Log Gamma Curves, section 3.
		switch {
		case x < .097465473:
			return .9 * (1 - math.Pow(10, (.12783901-x)/.36726845)) / 14.98325
		case x > .15277891:
			return .9 * (math.Pow(10, (x-.12240537)/.36726845) - 1) / 14.98325
		default:
			return .9 * (x - .12512219) / 1.9754798
		}
	case "pq":
		// ST 2084. Normalize diffuse white to 203 nits before the SDR view.
		p := math.Pow(x, 1/78.84375)
		return 10000. / 203 * math.Pow(max(0, p-.8359375)/(18.8515625-18.6875*p), 1/.1593017578125)
	case "hlg":
		// Inverse BT.2100 OETF, relative to the 75% signal level.
		const white = .26496256
		if x <= .5 {
			return x * x / (3 * white)
		}
		return (math.Exp((x-.55991073)/.17883277) + .28466892) / (12 * white)
	default:
		// Existing SDR pictures are display referred. Match the output
		// encoding so an unchanged Rec.709 grade is an identity transform.
		return math.Pow(x, 2.4)
	}
}

// Matrix products derived from the D65 primary chromaticities. Keep negative
// and super-white samples until darktable's view transform.
func videoRGB(r, g, b float64, input string) [3]float64 {
	switch input {
	case "clog3_cinema":
		return [3]float64{
			1.92386130*r - .79876066*g - .12510064*b,
			-.20431085*r + 1.49589851*g - .29158766*b,
			-.02368502*r - .42012701*g + 1.44381203*b,
		}
	case "clog3_2020", "hlg", "pq":
		return [3]float64{
			1.660491*r - .58764114*g - .07284986*b,
			-.12455047*r + 1.1328999*g - .00834943*b,
			-.01815076*r - .1005789*g + 1.11872966*b,
		}
	}
	return [3]float64{r, g, b}
}

// The lookup table is a synthetic RGB image. Both the native PFM reader and
// writer store rows bottom first. Red varies fastest in a Resolve .cube.
func videoGrid(input string) []byte {
	var level [cubeSize]float64
	for i := range level {
		level[i] = linearVideo(float64(i)/(cubeSize-1), input)
	}
	buf := make([]byte, 0, gridWidth*gridHeight*12+32)
	buf = fmt.Appendf(buf, "PF\n%d %d\n-1.0\n", gridWidth, gridHeight)
	for _, b := range level {
		for _, g := range level {
			for _, r := range level {
				for _, x := range videoRGB(r, g, b, input) {
					buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(float32(x)))
				}
			}
		}
	}
	return buf
}

// Only global, per-pixel controls can be represented in a LUT. Never paste
// spatial masks, geometry, denoise or auto exposure onto the color lattice.
func (g videoGrade) apply(e *engine) error {
	set := func(op string, values object) error {
		_, err := e.call("module_set", object{"operation": op, "values": values})
		return err
	}
	v := g.Values
	if v["exposure"] != 0 {
		if err := set("exposure", object{"exposure": v["exposure"]}); err != nil {
			return err
		}
	}
	if w, t := v["warmth"], v["tint"]; w != 0 || t != 0 {
		// Diagonal gains in darktable's linear Rec.2020 working space.
		err := set("channelmixerrgb", object{
			"adaptation": "DT_ADAPTATION_RGB", "illuminant": "DT_ILLUMINANT_PIPE", "gamut": 0, "clip": false,
			"red":   []float64{math.Exp2(.0045*w + .001*t), 0, 0, 0},
			"green": []float64{0, math.Exp2(-.003 * t), 0, 0},
			"blue":  []float64{0, 0, math.Exp2(-.006*w + .001*t), 0},
		})
		if err != nil {
			return err
		}
	}
	balance := object{}
	for _, pair := range []struct {
		key, field string
		scale      float64
	}{
		{"contrast", "contrast", .005}, {"saturation", "chroma_global", .01}, {"vibrance", "vibrance", .01},
		{"shadows", "shadows_Y", .009}, {"highlights", "highlights_Y", .009},
		{"shadow_hue", "shadows_H", 1}, {"shadow_chroma", "shadows_C", .0009},
		{"highlight_hue", "highlights_H", 1}, {"highlight_chroma", "highlights_C", .0009},
	} {
		if x := v[pair.key]; x != 0 {
			balance[pair.field] = x * pair.scale
		}
	}
	if len(balance) > 0 {
		if err := set("colorbalancergb", balance); err != nil {
			return err
		}
	}
	if g.Input != "rec709" {
		return set("sigmoid", object{"middle_grey_contrast": 1.4})
	}
	return nil
}

func (w workspace) lutWorkspace() workspace { return workspace{w.path("cache/v")} }

func (w workspace) renderGrid(ctx context.Context, g videoGrade, output string) error {
	if !slices.Contains(strings.Fields(videoInputs), g.Input) {
		return errors.New("unknown video input profile")
	}
	// Separate disposable catalog. Its only images are immutable color
	// lattices, one per input profile. Reset only this synthetic image.
	vw := w.lutWorkspace()
	lock, err := vw.lock(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	grid := vw.path("grid-v1-" + g.Input + ".pfm")
	if _, err := os.Stat(grid); os.IsNotExist(err) {
		_, err = writeNew(object{"path": grid}, []string{".pfm"}, func(path string) (object, error) {
			return object{}, os.WriteFile(path, videoGrid(g.Input), 0600)
		})
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	e, err := vw.connect(ctx, true)
	if err != nil {
		return err
	}
	defer e.conn.Close()
	stop := context.AfterFunc(ctx, func() { e.conn.Close() })
	defer stop()
	id, err := e.importOne(grid)
	if err != nil {
		return err
	}
	if _, err = e.call("session_open", object{"imgid": id}); err != nil {
		return err
	}
	if _, err = e.call("reset", nil); err != nil {
		return err
	}
	if err = g.apply(e); err != nil {
		return err
	}
	_, err = e.render(request{action: "export", id: id, args: object{"path": output, "profile": "DT_COLORSPACE_LIN_REC709", "bpp": 32, "metadata": "none", "save": true}})
	return err
}

func (w workspace) writeCube(ctx context.Context, g videoGrade, path string) error {
	render := filepath.Join(filepath.Dir(path), "grid.pfm")
	if err := w.renderGrid(ctx, g, render); err != nil {
		return fmt.Errorf("video color transform: %w", err)
	}
	defer os.Remove(render)
	data, err := os.ReadFile(render)
	if err != nil {
		return err
	}
	header := bytes.SplitN(data, []byte("\n"), 4)
	if len(header) != 4 || string(header[0]) != "PF" || string(header[1]) != fmt.Sprintf("%d %d", gridWidth, gridHeight) ||
		!bytes.HasPrefix(header[2], []byte("-1.")) || len(header[3]) != gridWidth*gridHeight*12 {
		return errors.New("unexpected darktable float grid")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	out := bufio.NewWriterSize(f, 65536)
	fmt.Fprintf(out, "TITLE \"dt %s to Rec.709 Gamma 2.4\"\nLUT_3D_SIZE %d\n", g.Input, cubeSize)
	pixels := header[3]
	fade := g.Values["fade"] * .0015
	for len(pixels) > 0 {
		line := out.AvailableBuffer()
		for i := range 3 {
			x := float64(math.Float32frombits(binary.LittleEndian.Uint32(pixels)))
			pixels = pixels[4:]
			if math.IsInf(x, 0) || math.IsNaN(x) {
				return errors.New("non-finite value in darktable color transform")
			}
			x = math.Pow(min(1, max(0, x)), 1/2.4)
			x += fade * (1 - x) * (1 - x)
			line = strconv.AppendFloat(line, x, 'f', 7, 64)
			if i < 2 {
				line = append(line, ' ')
			}
		}
		if _, err := out.Write(append(line, '\n')); err != nil {
			return err
		}
	}
	if err := out.Flush(); err != nil {
		return err
	}
	return f.Close()
}
