package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

const version = "0.1.0"
const tag = "v" + version
const manifest = "candidate.json"
const contract = "contract/0.1.0/"
const requestPath = "releases/0.1.0.json"

var packages = []string{"shiftsec-collector_0.1.0_amd64.deb", "shiftsec-collector_0.1.0_arm64.deb"}
var documents = []string{
	"CHANGELOG.md", "FIELD_GUIDE.md", "packaging/README.md",
	contract + "heartbeat.schema.json", contract + "inventory-snapshot.schema.json",
	contract + "examples/heartbeat.json", contract + "examples/inventory-complete.json",
	contract + "examples/inventory-partial.json",
}

type files map[string][]byte

type declaration struct {
	Version  string
	Source   string
	Run      int64
	Attempt  int
	Artifact int64
	Digest   string
	Metadata string
}

func (d declaration) valid() bool {
	hex := regexp.MustCompile("^[0-9a-f]{64}$")
	return d.Version == version && regexp.MustCompile("^[0-9a-f]{40}$").MatchString(d.Source) &&
		d.Run > 0 && d.Attempt > 0 && d.Artifact > 0 && hex.MatchString(d.Digest) && hex.MatchString(d.Metadata)
}

func digest(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func names() []string {
	return append(append([]string{"SHA256SUMS"}, packages...), documents...)
}

func (f files) metadata(source string) ([]byte, error) {
	hashes := map[string]string{}
	for _, name := range names() {
		if len(f[name]) == 0 {
			return nil, fmt.Errorf("empty or missing %s", name)
		}
		hashes[name] = digest(f[name])
	}
	var sums string
	for _, name := range packages {
		sums += hashes[name] + "  " + name + "\n"
	}
	if sums != string(f["SHA256SUMS"]) {
		return nil, fmt.Errorf("incorrect package checksums")
	}
	return json.MarshalIndent(map[string]any{
		"collector_version": version, "contract_version": "0.1.0",
		"source_sha": source, "sha256": hashes,
	}, "", "  ")
}

func (f files) verify(d declaration) error {
	expected, err := f.metadata(d.Source)
	if err != nil {
		return err
	}
	if !d.valid() || len(f) != len(names())+1 || !bytes.Equal(expected, f[manifest]) || digest(expected) != d.Metadata {
		return fmt.Errorf("candidate contents or identity mismatch")
	}
	return nil
}

func assemble(source, out string) error {
	f := files{}
	for _, name := range names() {
		path := name
		if name == "SHA256SUMS" || filepath.Ext(name) == ".deb" {
			path = filepath.Join("dist", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f[name] = data
	}
	meta, err := f.metadata(source)
	if err != nil {
		return err
	}
	f[manifest] = meta
	for name, data := range f {
		path := filepath.Join(out, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	fmt.Println(digest(meta))
	return nil
}

func unpack(data []byte, d declaration) (files, error) {
	if digest(data) != d.Digest {
		return nil, fmt.Errorf("artifact digest mismatch")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	f := files{}
	remaining := int64(512 << 20)
	for _, entry := range z.File {
		if _, exists := f[entry.Name]; exists || !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("unexpected archive entry %q", entry.Name)
		}
		r, err := entry.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(r, remaining+1))
		r.Close()
		remaining -= int64(len(b))
		if err != nil || remaining < 0 {
			return nil, fmt.Errorf("invalid or oversized archive")
		}
		f[entry.Name] = b
	}
	return f, f.verify(d)
}
