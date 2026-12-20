package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type openInput struct {
	Path string `json:"path" jsonschema:"Absolute path to one photo or video clip."`
}
type helpInput struct {
	Action string `json:"action,omitempty" jsonschema:"Action to explain. Omit for directory."`
	Scope  string `json:"scope,omitempty" jsonschema:"Filter to video, photo or catalog actions."`
}
type actionInput struct {
	Action string `json:"action" jsonschema:"An action from dt_help, e.g. video_grade, module_set, history_list or export."`
	ID     int    `json:"imgid,omitempty" jsonschema:"From dt_open. Omit for catalog-wide actions."`
	Params object `json:"params,omitempty" jsonschema:"Arguments for the action. For video_grade pass controls directly, e.g. {warmth: 8}."`
}
type previewInput struct {
	ID         int       `json:"imgid"`
	Width      int       `json:"width,omitempty"`
	Height     int       `json:"height,omitempty"`
	Quality    int       `json:"quality,omitempty" jsonschema:"JPEG quality from 1 to 100."`
	Time       *float64  `json:"time,omitempty" jsonschema:"Video frame in seconds. Omit for a contact sheet."`
	Times      []float64 `json:"times,omitempty" jsonschema:"Up to nine video timestamps in seconds."`
	Compare    bool      `json:"compare,omitempty" jsonschema:"Video source beside grade."`
	Original   bool      `json:"original,omitempty" jsonschema:"Show unprocessed video."`
	Zoom       float64   `json:"zoom,omitempty" jsonschema:"1 for actual pixels or 2 for 200 percent. Omit for fit."`
	X          *float64  `json:"center_x,omitempty" jsonschema:"Horizontal fraction of the displayed image."`
	Y          *float64  `json:"center_y,omitempty" jsonschema:"Vertical fraction of the displayed image."`
	Diagnostic object    `json:"diagnostic,omitempty" jsonschema:"Use operation, instance, view and options from module_get."`
	Proof      object    `json:"proof,omitempty" jsonschema:"Use profile, intent, bpc and gamut for a soft proof."`
	Mask       object    `json:"show_mask,omitempty" jsonschema:"Use operation and instance for yellow overlay. Add channel such as g_in to inspect a channel."`
	History    *int      `json:"history_end,omitempty" jsonschema:"Preview an earlier step without changing the edit."`
	Uncropped  bool      `json:"uncropped,omitempty"`
}

// Both ordinary previews and restore comparisons are returned inline.
func mcpResult(res result, err error) (*mcp.CallToolResult, object, error) {
	if err != nil || len(res.image) == 0 {
		return nil, res.data, err
	}
	delete(res.data, "file")
	delete(res.data, "path")
	text, err := json.Marshal(res.data)
	if err != nil {
		return nil, nil, err
	}
	content := []mcp.Content{
		&mcp.TextContent{Text: string(text)},
		&mcp.ImageContent{Data: res.image, MIMEType: "image/jpeg"},
	}
	return &mcp.CallToolResult{Content: content}, res.data, nil
}

func serve(ctx context.Context, w workspace, imageID int) error {
	s := photoServer(w, imageID)
	defer s.jobs.close()
	return s.Run(ctx, &mcp.StdioTransport{})
}

type dtServer struct {
	*mcp.Server
	jobs *videoJobs
}

func newMCPServer(w workspace) *dtServer {
	return photoServer(w, 0)
}

// Only the private control thread can open, export or snapshot files.
// Each model thread gets a separate MCP process bound to its working image.
// New actions are unavailable to that process until reviewed here.
func gradingAction(action string) bool {
	switch action {
	case "module_list", "module_get", "module_set", "module_enable", "module_add",
		"module_reset", "module_move", "module_rename", "order_get",
		"picker_list", "picker_apply", "curve_get", "curve_set", "capture_autotune",
		"geometry_get", "geometry_set", "perspective_fit", "coords", "sample",
		"toneequal_mask", "blend_get", "blend_set", "mask_pick", "mask_list",
		"mask_transform", "mask_manage", "mask_library", "mask_add", "mask_set",
		"mask_node", "mask_attach", "mask_remove", "retouch_list", "retouch_add",
		"retouch_set", "retouch_scales", "retouch_transfer", "retouch_remove",
		"liquify_get", "liquify_set", "liquify_node", "history_list", "undo", "redo":
		return true
	}
	return false
}

func photoServer(w workspace, imageID int) *dtServer {
	restricted := imageID > 0
	instructions := "To color grade a local video or photo, dt_open its path and dt_preview the returned imgid. Use dt_call (video_grade for clips, module_set for photos), preview again, then export to a new path. dt_help gives parameters."
	callHelp := "Edits autosave. For clips use video_grade. For photos inspect module_list or module_get, then module_set. Export with action=export and params.path (.mov ProRes, .mp4 H.264, .cube LUT or a photo format)."
	previewHelp := "See video frames or a photo inline. Use history_end for earlier edits. Photo previews support zoom and masks."
	if restricted {
		instructions = "Edit only the already open image using its supplied imgid. Use dt_help for the available editing controls and dt_preview to inspect your work. The application manages files, snapshots and export."
		callHelp = "Apply a color grade, adjust exposure, white balance or contrast. Use dt_help to list actions and dt_preview to inspect your changes."
		previewHelp = "Check a photo's color grade, inspect a zoomed region or view a module mask inline. Use history_end to compare with an earlier edit."
	}
	jobs := &videoJobs{wait: 20 * time.Second}
	s := mcp.NewServer(&mcp.Implementation{
		Name:        "dt",
		Version:     "0.2.0",
		Title:       "dt photo and video grading",
		Description: "Nondestructive darktable color grading for local photos and videos. Export photos, movies and Resolve LUTs.",
	}, &mcp.ServerOptions{Instructions: instructions})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dt_help",
		Title:       "Browse darktable actions",
		Description: "Find video or photo actions. Pass an action such as video_grade for units and usage.",
	},
		func(ctx context.Context, _ *mcp.CallToolRequest, in helpInput) (*mcp.CallToolResult, any, error) {
			if in.Scope != "" {
				if in.Action != "" || (in.Scope != "photo" && in.Scope != "catalog" && in.Scope != "video") {
					return nil, nil, errors.New("use action alone, or filter with scope=video, photo or catalog")
				}
				in.Action = in.Scope
			}
			text, err := describeActions(in.Action, restricted)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, err
		})
	if !restricted {
		mcp.AddTool(s, &mcp.Tool{
			Name:        "dt_open",
			Title:       "Open a video or photo for grading",
			Description: "Start here to color grade or colour correct local footage (MP4, MOV, Canon Log 3) or photos (RAW, JPEG, TIFF). Opens by reference. Returns imgid.",
		},
			func(ctx context.Context, _ *mcp.CallToolRequest, in openInput) (*mcp.CallToolResult, object, error) {
				res, err := w.run(ctx, request{action: "open", args: object{"path": in.Path}, mcp: true})
				return nil, res.data, err
			})
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dt_call",
		Title:       "Grade clips or edit photos",
		Description: callHelp,
	},
		func(ctx context.Context, _ *mcp.CallToolRequest, in actionInput) (*mcp.CallToolResult, object, error) {
			if restricted && (in.ID != imageID || !gradingAction(in.Action)) {
				return nil, nil, errors.New("use the assigned image and a grading action from dt_help")
			}
			if in.Action == "preview" || in.Action == "open" {
				return nil, nil, errors.New("use dt_preview or dt_open")
			}
			if in.Action == "video_status" {
				return mcpResult(jobs.status(ctx, in.ID, in.Params))
			}
			run := func(ctx context.Context) (result, error) {
				return w.run(ctx, request{action: in.Action, id: in.ID, args: in.Params, mcp: true})
			}
			if in.Action == "export" && in.ID >= videoIDBase {
				return mcpResult(jobs.start(ctx, in.ID, run))
			}
			return mcpResult(run(ctx))
		})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dt_preview",
		Title:       "Preview a grade",
		Description: previewHelp,
	},
		func(ctx context.Context, _ *mcp.CallToolRequest, in previewInput) (*mcp.CallToolResult, object, error) {
			if restricted && (in.ID != imageID || in.Proof != nil) {
				return nil, nil, errors.New("preview the assigned image without external proof profiles")
			}
			var p object
			b, err := json.Marshal(in)
			if err != nil {
				return nil, nil, err
			}
			if err = json.Unmarshal(b, &p); err != nil {
				return nil, nil, err
			}
			delete(p, "imgid")
			return mcpResult(w.run(ctx, request{action: "preview", id: in.ID, args: p, mcp: true}))
		})
	return &dtServer{Server: s, jobs: jobs}
}
