package core

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Public API -----------------------------------------------------------------

func TestApplicationFailuresCallClientRollbackAndKeepTheFailure(t *testing.T) {
	for _, phase := range []string{"deploy", "health"} {
		t.Run(phase, func(t *testing.T) {
			// Arrange.
			root, log, options := deploymentFailureFixture(t)
			t.Setenv("TEST_FAILURE_PHASE", phase)
			var output bytes.Buffer

			// Act.
			err := RunApplicationDeployment(t.Context(), root, options, nil, &output, &output)

			// Assert.
			if err == nil || !strings.Contains(err.Error(), phase) {
				t.Fatalf("application failure was lost: %v", err)
			}
			data, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}
			events := string(data)
			if !strings.Contains(events, "task rollback release=A") {
				t.Fatal("client rollback did not run", events)
			}
			if strings.Contains(events, "pulumi ") {
				t.Fatal("application rollback changed infrastructure", events)
			}
			if _, err := os.Stat(filepath.Join(root, ".premise")); !os.IsNotExist(err) {
				t.Fatal("deployment created a custom record store")
			}
		})
	}
}

func TestRollbackFailureReportsBothHealthAndRollbackErrors(t *testing.T) {
	// Arrange.
	root, _, options := deploymentFailureFixture(t)
	t.Setenv("TEST_FAILURE_PHASE", "health")
	t.Setenv("TEST_ROLLBACK_FAILURE", "1")

	// Act.
	err := RunApplicationDeployment(t.Context(), root, options, nil, io.Discard, io.Discard)

	// Assert.
	if err == nil || !strings.Contains(err.Error(), "health") || !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("missing original or rollback failure: %v", err)
	}
}

func TestEnvironmentFlowOrdersOptionalMigrationsAroundTheFirstApply(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, migrations := range []bool{false, true} {
			t.Run(fmt.Sprintf("existing=%t/migrations=%t", existing, migrations), func(t *testing.T) {
				// Arrange.
				root, log, _ := deploymentFailureFixture(t)
				t.Setenv("TEST_INFRA_EXISTS", map[bool]string{false: "0", true: "1"}[existing])
				if !migrations {
					if err := os.WriteFile(filepath.Join(root, "apps/web/mise.toml"), []byte("[tasks.build]\nrun = 'true'\n"), 0600); err != nil {
						t.Fatal(err)
					}
				}

				// Act.
				err := RunCIFlow(t.Context(), root, CIFlowOnDeploy, "dev", CIReleaseNone, io.Discard, io.Discard)

				// Assert.
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				events := string(data)
				migration, apply, deploy := strings.Index(events, "task migrate"), strings.Index(events, "up --stack dev"), strings.Index(events, "task deploy")
				if apply < 0 || deploy < apply {
					t.Fatal("infra apply did not precede deployment", events)
				}
				if !migrations && migration >= 0 {
					t.Fatal("ran an absent migration task", events)
				}
				if migrations && (migration < 0 || (existing && migration > apply) || (!existing && migration < apply) || deploy < migration) {
					t.Fatal("incorrect migration ordering", events)
				}
			})
		}
	}
}

func TestInfrastructureAndMigrationFailuresStopWithoutApplicationRollback(t *testing.T) {
	for _, phase := range []string{"init", "apply", "migration"} {
		t.Run(phase, func(t *testing.T) {
			// Arrange.
			root, log, _ := deploymentFailureFixture(t)
			t.Setenv("TEST_INFRA_EXISTS", "1")
			t.Setenv("TEST_FAILURE_PHASE", phase)

			// Act.
			err := RunCIFlow(t.Context(), root, CIFlowOnDeploy, "dev", CIReleaseNone, io.Discard, io.Discard)

			// Assert.
			if err == nil {
				t.Fatal("failed update reported success")
			}
			data, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if strings.Contains(string(data), "task rollback") || strings.Contains(string(data), "task deploy") || strings.Contains(string(data), "refresh") {
				t.Fatal("failed infra or migration triggered application recovery", string(data))
			}
		})
	}
}

func TestMergeFlowDeploysDevAndOnlyDestroysItsSelectedPreview(t *testing.T) {
	for _, environment := range []string{"dev", "preview"} {
		t.Run(environment, func(t *testing.T) {
			// Arrange.
			root, log, _ := deploymentFailureFixture(t)
			branch := ""
			if environment == "preview" {
				branch = "feature/cleanup"
			}
			stack, err := ResolveStackName(InfraOptions{Environment: environment, Branch: branch})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("TEST_PREVIEW_STACK", stack)

			// Act.
			err = RunCIFlowWithOptions(t.Context(), root, CIFlowOnMerge, environment, CIReleaseNone, CIFlowOptions{Branch: branch}, io.Discard, io.Discard)

			// Assert.
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if environment == "dev" && !strings.Contains(string(data), "task deploy") {
				t.Fatal("merge did not deploy dev", string(data))
			}
			if environment == "preview" && (!strings.Contains(string(data), "destroy --stack "+stack) || strings.Contains(string(data), "task deploy")) {
				t.Fatal("merge preview cleanup did not stay scoped", string(data))
			}
		})
	}
}

func TestConventionDeploymentHooks(t *testing.T) {
	t.Run("when workspace.deployment is omitted and apps define standard hooks", func(t *testing.T) {
		root, log := conventionDeploymentFixture(t, false)

		err := RunCIFlow(t.Context(), root, CIFlowOnDeploy, "dev", CIReleaseNone, io.Discard, io.Discard)

		t.Run("it runs migrate, infra apply, deploy, health, and e2e in order", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			data, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}
			events := string(data)
			apply := strings.Index(events, "up --stack dev")
			migrate := strings.Index(events, "task migrate")
			deploy := strings.Index(events, "task deploy")
			health := strings.Index(events, "task health")
			e2e := strings.Index(events, "task e2e")
			if apply < 0 || migrate < apply || deploy < migrate || health < deploy || e2e < health {
				t.Fatalf("unexpected hook order:\n%s", events)
			}
		})
	})

	t.Run("when workspace.deployment is omitted and health fails", func(t *testing.T) {
		root, log := conventionDeploymentFixture(t, false)
		t.Setenv("TEST_FAILURE_PHASE", "health")

		err := RunApplicationDeployment(t.Context(), root, DeployOptions{InfraOptions: InfraOptions{Environment: "dev"}, Release: "A"}, nil, io.Discard, io.Discard)

		t.Run("it rolls back without running e2e", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "health") {
				t.Fatalf("error = %v, want health failure", err)
			}
			data, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}
			events := string(data)
			if !strings.Contains(events, "task rollback release=A") {
				t.Fatalf("expected rollback:\n%s", events)
			}
			if strings.Contains(events, "task e2e") {
				t.Fatalf("e2e ran after health failure:\n%s", events)
			}
		})
	})

	t.Run("when workspace.deployment is omitted and post-health e2e fails", func(t *testing.T) {
		root, log := conventionDeploymentFixture(t, false)
		t.Setenv("TEST_FAILURE_PHASE", "e2e")

		err := RunApplicationDeployment(t.Context(), root, DeployOptions{InfraOptions: InfraOptions{Environment: "dev"}, Release: "A"}, nil, io.Discard, io.Discard)

		t.Run("it returns the e2e error without triggering rollback", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "e2e") {
				t.Fatalf("error = %v, want e2e failure", err)
			}
			data, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}
			events := string(data)
			if !strings.Contains(events, "task health") || !strings.Contains(events, "task e2e") {
				t.Fatalf("expected health and e2e:\n%s", events)
			}
			if strings.Contains(events, "task rollback") {
				t.Fatalf("post-health e2e failure triggered rollback:\n%s", events)
			}
		})
	})

	t.Run("when workspace.deployment and workspace.infra are omitted and root mise.toml defines hooks", func(t *testing.T) {
		root, log := conventionDeploymentFixture(t, true)
		t.Setenv("PULUMI_BACKEND_URL", "gs://root-hooks-state/app")

		err := RunCIFlow(t.Context(), root, CIFlowOnDeploy, "dev", CIReleaseNone, io.Discard, io.Discard)

		t.Run("it runs root migrate, deploy, health, and e2e with auto-detected infra", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			data, readErr := os.ReadFile(log)
			if readErr != nil {
				t.Fatal(readErr)
			}
			events := string(data)
			for _, want := range []string{"up --stack dev", "task migrate", "task deploy", "task health", "task e2e"} {
				if !strings.Contains(events, want) {
					t.Fatalf("missing %q in events:\n%s", want, events)
				}
			}
		})
	})
}

// Private helpers ------------------------------------------------------------

func conventionDeploymentFixture(t *testing.T, rootHooksOnly bool) (string, string) {
	t.Helper()
	root := t.TempDir()
	writePulumiYAML(t, filepath.Join(root, "infra/env"), "minimal")
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	hooksMise := `monorepo_root = true
[tasks.migrate]
run = "echo migrate"
[tasks.deploy]
run = "echo deploy"
[tasks.health]
run = "echo health"
[tasks.rollback]
run = "echo rollback"
[tasks.e2e]
run = "echo e2e"
`
	if rootHooksOnly {
		if err := os.WriteFile(filepath.Join(root, ManifestFilename), []byte("workspace:\n  name: minimal\n  schema-version: \"0.3\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte(hooksMise), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		manifestContent := "workspace:\n  name: minimal\n  schema-version: \"0.3\"\n  infra:\n    backend: gs://minimal-state/app\n"
		if err := os.WriteFile(filepath.Join(root, ManifestFilename), []byte(manifestContent), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte("monorepo_root = true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "apps/web"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "apps/web/mise.toml"), []byte(hooksMise), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pulumi, err := os.ReadFile("testdata/deployment/pulumi.sh")
	if err != nil {
		t.Fatal(err)
	}
	mise, err := os.ReadFile("testdata/deployment/mise.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string][]byte{"pulumi": pulumi, "mise": mise} {
		if err := os.WriteFile(filepath.Join(root, "bin", name), script, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(root, "events")
	t.Setenv("TEST_DEPLOY_LOG", log)
	t.Setenv("TEST_FAILURE_PHASE", "")
	t.Setenv("TEST_ROLLBACK_FAILURE", "")
	t.Setenv("TEST_INFRA_EXISTS", "0")
	t.Setenv("CI", "")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITLAB_CI", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	return root, log
}

func deploymentFailureFixture(t *testing.T) (string, string, DeployOptions) {
	t.Helper()
	root := t.TempDir()
	prepareInfraTestProject(t, root)
	for _, dir := range []string{"infra/environment", "apps/web", "bin"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	manifest := infraTestManifest()
	if err := os.MkdirAll(filepath.Join(root, "apps/web"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "apps/web/mise.toml"), []byte("[tasks.migrate]\nrun = 'echo migration'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest.Workspace.Projects = append(manifest.Workspace.Projects, Project{Name: "web", Template: "registry/app", Path: "apps/web"})
	manifest.Workspace.Deployment = &Deployment{
		Applications: []DeploymentApplication{{
			Project:  "web",
			Deploy:   "deploy",
			Health:   "health",
			Rollback: "rollback",
		}},
	}
	if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
		t.Fatal(err)
	}
	pulumi, err := os.ReadFile("testdata/deployment/pulumi.sh")
	if err != nil {
		t.Fatal(err)
	}

	mise, err := os.ReadFile("testdata/deployment/mise.sh")
	if err != nil {
		t.Fatal(err)
	}

	for name, script := range map[string][]byte{"pulumi": pulumi, "mise": mise} {
		if err := os.WriteFile(filepath.Join(root, "bin", name), script, 0700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(root, "events")
	t.Setenv("TEST_DEPLOY_LOG", log)
	t.Setenv("TEST_FAILURE_PHASE", "")
	t.Setenv("TEST_ROLLBACK_FAILURE", "")
	t.Setenv("CI", "")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITLAB_CI", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	return root, log, DeployOptions{InfraOptions: InfraOptions{Environment: "dev"}, Release: "A"}
}
