package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Codex stores the actual messages, calls and timing. Only the model settings
// are missing from turn history, so remember those for the matching turn.
type runSettings struct {
	Turn        string `json:"turnId"`
	Model       string `json:"model,omitempty"`
	Effort      string `json:"reasoningEffort,omitempty"`
	ReplacedJob string `json:"replacedJob,omitempty"`
}

type runItem struct {
	ID, Type, Status, Tool, Text string
	Arguments                    json.RawMessage
	DurationMs                   *int64
}

// Use fixed, readable labels for both the live stream and history. No paths,
// commands, queries, tool inputs or results are sent to the activity panel.
var moduleNames = map[string]string{
	"exposure": "exposure", "colorbalancergb": "color balance", "temperature": "white balance",
	"channelmixerrgb": "color calibration", "colorequal": "color equalizer", "colorzones": "color zones",
	"filmicrgb": "filmic RGB", "sigmoid": "sigmoid contrast", "agx": "AgX",
	"denoiseprofile": "noise reduction", "diffuse": "diffusion", "bilat": "local contrast",
	"contrastntexture": "contrast and texture", "grain": "grain", "vignette": "vignette",
	"crop": "crop", "lens": "lens correction", "toneequal": "tone equalizer", "rgbcurve": "RGB curve",
	"tonecurve": "tone curve", "bloom": "bloom", "primaries": "primaries", "sharpen": "sharpening",
	"highlights": "highlight recovery", "hazeremoval": "haze removal", "retouch": "retouching",
}

func (i runItem) toolEvent(starting bool) event {
	ev := event{Type: "tool", Item: i.ID, Tool: i.Type, Status: i.Status, Duration: i.DurationMs}
	if starting {
		ev.Status = "inProgress"
	} else if ev.Status == "" { // Web searches and image views have no status.
		ev.Status = "completed"
	}
	label := func(active, finished string) string {
		if ev.Status == "completed" {
			return finished
		}
		return active
	}
	switch i.Type {
	case "webSearch":
		ev.Label = label("Searching the web", "Searched the web")
	case "commandExecution":
		ev.Label = label("Running a command", "Ran a command")
	case "imageView":
		ev.Label = label("Inspecting an image", "Inspected an image")
	case "fileChange":
		ev.Label = label("Updating files", "Updated files")
	case "mcpToolCall":
		ev.Tool = i.Tool
		switch i.Tool {
		case "dt_help":
			ev.Label = label("Checking controls", "Checked controls")
		case "dt_preview":
			ev.Label = label("Reviewing the preview", "Reviewed the preview")
		case "dt_call":
			var args struct {
				Action string
				Params struct{ Operation string }
			}
			_ = json.Unmarshal(i.Arguments, &args)
			module := moduleNames[args.Params.Operation]
			if module == "" {
				module = "module settings"
			}
			switch args.Action {
			case "module_get", "blend_get", "curve_get":
				ev.Label = label("Checking ", "Checked ") + module
			case "module_set", "module_enable", "module_add", "module_action", "curve_set":
				ev.Label = label("Adjusting ", "Adjusted ") + module
			case "mask_add", "mask_set", "mask_node", "mask_pick", "mask_ai", "blend_set":
				ev.Label = label("Refining a mask", "Refined a mask")
			case "geometry_set", "perspective_fit":
				ev.Label = label("Adjusting framing", "Adjusted framing")
			case "render_variants":
				ev.Label = label("Rendering variations", "Rendered variations")
			case "sample", "scope", "pixels":
				ev.Label = label("Measuring colors", "Measured colors")
			case "history_list":
				ev.Label = label("Checking edit history", "Checked edit history")
			case "image_info", "module_list", "geometry_get", "mask_list", "preset_list":
				ev.Label = label("Checking photo settings", "Checked photo settings")
			default:
				ev.Label = label("Using darktable", "Used darktable")
			}
		case "browser_take_screenshot":
			ev.Label = label("Capturing a reference", "Captured a reference")
		case "browser_navigate":
			ev.Label = label("Opening a page", "Opened a page")
		default:
			switch {
			case strings.HasPrefix(i.Tool, "browser_"):
				ev.Label = label("Using the browser", "Used the browser")
			case strings.HasPrefix(i.Tool, "dt_"):
				ev.Label = label("Using darktable", "Used darktable")
			default:
				ev.Label = label("Using a tool", "Used a tool")
			}
		}
	default:
		return event{}
	}
	return ev
}

// Read only the latest turn, on demand. A run can finish without creating a
// grade, so never infer which version it belongs to from the selected image.
func (s *server) latestRun(w http.ResponseWriter, r *http.Request, p photo) {
	if j := s.libraryJob(p); j != nil {
		respond(w, 200, s.queue.savedRun(j))
		return
	}
	if p.Thread == "" {
		respond(w, 200, nil)
		return
	}
	var page struct {
		Data []struct {
			ID, Status string
			StartedAt  int64
			DurationMs *int64
			Items      []runItem
		}
	}
	if err := s.c.call(r.Context(), "thread/turns/list", object{
		"threadId": p.Thread, "limit": 1, "itemsView": "full", "sortDirection": "desc",
	}, &page); err != nil {
		fail(w, 502, "Could not load the last run.")
		return
	}
	if len(page.Data) == 0 {
		respond(w, 200, nil)
		return
	}
	turn := page.Data[0]
	items := []event{}
	for _, i := range turn.Items {
		if i.Type == "agentMessage" && i.Text != "" {
			items = append(items, event{Type: "text", Item: i.ID, Delta: i.Text})
		} else if ev := i.toolEvent(i.Status == "inProgress"); ev.Type != "" {
			items = append(items, ev)
		}
	}
	info := object{"turnId": turn.ID, "startedAt": turn.StartedAt, "durationMs": turn.DurationMs,
		"status": turn.Status, "items": items}
	if p.LastRun != nil && turn.ID == p.LastRun.Turn {
		info["model"], info["reasoningEffort"] = p.LastRun.Model, p.LastRun.Effort
	}
	respond(w, 200, info)
}
