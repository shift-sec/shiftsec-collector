package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeAPI struct {
	t      *testing.T
	d      declaration
	zip    []byte
	run    map[string]any
	target string
	live   bool
	writes int
	assets files
}

func fixture(t *testing.T) (*fakeAPI, files) {
	t.Helper()
	d := declaration{Version: version, Source: strings.Repeat("a", 40), Run: 7, Attempt: 1, Artifact: 8}
	f := files{}
	for _, name := range names() {
		f[name] = []byte(name)
	}
	f["SHA256SUMS"] = nil
	for _, name := range packages {
		f["SHA256SUMS"] = append(f["SHA256SUMS"], []byte(fmt.Sprintf("%s  %s\n", digest(f[name]), name))...)
	}
	meta, err := f.metadata(d.Source)
	if err != nil {
		t.Fatal(err)
	}
	f[manifest] = meta
	d.Metadata = digest(meta)
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range f {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	d.Digest = digest(b.Bytes())
	r := repository{repo}
	run := map[string]any{
		"id": d.Run, "path": workflow, "event": "push", "head_branch": "main", "run_attempt": 1,
		"repository": r, "head_repository": r, "head_sha": d.Source, "status": "completed", "conclusion": "success",
	}
	return &fakeAPI{t: t, d: d, zip: b.Bytes(), run: run, assets: files{}}, f
}

func (a *fakeAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	status := 200
	var result any
	if req.Method != "GET" {
		a.writes++
	}
	url := req.URL.String()
	switch {
	case url == api+"/actions/runs/7":
		result = a.run
	case url == api+"/actions/artifacts/8":
		result = map[string]any{
			"id": 8, "name": "candidate-" + a.d.Source + "-1", "digest": "sha256:" + digest(a.zip),
			"workflow_run": map[string]any{"id": 7, "head_sha": a.d.Source},
		}
	case url == api+"/actions/artifacts/8/zip":
		result = a.zip
	case url == api+"/git/ref/tags/"+tag:
		if a.target == "" {
			status = 404
		}
		result = map[string]any{"object": map[string]string{"type": "commit", "sha": a.target}}
	case url == api+"/git/refs" && req.Method == "POST":
		var ref struct{ Ref, SHA string }
		if json.NewDecoder(req.Body).Decode(&ref) != nil || ref.Ref != "refs/tags/"+tag || a.target != "" {
			a.t.Fatal("unexpected ref creation")
		}
		a.target = ref.SHA
	case url == api+"/releases/tags/"+tag:
		if !a.live {
			status = 404
		}
		var assets []map[string]string
		for name := range a.assets {
			assets = append(assets, map[string]string{"name": name})
		}
		result = map[string]any{"tag_name": tag, "assets": assets}
	case url == api+"/releases" && req.Method == "POST":
		var params map[string]any
		if json.NewDecoder(req.Body).Decode(&params) != nil || params["target_commitish"] != a.d.Source ||
			params["draft"] != true || params["tag_name"] != tag {
			a.t.Fatal("incorrect draft")
		}
		result = release{ID: 9, Draft: true, Tag: tag}
	case strings.HasPrefix(url, uploads+"/releases/9/assets?name=") && req.Method == "POST":
		name := req.URL.Query().Get("name")
		data, err := io.ReadAll(req.Body)
		if err != nil || a.live || a.assets[name] != nil {
			a.t.Fatal("invalid upload")
		}
		a.assets[name] = data
		result = map[string]string{"name": name, "digest": "sha256:" + digest(data)}
	case url == api+"/releases/9" && req.Method == "PATCH":
		var params map[string]any
		if json.NewDecoder(req.Body).Decode(&params) != nil || params["draft"] != false {
			a.t.Fatal("unexpected release update")
		}
		a.live = true
	case strings.HasPrefix(url, web+"/releases/download/"+tag+"/"):
		if req.Header.Get("Authorization") != "" {
			a.t.Fatal("authenticated download")
		}
		result = a.assets[strings.TrimPrefix(url, web+"/releases/download/"+tag+"/")]
	default:
		a.t.Fatalf("unexpected request %s", url)
	}
	data, ok := result.([]byte)
	if !ok {
		data, _ = json.Marshal(result)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func TestRejectBeforeWrites(t *testing.T) {
	for _, test := range []string{"missing", "extra", "package", "document", "version", "digest", "metadata", "failed", "workflow", "branch", "source", "tag", "dispatch", "absent"} {
		t.Run(test, func(t *testing.T) {
			a, f := fixture(t)
			g := github{http: &http.Client{Transport: a}}
			event := "push"
			switch test {
			case "missing", "extra", "package", "document":
				switch test {
				case "missing":
					delete(f, documents[0])
				case "extra":
					f["extra"] = []byte("extra")
				case "package":
					f[packages[0]] = []byte("bad")
				case "document":
					f[documents[1]] = []byte("bad")
				}
				if f.verify(a.d) == nil {
					t.Fatal("accepted invalid contents")
				}
				return
			case "version":
				a.d.Version = "1.0.0"
			case "digest":
				a.d.Digest = digest(nil)
			case "metadata":
				a.d.Metadata = digest(nil)
			case "failed":
				a.run["conclusion"] = "failure"
			case "workflow":
				a.run["path"] = "other.yml"
			case "branch":
				a.run["head_branch"] = "other"
			case "source":
				a.run["head_sha"] = "other"
			case "tag":
				a.target = "other"
			case "dispatch":
				event = "workflow_dispatch"
			}
			if g.publish(a.d, event, "refs/heads/main", repo, test != "absent") == nil || a.writes != 0 {
				t.Fatal("invalid request accepted or attempted writes")
			}
		})
	}
}

func TestPublishAndReadBack(t *testing.T) {
	a, f := fixture(t)
	g := github{"test", &http.Client{Transport: a}}
	publish := func() error {
		return g.publish(a.d, "push", "refs/heads/main", repo, true)
	}
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	if !a.live || a.target != a.d.Source || len(a.assets) != len(f) {
		t.Fatal("incorrect release")
	}
	for name, data := range f {
		if !bytes.Equal(data, a.assets[asset(name)]) {
			t.Fatalf("incorrect bytes for %s", name)
		}
	}
	writes := a.writes
	if err := publish(); err != nil || a.writes != writes {
		t.Fatal("unsafe retry", err)
	}
	a.assets[packages[0]] = []byte("altered")
	if publish() == nil || a.writes != writes {
		t.Fatal("accepted or replaced altered asset")
	}
	delete(a.assets, manifest)
	if publish() == nil || a.writes != writes {
		t.Fatal("accepted incomplete release")
	}
}

func TestAssembleAndReadDeclaration(t *testing.T) {
	a, f := fixture(t)
	t.Chdir(t.TempDir())
	for _, name := range append(packages, "SHA256SUMS") {
		if err := os.MkdirAll("dist", 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join("dist", name), f[name], 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := assemble(a.d.Source, "out"); err == nil {
		t.Fatal("assembled without documentation")
	}
	for _, name := range documents {
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, f[name], 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := assemble(a.d.Source, "out"); err != nil {
		t.Fatal(err)
	}
	for name, want := range f {
		got, err := os.ReadFile(filepath.Join("out", name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("incorrect copy of %s", name)
		}
	}
	if err := os.Mkdir("releases", 0755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(a.d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(requestPath, data, 0644); err != nil {
		t.Fatal(err)
	}
	if got, err := readDeclaration(); err != nil || got != a.d {
		t.Fatal("declaration did not round trip", err)
	}
}
