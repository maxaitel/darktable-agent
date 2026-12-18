package main

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
)

// Retain the result only until its matching turn consumes the event. The
// bytes returned to Codex preserve zoom, masks and the exact point in history
// even when another edit lands before the frontend receives the event.
type previewSource struct {
	args, result json.RawMessage
}

func (e event) frame(imageID int) object {
	var args struct {
		ImgID             int
		Zoom              float64
		ShowMask          map[string]any `json:"show_mask"`
		Diagnostic, Proof map[string]any
		Uncropped         bool
		HistoryEnd        *int `json:"history_end"`
	}
	if json.Unmarshal(e.preview.args, &args) != nil || args.ImgID != imageID {
		return nil
	}
	var result struct {
		toolResult
		ExecStructured json.RawMessage `json:"structured_content"`
	}
	if json.Unmarshal(e.preview.result, &result) != nil || result.IsError {
		return nil
	}
	if len(result.Structured) == 0 {
		result.Structured = result.ExecStructured
	}
	var meta struct{ ImgID int }
	if json.Unmarshal(result.Structured, &meta) != nil || meta.ImgID != imageID {
		return nil
	}
	for _, part := range result.Content {
		if part.Type != "image" || part.MimeType != "image/jpeg" {
			continue
		}
		size, err := jpeg.DecodeConfig(bytes.NewReader(part.Data))
		if err != nil || size.Width < 1 || size.Width > 8192 || size.Height < 1 || size.Height > 8192 {
			continue
		}
		view := "photo"
		switch {
		case args.ShowMask != nil:
			view = "mask"
		case args.Diagnostic != nil:
			view = "diagnostic"
		case args.Proof != nil:
			view = "proof"
		case args.Zoom > 0:
			view = "zoom"
		case args.Uncropped:
			view = "uncropped"
		case args.HistoryEnd != nil:
			view = "history"
		}
		return object{"type": "preview", "turnId": e.Turn, "itemId": e.Item, "view": view, "jpeg": part.Data}
	}
	return nil
}
