package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// Loading an old edit must not move the working photo's history. Also check
// that multiple darktable commands in the same turn count as one grade.
func TestRecoverGrades(t *testing.T) {
	f := newFixture(t)
	if err := f.s.save(photo{ID: photoID, ImageID: 7, Thread: "old"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- f.s.upgradePhotos(context.Background()) }()
	f.copyGrade(t, 7, 8, true)
	for _, end := range []int{11, 28} {
		m := f.read(t, "mcpServer/tool/call")
		if !strings.Contains(string(m.Params), `"action":"history_list"`) {
			t.Fatal(string(m.Params))
		}
		f.reply(t, m, object{"structuredContent": object{"history_end": end}})
	}
	m := f.read(t, "thread/read")
	if !strings.Contains(string(m.Params), `"threadId":"old"`) {
		t.Fatal(string(m.Params))
	}
	step := func(id, start, end int) object {
		return object{"server": "dt", "tool": "dt_call", "status": "completed", "result": object{"structuredContent": object{"imgid": id, "history_start": start, "history_end": end}}}
	}
	f.reply(t, m, object{"thread": object{"turns": []object{
		{"status": "interrupted", "items": []object{step(7, 11, 12)}},
		{"status": "completed", "items": []object{step(7, 12, 13), step(7, 13, 21), step(70, 21, 23)}},
		{"status": "completed", "items": []object{step(7, 21, 28)}},
	}}})
	f.copyGrade(t, 7, 9, false)
	m = f.read(t, "mcpServer/tool/call")
	if !strings.Contains(string(m.Params), `"action":"history_end","imgid":9,"params":{"end":21}`) {
		t.Fatal(string(m.Params))
	}
	f.reply(t, m, object{})
	f.copyGrade(t, 7, 10, false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := f.s.upgradePhotos(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, ok := f.s.load(photoID)
	if !ok || p.ImageID != 7 || len(p.Grades) != 3 || p.Grades[0].ImageID != 8 || p.Grades[1].ImageID != 9 || p.Grades[2].ImageID != 10 || *p.CurrentGrade != 2 {
		t.Fatal(p)
	}
}

func TestGradeSelection(t *testing.T) {
	f := newFixture(t)
	p, _ := f.s.load(photoID)
	p.Grades = append(p.Grades, grade{ImageID: 9, Prompt: "vintage"})
	one := 1
	p.CurrentGrade = &one
	if err := f.s.save(p); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/preview?grade=-1", "/preview?grade=7", "/export.jpg?grade=bad", "/export.jpg?grade=2"} {
		result(t, f.request(httptest.NewRequest("GET", "http://localhost"+route+path, nil)), 400)
	}
	result(t, f.request(post(route+"/turns", `{"grade":7}`)), 400)
	result(t, f.request(post(route+"/edits", `{"action":"undo","grade":-1}`)), 400)

	done := f.request(httptest.NewRequest("GET", "http://localhost"+route+"/preview?grade=0&size=640", nil))
	f.preview(t, 8, "original")
	if got := result(t, done, 200); got != "original" {
		t.Fatal(got)
	}
	if live, _ := f.s.load(photoID); *live.CurrentGrade != 1 {
		t.Fatal("browsing changed the working grade")
	}

	done = f.request(post(route+"/turns", `{"prompt":"cooler","grade":0}`))
	f.reply(t, f.read(t, "account/read"), object{"account": object{"type": "chatgpt"}})
	m := f.read(t, "mcpServer/tool/call")
	var call struct {
		Arguments struct {
			Action string
			Params struct {
				From   int
				ImgIDs []int
				Mode   string
			}
		}
	}
	if err := json.Unmarshal(m.Params, &call); err != nil {
		t.Fatal(err)
	}
	a := call.Arguments
	if a.Action != "history_paste" || a.Params.From != 8 || a.Params.Mode != "restore" || len(a.Params.ImgIDs) != 1 || a.Params.ImgIDs[0] != 7 {
		t.Fatal(a)
	}
	f.reply(t, m, object{})
	f.preview(t, 7, "original")
	f.reply(t, f.read(t, "thread/start"), object{"thread": object{"id": "t"}})
	f.reply(t, f.read(t, "turn/start"), object{"turn": object{"id": "a"}})
	f.notify(t, "turn/completed", object{"threadId": "t", "turn": object{"id": "a", "status": "completed"}})
	f.preview(t, 7, "cool")
	f.copyGrade(t, 7, 10, false)
	if got := result(t, done, 200); !strings.Contains(got, `"grade":2`) {
		t.Fatal(got)
	}
	saved, _ := f.s.load(photoID)
	if len(saved.Grades) != 3 || saved.Grades[1] != p.Grades[1] || saved.Grades[2].Prompt != "cooler" {
		t.Fatal(saved)
	}
}

func TestRecoverUndoBeforeBase(t *testing.T) {
	f := newFixture(t)
	if err := f.s.save(photo{ID: photoID, ImageID: 7}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- f.s.upgradePhotos(context.Background()) }()
	f.copyGrade(t, 7, 8, true)
	for _, end := range []int{4, 0} {
		f.reply(t, f.read(t, "mcpServer/tool/call"), object{"structuredContent": object{"history_end": end}})
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	p, ok := f.s.load(photoID)
	if !ok || p.CurrentGrade != nil || p.ImageID != 7 || len(p.Grades) != 1 || p.Grades[0].ImageID != 8 {
		t.Fatal(p)
	}
}

func TestNoGradeForUnchangedOrStoppedTurn(t *testing.T) {
	for _, status := range []string{"completed", "failed", "interrupted"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			done := f.request(post(route+"/turns", ""))
			f.reply(t, f.read(t, "account/read"), object{"account": object{"type": "chatgpt"}})
			f.preview(t, 7, "before")
			f.reply(t, f.read(t, "thread/start"), object{"thread": object{"id": "t"}})
			f.reply(t, f.read(t, "turn/start"), object{"turn": object{"id": "a"}})
			f.notify(t, "turn/completed", object{"threadId": "t", "turn": object{"id": "a", "status": status}})
			if status == "completed" {
				f.preview(t, 7, "before")
			}
			result(t, done, 200)
			p, _ := f.s.load(photoID)
			if len(p.Grades) != 1 || (status == "completed") != (p.CurrentGrade != nil) {
				t.Fatal(p)
			}
		})
	}
}
