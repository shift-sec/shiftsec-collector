package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func packageCommand(version, out string) *exec.Cmd {
	cmd := exec.Command("go", "run", "./packaging", version, out)
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	return cmd
}

func TestInvalidRelease(t *testing.T) {
	output, err := packageCommand("v0.1.0", t.TempDir()).CombinedOutput()
	if err == nil || !bytes.Contains(output, []byte("invalid release version")) {
		t.Fatalf("unexpected result: %v, %s", err, output)
	}
}

func TestPackages(t *testing.T) {
	out := t.TempDir()
	if output, err := packageCommand("0.1.0", out).CombinedOutput(); err != nil {
		t.Fatalf("package build: %v, %s", err, output)
	}
	sums, err := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(sums)), "\n")
	if len(lines) != 2 {
		t.Fatalf("unexpected checksums: %s", sums)
	}
	for i, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			name := "shiftsec-collector_0.1.0_" + arch + ".deb"
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			matches := func() bool {
				return lines[i] == fmt.Sprintf("%x  %s", sha256.Sum256(data), name)
			}
			if !matches() {
				t.Fatal("package checksum mismatch")
			}
			inspectDeb(t, data, arch)
			data[len(data)/2] ^= 1
			if matches() {
				t.Fatal("modified package passed checksum verification")
			}
		})
	}
}

func inspectDeb(t *testing.T, data []byte, arch string) {
	take := func(n int) []byte {
		t.Helper()
		if n < 0 || n > len(data) {
			t.Fatalf("invalid member length %d", n)
		}
		b := data[:n]
		data = data[n:]
		return b
	}
	next := func(name string) []byte {
		h := take(60)
		if strings.TrimSpace(string(h[:16])) != name || string(h[58:]) != "\x60\n" {
			t.Fatalf("expected %s header, got %q", name, h)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(h[48:58])))
		if err != nil {
			t.Fatal(err)
		}
		b := take(n)
		if n%2 != 0 && string(take(1)) != "\n" {
			t.Fatal("invalid ar padding")
		}
		return b
	}
	if string(take(8)) != "!<arch>\n" || string(next("debian-binary")) != "2.0\n" {
		t.Fatal("invalid Debian archive")
	}
	control := unpack(t, next("control.tar.gz"), "./control", 0644)
	fields, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(control, '\n')))).ReadMIMEHeader()
	if err != nil {
		t.Fatal(err)
	}
	if fields.Get("Package") != "shiftsec-collector" || fields.Get("Version") != "0.1.0" || fields.Get("Architecture") != arch {
		t.Fatalf("unexpected metadata: %v", fields)
	}
	bin := unpack(t, next("data.tar.gz"), "./usr/bin/shiftsec-collector", 0755)
	if len(data) != 0 {
		t.Fatal("unexpected archive members")
	}
	exe, err := elf.NewFile(bytes.NewReader(bin))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}
	if exe.Machine != want[arch] || exe.Section(".interp") != nil {
		t.Fatalf("expected static %s executable, got %s", arch, exe.Machine)
	}
	info, err := buildinfo.Read(bytes.NewReader(bin))
	if err != nil {
		t.Fatal(err)
	}
	settings := make(map[string]string)
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if info.Path != "github.com/shift-sec/shiftsec-collector/cmd/shiftsec-collector" ||
		settings["CGO_ENABLED"] != "0" || settings["GOOS"] != "linux" || settings["GOARCH"] != arch ||
		!strings.Contains(" "+settings["-ldflags"]+" ", " -X main.version="+fields.Get("Version")+" ") {
		t.Fatalf("unexpected collector build: %s %v", info.Path, settings)
	}
}

func unpack(t *testing.T, data []byte, path string, mode int64) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	h, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if h.Name != path || h.Mode != mode || h.Uid != 0 || h.Gid != 0 || h.Typeflag != tar.TypeReg {
		t.Fatalf("unexpected tar header: %+v", h)
	}
	content, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("expected end of tar: %v", err)
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		t.Fatal(err)
	}
	return content
}
