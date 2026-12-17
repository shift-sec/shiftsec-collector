package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"
)

const repo = "shift-sec/shiftsec-collector"
const web = "https://github.com/" + repo
const api = "https://api.github.com/repos/" + repo
const uploads = "https://uploads.github.com/repos/" + repo
const workflow = ".github/workflows/shiftsec-ci.yml"

type github struct {
	token string
	http  *http.Client
}

var missing = errors.New("resource not found")

func (g github) call(method, url string, body any, result any) error {
	var payload []byte
	content := "application/json"
	if data, ok := body.([]byte); ok {
		payload = data
		content = "application/octet-stream"
	} else if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", content)
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return missing
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: %s", method, url, resp.Status)
	}
	if result == nil {
		return nil
	}
	if data, ok := result.(*[]byte); ok {
		*data, err = io.ReadAll(io.LimitReader(resp.Body, 512<<20))
		return err
	}
	return json.NewDecoder(resp.Body).Decode(result)
}

type repository struct {
	Name string `json:"full_name"`
}

func (g github) candidate(d declaration, current bool) (files, error) {
	if !d.valid() {
		return nil, fmt.Errorf("invalid declaration")
	}
	if !current {
		var run struct {
			ID         int64
			Path       string
			Event      string
			Status     string
			Conclusion string
			Repository repository
			Head       repository `json:"head_repository"`
			Branch     string     `json:"head_branch"`
			SHA        string     `json:"head_sha"`
			Attempt    int        `json:"run_attempt"`
		}
		if err := g.call("GET", fmt.Sprintf("%s/actions/runs/%d", api, d.Run), nil, &run); err != nil {
			return nil, err
		}
		if run.ID != d.Run || run.Path != workflow || run.Event != "push" || run.Branch != "main" ||
			run.Repository.Name != repo || run.Head.Name != repo || run.SHA != d.Source ||
			run.Status != "completed" || run.Conclusion != "success" || run.Attempt != d.Attempt {
			return nil, fmt.Errorf("untrusted or unsuccessful candidate run")
		}
	}
	var artifact struct {
		ID      int64
		Name    string
		Digest  string
		Expired bool
		Run     struct {
			ID  int64
			SHA string `json:"head_sha"`
		} `json:"workflow_run"`
	}
	url := fmt.Sprintf("%s/actions/artifacts/%d", api, d.Artifact)
	if err := g.call("GET", url, nil, &artifact); err != nil {
		return nil, err
	}
	if artifact.ID != d.Artifact || artifact.Expired || artifact.Digest != "sha256:"+d.Digest ||
		artifact.Name != fmt.Sprintf("candidate-%s-%d", d.Source, d.Attempt) ||
		artifact.Run.ID != d.Run || artifact.Run.SHA != d.Source {
		return nil, fmt.Errorf("unrelated or expired artifact")
	}
	var data []byte
	if err := g.call("GET", url+"/zip", nil, &data); err != nil {
		return nil, err
	}
	return unpack(data, d)
}

type release struct {
	ID         int64
	Tag        string `json:"tag_name"`
	Draft      bool
	Prerelease bool
	Assets     []struct{ Name string }
}

func asset(name string) string {
	if name == "packaging/README.md" {
		return "INSTALL.md"
	}
	return filepath.Base(name)
}

func (g github) checkTag(d declaration) error {
	var ref struct {
		Object struct{ Type, SHA string }
	}
	if err := g.call("GET", api+"/git/ref/tags/"+tag, nil, &ref); err != nil {
		return err
	}
	if ref.Object.Type != "commit" || ref.Object.SHA != d.Source {
		return fmt.Errorf("conflicting release tag")
	}
	return nil
}

func (g github) download(d declaration) (files, error) {
	if err := g.checkTag(d); err != nil {
		return nil, err
	}
	var r release
	if err := g.call("GET", api+"/releases/tags/"+tag, nil, &r); err != nil {
		return nil, err
	}
	if r.Tag != tag || r.Draft || r.Prerelease || len(r.Assets) != len(names())+1 {
		return nil, fmt.Errorf("unexpected public release")
	}
	available := map[string]bool{}
	for _, entry := range r.Assets {
		available[entry.Name] = true
	}
	f := files{}
	for _, name := range append(names(), manifest) {
		if !available[asset(name)] {
			return nil, fmt.Errorf("missing release asset %s", asset(name))
		}
		var data []byte
		if err := g.call("GET", web+"/releases/download/"+tag+"/"+asset(name), nil, &data); err != nil {
			return nil, err
		}
		f[name] = data
	}
	return f, f.verify(d)
}

func description(f files) string {
	body := string(f["CHANGELOG.md"]) + "\n\nTested on Ubuntu 24.04 LTS and Debian 12 for amd64 and arm64.\n\n"
	for _, name := range documents {
		body += fmt.Sprintf("- [%s](%s/releases/download/%s/%s)\n", name, web, tag, asset(name))
	}
	return body
}

func (g github) publish(d declaration, event, ref, repositoryName string, added bool) error {
	if !added || event != "push" || ref != "refs/heads/main" || repositoryName != repo {
		return fmt.Errorf("publication not authorized")
	}
	f, err := g.candidate(d, false)
	if err != nil {
		return err
	}
	tagErr := g.checkTag(d)
	if tagErr != nil && tagErr != missing {
		return tagErr
	}
	var existing release
	err = g.call("GET", api+"/releases/tags/"+tag, nil, &existing)
	if err == nil {
		_, err = (github{http: g.http}).download(d)
		return err
	}
	if err != missing {
		return err
	}
	if tagErr == missing {
		if err := g.call("POST", api+"/git/refs", map[string]string{"ref": "refs/tags/" + tag, "sha": d.Source}, nil); err != nil {
			return err
		}
	}
	var draft release
	params := map[string]any{"tag_name": tag, "target_commitish": d.Source, "name": tag, "body": description(f), "draft": true}
	if err := g.call("POST", api+"/releases", params, &draft); err != nil {
		return err
	}
	if !draft.Draft || draft.ID <= 0 || draft.Tag != tag || len(draft.Assets) != 0 {
		return fmt.Errorf("unexpected draft")
	}
	path := fmt.Sprintf("/releases/%d", draft.ID)
	for name, data := range f {
		var uploaded struct{ Name, Digest string }
		if err := g.call("POST", uploads+path+"/assets?name="+asset(name), data, &uploaded); err != nil {
			return err
		}
		if uploaded.Name != asset(name) || uploaded.Digest != "sha256:"+digest(data) {
			return fmt.Errorf("upload mismatch for %s", name)
		}
	}
	if err := g.checkTag(d); err != nil {
		return err
	}
	return g.call("PATCH", api+path, map[string]bool{"draft": false}, nil)
}

func client(token string) github {
	return github{token, &http.Client{Timeout: 3 * time.Minute}}
}
