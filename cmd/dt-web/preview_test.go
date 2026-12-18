package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

// Script app-server notifications through the same JSON and SSE paths as a
// real turn. No second darktable render should be requested for a frame.
func TestLivePreview(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 256, 128)), nil); err != nil {
		t.Fatal(err)
	}
	for _, opt := range []bool{true, false} {
		f := newFixture(t)
		body := "{}"
		if opt {
			body = `{"previews":true}`
		}
		done := f.request(post(route+"/turns", body))
		f.reply(t, f.read(t, "account/read"), object{"account": object{"type": "chatgpt"}})
		f.preview(t, 7, "original")
		f.reply(t, f.read(t, "thread/start"), object{"thread": object{"id": "local"}})
		start := f.read(t, "turn/start")
		args := object{"imgid": 7, "quality": 90}
		meta := object{"imgid": 7, "private": "private"}
		part := object{"type": "image", "mimeType": "image/jpeg", "data": jpg.Bytes()}
		item := object{"type": "mcpToolCall", "id": "step", "server": "dt", "tool": "dt_preview", "status": "completed",
			"arguments": args, "result": object{"structuredContent": meta, "content": []object{part}}}
		notify := func(thread, turn string) {
			f.notify(t, "item/completed", object{"threadId": thread, "turnId": turn, "item": item})
		}
		// App-server may emit the first preview before acknowledging turn/start.
		notify("local", "active")
		f.reply(t, start, object{"turn": object{"id": "active"}})
		notify("other", "active")
		notify("local", "old")
		item["server"] = "playwright"
		notify("local", "active")
		item["server"] = "dt"
		item["status"] = "failed"
		notify("local", "active")
		item["status"] = "completed"
		args["imgid"] = 8
		notify("local", "active")
		args["imgid"] = 7
		meta["imgid"] = 8
		notify("local", "active")
		meta["imgid"] = 7
		part["mimeType"] = "image/png"
		notify("local", "active")
		part["mimeType"] = "image/jpeg"
		item["result"].(object)["isError"] = true
		notify("local", "active")
		delete(item["result"].(object), "isError")
		part["data"] = []byte("private")
		notify("local", "active")
		part["data"] = jpg.Bytes()
		args["history_end"] = 0
		notify("local", "active")
		args["uncropped"] = true
		notify("local", "active")
		args["zoom"] = 1
		notify("local", "active")
		args["proof"] = object{"profile": "srgb"}
		notify("local", "active")
		args["diagnostic"] = object{"operation": "exposure"}
		notify("local", "active")
		args["show_mask"] = object{"operation": "exposure"}
		notify("local", "active")
		f.notify(t, "turn/completed", object{"threadId": "local", "turn": object{"id": "active", "status": "interrupted"}})
		out := result(t, done, 200)
		if strings.Contains(out, "private") || strings.Contains(out, `"arguments"`) || strings.Contains(out, `"result"`) {
			t.Fatal("exposed raw tool output")
		}
		b64 := base64.StdEncoding.EncodeToString(jpg.Bytes())
		if !opt {
			if strings.Contains(out, b64) || strings.Contains(out, `"type":"preview"`) {
				t.Fatal("images sent without opt-in")
			}
			continue
		}
		if strings.Count(out, b64) != 7 {
			t.Fatal("expected exactly seven scoped frames")
		}
		var views []string
		for _, line := range strings.Split(out, "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev struct {
				Type, ItemID, TurnID, View string
				JPEG                       []byte
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				t.Fatal(err)
			}
			if ev.Type == "preview" {
				if ev.ItemID != "step" || ev.TurnID != "active" || !bytes.Equal(ev.JPEG, jpg.Bytes()) {
					t.Fatal("wrong preview frame")
				}
				views = append(views, ev.View)
			}
		}
		if strings.Join(views, ",") != "photo,history,uncropped,zoom,proof,diagnostic,mask" {
			t.Fatal(views)
		}
	}
}
