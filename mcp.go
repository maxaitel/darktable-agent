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

func serve(ctx context.Context, w workspace) error {
	return newMCPServer(w).Run(ctx, &mcp.StdioTransport{})
}

func newMCPServer(w workspace) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:        "dt",
		Version:     "0.1.0",
		Title:       "darktable photo editor",
		Description: "Nondestructive color grading, color correction, RAW development, masking and export for local photos.",
	}, &mcp.ServerOptions{
		Instructions: `For requests like "color grade this photo", "colour grade IMG_1234.CR3" or "give this shot a film look", start with dt_open on the local photo.` +
			" Pass its imgid to dt_preview to inspect the image, adjust modules with dt_call, then check the result with dt_preview. Use dt_help for action parameters." +
			" Edits autosave in a private darktable catalog. To deliver an edited file, export to a new path.",
	})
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
			text, err := describe(in.Action)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, err
		})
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
	mcp.AddTool(s, &mcp.Tool{
		Name:  "dt_call",
		Title: "Edit photos and manage the darktable catalog",
		Description: "Apply a color grade, adjust exposure, white balance or contrast, or run another darktable action from dt_help. " +
			"Use module_list and module_get to inspect controls and module_set to edit. Edits autosave. " +
			"Mask positions default to image fractions. Use space=pixels for fine placement, mask_import for soft masks, mask_trace for paths, mask_render for measurements. Use export with path to write a new file.",
	},
		func(ctx context.Context, _ *mcp.CallToolRequest, in actionInput) (*mcp.CallToolResult, object, error) {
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
