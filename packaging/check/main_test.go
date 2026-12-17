package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shift-sec/shiftsec-collector/internal/contract"
)

func TestChecksum(t *testing.T) {
	sum := fmt.Sprintf("%x  test.deb\n", sha256.Sum256([]byte("package")))
	if _, err := verify(strings.NewReader("package"), "test.deb", sum); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", sum + sum, "bad  test.deb", strings.ReplaceAll(sum, "test", "other")} {
		if _, err := verify(strings.NewReader("package"), "test.deb", invalid); err == nil {
			t.Fatalf("accepted invalid manifest %q", invalid)
		}
	}
	if _, err := verify(strings.NewReader("modified"), "test.deb", sum); err == nil {
		t.Fatal("accepted modified package")
	}
}

func TestStartupMessages(t *testing.T) {
	want := target{contract.Collector{Version: "0.1.0", OS: "linux", Arch: "amd64"}, "ubuntu", "24.04"}
	for path, file := range map[string]string{heartbeat: "heartbeat", inventory: "inventory-complete"} {
		data, err := os.ReadFile("../../contract/0.1.0/examples/" + file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		body := strings.NewReplacer("scheduled", "startup", "docker-ce", "shiftsec-collector", "5:28.5.2-1~ubuntu.24.04~noble", "0.1.0").Replace(string(data))
		check := func(body, token string) error {
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			return want.validate(r, "secret")
		}
		if err := check(body, "secret"); err != nil {
			t.Fatal(err)
		}
		if check(body, "wrong") == nil || check("{}", "secret") == nil {
			t.Fatal("accepted invalid request", path)
		}
		changes := map[string]string{`"version": "0.1.0"`: `"version": "0.2.0"`, "amd64": "arm64"}
		if path == inventory {
			changes["startup"] = "scheduled"
			changes["ubuntu"] = "debian"
			changes["24.04"] = "22.04"
			changes["shiftsec-collector"] = "other"
			changes[`"shiftsec-collector", "version": "0.1.0"`] = `"shiftsec-collector", "version": "0.2.0"`
		}
		for old, replacement := range changes {
			if check(strings.Replace(body, old, replacement, 1), "secret") == nil {
				t.Errorf("%s accepted %s instead of %s", path, replacement, old)
			}
		}
	}
}

func TestMissingSubmissions(t *testing.T) {
	for _, path := range []string{heartbeat, inventory} {
		received := make(chan submission, 2)
		received <- submission{path, nil}
		received <- submission{path, nil}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		err := await(ctx, received)
		cancel()
		if err == nil {
			t.Fatal("accepted only", path)
		}
	}
}
