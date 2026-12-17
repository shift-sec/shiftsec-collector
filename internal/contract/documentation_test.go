package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestReleaseDocumentationReferences(t *testing.T) {
	root := filepath.Join("..", "..")
	contractFiles := []string{
		"contract/0.1.0/heartbeat.schema.json",
		"contract/0.1.0/inventory-snapshot.schema.json",
		"contract/0.1.0/examples/heartbeat.json",
		"contract/0.1.0/examples/inventory-complete.json",
		"contract/0.1.0/examples/inventory-partial.json",
	}
	link := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	for document, required := range map[string][]string{
		"README.md":      append([]string{"FIELD_GUIDE.md", "CHANGELOG.md"}, contractFiles...),
		"FIELD_GUIDE.md": contractFiles,
		"CHANGELOG.md":   {"FIELD_GUIDE.md"},
	} {
		t.Run(document, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, document))
			if err != nil {
				t.Fatal(err)
			}
			linked := make(map[string]bool)
			for _, match := range link.FindAllSubmatch(data, -1) {
				target := string(match[1])
				linked[target] = true
				info, err := os.Stat(filepath.Join(root, target))
				if err != nil {
					t.Error(err)
				} else if !info.Mode().IsRegular() || info.Size() == 0 {
					t.Errorf("expected a nonempty file at %q", target)
				}
			}
			for _, target := range required {
				if !linked[target] {
					t.Errorf("missing link to %q", target)
				}
			}
		})
	}
}
