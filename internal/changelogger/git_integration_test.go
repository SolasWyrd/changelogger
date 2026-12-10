package changelogger

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppUsesOriginTagsWithoutChangingLocalTags(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	dir := t.TempDir()
	setUserConfigContent(t, dir, `{"taskSystemLink":"https://tracker.example","taskLinkMode":"never","commitMode":"never","changelogMode":"current"}`)
	remote := filepath.Join(dir, "origin.git")
	project := filepath.Join(dir, "project")

	runGit := func(dir, input string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}

	runGit(dir, "", "init", "--bare", remote)
	runGit(remote, `commit refs/heads/master
mark :1
committer Fixture <fixture@example.test> 1710000000 +0000
data 15
initial release

commit refs/heads/master
mark :2
committer Fixture <fixture@example.test> 1710000060 +0000
data 40
[AB123456-CD123456] fix: released change

commit refs/heads/develop
mark :3
committer Fixture <fixture@example.test> 1710000120 +0000
data 39
[AB123456-CD123456] fix: pending change
from :2

done
`, "fast-import", "--quiet")
	runGit(dir, "", "clone", "--no-tags", "--branch", "develop", remote, project)
	runGit(remote, "", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "tag", "-a", "3.13.2", "-m", "Release", "master")
	runGit(project, "", "tag", "3.13.2", "origin/master~1")
	runGit(project, "", "tag", "99.0.0", "HEAD")
	runGit(project, "", "config", "fetch.pruneTags", "true")
	runGit(project, "", "update-ref", originTagRefs+"/3.13.2", "origin/master~1")
	runGit(project, "", "update-ref", originTagRefs+"/8.0.0", "HEAD")
	tagsBefore := runGit(project, "", "show-ref", "--tags")

	chdir(t, project)
	writeFile(t, ".env", "REPOSITORY_LINK=https://git.example/group/app/-/tags/\n")
	writeFile(t, "CHANGELOG.md", "# History\n")
	var output bytes.Buffer
	app := NewApp(nil, strings.NewReader("\n"), &output, fixedTime, OSRunner{})
	if err := app.Run(); err != nil {
		t.Fatalf("Run(): %v\n%s", err, output.String())
	}
	if got := runGit(project, "", "show-ref", "--tags"); got != tagsBefore {
		t.Fatalf("local tags changed:\nbefore: %s\nafter: %s", tagsBefore, got)
	}
	changelog := readFile(t, "CHANGELOG.md")
	if !strings.Contains(changelog, "/-/tags/3.13.3") || !strings.Contains(changelog, "Pending change") || strings.Contains(changelog, "Released change") {
		t.Fatalf("changelog did not use the release tag from origin:\n%s", changelog)
	}
}
