package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

type object = map[string]any

type message struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

// A single app-server owns the login. Only this process sees its stdio stream.
// Decode complete JSON values because an inline photo can exceed scanner limits.
type codex struct {
	input         *json.Encoder
	writeMu       sync.Mutex
	mu            sync.Mutex
	next          int
	pending       map[string]chan message
	notify        func(string, json.RawMessage)
	done          chan struct{}
	control       string
	effort, model string
}

func referenceArgs() []string {
	if os.Getenv("DT_REFERENCES") != "1" {
		return nil
	}
	return []string{"-c", "web_search=live", "-c",
		`mcp_servers.playwright={url="http://browser:8931/mcp",default_tools_approval_mode="approve",tool_timeout_sec=90,enabled_tools=["browser_navigate","browser_snapshot","browser_take_screenshot","browser_close"]}`}
}

func startCodex(ctx context.Context, notify func(string, json.RawMessage)) (*codex, error) {
	cmd := exec.CommandContext(ctx, "codex", append([]string{"app-server", "--stdio"}, referenceArgs()...)...)
	// Codex diagnostics can include local paths, account details and request content.
	// Keep stdout private to the JSON decoder and stderr out of container logs.
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	c := &codex{input: json.NewEncoder(in), pending: make(map[string]chan message), notify: notify, done: make(chan struct{})}
	go func() {
		c.read(out)
		in.Close()
		close(c.done)
		cmd.Wait()
	}()
	timeout, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err = c.call(timeout, "initialize", object{"clientInfo": object{"name": "dt_local", "title": "Darkroom", "version": "0.1.0"}}, nil); err != nil {
		return nil, err
	}
	if err = c.send(object{"method": "initialized", "params": object{}}); err != nil {
		return nil, err
	}
	// This thread has no model turns. It lets the UI drive existing MCP tools
	// directly even before the user signs in.
	var reply struct {
		Thread                 struct{ ID string }
		ReasoningEffort, Model string
	}
	if err = c.call(timeout, "thread/start", object{"ephemeral": true}, &reply); err != nil {
		return nil, err
	}
	c.control = reply.Thread.ID
	c.effort, c.model = reply.ReasoningEffort, reply.Model
	return c, nil
}

func (c *codex) send(v object) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.input.Encode(v)
}

func (c *codex) read(r io.Reader) {
	dec := json.NewDecoder(r)
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			return
		}
		switch {
		case m.Method == "":
			c.mu.Lock()
			ch := c.pending[string(m.ID)]
			delete(c.pending, string(m.ID))
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case m.ID != nil:
			// Never auto-approve host access or forward arbitrary server RPCs.
			if c.send(object{"id": m.ID, "error": object{"code": -32601, "message": "Interactive request unavailable"}}) != nil {
				return
			}
		default:
			c.notify(m.Method, m.Params)
		}
	}
}

func (c *codex) call(ctx context.Context, method string, params object, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ch := make(chan message, 1)
	c.mu.Lock()
	c.next++
	id := c.next
	key := fmt.Sprint(id)
	c.pending[key] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, key); c.mu.Unlock() }()
	if err := c.send(object{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	select {
	case <-c.done:
		return errors.New("Codex app-server stopped")
	case <-ctx.Done():
		return ctx.Err()
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if result != nil {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	}
}

type toolResult struct {
	Structured json.RawMessage `json:"structuredContent"`
	Content    []struct {
		Type, Text, MimeType string
		Data                 []byte
	}
	IsError bool
}

func (c *codex) tool(ctx context.Context, name string, args object) (toolResult, error) {
	var result toolResult
	err := c.call(ctx, "mcpServer/tool/call", object{"threadId": c.control, "server": "dt", "tool": name, "arguments": args}, &result)
	if err != nil {
		return result, err
	}
	if result.IsError {
		for _, part := range result.Content {
			if part.Type == "text" {
				return result, errors.New(part.Text)
			}
		}
		return result, errors.New("darktable tool failed")
	}
	return result, nil
}

type account struct {
	Type string `json:"type"`
	Plan string `json:"planType,omitempty"`
}

func (c *codex) account(ctx context.Context) (*account, error) {
	var out struct{ Account *account }
	err := c.call(ctx, "account/read", object{"refreshToken": false}, &out)
	if err == nil && out.Account != nil && out.Account.Type != "chatgpt" {
		return nil, errors.New("expected a ChatGPT login")
	}
	return out.Account, err
}
