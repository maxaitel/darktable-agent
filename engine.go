package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type object = map[string]any
type engine struct {
	conn net.Conn
	dec  *json.Decoder
	seq  int
}
type workspace struct{ dir string }

func local() (workspace, error) {
	dir := os.Getenv("DT_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return workspace{}, err
		}
		dir = filepath.Join(home, ".local", "share", "dt-agent")
	}
	abs, err := filepath.Abs(dir)
	return workspace{abs}, err
}
func (w workspace) path(name string) string { return filepath.Join(w.dir, name) }
func engineBinary() (string, error) {
	if path := os.Getenv("DT_ENGINE"); path != "" {
		return filepath.Abs(path)
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(self)
	for _, p := range []string{filepath.Join(dir, "darktable-api"), filepath.Join(dir, ".build/engine/bin/darktable-api")} {
		if s, e := os.Stat(p); e == nil && s.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", errors.New("missing darktable-api. Run make install or set DT_ENGINE to its absolute path")
}

// Keep read/modify/write (especially moving a single path node) together across CLI and MCP processes.
func (w workspace) lock(ctx context.Context) (*os.File, error) {
	if err := os.MkdirAll(w.dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(w.path("lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func (w workspace) ensureDirs() error {
	for _, name := range []string{"config", "cache", "data", "config/luts"} {
		if err := os.MkdirAll(w.path(name), 0700); err != nil {
			return err
		}
	}
	return nil
}

func (w workspace) environment() []string {
	return append(os.Environ(), "DT_AGENT_DATA_DIR="+w.path("data"), "XDG_DATA_HOME="+w.path("data"), "XDG_CACHE_HOME="+w.path("cache"))
}
func (w workspace) core() []string {
	return []string{"--configdir", w.path("config"), "--cachedir", w.path("cache"), "--library", w.path("config/library.db"), "--conf", "write_sidecar_files=never", "--conf", "plugins/darkroom/lut3d/def_path=" + w.path("config/luts"),
		"--conf", "plugins/ai/enabled=true", "--conf", "plugins/ai/auto_check_updates=false",
		"--conf", "plugins/ai/repository=darktable-org/darktable-ai",
		"--conf", "plugins/ai/models_path=" + w.path("data/darktable/models")}
}

// The library lock disappears before plugins and model runtimes finish
// shutting down. The API's advisory lock lives until the process exits.
func (w workspace) workerBusy() (bool, error) {
	file, err := os.Open(w.path("api.sock.lock"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_NB|syscall.LOCK_SH)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

// The caller holds this workspace's lock, so no new session can race shutdown.
func (w workspace) stopWorker(ctx context.Context) error {
	e, err := w.connect(ctx, false)
	if err != nil || e == nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { e.conn.Close() })
	_, err = e.call("shutdown", nil)
	stop()
	e.conn.Close()
	if err != nil {
		return err
	}
	for {
		busy, err := w.workerBusy()
		if err != nil || !busy {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (w workspace) connect(ctx context.Context, start bool) (*engine, error) {
	socket := w.path("api.sock")
	if len(socket) > 102 {
		return nil, errors.New("socket path too long. Set DT_HOME to a shorter private directory")
	}
	dial := func() (net.Conn, error) { return net.DialTimeout("unix", socket, time.Second) }
	conn, err := dial()
	for err != nil && (errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist)) {
		busy, check := w.workerBusy()
		if check != nil {
			return nil, check
		}
		if !busy {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
			conn, err = dial()
		}
	}
	if err != nil {
		if !errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if !start {
			return nil, nil
		}
		bin, err := engineBinary()
		if err != nil {
			return nil, err
		}
		if err := w.ensureDirs(); err != nil {
			return nil, err
		}
		log, err := os.OpenFile(w.path("engine.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return nil, err
		}
		defer log.Close()
		cmd := exec.Command(bin, append([]string{"--listen", socket, "--idle-exit", "90", "--core"}, w.core()...)...)
		cmd.Dir = w.dir
		cmd.Env = w.environment()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdout, cmd.Stderr = log, log
		if err = cmd.Start(); err != nil {
			return nil, err
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		timeout := time.After(2 * time.Minute)
		for conn == nil {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case status := <-done:
				return nil, fmt.Errorf("engine exited (%v), see %s", status, log.Name())
			case <-timeout:
				return nil, fmt.Errorf("engine startup timed out, see %s", log.Name())
			case <-time.After(40 * time.Millisecond):
				conn, _ = dial()
			}
		}
	}
	if until, ok := ctx.Deadline(); ok {
		conn.SetDeadline(until)
	}
	return &engine{conn: conn, dec: json.NewDecoder(conn)}, nil
}

func (e *engine) call(method string, p object) (object, error) {
	e.seq++
	if p == nil {
		p = object{}
	}
	err := json.NewEncoder(e.conn).Encode(object{"jsonrpc": "2.0", "id": e.seq, "method": method, "params": p})
	if err != nil {
		return nil, err
	}
	for {
		var msg struct {
			ID     int
			Result object
			Error  *struct {
				Message string
				Code    int
			}
		}
		if err = e.dec.Decode(&msg); err != nil {
			return nil, fmt.Errorf("%s: engine reply failed (%w), check engine.log before retrying", method, err)
		}
		// Asynchronous notifications carry no request ID.
		if msg.ID == 0 {
			continue
		}
		if msg.ID != e.seq {
			return nil, errors.New("out-of-order response")
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("%s (%d): %s", method, msg.Error.Code, msg.Error.Message)
		}
		return msg.Result, nil
	}
}

func (w workspace) selected() (int, error) {
	b, err := os.ReadFile(w.path("current"))
	if err != nil {
		return 0, errors.New("no selection. Run dt open FILE or use dt --id N")
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}
func (e *engine) importFiles(p object) (object, error) {
	paths, ok := p["paths"].([]any)
	if !ok || len(paths) == 0 {
		return nil, errors.New("paths must be a nonempty JSON array of files or folders")
	}
	for i, v := range paths {
		path, ok := v.(string)
		if !ok || path == "" {
			return nil, errors.New("expected nonempty photo paths")
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		paths[i], err = filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, err
		}
	}
	// Do not let matching names and timestamps in different folders alias a photo.
	p["skip_existing"] = false
	j, err := e.call("import", p)
	if err != nil {
		return nil, err
	}
	for j["state"] == "running" {
		time.Sleep(60 * time.Millisecond)
		j, err = e.call("job_status", object{"job": j["job"]})
		if err != nil {
			return nil, err
		}
	}
	result, _ := j["result"].(object)
	if j["state"] != "done" || result == nil {
		return nil, fmt.Errorf("import failed: %v", j)
	}
	return result, nil
}

func (e *engine) importOne(path string) (int, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if !st.Mode().IsRegular() {
		return 0, errors.New("open takes a single file. Use import for folders")
	}
	result, err := e.importFiles(object{"paths": []any{path}})
	if err != nil {
		return 0, err
	}
	for _, key := range []string{"imported", "skipped"} {
		rows, _ := result[key].([]any)
		if len(rows) > 0 {
			row, _ := rows[0].(object)
			id, _ := row["imgid"].(float64)
			if id > 0 {
				return int(id), nil
			}
		}
	}
	return 0, fmt.Errorf("import %q failed: %v", path, result)
}
