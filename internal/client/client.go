// Package client is the Go client for the HTTP API, used by the bq command.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/zyros-dev/build-queue/internal/snapshot"
	"github.com/zyros-dev/build-queue/internal/store"
)

// Client calls one server.
type Client struct {
	Server string
	Token  string
	HTTP   *http.Client
}

// New returns a client for a server address.
func New(server, token string) *Client {
	return &Client{Server: strings.TrimRight(server, "/"), Token: token, HTTP: &http.Client{}}
}

func (c *Client) send(ctx context.Context, method, path, ctype string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Server+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach %s: %w", c.Server, err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return nil, errors.New(e.Error)
	}
	return resp, nil
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	ctype := ""
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, ctype = bytes.NewReader(raw), "application/json"
	}
	resp, err := c.send(ctx, method, path, ctype, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// WorkerView is a worker with its live use and running builds.
type WorkerView struct {
	store.Worker
	Live    store.Sample `json:"live"`
	Running []store.Job  `json:"running"`
}

// State is the overview of the whole system.
type State struct {
	Me      store.User   `json:"me"`
	Shared  bool         `json:"shared"`
	Workers []WorkerView `json:"workers"`
	Queue   []store.Job  `json:"queue"`
	Recent  []store.Job  `json:"recent"`
}

// State fetches the overview.
func (c *Client) State(ctx context.Context) (State, error) {
	var s State
	return s, c.call(ctx, http.MethodGet, "/state", nil, &s)
}

// Plan asks which files of a manifest the server still needs.
func (c *Client) Plan(ctx context.Context, workspace string, m snapshot.Manifest) ([]string, error) {
	var out struct {
		Need []string `json:"need"`
	}
	err := c.call(ctx, http.MethodPost, "/workspaces/"+workspace+"/plan", map[string]any{"manifest": m}, &out)
	return out.Need, err
}

// Submitted is the answer to a submitted build.
type Submitted struct {
	Job        store.Job `json:"job"`
	Superseded int       `json:"superseded"`
}

// Submit uploads a tar (meta entry first) and queues a build.
func (c *Client) Submit(ctx context.Context, workspace string, tar io.Reader) (Submitted, error) {
	var out Submitted
	resp, err := c.send(ctx, http.MethodPost, "/workspaces/"+workspace+"/jobs", "application/x-tar", tar)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	return out, json.NewDecoder(resp.Body).Decode(&out)
}

// Job fetches one build.
func (c *Client) Job(ctx context.Context, id int64) (store.Job, error) {
	var out struct {
		Job store.Job `json:"job"`
	}
	return out.Job, c.call(ctx, http.MethodGet, fmt.Sprintf("/jobs/%d", id), nil, &out)
}

// Cancel stops a build.
func (c *Client) Cancel(ctx context.Context, id int64) (store.Job, error) {
	var j store.Job
	return j, c.call(ctx, http.MethodDelete, fmt.Sprintf("/jobs/%d", id), nil, &j)
}

// Logs copies a build's output to w, waiting for more when follow is set.
func (c *Client) Logs(ctx context.Context, id int64, follow bool, w io.Writer) error {
	path := fmt.Sprintf("/jobs/%d/logs", id)
	if follow {
		path += "?follow=1"
	}
	resp, err := c.send(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, resp.Body)
	return err
}

// Artifacts downloads a build's artifact tar to w.
func (c *Client) Artifacts(ctx context.Context, id int64, w io.Writer) error {
	resp, err := c.send(ctx, http.MethodGet, fmt.Sprintf("/jobs/%d/artifacts", id), "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, resp.Body)
	return err
}

// AddWorker registers a worker.
func (c *Client) AddWorker(ctx context.Context, name, address string, gpu bool, diskBudget int64) (store.Worker, error) {
	var w store.Worker
	in := map[string]any{"name": name, "address": address, "gpu": gpu, "disk_budget_bytes": diskBudget}
	return w, c.call(ctx, http.MethodPost, "/workers", in, &w)
}

// RemoveWorker removes a worker.
func (c *Client) RemoveWorker(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodDelete, fmt.Sprintf("/workers/%d", id), nil, nil)
}

// NewUser is the answer to adding a user: the one-time token and the guide.
type NewUser struct {
	User  store.User `json:"user"`
	Token string     `json:"token"`
	Guide string     `json:"guide"`
}

// AddUser adds a user.
func (c *Client) AddUser(ctx context.Context, name string, admin bool) (NewUser, error) {
	var out NewUser
	return out, c.call(ctx, http.MethodPost, "/users", map[string]any{"name": name, "admin": admin}, &out)
}

// Users lists users.
func (c *Client) Users(ctx context.Context) ([]store.User, error) {
	var out []store.User
	return out, c.call(ctx, http.MethodGet, "/users", nil, &out)
}
