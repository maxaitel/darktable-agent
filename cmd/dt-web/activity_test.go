package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestActivityEvents(t *testing.T) {
	f := newFixture(t)
	f.s.active = &stream{thread: "local", turn: "a", events: make(chan event, 8)}
	item := object{
		"id": "tool-1", "type": "mcpToolCall", "server": "dt", "tool": "dt_call",
		"arguments": object{"action": "module_set", "params": object{"operation": "colorbalancergb", "values": "private"}},
		"result":    object{"content": "private"},
	}
	notify := func(method string, item object) {
		b, _ := json.Marshal(object{"threadId": "local", "turnId": "a", "item": item})
		f.s.notify(method, b)
	}
	notify("item/completed", object{"type": "reasoning", "text": "private"})
	notify("item/started", item)
	item["status"], item["durationMs"] = "completed", 1550
	notify("item/completed", item)
	notify("item/completed", object{"id": "search", "type": "webSearch", "query": "private"})
	notify("item/completed", object{"id": "failed", "type": "mcpToolCall", "tool": "browser_navigate", "status": "failed", "arguments": object{"url": "private"}})
	if len(f.s.active.events) != 4 {
		t.Fatal("wrong number of tool events")
	}
	first, last, web, failed := <-f.s.active.events, <-f.s.active.events, <-f.s.active.events, <-f.s.active.events
	if first.Item != "tool-1" || first.Label != "Adjusting color balance" || first.Status != "inProgress" ||
		last.Item != first.Item || last.Label != "Adjusted color balance" || last.Duration == nil || *last.Duration != 1550 ||
		web.Status != "completed" || web.Label != "Searched the web" || failed.Status != "failed" {
		t.Fatalf("unexpected events: %+v %+v %+v %+v", first, last, web, failed)
	}
	b, _ := json.Marshal([]event{first, last, web, failed})
	if strings.Contains(string(b), "private") {
		t.Fatal("raw input or output leaked")
	}
}

func TestLatestRun(t *testing.T) {
	f := newFixture(t)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+route+"/run", nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "null" {
		t.Fatal("expected no run for new photo")
	}
	p, _ := f.s.load(photoID)
	p.Thread = "own-thread"
	p.LastRun = &runSettings{Turn: "latest", Model: "test-model", Effort: "max"}
	if err := f.s.save(p); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"latest", "older"} {
		done := f.request(httptest.NewRequest("GET", "http://localhost"+route+"/run?threadId=other", nil))
		m := f.read(t, "thread/turns/list")
		var params struct {
			ThreadID, SortDirection, ItemsView string
			Limit                              int
		}
		if json.Unmarshal(m.Params, &params) != nil || params.ThreadID != p.Thread || params.SortDirection != "desc" || params.ItemsView != "full" || params.Limit != 1 {
			t.Fatal(string(m.Params))
		}
		f.reply(t, m, object{"data": []object{{
			"id": id, "status": "completed", "startedAt": 42, "durationMs": 12345,
			"items": []object{
				{"type": "userMessage", "content": "private"},
				{"type": "reasoning", "summary": "private", "text": "private"},
				{"type": "commandExecution", "id": "c", "command": "private", "aggregatedOutput": "private", "status": "failed"},
				{"type": "mcpToolCall", "id": "a", "tool": "dt_call", "status": "completed", "arguments": object{"action": "module_get", "params": object{"operation": "private"}}},
				{"type": "agentMessage", "id": "note", "text": "Lifted the highlights."},
			},
		}}})
		body := result(t, done, 200)
		if strings.Contains(body, "private") || strings.Contains(body, "test-model") != (id == "latest") ||
			strings.Contains(body, "max") != (id == "latest") || !strings.Contains(body, `"durationMs":12345`) ||
			!strings.Contains(body, "Lifted the highlights.") || !strings.Contains(body, "Checked module settings") ||
			!strings.Contains(body, `"status":"failed"`) || strings.Count(body, `"type":"tool"`) != 2 {
			t.Fatal(body)
		}
	}
}
