package changelogger

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var testOriginFetchArgs = []string{
	"fetch", "--no-tags", "--prune", "--no-prune-tags", "--refmap=", "origin",
	"+refs/tags/*:" + originTagRefs + "/*", "+refs/heads/master:refs/remotes/origin/master",
}

func TestAppRunWritesChangelogAndRunsGitWorkflow(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB222222-CD222222-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..develop"): {{
			output: strings.Join([]string{
				"001|Dev One|[OPS-AB111111-CD111111] feat: добавлен экспорт|2026-01-01",
				"002|Dev Two|[OPS-AB222222-CD222222] fix: исправлена проверка|2026-01-02",
			}, "\n"),
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}, {}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
		runnerKey("git", "add", "./CHANGELOG.md"):                             {{}},
		runnerKey("git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"):  {{}},
		runnerKey("git", "push", "origin", branch):                            {{}},
		runnerKey("git", "branch", "-D", branch):                              {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("2\ny\n\n\n\ny\ny\n\ny\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	wantChangelog := "# History\n\n" +
		"## [ [1.3.0](https://git.example/group/app/-/tags/1.3.0) ] - 15.06.2026\n\n" +
		"- Реализовано:\n" +
		"  - Добавлен экспорт [Заявка](https://tracker.example/item/AB111111)\n" +
		"- Исправлено:\n" +
		"  - Исправлена проверка [Заявка](https://tracker.example/item/AB222222)\n\n"
	if changelog != wantChangelog {
		t.Fatalf("CHANGELOG.md mismatch\nwant:\n%s\ngot:\n%s", wantChangelog, changelog)
	}

	wantCommands := [][]string{
		append([]string{"git"}, testOriginFetchArgs...),
		{"git", "rev-list", "--glob=" + originTagRefs + "/*", "--max-count=1"},
		{"git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs},
		{"git", "rev-parse", "origin/master"},
		{"git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs + "/1.2.3..develop"},
		{"git", "cherry", "-v", "master123", originTagRefs + "/1.2.3"},
		{"git", "branch", "--list", branch},
		{"git", "checkout", "develop"},
		{"git", "checkout", "-b", branch},
		{"git", "add", "./CHANGELOG.md"},
		{"git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"},
		{"git", "push", "origin", branch},
		{"git", "checkout", "develop"},
		{"git", "branch", "-D", branch},
	}
	if !reflect.DeepEqual(runner.commands, wantCommands) {
		t.Fatalf("commands = %#v, want %#v", runner.commands, wantCommands)
	}

	if !strings.Contains(output.String(), "Следующая версия приложения: 1.3.0") {
		t.Fatalf("output does not contain next version:\n%s", output.String())
	}
}

func TestAppRunSkipsReleaseAlreadyInChangelog(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfigContent(t, dir, `{"taskSystemLink":"https://tracker.example","taskLinkMode":"never","changelogMode":"current"}`)
	writeFile(t, ".env", "REPOSITORY_LINK=https://git.example/group/app/-/tags/\n")
	writeFile(t, "CHANGELOG.md", "# History\n")

	run := func(input string, expectFullWorkflow bool) (string, error) {
		results := map[string][]runnerResult{
			runnerKey("git", testOriginFetchArgs...):                                    {{}},
			runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
			runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		}
		if expectFullWorkflow {
			results[runnerKey("git", "rev-parse", "origin/master")] = []runnerResult{{output: "master123\n"}}
			results[runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD")] = []runnerResult{{
				output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
			}}
			results[runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3")] = []runnerResult{{}}
		}
		runner := newScriptedRunner(results)
		var output bytes.Buffer
		err := NewApp(nil, strings.NewReader(input), &output, fixedTime, runner).Run()
		return output.String(), err
	}

	if output, err := run("\n\nn\n\n", true); err != nil {
		t.Fatalf("first Run() error = %v\noutput:\n%s", err, output)
	}
	original := readFile(t, "CHANGELOG.md")
	if !strings.Contains(original, "## [ [1.2.4](") {
		t.Fatalf("first run did not write the release:\n%s", original)
	}

	output, err := run("", false)
	if content := readFile(t, "CHANGELOG.md"); content != original {
		t.Fatalf("second run changed the changelog:\n%s", content)
	}
	if err != nil {
		t.Fatalf("second Run() error = %v\noutput:\n%s", err, output)
	}
	if want := "Версия 1.2.4 уже есть в CHANGELOG.md. Файл не изменён.\n"; output != want {
		t.Fatalf("second run output = %q, want %q", output, want)
	}
}

func TestAppRunStopsWhenFetchFails(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, ".env", "REPOSITORY_LINK=https://git.example/group/app/-/tags/\n")
	const initialChangelog = "# History\n"
	writeFile(t, "CHANGELOG.md", initialChangelog)

	fetchErr := errors.New("origin unavailable")
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...): {{err: fetchErr}},
	})
	var output bytes.Buffer
	app := NewApp(nil, strings.NewReader(""), &output, fixedTime, runner)

	if err := app.Run(); !errors.Is(err, fetchErr) {
		t.Fatalf("Run() error = %v, want wrapped %v", err, fetchErr)
	}
	wantCommands := [][]string{append([]string{"git"}, testOriginFetchArgs...)}
	if !reflect.DeepEqual(runner.commands, wantCommands) {
		t.Fatalf("commands = %#v, want %#v", runner.commands, wantCommands)
	}
	if changelog := readFile(t, "CHANGELOG.md"); changelog != initialChangelog {
		t.Fatalf("CHANGELOG.md changed after failed fetch:\n%s", changelog)
	}
}

func TestAppRunUsesTagLinkArgumentBeforeEnvAndGitRemote(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/env-app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..develop"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}, {}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
		runnerKey("git", "add", "./CHANGELOG.md"):                             {{}},
		runnerKey("git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"):  {{}},
		runnerKey("git", "push", "origin", branch):                            {{}},
		runnerKey("git", "branch", "-D", branch):                              {{}},
	})

	input := strings.NewReader("2\ny\n\n\n\ny\ny\n\ny\n")
	app := NewApp([]string{"https://git.example/group/arg-app/-/tags/"}, input, &bytes.Buffer{}, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if !strings.Contains(changelog, "https://git.example/group/arg-app/-/tags/1.2.4") {
		t.Fatalf("changelog does not use tag link argument:\n%s", changelog)
	}

	for _, command := range runner.commands {
		if reflect.DeepEqual(command, []string{"git", "remote", "get-url", "origin"}) {
			t.Fatal("Run() called git remote even though repository link argument was provided")
		}
	}
}

func TestAppRunCanWriteChangelogWithoutTaskLinks(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..develop"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}, {}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
		runnerKey("git", "add", "./CHANGELOG.md"):                             {{}},
		runnerKey("git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"):  {{}},
		runnerKey("git", "push", "origin", branch):                            {{}},
		runnerKey("git", "branch", "-D", branch):                              {{}},
	})

	input := strings.NewReader("2\nn\n\n\n\ny\ny\n\ny\n")
	app := NewApp(nil, input, &bytes.Buffer{}, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if strings.Contains(changelog, "[Заявка]") || strings.Contains(changelog, "tracker.example") {
		t.Fatalf("changelog contains task link even though links were disabled:\n%s", changelog)
	}
	if !strings.Contains(changelog, "  - Исправлена проверка\n") {
		t.Fatalf("changelog does not contain plain change description:\n%s", changelog)
	}
}

func TestAppRunDoesNotAddTaskLinksByDefault(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}, {}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
		runnerKey("git", "add", "./CHANGELOG.md"):                             {{}},
		runnerKey("git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"):  {{}},
		runnerKey("git", "push", "origin", branch):                            {{}},
		runnerKey("git", "branch", "-D", branch):                              {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\n\n\n\ny\ny\n\ny\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if strings.Contains(changelog, "[Заявка]") || strings.Contains(changelog, "tracker.example") {
		t.Fatalf("changelog contains task link even though default answer was used:\n%s", changelog)
	}
	if !strings.Contains(output.String(), "Enter - n") {
		t.Fatalf("output does not show default answer for task links:\n%s", output.String())
	}
}

func TestAppRunCanSaveTaskLinkAndCommitPreferences(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}, {}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
		runnerKey("git", "add", "./CHANGELOG.md"):                             {{}},
		runnerKey("git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"):  {{}},
		runnerKey("git", "push", "origin", branch):                            {{}},
		runnerKey("git", "branch", "-D", branch):                              {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\ny\n1\n\ny\ny\n1\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	config := readFile(t, globalConfigFile(t))
	for _, want := range []string{
		`"taskLinkMode": "always"`,
		`"commitMode": "always"`,
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("global config does not contain %q:\n%s", want, config)
		}
	}
}

func TestAppRunUsesSavedPreferencesWithoutAskingAgain(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfigContent(t, dir, `{
  "taskSystemLink": "https://tracker.example/item/{code}",
  "changelogPath": "./CHANGELOG.md",
  "taskLinkMode": "never",
  "commitMode": "never"
}
`)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\n\ny\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if strings.Contains(changelog, "[Заявка]") || strings.Contains(changelog, "tracker.example") {
		t.Fatalf("changelog contains task link with saved never mode:\n%s", changelog)
	}

	for _, unexpected := range []string{
		"Добавлять ссылку на заявку",
		"Создать коммит?",
		"Запомнить",
	} {
		if strings.Contains(output.String(), unexpected) {
			t.Fatalf("output contains %q despite saved preferences:\n%s", unexpected, output.String())
		}
	}
}

func TestAppRunCanWriteChangelogOnCurrentBranch(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfigContent(t, dir, `{
  "taskSystemLink": "https://tracker.example/item/{code}",
  "changelogPath": "./CHANGELOG.md",
  "taskLinkMode": "always",
  "commitMode": "always"
}
`)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "add", "./CHANGELOG.md"):                             {{}},
		runnerKey("git", "commit", "-m", "wip: Отредактирован CHANGELOG.md"):  {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\n\n\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if !strings.Contains(changelog, "  - Исправлена проверка [Заявка](https://tracker.example/item/AB111111)\n") {
		t.Fatalf("CHANGELOG.md does not contain generated change:\n%s", changelog)
	}

	for _, command := range runner.commands {
		if len(command) >= 2 && command[0] == "git" && command[1] == "checkout" {
			t.Fatalf("current branch mode should not checkout branches, commands = %#v", runner.commands)
		}
		if reflect.DeepEqual(command, []string{"git", "branch", "--list", "feature/OPS-AB111111-CD111111-assign-to-changelog"}) {
			t.Fatalf("current branch mode should not inspect generated branch, commands = %#v", runner.commands)
		}
	}
	if !strings.Contains(output.String(), "текущей ветке") {
		t.Fatalf("output does not show changelog mode prompt:\n%s", output.String())
	}
}

func TestAppRunUsesSavedChangelogBranchModeWithoutAsking(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfigContent(t, dir, `{
  "taskSystemLink": "https://tracker.example/item/{code}",
  "changelogPath": "./CHANGELOG.md",
  "taskLinkMode": "always",
  "commitMode": "never",
  "changelogMode": "branch"
}
`)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..develop"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\n\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	if strings.Contains(output.String(), "Как записать CHANGELOG.md?") {
		t.Fatalf("output contains changelog mode prompt despite saved mode:\n%s", output.String())
	}

	wantCommands := [][]string{
		append([]string{"git"}, testOriginFetchArgs...),
		{"git", "rev-list", "--glob=" + originTagRefs + "/*", "--max-count=1"},
		{"git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs},
		{"git", "rev-parse", "origin/master"},
		{"git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs + "/1.2.3..develop"},
		{"git", "cherry", "-v", "master123", originTagRefs + "/1.2.3"},
		{"git", "branch", "--list", branch},
		{"git", "checkout", "develop"},
		{"git", "checkout", "-b", branch},
	}
	if !reflect.DeepEqual(runner.commands, wantCommands) {
		t.Fatalf("commands = %#v, want %#v", runner.commands, wantCommands)
	}
}

func TestAppRunCancelsBeforeCreatingBranch(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer string
		want   string
	}{
		{name: "declined", answer: "n\n", want: "выполнение команды отменено"},
		{name: "closed input", answer: "", want: "ввод завершён"},
		{name: "only whitespace before EOF", answer: "  ", want: "ввод завершён"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)
			setUserConfigContent(t, dir, `{"taskSystemLink":"https://tracker.example","taskLinkMode":"never","changelogMode":"branch"}`)
			writeFile(t, ".env", "REPOSITORY_LINK=https://git.example/group/app/-/tags/\n")
			const initialChangelog = "# History\n"
			writeFile(t, "CHANGELOG.md", initialChangelog)

			runner := newScriptedRunner(map[string][]runnerResult{
				runnerKey("git", testOriginFetchArgs...):                                    {{}},
				runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
				runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
				runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
				runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..develop"): {{
					output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
				}},
				runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{}},
			})
			app := NewApp(nil, strings.NewReader("\n\n"+tt.answer), &bytes.Buffer{}, fixedTime, runner)
			if err := app.Run(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run() error = %v, want %q", err, tt.want)
			}
			for _, command := range runner.commands {
				if command[1] == "checkout" || command[1] == "branch" {
					t.Fatalf("Run() used a branch command before confirmation: %v", command)
				}
			}
			if got := readFile(t, "CHANGELOG.md"); got != initialChangelog {
				t.Fatalf("changelog changed after cancellation:\n%s", got)
			}
		})
	}
}

func TestAppRunAcceptsDefaultYesForFinalConfirmation(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\ny\n\n\n\nn\n\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if !strings.Contains(changelog, "  - Исправлена проверка [Заявка](https://tracker.example/item/AB111111)\n") {
		t.Fatalf("CHANGELOG.md does not contain generated change:\n%s", changelog)
	}
	if !strings.Contains(output.String(), "Все верно?") || !strings.Contains(output.String(), "Enter - y") {
		t.Fatalf("output does not show default yes confirmation:\n%s", output.String())
	}
}

func TestAppRunSkipsFinalConfirmationWhenCommitPreferenceIsSaved(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfigContent(t, dir, `{
  "taskSystemLink": "https://tracker.example/item/{code}",
  "changelogPath": "./CHANGELOG.md",
  "taskLinkMode": "always",
  "commitMode": "never"
}
`)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), "# History\n")

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("\n\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	if strings.Contains(output.String(), "Все верно?") {
		t.Fatalf("output contains final confirmation despite saved commit preference:\n%s", output.String())
	}
	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if !strings.Contains(changelog, "  - Исправлена проверка [Заявка](https://tracker.example/item/AB111111)\n") {
		t.Fatalf("CHANGELOG.md does not contain generated change:\n%s", changelog)
	}
}

func TestAppRunWritesChangelogWithoutCommitWhenCommitIsDeclined(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"CHANGELOG_PATH=./CHANGELOG.md",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))
	initialChangelog := "# History\n"
	writeFile(t, filepath.Join(dir, "CHANGELOG.md"), initialChangelog)

	branch := "feature/OPS-AB111111-CD111111-assign-to-changelog"
	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..develop"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] fix: исправлена проверка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
		runnerKey("git", "branch", "--list", branch):                          {{output: ""}},
		runnerKey("git", "checkout", "develop"):                               {{}},
		runnerKey("git", "checkout", "-b", branch):                            {{}},
	})

	var output bytes.Buffer
	input := strings.NewReader("2\ny\n\n\n\ny\nn\n\n")
	app := NewApp(nil, input, &output, fixedTime, runner)

	if err := app.Run(); err != nil {
		t.Fatalf("Run() error = %v\noutput:\n%s", err, output.String())
	}

	changelog := readFile(t, filepath.Join(dir, "CHANGELOG.md"))
	if changelog == initialChangelog {
		t.Fatal("CHANGELOG.md was not changed after commit was declined")
	}
	if !strings.Contains(changelog, "  - Исправлена проверка [Заявка](https://tracker.example/item/AB111111)\n") {
		t.Fatalf("CHANGELOG.md does not contain generated change:\n%s", changelog)
	}

	wantCommands := [][]string{
		append([]string{"git"}, testOriginFetchArgs...),
		{"git", "rev-list", "--glob=" + originTagRefs + "/*", "--max-count=1"},
		{"git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs},
		{"git", "rev-parse", "origin/master"},
		{"git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs + "/1.2.3..develop"},
		{"git", "cherry", "-v", "master123", originTagRefs + "/1.2.3"},
		{"git", "branch", "--list", branch},
		{"git", "checkout", "develop"},
		{"git", "checkout", "-b", branch},
	}
	if !reflect.DeepEqual(runner.commands, wantCommands) {
		t.Fatalf("commands = %#v, want %#v", runner.commands, wantCommands)
	}
	if strings.Contains(output.String(), "Ошибка") || strings.Contains(output.String(), "не изменен") {
		t.Fatalf("output contains an error-like message after commit was declined:\n%s", output.String())
	}
}

func TestAppRunReturnsErrorWhenNoSupportedCommitsFound(t *testing.T) {
	dir := t.TempDir()
	chdir(t, dir)
	setUserConfig(t, dir)

	writeFile(t, filepath.Join(dir, ".env"), strings.Join([]string{
		"REPOSITORY_LINK=https://git.example/group/app/-/tags/",
		"TASK_SYSTEM_LINK=https://tracker.example/item/{code}",
		"",
	}, "\n"))

	runner := newScriptedRunner(map[string][]runnerResult{
		runnerKey("git", testOriginFetchArgs...):                                    {{}},
		runnerKey("git", "rev-list", "--glob="+originTagRefs+"/*", "--max-count=1"): {{output: "tagcommit\n"}},
		runnerKey("git", "for-each-ref", "--points-at", "tagcommit", "--sort=refname", "--sort=-taggerdate", "--count=1", "--format=%(refname:lstrip=4)", originTagRefs): {{output: "1.2.3\n"}},
		runnerKey("git", "rev-parse", "origin/master"): {{output: "master123\n"}},
		runnerKey("git", "log", "--pretty=format:%h|%an|%s|%cs", "--no-merges", originTagRefs+"/1.2.3..HEAD"): {{
			output: "001|Dev One|[OPS-AB111111-CD111111] docs: обновлена справка|2026-01-01",
		}},
		runnerKey("git", "cherry", "-v", "master123", originTagRefs+"/1.2.3"): {{output: ""}},
	})

	app := NewApp(nil, strings.NewReader("\n\n\n"), &bytes.Buffer{}, fixedTime, runner)
	err := app.Run()
	if err == nil {
		t.Fatal("Run() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "отсутствуют коммиты") {
		t.Fatalf("Run() error = %v", err)
	}
}

func TestAskVersionLevelReturnsDefaultOrTypedValue(t *testing.T) {
	appWithDefault := NewApp(nil, strings.NewReader("\n"), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))
	level, err := appWithDefault.askVersionLevel(Version{Major: 1, Minor: 2, Patch: 3}, "minor", "есть feat")
	if err != nil {
		t.Fatalf("askVersionLevel() error = %v", err)
	}
	if level != "minor" {
		t.Fatalf("askVersionLevel() = %q, want %q", level, "minor")
	}

	appWithTypedValue := NewApp(nil, strings.NewReader("major\n"), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))
	level, err = appWithTypedValue.askVersionLevel(Version{Major: 1, Minor: 2, Patch: 3}, "fix", "нет feat")
	if err != nil {
		t.Fatalf("askVersionLevel() error = %v", err)
	}
	if level != "major" {
		t.Fatalf("askVersionLevel() = %q, want %q", level, "major")
	}
}

func TestAskBranchNameBuildsBranchWithOptionalPrefix(t *testing.T) {
	tests := []struct {
		name        string
		prefix      string
		defaultTask string
		input       string
		want        string
	}{
		{
			name:        "uses default task and prefix",
			prefix:      "OPS",
			defaultTask: "AB123456-CD789000",
			input:       "\n",
			want:        "feature/OPS-AB123456-CD789000-assign-to-changelog",
		},
		{
			name:  "uses typed task without prefix",
			input: "AB123456-CD789000\n",
			want:  "feature/AB123456-CD789000-assign-to-changelog",
		},
		{
			name:   "normalizes lowercase task through validation only",
			prefix: "OPS",
			input:  "ab123456-cd789000\n",
			want:   "feature/OPS-ab123456-cd789000-assign-to-changelog",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := NewApp(nil, strings.NewReader(tt.input), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))
			got, err := app.askBranchName(tt.prefix, tt.defaultTask)
			if err != nil {
				t.Fatalf("askBranchName() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("askBranchName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAskBranchNameRejectsInvalidTask(t *testing.T) {
	app := NewApp(nil, strings.NewReader("invalid\n"), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))

	_, err := app.askBranchName("OPS", "")
	if err == nil {
		t.Fatal("askBranchName() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "неверный формат") {
		t.Fatalf("askBranchName() error = %v", err)
	}
}

func TestAskConfirmationAcceptsYesOnly(t *testing.T) {
	for _, input := range []string{"y\n", "yes\n", "Y\n", "YES\n"} {
		t.Run(strings.TrimSpace(input), func(t *testing.T) {
			app := NewApp(nil, strings.NewReader(input), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))
			if err := app.askConfirmation("Continue?"); err != nil {
				t.Fatalf("askConfirmation() error = %v", err)
			}
		})
	}

	app := NewApp(nil, strings.NewReader("n\n"), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))
	if err := app.askConfirmation("Continue?"); err == nil {
		t.Fatal("askConfirmation() error = nil, want cancellation")
	}
}

func TestReadLineAcceptsAnExplicitAnswerWithoutTrailingNewline(t *testing.T) {
	app := NewApp(nil, strings.NewReader("  value  "), &bytes.Buffer{}, fixedTime, newScriptedRunner(nil))

	got, err := app.readLine()
	if err != nil {
		t.Fatalf("readLine() error = %v", err)
	}
	if got != "value" {
		t.Fatalf("readLine() = %q, want %q", got, "value")
	}
}

func setUserConfig(t *testing.T, dir string) {
	t.Helper()

	setUserConfigContent(t, dir, `{
  "taskSystemLink": "https://tracker.example/item/{code}",
  "changelogPath": "./CHANGELOG.md"
}
`)
}

func setUserConfigContent(t *testing.T, dir string, content string) {
	t.Helper()

	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg-config"))
	t.Setenv("APPDATA", filepath.Join(dir, "appdata"))

	writeFile(t, globalConfigFile(t), content)
}

func globalConfigFile(t *testing.T) string {
	t.Helper()

	homeDir, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	return filepath.Join(homeDir, ".config", "changelogger", "config.json")
}

func chdir(t *testing.T, dir string) {
	t.Helper()

	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatal(err)
		}
	})
}
