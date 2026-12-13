package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

type ciCall struct {
	directory   string
	environment []string
	name        string
	arguments   []string
}

type fakeCIRunner struct {
	tasks                 map[string]bool
	taskErrs              map[string]error
	failures              map[string]error
	publishRC             bool
	publishRCErr          error
	releaseCandidateKinds []ProjectKind
	releaseModes          []CIReleaseMode
	calls                 []ciCall
}

func (runner *fakeCIRunner) TaskExists(_ context.Context, directory, task string) (bool, error) {
	key := filepath.Clean(directory) + "|" + task
	if err := runner.taskErrs[key]; err != nil {
		return false, err
	}
	return runner.tasks[key], nil
}

func (runner *fakeCIRunner) ShouldPublishRC(_ context.Context, _ string) (bool, error) {
	return runner.publishRC, runner.publishRCErr
}

func (runner *fakeCIRunner) PublishReleaseCandidate(_ context.Context, _ string, kind ProjectKind) error {
	runner.releaseCandidateKinds = append(runner.releaseCandidateKinds, kind)
	return nil
}

func (runner *fakeCIRunner) ReleaseStable(_ context.Context, _ string, mode CIReleaseMode) error {
	runner.releaseModes = append(runner.releaseModes, mode)
	return nil
}

func (runner *fakeCIRunner) Run(_ context.Context, directory string, environment []string, name string, arguments ...string) error {
	call := ciCall{
		directory:   filepath.Clean(directory),
		environment: append([]string{}, environment...),
		name:        name,
		arguments:   append([]string{}, arguments...),
	}
	runner.calls = append(runner.calls, call)
	key := name + " " + strings.Join(arguments, " ")
	if err := runner.failures[filepath.Clean(directory)+"|"+key]; err != nil {
		return err
	}
	return runner.failures[key]
}

func newFakeCIRunner() *fakeCIRunner {
	return &fakeCIRunner{
		tasks:    map[string]bool{},
		taskErrs: map[string]error{},
		failures: map[string]error{},
	}
}

func TestParseCIFlow(t *testing.T) {
	for _, value := range []string{"on-commit", "on-merge", "on-deploy"} {
		flow, err := ParseCIFlow(value)
		if err != nil {
			t.Fatal(err)
		}
		if string(flow) != value {
			t.Fatalf("ParseCIFlow(%q) = %q", value, flow)
		}
	}
	if _, err := ParseCIFlow("on-release"); err == nil || !strings.Contains(err.Error(), "expected on-commit") {
		t.Fatalf("ParseCIFlow(on-release) error = %v", err)
	}
}

func TestCITargets(t *testing.T) {
	for _, test := range []struct {
		flow        CIFlow
		environment string
		want        string
		wantErr     bool
	}{
		{flow: CIFlowOnCommit, want: "preview"},
		{flow: CIFlowOnMerge, want: "dev"},
		{flow: CIFlowOnDeploy, want: "stage"},
		{flow: CIFlowOnDeploy, environment: "prod", want: "prod"},
		{flow: CIFlowOnCommit, environment: "stage", wantErr: true},
		{flow: CIFlowOnDeploy, environment: "preview", want: "preview"},
	} {
		got, err := ciTarget(test.flow, test.environment)
		if test.wantErr {
			if err == nil {
				t.Fatalf("ciTarget(%q, %q) unexpectedly succeeded", test.flow, test.environment)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Fatalf("ciTarget(%q, %q) = %q, want %q", test.flow, test.environment, got, test.want)
		}
	}
}

func TestCIFlowRootOverridePrecedesProjectClassification(t *testing.T) {
	root := writeCIProject(t, []Template{templateFixture("app", "app")}, true)
	runner := newFakeCIRunner()
	runner.tasks[root+"|on-commit"] = true

	if err := runCIFlow(context.Background(), root, CIFlowOnCommit, "preview", CIReleaseNone, runner); err != nil {
		t.Fatal(err)
	}
	want := []ciCall{{directory: root, environment: []string{}, name: "mise", arguments: []string{"run", "on-commit"}}}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("override calls = %#v, want %#v", runner.calls, want)
	}
}

func TestOnMergeFlowOwnsStableReleaseAfterOverride(t *testing.T) {
	root := writeCIProject(t, nil, true)
	runner := newFakeCIRunner()
	runner.tasks[root+"|on-merge"] = true

	if err := runCIFlow(context.Background(), root, CIFlowOnMerge, "dev", CIReleaseAuto, runner); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(runner.releaseModes, []CIReleaseMode{CIReleaseAuto}) {
		t.Fatalf("release modes = %#v, want auto", runner.releaseModes)
	}
}

func TestPackagesReleasePhaseSkipsLifecycle(t *testing.T) {
	root := writeCIProject(t, nil, true)
	runner := newFakeCIRunner()

	if err := runCIFlow(context.Background(), root, CIFlowOnMerge, "dev", CIReleasePackages, runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("packages release ran lifecycle: %#v", runner.calls)
	}
	if !reflect.DeepEqual(runner.releaseModes, []CIReleaseMode{CIReleasePackages}) {
		t.Fatalf("release modes = %#v, want packages", runner.releaseModes)
	}
}

func TestCIFlowOverrideFailureDoesNotFallBack(t *testing.T) {
	root := writeCIProject(t, nil, true)
	runner := newFakeCIRunner()
	runner.tasks[root+"|on-merge"] = true
	runner.failures["mise run on-merge"] = errors.New("override failed")

	err := runCIFlow(context.Background(), root, CIFlowOnMerge, "dev", CIReleaseNone, runner)
	if err == nil || !strings.Contains(err.Error(), "override failed") {
		t.Fatalf("runCIFlow() error = %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("override failure ran %d commands, want 1", len(runner.calls))
	}
}

func TestMonorepoCIFlowUsesLifecycleOrderAndPublishesMarkedRC(t *testing.T) {
	root := writeCIProject(t, nil, true)
	runner := newFakeCIRunner()
	runner.publishRC = true

	if err := runCIFlow(context.Background(), root, CIFlowOnCommit, "preview", CIReleaseAuto, runner); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, call := range runner.calls {
		line := call.name + " " + strings.Join(call.arguments, " ")
		if len(call.environment) > 0 {
			line += " [" + strings.Join(call.environment, ",") + "]"
		}
		got = append(got, line)
	}
	want := []string{
		"pm install",
		"mise run --jobs 1 //...:build",
		"mise run --jobs 1 //...:test",
		"mise run --jobs 1 //...:format",
		"mise run --jobs 1 //...:format:check",
		"mise run --jobs 1 //...:lint",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("monorepo calls = %#v, want %#v", got, want)
	}
	if !reflect.DeepEqual(runner.releaseCandidateKinds, []ProjectKind{ProjectKindMonorepo}) {
		t.Fatalf("RC project kinds = %#v, want monorepo", runner.releaseCandidateKinds)
	}
}

func TestShouldPublishRCRequiresPushMarkerOutsideMain(t *testing.T) {
	root := t.TempDir()
	repository, err := git.PlainInit(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	worktree, err := repository.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Commit("feat: publish candidate [publish-rc]", &git.CommitOptions{Author: &object.Signature{
		Name: "Test", Email: "test@example.com", When: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	runner := &commandCIRunner{}
	t.Setenv("GITHUB_EVENT_NAME", "push")
	t.Setenv("GITHUB_REF", "refs/heads/feature/test")
	publish, err := runner.ShouldPublishRC(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !publish {
		t.Fatal("marked feature push did not enable RC publication")
	}
	t.Setenv("GITHUB_EVENT_NAME", "pull_request")
	if publish, err := runner.ShouldPublishRC(context.Background(), root); err != nil || publish {
		t.Fatalf("pull request RC decision = %v, %v; want false", publish, err)
	}
	t.Setenv("GITHUB_EVENT_NAME", "push")
	t.Setenv("GITHUB_REF", "refs/heads/main")
	if publish, err := runner.ShouldPublishRC(context.Background(), root); err != nil || publish {
		t.Fatalf("main RC decision = %v, %v; want false", publish, err)
	}
	t.Setenv("GITHUB_EVENT_NAME", "")
	t.Setenv("GITHUB_REF", "refs/heads/feature/test")
	if publish, err := runner.ShouldPublishRC(context.Background(), root); err != nil || publish {
		t.Fatalf("missing event RC decision = %v, %v; want false", publish, err)
	}
	t.Setenv("GITHUB_EVENT_NAME", "push")
	t.Setenv("GITHUB_REF", "refs/tags/v1.2.3")
	if publish, err := runner.ShouldPublishRC(context.Background(), root); err != nil || publish {
		t.Fatalf("tag push RC decision = %v, %v; want false", publish, err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("unmarked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Commit("docs: no candidate", &git.CommitOptions{Author: &object.Signature{
		Name: "Test", Email: "test@example.com", When: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_REF", "refs/heads/feature/test")
	if publish, err := runner.ShouldPublishRC(context.Background(), root); err != nil || publish {
		t.Fatalf("unmarked push RC decision = %v, %v; want false", publish, err)
	}
}

func TestOnCommitWithoutMarkerDoesNotPublishRC(t *testing.T) {
	root := writeCIProject(t, nil, true)
	runner := newFakeCIRunner()
	runner.tasks[root+"|publish:rc"] = true

	if err := runCIFlow(context.Background(), root, CIFlowOnCommit, "preview", CIReleaseAuto, runner); err != nil {
		t.Fatal(err)
	}
	for _, call := range runner.calls {
		if strings.Join(call.arguments, " ") == "run publish:rc" {
			t.Fatal("on-commit published RC without the marker decision")
		}
	}
}

func TestRegistryCIFlowRunsEachTemplateAndSkipsAppTasksForLibraries(t *testing.T) {
	app := templateFixture("z-app", "app")
	library := templateFixture("a-lib", "lib")
	root := writeCIProject(t, []Template{app, library}, false)
	for _, template := range []Template{app, library} {
		if err := os.MkdirAll(filepath.Join(root, "templates", template.Name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runner := newFakeCIRunner()
	appDirectory := filepath.Join(root, "templates", app.Name)
	runner.tasks[appDirectory+"|deploy"] = true
	runner.tasks[appDirectory+"|e2e"] = true

	if err := runCIFlow(context.Background(), root, CIFlowOnDeploy, "stage", CIReleaseNone, runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) == 0 || runner.calls[0].directory != filepath.Join(root, "templates", library.Name) {
		t.Fatalf("registry did not run templates in name order: %#v", runner.calls)
	}
	var libraryAppTask bool
	var appDeploy bool
	for _, call := range runner.calls {
		joined := strings.Join(call.arguments, " ")
		if call.directory == filepath.Join(root, "templates", library.Name) && (strings.Contains(joined, "deploy") || strings.Contains(joined, "e2e")) {
			libraryAppTask = true
		}
		if call.directory == appDirectory && joined == "run --jobs 1 deploy -- stage" {
			appDeploy = true
		}
	}
	if libraryAppTask {
		t.Fatal("library template ran an app-only task")
	}
	if !appDeploy {
		t.Fatal("app template did not run deploy stage")
	}
	firstAppCall := -1
	for index, call := range runner.calls {
		if call.directory == appDirectory {
			firstAppCall = index
			break
		}
	}
	if firstAppCall < 0 || runner.calls[firstAppCall].name != "mise" || !reflect.DeepEqual(runner.calls[firstAppCall].arguments, []string{"install"}) {
		t.Fatalf("first app command = %#v, want mise install", runner.calls[firstAppCall])
	}
}

func TestValidationFlowsDoNotRunApplicationDeployTasks(t *testing.T) {
	for _, flow := range []CIFlow{CIFlowOnCommit, CIFlowOnMerge} {
		for _, task := range ciTasks(flow, "preview") {
			if task.name == "deploy" || task.name == "e2e" {
				t.Fatalf("%s includes deployment task %s", flow, task.name)
			}
		}
		root := t.TempDir()
		runner := newFakeCIRunner()
		runner.tasks[root+"|deploy"] = true
		runner.tasks[root+"|e2e"] = true
		project := CIPlatformProject{Name: "web", Path: ".", Kind: "app"}
		if err := runSelectedProject(context.Background(), root, project, "linux", flow, "preview", "", "", "", runner); err != nil {
			t.Fatal(err)
		}
		for _, call := range runner.calls {
			if strings.Contains(strings.Join(call.arguments, " "), "deploy") || strings.Contains(strings.Join(call.arguments, " "), "e2e") {
				t.Fatalf("%s ran deployment during validation", flow)
			}
		}
	}
}

func TestRegistryCIStopsFailedTemplateBeforeDeployAndContinues(t *testing.T) {
	app := templateFixture("a-app", "app")
	library := templateFixture("z-lib", "lib")
	root := writeCIProject(t, []Template{app, library}, false)
	for _, template := range []Template{app, library} {
		if err := os.MkdirAll(filepath.Join(root, "templates", template.Name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runner := newFakeCIRunner()
	appDirectory := filepath.Join(root, "templates", app.Name)
	libraryDirectory := filepath.Join(root, "templates", library.Name)
	runner.tasks[appDirectory+"|deploy"] = true
	runner.failures[appDirectory+"|mise run --jobs 1 build"] = errors.New("build failed")

	err := runCIFlow(context.Background(), root, CIFlowOnCommit, "preview", CIReleaseNone, runner)
	if err == nil || !strings.Contains(err.Error(), "build failed") {
		t.Fatalf("runCIFlow() error = %v", err)
	}
	var appDeploy, continued bool
	for _, call := range runner.calls {
		joined := strings.Join(call.arguments, " ")
		if call.directory == appDirectory && strings.Contains(joined, "deploy") {
			appDeploy = true
		}
		if call.directory == libraryDirectory {
			continued = true
		}
	}
	if appDeploy {
		t.Fatal("failed app template proceeded to deployment")
	}
	if !continued {
		t.Fatal("registry stopped before validating the next template")
	}
}

func TestRegistryCIUsesFormattingContract(t *testing.T) {
	template := templateFixture("app", "app")
	root := writeCIProject(t, []Template{template}, false)
	directory := filepath.Join(root, "templates", template.Name)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	runner := newFakeCIRunner()

	if err := runCIFlow(context.Background(), root, CIFlowOnCommit, "preview", CIReleaseNone, runner); err != nil {
		t.Fatal(err)
	}

	var lifecycle []string
	for _, call := range runner.calls {
		if call.directory == directory {
			lifecycle = append(lifecycle, strings.Join(call.arguments, " "))
		}
	}
	want := []string{
		"install",
		"run --jobs 1 install",
		"run --jobs 1 build",
		"run --jobs 1 test",
		"run --jobs 1 format",
		"run --jobs 1 format:check",
		"run --jobs 1 lint",
	}
	if !reflect.DeepEqual(lifecycle, want) {
		t.Fatalf("registry lifecycle = %#v, want format contract %#v", lifecycle, want)
	}
}

func TestCIFlowAllowsTemplatesInMonorepoLifecycle(t *testing.T) {
	root := writeCIProject(t, []Template{templateFixture("app", "app")}, true)
	runner := newFakeCIRunner()
	if err := runCIFlow(context.Background(), root, CIFlowOnCommit, "preview", CIReleaseNone, runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) == 0 || runner.calls[0].name != "pm" || strings.Join(runner.calls[0].arguments, " ") != "install" {
		t.Fatalf("hybrid workspace did not run monorepo lifecycle: %#v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.Contains(call.directory, filepath.Join("templates", "app")) {
			t.Fatalf("monorepo lifecycle unexpectedly ran registry fallback: %#v", call)
		}
	}
}

func TestCIStagingValidation(t *testing.T) {
	for _, test := range []struct {
		name    string
		flow    CIFlow
		options CIFlowOptions
		want    string
	}{
		{name: "channel requires version", flow: CIFlowOnCommit, options: CIFlowOptions{Channel: "rc", OutputDir: t.TempDir()}, want: "provided together"},
		{name: "version requires channel", flow: CIFlowOnCommit, options: CIFlowOptions{Version: "v1.0.0-rc.1", OutputDir: t.TempDir()}, want: "provided together"},
		{name: "absolute output", flow: CIFlowOnCommit, options: CIFlowOptions{OutputDir: "relative"}, want: "absolute"},
		{name: "channel mismatch", flow: CIFlowOnCommit, options: CIFlowOptions{Channel: "stable", Version: "v1.0.0", OutputDir: t.TempDir()}, want: "does not match"},
		{name: "version mismatch", flow: CIFlowOnCommit, options: CIFlowOptions{Channel: "rc", Version: "nonsense", OutputDir: t.TempDir()}, want: "invalid release version"},
		{name: "valid rc", flow: CIFlowOnCommit, options: CIFlowOptions{Channel: "rc", Version: "v1.0.0-rc.1", OutputDir: t.TempDir()}},
		{name: "valid stable", flow: CIFlowOnMerge, options: CIFlowOptions{Channel: "stable", Version: "v1.0.0", OutputDir: t.TempDir()}},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateCIStaging(test.flow, test.options)
			if test.want == "" && err != nil {
				t.Fatal(err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestCIFlowRejectsDirectPublication(t *testing.T) {
	for _, flow := range []CIFlow{CIFlowOnCommit, CIFlowOnMerge} {
		err := RunCIFlowWithOptions(t.Context(), t.TempDir(), flow, "", CIReleaseAuto, CIFlowOptions{}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "cannot publish directly") {
			t.Fatalf("flow %s: error = %v", flow, err)
		}
	}
}

func TestCIOutputRejectsStaleFiles(t *testing.T) {
	root := t.TempDir()
	if err := prepareCIOutput(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "stale.msi"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prepareCIOutput(root); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("error = %v", err)
	}
}

func TestPlanCIScheduleUsesOneMatrixForAllProjects(t *testing.T) {
	projects := []CIPlatformProject{
		{Name: "lib", CheckPlatforms: []string{"linux"}, ReleasePlatforms: []string{}},
		{Name: "tauri", CheckPlatforms: []string{"linux", "macos", "windows"}, ReleasePlatforms: []string{"linux", "macos", "windows"}},
	}
	plan, err := planProjectSchedule(projects)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != "matrix" || !plan.HasNative || len(plan.Matrix) != 4 {
		t.Fatalf("schedule = %#v, want four rows in one matrix", plan)
	}
	if plan.Matrix[0].Project != "lib" || plan.Matrix[0].Platform != "linux" || plan.Matrix[0].Native {
		t.Fatalf("single-platform project omitted from matrix: %#v", plan.Matrix[0])
	}
	if plan.Matrix[2].Runner != "macos-14" || plan.Matrix[3].Runner != "windows-2022" {
		t.Fatalf("wrong runner images: %#v", plan.Matrix)
	}
}

func TestPlanCIScheduleSingleRunnerAndNoNative(t *testing.T) {
	plan, err := planProjectSchedule([]CIPlatformProject{{Name: "app", CheckPlatforms: []string{"macos"}}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != "single" || plan.Runner != "macos-14" || plan.HasNative || len(plan.Matrix) != 0 {
		t.Fatalf("single schedule = %#v", plan)
	}
	if _, err := planProjectSchedule(nil); err == nil {
		t.Fatal("empty project schedule accepted")
	}
}

func TestCIPlanAndSharedOnMergeFlows(t *testing.T) {
	t.Run("when planning CI", func(t *testing.T) {
		t.Run("it detects env and shared infra", func(t *testing.T) {
			// Arrange.
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "apps/web"), 0o755); err != nil {
				t.Fatal(err)
			}
			writePulumiYAML(t, filepath.Join(root, "infra/env"), "app")
			writePulumiYAML(t, filepath.Join(root, "infra/shared"), "app-shared")
			manifest := NewManifest("app")
			manifest.Workspace.Kind = ProjectKindMonorepo
			manifest.Workspace.Projects = []Project{{Name: "web", Template: "t:web", Path: "apps/web"}}
			manifest.Workspace.Infra = &Infrastructure{
				Directory:       "infra/env",
				SharedDirectory: "infra/shared",
			}

			// Act.
			plan, err := PlanCISchedule(t.Context(), root, manifest, CIFlowOnMerge, "", "")
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := WriteCIPlanOutputs(&output, "github", plan); err != nil {
				t.Fatal(err)
			}

			// Assert.
			text := output.String()
			for _, want := range []string{"mode=single\n", "has_infra=true\n", "has_env_infra=true\n", "has_shared_infra=true\n"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q in outputs:\n%s", want, text)
				}
			}
		})

		t.Run("it allows shared-only platform repos without projects", func(t *testing.T) {
			// Arrange.
			root := t.TempDir()
			writePulumiYAML(t, filepath.Join(root, "infra/shared"), "platform-shared")
			manifest := NewManifest("platform")
			manifest.Workspace.Kind = ProjectKindMonorepo
			manifest.Workspace.Infra = &Infrastructure{
				SharedDirectory: "infra/shared",
			}

			// Act.
			plan, err := PlanCISchedule(t.Context(), root, manifest, CIFlowOnMerge, "", "")
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := WriteCIPlanOutputs(&output, "github", plan); err != nil {
				t.Fatal(err)
			}

			// Assert.
			text := output.String()
			for _, want := range []string{"mode=none\n", "has_infra=true\n", "has_env_infra=false\n", "has_shared_infra=true\n"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q in outputs:\n%s", want, text)
				}
			}
		})
	})

	t.Run("when running on-merge", func(t *testing.T) {
		t.Run("it applies shared infra only when shared is selected", func(t *testing.T) {
			// Arrange.
			root := t.TempDir()
			writePulumiYAML(t, filepath.Join(root, "infra/shared"), "app-shared")
			writePulumiYAML(t, filepath.Join(root, "infra/env"), "app")
			manifest := NewManifest("app")
			manifest.Workspace.Kind = ProjectKindMonorepo
			manifest.Workspace.Infra = &Infrastructure{
				Directory:       "infra/env",
				SharedDirectory: "infra/shared",
				Backend:         "remote",
				Backends:        map[string]InfraBackend{"remote": {URL: "gs://state"}},
				Environments:    map[string]InfraEnvironment{"shared": {}, "dev": {}},
			}
			if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
				t.Fatal(err)
			}
			logFile := filepath.Join(t.TempDir(), "pulumi.log")
			bin := t.TempDir()
			miseScript := "#!/bin/sh\nset -eu\nif [ \"$1 $2 $3\" = 'exec -- pulumi' ]; then\n  shift 3\n  printf '%s|%s\\n' \"$PWD\" \"$*\" >> \"$PULUMI_LOG\"\n  exit 0\nfi\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(miseScript), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("CI", "")
			t.Setenv("GITHUB_ACTIONS", "")
			t.Setenv("GITLAB_CI", "")
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
			t.Setenv("PULUMI_LOG", logFile)

			// Act.
			err := RunCIFlowWithOptions(t.Context(), root, CIFlowOnMerge, "shared", CIReleaseNone, CIFlowOptions{}, io.Discard, io.Discard)
			if err != nil {
				t.Fatal(err)
			}

			// Assert.
			data, err := os.ReadFile(logFile)
			if err != nil {
				t.Fatal(err)
			}
			logged := string(data)
			for _, want := range []string{"infra/shared|install", "infra/shared|stack select shared", "infra/shared|preview --stack shared", "infra/shared|up --stack shared --yes"} {
				if !strings.Contains(logged, want) {
					t.Fatalf("missing %q in pulumi log:\n%s", want, logged)
				}
			}
			if strings.Contains(logged, "infra/env") || strings.Contains(logged, "--stack dev") {
				t.Fatalf("shared flow touched dev environment:\n%s", logged)
			}
		})

		t.Run("it applies shared first then dev", func(t *testing.T) {
			// Arrange.
			root := t.TempDir()
			writePulumiYAML(t, filepath.Join(root, "infra/shared"), "app-shared")
			writePulumiYAML(t, filepath.Join(root, "infra/env"), "app")
			manifest := NewManifest("app")
			manifest.Workspace.Kind = ProjectKindMonorepo
			manifest.Workspace.Infra = &Infrastructure{
				Directory:       "infra/env",
				SharedDirectory: "infra/shared",
				Backend:         "remote",
				Backends:        map[string]InfraBackend{"remote": {URL: "gs://state"}},
				Environments:    map[string]InfraEnvironment{"shared": {}, "dev": {}},
			}
			if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
				t.Fatal(err)
			}
			logFile := filepath.Join(t.TempDir(), "pulumi.log")
			bin := t.TempDir()
			miseScript := "#!/bin/sh\nset -eu\nif [ \"$1 $2 $3\" = 'exec -- pulumi' ]; then\n  shift 3\n  printf '%s|%s\\n' \"$PWD\" \"$*\" >> \"$PULUMI_LOG\"\n  if [ \"$1 $2\" = 'stack ls' ]; then printf '[]'; fi\n  exit 0\nfi\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(miseScript), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("CI", "")
			t.Setenv("GITHUB_ACTIONS", "")
			t.Setenv("GITLAB_CI", "")
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
			t.Setenv("PULUMI_LOG", logFile)

			// Act.
			err := RunCIFlowWithOptions(t.Context(), root, CIFlowOnMerge, "dev", CIReleaseNone, CIFlowOptions{}, io.Discard, io.Discard)
			if err != nil {
				t.Fatal(err)
			}

			// Assert.
			data, err := os.ReadFile(logFile)
			if err != nil {
				t.Fatal(err)
			}
			logged := string(data)
			sharedUp := strings.Index(logged, "infra/shared|up --stack shared --yes")
			devUp := strings.Index(logged, "infra/env|up --stack dev --yes")
			if sharedUp == -1 || devUp == -1 || sharedUp >= devUp {
				t.Fatalf("expected shared apply before dev apply, got:\n%s", logged)
			}
		})
	})
}

func TestCIPlanAutoDiscoveryAndE2EProjects(t *testing.T) {
	t.Run("when planning a minimal 0.3 workspace with e2e and infra/env/Pulumi.yaml", func(t *testing.T) {
		root := t.TempDir()
		for _, relative := range []string{"apps/web", "e2e/smoke"} {
			if err := os.MkdirAll(filepath.Join(root, relative), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "apps/web/mise.toml"), []byte("[tasks.migrate]\nrun = 'true'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "e2e/smoke/mise.toml"), []byte("[tasks.test]\nrun = 'true'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writePulumiYAML(t, filepath.Join(root, "infra/env"), "minimal")
		if err := os.WriteFile(filepath.Join(root, ManifestFilename), []byte("workspace:\n  name: minimal\n  schema-version: \"0.3\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
		if err != nil {
			t.Fatal(err)
		}
		projects, projErr := SelectCIProjects(root, manifest, CIFlowOnCommit)
		schedule, schedErr := PlanCISchedule(t.Context(), root, manifest, CIFlowOnCommit, "", "")

		t.Run("it selects e2e projects with kind e2e", func(t *testing.T) {
			if projErr != nil {
				t.Fatal(projErr)
			}
			if len(projects) != 2 || projects[1].Name != "smoke" || projects[1].Kind != "e2e" {
				t.Fatalf("projects = %#v", projects)
			}
		})

		t.Run("it detects infra and migrations without workspace.infra or workspace.deployment", func(t *testing.T) {
			if schedErr != nil {
				t.Fatal(schedErr)
			}
			if !schedule.HasInfrastructure || !schedule.HasEnvInfrastructure || schedule.HasSharedInfrastructure {
				t.Fatalf("infra flags = %+v", schedule)
			}
			if len(schedule.Migrations) != 1 || schedule.Migrations[0].Name != "web" {
				t.Fatalf("migrations = %#v, want [web]", schedule.Migrations)
			}
		})
	})

	t.Run("when running checks on an e2e project without optional build or lint tasks", func(t *testing.T) {
		root := t.TempDir()
		e2eDir := filepath.Join(root, "e2e/smoke")
		if err := os.MkdirAll(e2eDir, 0o755); err != nil {
			t.Fatal(err)
		}
		runner := newFakeCIRunner()
		runner.tasks[e2eDir+"|build"] = false
		runner.tasks[e2eDir+"|format:check"] = false
		runner.tasks[e2eDir+"|lint"] = false

		err := runSelectedProject(t.Context(), root, CIPlatformProject{Name: "smoke", Path: "e2e/smoke", Kind: "e2e"}, "linux", CIFlowOnCommit, "preview", "", "", "", runner)

		t.Run("it runs install and test while skipping absent optional tasks", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			want := []ciCall{
				{directory: e2eDir, environment: []string{}, name: "mise", arguments: []string{"install"}},
				{directory: e2eDir, environment: []string{}, name: "mise", arguments: []string{"run", "test"}},
			}
			if !reflect.DeepEqual(runner.calls, want) {
				t.Fatalf("calls = %#v, want %#v", runner.calls, want)
			}
		})
	})
}

func writeCIProject(t *testing.T, templates []Template, monorepo bool) string {
	t.Helper()
	root := t.TempDir()
	manifest := NewManifest("ci-fixture")
	manifest.TemplateRegistry = &TemplateRegistry{WorkspaceFiles: []string{}, Templates: templates}
	if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
		t.Fatal(err)
	}
	mise := "[tasks.build]\nrun = 'echo build'\n"
	if monorepo {
		mise = "monorepo_root = true\n" + mise
	}
	if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte(mise), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}
