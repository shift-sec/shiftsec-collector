package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./packaging VERSION OUTPUT_DIRECTORY")
	}
	if err := build(os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func build(version, out string) error {
	if !regexp.MustCompile(`^(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$`).MatchString(version) {
		return fmt.Errorf("invalid release version %q, expected major.minor.patch", version)
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(out, ".build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	var sums strings.Builder
	var files []string
	for _, arch := range []string{"amd64", "arm64"} {
		bin := filepath.Join(stage, "shiftsec-collector")
		cmd := exec.Command("go", "build", "-mod=readonly", "-buildvcs=false",
			"-ldflags", "-s -w -X main.version="+version, "-o", bin, "./cmd/shiftsec-collector")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build linux/%s: %w", arch, err)
		}
		name := fmt.Sprintf("shiftsec-collector_%s_%s.deb", version, arch)
		digest := sha256.New()
		f, err := os.Create(filepath.Join(stage, name))
		if err != nil {
			return err
		}
		err = writeDeb(io.MultiWriter(f, digest), bin, version, arch)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		fmt.Fprintf(&sums, "%x  %s\n", digest.Sum(nil), name)
		files = append(files, name)
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		return err
	}
	for _, name := range append(files, "SHA256SUMS") {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(out, name)); err != nil {
			return err
		}
	}
	return nil
}

func writeDeb(w io.Writer, bin, version, arch string) error {
	f, err := os.Open(bin)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	control := fmt.Sprintf(`Package: shiftsec-collector
Version: %s
Architecture: %s
Maintainer: ShiftSec <shift-sec@users.noreply.github.com>
Description: Collect host and Docker inventory for ShiftSec
`, version, arch)
	if _, err := io.WriteString(w, "!<arch>\n"); err != nil {
		return err
	}
	if err := member(w, "debian-binary", []byte("2.0\n")); err != nil {
		return err
	}
	if err := tarMember(w, "control.tar.gz", "./control", 0644, int64(len(control)), strings.NewReader(control)); err != nil {
		return err
	}
	return tarMember(w, "data.tar.gz", "./usr/bin/shiftsec-collector", 0755, info.Size(), f)
}

func tarMember(w io.Writer, archive, path string, mode, size int64, src io.Reader) error {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: path, Mode: mode, Size: size}); err != nil {
		return err
	}
	if _, err := io.Copy(tw, src); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return member(w, archive, buf.Bytes())
}

// Debian uses short ar member names and pads odd sizes to an even boundary.
func member(w io.Writer, name string, data []byte) error {
	if _, err := fmt.Fprintf(w, "%-16s%-12d%-6d%-6d%-8o%-10d\x60\n", name, 0, 0, 0, 0100644, len(data)); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if len(data)%2 != 0 {
		_, err := io.WriteString(w, "\n")
		return err
	}
	return nil
}
