package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"
)

// Grades are immutable darktable virtual copies, indexed from Base (0).
// Only the original working imgid is ever passed to the model for editing.
type grade struct {
	ImageID int    `json:"imgid"`
	Prompt  string `json:"prompt,omitempty"`
}

func (s *server) snapshot(ctx context.Context, p *photo, prompt string, virgin bool) error {
	out, err := s.c.tool(ctx, "dt_call", object{
		"action": "image_duplicate", "imgid": p.ImageID, "params": object{"virgin": virgin},
	})
	if err != nil {
		return err
	}
	var copy grade
	if json.Unmarshal(out.Structured, &copy) != nil || copy.ImageID < 1 || copy.ImageID == p.ImageID {
		return errors.New("darktable returned an invalid grade")
	}
	number := len(p.Grades)
	copy.Prompt = prompt
	p.Grades = append(p.Grades, copy)
	p.CurrentGrade = &number
	return nil
}

// A turn may contain many operations, or just a conversation. Commit a
// changed grade before reporting completion, even if the browser disconnects.
func (s *server) finishGrade(ctx context.Context, p *photo, before []byte, previous *int, prompt string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	after, err := s.currentPreview(ctx, *p)
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		p.CurrentGrade = previous
		return s.save(*p)
	}
	if err := s.snapshot(ctx, p, prompt, false); err != nil {
		return err
	}
	return s.saveEdit(*p)
}

// Only publish work for an immutable, durably saved edit. Rendering it
// belongs to the server, independent of the turn or the requesting tab.
func (s *server) saveEdit(p photo) error {
	if err := s.save(p); err != nil {
		return err
	}
	if p.CurrentGrade != nil && s.queue != nil {
		s.queue.enqueueJPEG(p)
	}
	return nil
}

func (s *server) currentPreview(ctx context.Context, p photo) ([]byte, error) {
	return s.previewJPEG(ctx, object{"imgid": p.ImageID, "width": 1600, "height": 1600, "quality": 91})
}

func (s *server) historyEnd(ctx context.Context, id int) (int, error) {
	out, err := s.c.tool(ctx, "dt_call", object{"action": "history_list", "imgid": id})
	if err != nil {
		return 0, err
	}
	var state struct {
		End *int `json:"history_end"`
	}
	if json.Unmarshal(out.Structured, &state) != nil || state.End == nil {
		return 0, errors.New("missing history position")
	}
	return *state.End, nil
}

// Older photos have no snapshots. Read just the ending history positions of
// completed edits from Codex, discarding branches overwritten by later edits.
func (s *server) previousEnds(ctx context.Context, p photo, base, current int) []int {
	if p.Thread == "" || current <= base+1 {
		return nil
	}
	var result struct {
		Thread struct {
			Turns []struct {
				Status string
				Items  []struct {
					Server, Tool, Status string
					Result               struct{ StructuredContent json.RawMessage }
				}
			}
		}
	}
	if err := s.c.call(ctx, "thread/read", object{"threadId": p.Thread, "includeTurns": true}, &result); err != nil {
		log.Print("Could not read earlier grades. Keeping the current edit and base.")
		return nil
	}
	var ends []int
	for _, turn := range result.Thread.Turns {
		end := 0
		for _, item := range turn.Items {
			if item.Server != "dt" || item.Tool != "dt_call" || item.Status != "completed" {
				continue
			}
			var step struct {
				ImageID int  `json:"imgid"`
				Start   *int `json:"history_start"`
				End     int  `json:"history_end"`
			}
			if json.Unmarshal(item.Result.StructuredContent, &step) != nil || step.ImageID != p.ImageID || step.Start == nil {
				continue
			}
			for len(ends) > 0 && ends[len(ends)-1] > *step.Start {
				ends = ends[:len(ends)-1]
			}
			end = step.End
		}
		if turn.Status == "completed" && end > base && end < current && (len(ends) == 0 || end > ends[len(ends)-1]) {
			ends = append(ends, end)
		}
	}
	return ends
}

// Only rewind new virtual copies. The user's working image stays untouched.
func (s *server) upgradePhotos(ctx context.Context) error {
	photos, err := s.photos()
	if err != nil {
		return err
	}
	for _, p := range photos {
		if p.ImageID == 0 || len(p.Grades) != 0 {
			continue
		}
		if err := s.snapshot(ctx, &p, "", true); err != nil {
			return err
		}
		base, err := s.historyEnd(ctx, p.Grades[0].ImageID)
		if err != nil {
			return err
		}
		current, err := s.historyEnd(ctx, p.ImageID)
		if err != nil {
			return err
		}
		for _, end := range s.previousEnds(ctx, p, base, current) {
			if err := s.snapshot(ctx, &p, "", false); err != nil {
				return err
			}
			copy := p.Grades[len(p.Grades)-1]
			if _, err := s.c.tool(ctx, "dt_call", object{"action": "history_end", "imgid": copy.ImageID, "params": object{"end": end}}); err != nil {
				return err
			}
		}
		if current < base {
			// Undoing import defaults is a working state, not a completed grade.
			p.CurrentGrade = nil
		} else if current > base {
			if err := s.snapshot(ctx, &p, "", false); err != nil {
				return err
			}
		}
		if err := s.save(p); err != nil {
			return err
		}
	}
	return nil
}

func (p photo) image(number *int) (int, error) {
	if p.ImageID == 0 {
		return 0, errors.New("photo still importing")
	}
	if number == nil {
		return p.ImageID, nil
	}
	if *number < 0 || *number >= len(p.Grades) {
		return 0, errors.New("unknown grade")
	}
	return p.Grades[*number].ImageID, nil
}

// Viewing and exporting never change the live history or the undo stack.
func (p photo) displayImage(r *http.Request) (int, error) {
	if p.ImageID == 0 {
		return 0, errors.New("photo still importing")
	}
	if !r.URL.Query().Has("grade") {
		return p.ImageID, nil
	}
	n, err := strconv.Atoi(r.URL.Query().Get("grade"))
	if err != nil {
		return 0, errors.New("invalid grade number")
	}
	return p.image(&n)
}

// Restore a selected version only when the user actually edits from it.
// This preserves masks, module order and the original undo/redo history.
func (s *server) selectGrade(ctx context.Context, p *photo, number *int) error {
	if number == nil || (p.CurrentGrade != nil && *p.CurrentGrade == *number) {
		return nil
	}
	source, err := p.image(number)
	if err != nil {
		return err
	}
	_, err = s.c.tool(ctx, "dt_call", object{
		"action": "history_paste",
		"params": object{"from": source, "imgids": []int{p.ImageID}, "mode": "restore"},
	})
	if err != nil {
		return err
	}
	p.CurrentGrade = number
	return s.save(*p)
}
