package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A private, non-interactive Codex CLI session owns the background edit.
// Only media, a brief and a grade selection cross the web boundary. No
// caller gets a shell, CLI flags, a thread ID to attach to, or a login flow.
func (s *server) gradeJob(ctx context.Context, p *photo, j job, f *feed) error {
	if err := s.selectGrade(ctx, p, j.Grade); err != nil {
		return err
	}
	before, err := s.currentPreview(ctx, *p)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "darkroom-input-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	preview := filepath.Join(dir, "preview.jpg")
	if err = os.WriteFile(preview, before, 0600); err != nil {
		return err
	}
	instruction := instructions(p.ImageID)
	args := []string{"exec", "--json", "--skip-git-repo-check", "-c", "developer_instructions=" + strconv.Quote(instruction)}
	// Give the model a separate MCP instance scoped to just this working image.
	mcpArgs, err := json.Marshal(gradingArgs(p.ImageID))
	if err != nil {
		return err
	}
	args = append(args, "-c", "mcp_servers.dt.args="+string(mcpArgs))
	args = append(args, referenceArgs()...)
	if p.Thread != "" {
		args = append(args, "resume", "--image", preview, p.Thread, "-")
	} else {
		args = append(args, "--image", preview, "-")
	}
	cmd := exec.CommandContext(ctx, "codex", args...)
	cmd.Dir = filepath.Join(s.work, p.ID)
	cmd.Stdin = strings.NewReader(brief(j.Prompt, p.Thread == ""))
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	previous := p.CurrentGrade
	p.CurrentGrade = nil
	p.LastRun = &runSettings{Turn: j.ID, Effort: s.c.effort, Model: s.c.model}
	if err = s.save(*p); err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	thread, streamErr := consumeExec(out, p.ImageID, f)
	if streamErr != nil {
		_ = cmd.Process.Signal(os.Interrupt)
		out.Close()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if streamErr != nil {
		return streamErr
	}
	if waitErr != nil {
		return waitErr
	}
	if thread != "" {
		p.Thread = thread
	}
	return s.finishGrade(ctx, p, before, previous, j.Prompt)
}

func gradeError(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "token") || strings.Contains(msg, "log in") || strings.Contains(msg, "login") || strings.Contains(msg, "sign in") || strings.Contains(msg, "sign-in") || strings.Contains(msg, "unauthorized"):
		return "The server needs a fresh Codex sign-in. Your photo is saved."
	case strings.Contains(msg, "limit") || strings.Contains(msg, "quota"):
		return "Codex reached a usage limit. Your photo is saved. Retry when usage resets."
	default:
		return "The grade could not finish. Your photo is saved. Retry to continue."
	}
}

// JSONL is decoded as a sequence of complete JSON values. A single inline
// JPEG can exceed the line length accepted by a buffered scanner.
func consumeExec(src io.Reader, imgid int, f *feed) (string, error) {
	var thread, issue string
	completed := false
	decoder := json.NewDecoder(src)
	started := make(map[string]time.Time)
	for {
		var e struct {
			Type, Message string
			Thread        string `json:"thread_id"`
			Error         struct{ Message string }
			Item          struct {
				runItem
				Server string
				Result json.RawMessage
			}
		}
		err := decoder.Decode(&e)
		if err == io.EOF {
			break
		}
		if err != nil {
			return thread, fmt.Errorf("invalid Codex event: %w", err)
		}
		switch e.Type {
		case "thread.started":
			thread = e.Thread
		case "error":
			issue = e.Message
		case "turn.failed":
			if e.Error.Message != "" {
				issue = e.Error.Message
			}
		case "turn.completed":
			completed = true
		case "item.started", "item.completed":
			item := e.Item.runItem
			start := e.Type == "item.started"
			if start {
				started[item.ID] = time.Now()
			} else if when, ok := started[item.ID]; ok {
				ms := time.Since(when).Milliseconds()
				item.DurationMs = &ms
				delete(started, item.ID)
			}
			switch item.Type {
			case "agent_message":
				if !start && item.Text != "" {
					f.record(event{Type: "text", Item: item.ID, Delta: item.Text})
				}
				continue
			case "mcp_tool_call":
				item.Type = "mcpToolCall"
			case "command_execution":
				item.Type = "commandExecution"
			case "web_search":
				item.Type = "webSearch"
			case "file_change":
				item.Type = "fileChange"
			case "image_view":
				item.Type = "imageView"
			default:
				continue
			}
			ev := item.toolEvent(start)
			f.record(ev)
			if !start && item.Type == "mcpToolCall" && e.Item.Server == "dt" && ev.Tool == "dt_preview" && ev.Status == "completed" {
				ev.Turn = f.run.ID
				ev.preview = &previewSource{args: item.Arguments, result: e.Item.Result}
				if frame := ev.frame(imgid); frame != nil {
					f.frame(frame)
				}
			}
		}
	}
	if !completed {
		if issue == "" {
			issue = "Codex disconnected during the grade."
		}
		// Sanitize CLI error messages before crossing the process boundary.
		return thread, errors.New(gradeError(errors.New(issue)))
	}
	return thread, nil
}
