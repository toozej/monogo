package readme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDemo(t *testing.T) {
	repo := Repo{Name: "monogo", URL: "https://github.com/toozej/monogo", Description: "Go monorepo"}
	data := Data{RecentStarredRepos: []Repo{repo}}
	output := filepath.Join(t.TempDir(), "README.md")
	if err := Render("../../templates/README.md.tpl", output, &data); err != nil {
		t.Fatal(err)
	}
	markdown, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(markdown), repo.URL) {
		t.Fatal("Missing repository in the generated README")
	}
	t.Logf("Profile README with a sample star:\n%s", markdown)
}
