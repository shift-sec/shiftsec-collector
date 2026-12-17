// Command check verifies a package and exercises the installed collector.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/shift-sec/shiftsec-collector/internal/contract"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "checksum" {
		file, err := os.Open(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		defer file.Close()
		sums, err := os.ReadFile("SHA256SUMS")
		if err != nil {
			log.Fatal(err)
		}
		digest, err := verify(file, file.Name(), string(sums))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(digest)
		return
	}
	if len(os.Args) != 5 {
		log.Fatal("expected version, architecture, distribution and distribution version")
	}
	want := target{contract.Collector{Version: os.Args[1], OS: "linux", Arch: os.Args[2]}, os.Args[3], os.Args[4]}
	if err := want.run(); err != nil {
		log.Fatal(err)
	}
}

func verify(file io.Reader, name, sums string) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	found := false
	for _, line := range strings.Split(sums, "\n") {
		if strings.HasSuffix(line, "  "+name) {
			if found || line != digest+"  "+name {
				return "", fmt.Errorf("invalid checksum for %s", name)
			}
			found = true
		}
	}
	if !found {
		return "", fmt.Errorf("missing checksum for %s", name)
	}
	return digest, nil
}

type target struct {
	collector contract.Collector
	distro    string
	release   string
}

const (
	heartbeat = "/api/collector/heartbeat"
	inventory = "/api/collector/inventory"
)

func (t target) validate(r *http.Request, token string) error {
	if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+token {
		return fmt.Errorf("expected authenticated POST")
	}
	var kind contract.Kind
	switch r.URL.Path {
	case heartbeat:
		kind = contract.KindHeartbeat
	case inventory:
		kind = contract.KindSnapshot
	default:
		return fmt.Errorf("unexpected submission path")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	if err := contract.Validate(kind, body); err != nil {
		return err
	}
	// Both schemas carry the same collector metadata.
	var msg contract.Snapshot
	if err := json.Unmarshal(body, &msg); err != nil {
		return err
	}
	if msg.Collector != t.collector {
		return fmt.Errorf("unexpected collector metadata: %+v", msg.Collector)
	}
	if kind == contract.KindHeartbeat {
		return nil
	}
	host := msg.Host.OS
	if msg.Trigger != "startup" || msg.Completeness.Status != "complete" ||
		host.ID == nil || *host.ID != t.distro || host.VersionID == nil || *host.VersionID != t.release {
		return fmt.Errorf("expected complete startup inventory for %s %s", t.distro, t.release)
	}
	for _, pkg := range msg.Host.Packages {
		if pkg.Name == "shiftsec-collector" && pkg.Type == "deb" && pkg.Version == t.collector.Version &&
			pkg.Architecture != nil && *pkg.Architecture == t.collector.Arch {
			return nil
		}
	}
	return fmt.Errorf("installed collector missing from host packages")
}

type submission struct {
	path string
	err  error
}

func await(ctx context.Context, received <-chan submission) error {
	pending := map[string]bool{heartbeat: true, inventory: true}
	for len(pending) > 0 {
		select {
		case <-ctx.Done():
			return fmt.Errorf("missing submissions %v: %w", pending, ctx.Err())
		case result := <-received:
			if result.err != nil {
				return result.err
			}
			delete(pending, result.path)
		}
	}
	return nil
}

func (t target) run() error {
	// Model an empty Docker Engine on a private socket inside the container.
	socket, err := net.Listen("unix", "/tmp/docker.sock")
	if err != nil {
		return err
	}
	engine := http.NewServeMux()
	engine.HandleFunc("GET /containers/json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "[]")
	})
	engine.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	server := &http.Server{Handler: engine}
	defer server.Close()
	go server.Serve(socket)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	token := rand.Text()
	received := make(chan submission, 2)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := t.validate(r, token)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			w.WriteHeader(http.StatusAccepted)
		}
		select {
		case received <- submission{r.URL.Path, err}:
		case <-ctx.Done():
		}
	}))
	defer api.Close()
	cmd := exec.CommandContext(ctx, "/usr/bin/shiftsec-collector")
	cmd.Env = []string{"SHIFTSEC_API_URL=" + api.URL, "SHIFTSEC_TOKEN=" + token, "SHIFTSEC_DOCKER_HOST=" + socket.Addr().String()}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := await(ctx, received); err != nil {
		cancel()
		cmd.Wait()
		return err
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		cancel()
		cmd.Wait()
		return err
	}
	return cmd.Wait()
}
