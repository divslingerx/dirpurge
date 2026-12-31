package scanner

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackageJSON_OversizedFileIsIgnored(t *testing.T) {
	s := newProjectScanner(t, 0)
	s.opts.Config.TargetFolders = []string{"node_modules"}
	dir := s.opts.Config.Directory
	CreateTestDir(t, filepath.Join(dir, "node_modules"))
	CreateTestFile(t, dir, "package.json", `{"name": "big"}`+strings.Repeat(" ", 2<<20))

	results := CollectResults(t, s.Start(), 5*time.Second)
	if len(results) != 1 || results[0].ProjectName != "" {
		t.Errorf("got %+v, want one result without a project name", results)
	}
}
