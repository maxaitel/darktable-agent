package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type openInput struct {
	Path string `json:"path" jsonschema:"Absolute path to a single photo."`
}
type helpInput struct {
	Action string `json:"action,omitempty" jsonschema:"Action to explain. Omit for directory."`
	Scope  string `json:"scope,omitempty" jsonschema:"Filter the directory to photo or catalog actions."`
}
type actionInput struct {
	Action string `json:"action" jsonschema:"An action from dt_help, e.g. module_get, module_set, mask_add, mask_node or history_list."`
	ID     int    `json:"imgid,omitempty" jsonschema:"From dt_open. Omit for catalog-wide actions."`
	Params object `json:"params,omitempty" jsonschema:"Arguments for the action. Example for module_set is {operation: exposure, values: {exposure: 0.4}}."`
}
type previewInput struct {
	ID         int      `json:"imgid"`
	Width      int      `json:"width,omitempty"`
	Height     int      `json:"height,omitempty"`
	Quality    int      `json:"quality,omitempty" jsonschema:"JPEG quality from 1 to 100."`
	Zoom       float64  `json:"zoom,omitempty" jsonschema:"1 for actual pixels or 2 for 200 percent. Omit for fit."`
	X          *float64 `json:"center_x,omitempty" jsonschema:"Horizontal fraction of the displayed image."`
	Y          *float64 `json:"center_y,omitempty" jsonschema:"Vertical fraction of the displayed image."`
	Diagnostic object   `json:"diagnostic,omitempty" jsonschema:"Use operation, instance, view and options from module_get."`
	Proof      object   `json:"proof,omitempty" jsonschema:"Use profile, intent, bpc and gamut for a soft proof."`
	Mask       object   `json:"show_mask,omitempty" jsonschema:"Use operation and instance for yellow overlay. Add channel such as g_in to inspect a channel."`
	History    *int     `json:"history_end,omitempty" jsonschema:"Preview an earlier step without changing the edit."`
	Uncropped  bool     `json:"uncropped,omitempty"`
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
	return photoServer(w, imageID).Run(ctx, &mcp.StdioTransport{})
}

func newMCPServer(w workspace) *mcp.Server {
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

func photoServer(w workspace, imageID int) *mcp.Server {
	restricted := imageID > 0
	instructions := `For requests like "color grade this photo", "colour grade example.CR3" or "give this shot a film look", start with dt_open on the local photo.` +
		" Pass its imgid to dt_preview to inspect the image, adjust modules with dt_call, then check the result with dt_preview. Use dt_help for action parameters." +
		" Edits autosave in a private darktable catalog. To deliver an edited file, export to a new path."
	callHelp := "Apply a color grade, adjust exposure, white balance or contrast. Use dt_help to list actions and dt_preview to inspect your changes."
	if restricted {
		instructions = "Edit only the already open image using its supplied imgid. Use dt_help for the available editing controls and dt_preview to inspect your work. The application manages files, snapshots and export."
	}
	s := mcp.NewServer(&mcp.Implementation{
		Name:        "dt",
		Version:     "0.1.0",
		Title:       "darktable photo editor",
		Description: "Nondestructive color grading, color correction, RAW development, masking and export for local photos.",
	}, &mcp.ServerOptions{Instructions: instructions})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dt_help",
		Title:       "Browse darktable actions",
		Description: "Find darktable actions for photo editing, masking, catalog management and export. Pass an action for units and usage.",
	},
		func(ctx context.Context, _ *mcp.CallToolRequest, in helpInput) (*mcp.CallToolResult, any, error) {
			if in.Scope != "" {
				if in.Action != "" || (in.Scope != "photo" && in.Scope != "catalog") {
					return nil, nil, errors.New("use action alone, or filter the directory with scope=photo or catalog")
				}
				in.Action = in.Scope
			}
			text, err := describeActions(in.Action, restricted)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, err
		})
	if !restricted {
		mcp.AddTool(s, &mcp.Tool{
			Name:  "dt_open",
			Title: "Open a photo for color grading or editing",
			Description: "Start here to color grade, color correct or edit an existing local photo (including RAW, JPEG and TIFF) in darktable. " +
				"Opens the original by reference in a private catalog. Pass the returned imgid to dt_preview and dt_call.",
		},
			func(ctx context.Context, _ *mcp.CallToolRequest, in openInput) (*mcp.CallToolResult, object, error) {
				res, err := w.run(ctx, request{action: "open", args: object{"path": in.Path}, mcp: true})
				return nil, res.data, err
			})
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dt_call",
		Title:       "Edit photos and manage the darktable catalog",
		Description: callHelp,
	},
		func(ctx context.Context, _ *mcp.CallToolRequest, in actionInput) (*mcp.CallToolResult, object, error) {
			if restricted && (in.ID != imageID || !gradingAction(in.Action)) {
				return nil, nil, errors.New("use the assigned image and a grading action from dt_help")
			}
			if in.Action == "preview" || in.Action == "open" {
				return nil, nil, errors.New("use dt_preview or dt_open")
			}
			return mcpResult(w.run(ctx, request{action: in.Action, id: in.ID, args: in.Params, mcp: true}))
		})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dt_preview",
		Title:       "Preview a darktable edit",
		Description: "Check a photo's color grade, inspect a zoomed region or view a module mask inline. Use history_end to compare with an earlier edit. Creates no persistent output.",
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
	return s
}
