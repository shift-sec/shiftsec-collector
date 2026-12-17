package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"
)

func number(key string) int64 {
	n, err := strconv.ParseInt(os.Getenv(key), 10, 64)
	if err != nil {
		log.Fatal(err)
	}
	return n
}

func readDeclaration() (declaration, error) {
	var d declaration
	data, err := os.ReadFile(requestPath)
	if err != nil {
		return d, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&d); err != nil || decoder.More() || !json.Valid(data) || !d.valid() {
		return d, fmt.Errorf("invalid release declaration")
	}
	return d, nil
}

func acceptance(d declaration, f files) {
	data, _ := json.Marshal(d)
	fmt.Printf("Acceptance run=%s/actions/runs/%d declaration=%s\n%s", web, d.Run, data, f["SHA256SUMS"])
}

func run(mode string) error {
	env := os.Getenv
	g := client(env("GH_TOKEN"))
	switch mode {
	case "assemble":
		return assemble(env("SOURCE"), "../bundle")
	case "accept":
		d := declaration{version, env("SOURCE"), number("GITHUB_RUN_ID"), int(number("GITHUB_RUN_ATTEMPT")),
			number("ARTIFACT"), env("DIGEST"), env("METADATA")}
		f, err := g.candidate(d, true)
		if err != nil {
			return err
		}
		acceptance(d, f)
		return nil
	}
	d, err := readDeclaration()
	if err != nil {
		return err
	}
	switch mode {
	case "validate":
		return nil
	case "publish":
		err = g.publish(d, env("GITHUB_EVENT_NAME"), env("GITHUB_REF"), env("GITHUB_REPOSITORY"), env("ADDED") == "true")
	case "public":
		var f files
		for attempt := 0; attempt < 4; attempt++ {
			if attempt > 0 {
				time.Sleep(10 * time.Second)
			}
			f, err = client("").download(d)
			if err == nil {
				acceptance(d, f)
				break
			}
		}
	default:
		return fmt.Errorf("unknown command")
	}
	fmt.Printf("Acceptance %s success=%t release=%s/releases/tag/%s source=%s\n", mode, err == nil, web, tag, d.Source)
	return err
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("expected assemble, accept, validate, publish or public")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
