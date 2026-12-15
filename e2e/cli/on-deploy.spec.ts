/**
 * @module-tag e2e
 * @module-tag cli
 * @module-tag on-deploy
 */
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { beforeAll, describe, expect, it } from "vitest";
import {
  configureLiveInfraWorkspace,
  copyScaffold,
  useSuiteHarness,
  type LiveInfraContext,
} from "../../libs/testutils/fixtures.js";
import { isLiveOrRecordMode } from "../../libs/testutils/mode.js";
import { TESTDATA_ROOT } from "../../libs/testutils/premise-harness.js";
import { installPulumiReplayShim } from "../../libs/testutils/shims.js";
import { hostCIPlatform } from "../../libs/tsutils/fs.js";
import { assertSavedPulumiState, readGcsObject } from "../../libs/tsutils/gcsx.js";

// Tests ----------------------------------------------------------------------

describe("premise on-deploy", { tags: ["e2e", "cli", "ci", "on-deploy"] }, () => {
  describe("Given a project with infra and generic apps and libs", () => {
    describe(
      "When promoting immutable release B across dev, stage, and prod",
      { tags: ["gcp", "pulumi", "live"] },
      () => {
        const suite = useSuiteHarness("on_deploy_promote_live", import.meta.filename, {
          env: { PM_RELEASE: "A" },
          enabled: isLiveOrRecordMode(),
        });
        let ctx: LiveInfraContext;
        let expectedHtml = "";
        const bucketsBefore = new Map<string, string>();
        const eventsByEnv = new Map<string, string>();

        beforeAll(async () => {
          if (!isLiveOrRecordMode()) return;
          const h = suite();
          ctx = await configureLiveInfraWorkspace(h, { copyFixture: true, initGit: true });
          const stagedDir = join(h.outputDir, "staged-release-B");
          await mkdir(stagedDir, { recursive: true });
          await h.pm(
            [
              "ci",
              "flow",
              "on-merge",
              "--release",
              "none",
              "--project",
              "web",
              "--platform",
              hostCIPlatform(),
              "--channel",
              "stable",
              "--version",
              "v1.1.0",
              "--output-dir",
              stagedDir,
            ],
            { env: { PM_RELEASE: "B" } },
          );
          await copyScaffold(stagedDir, join(h.workspace, "apps/web/releases/B"));
          expectedHtml = await readFile(join(stagedDir, "index.html"), "utf8");

          for (const env of ["dev", "stage", "prod"] as const) {
            ctx.touched.add(env);
            await h.pm(["ci", "flow", "on-deploy", "--environment", env], {
              env: { PM_RELEASE: "A" },
            });
            const bucket = (
              await h.pm(["infra", "query", "--env", env, "--output", "bucketName"])
            ).stdout.trim();
            ctx.buckets.set(env, bucket);
            bucketsBefore.set(env, bucket);

            const eventsFile = join(h.outputDir, `events-${env}.log`);
            await h.pm(["ci", "flow", "on-deploy", "--environment", env], {
              env: { PM_RELEASE: "B", PREMISE_TEST_EVENTS: eventsFile },
            });
            eventsByEnv.set(env, await readFile(eventsFile, "utf8"));
          }

          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        });

        it.skipIf(!isLiveOrRecordMode())(
          "It should promote exact staged bytes in-place to dev, stage, and prod",
          async () => {
            const h = suite();
            for (const env of ["dev", "stage", "prod"] as const) {
              const bucket = bucketsBefore.get(env)!;
              expect(await readGcsObject(bucket, "index.html", h.workspace)).toBe(expectedHtml);
              expect(
                (
                  await h.pm(["infra", "query", "--env", env, "--output", "bucketName"])
                ).stdout.trim(),
              ).toBe(bucket);
            }
          },
        );

        it.skipIf(!isLiveOrRecordMode())(
          "It should execute migrate -> deploy -> health in order for each environment",
          () => {
            for (const env of ["dev", "stage", "prod"] as const) {
              expect(eventsByEnv.get(env)).toBe(
                `migrate:${env}:B\ndeploy:${env}:B\nhealth:${env}:B\n`,
              );
            }
          },
        );

        it.skipIf(!isLiveOrRecordMode())(
          "It should save stack state in each environment's configured backend",
          async () => {
            const h = suite();
            for (const env of ["dev", "stage", "prod"] as const) {
              await assertSavedPulumiState({
                backendUrl: env === "prod" ? ctx.alternateBackend : ctx.primaryBackend,
                env,
                cwd: h.workspace,
              });
            }
          },
        );
      },
    );
  });

  describe("Given a project without infra and generic apps and libs", { tags: ["replay"] }, () => {
    describe("When running on-deploy for stage", () => {
      const suite = useSuiteHarness("on_deploy_generic_no_infra", import.meta.filename, {
        env: { PM_RELEASE: "A" },
      });
      let planOutput = "";
      let deployResult: { code: number | null; combined: string };

      beforeAll(async () => {
        const h = suite();
        await copyScaffold(join(TESTDATA_ROOT, "workspaces/generic-no-infra"), h.workspace);
        await h.initGit("chore: initial generic project", "v1.0.0");
        planOutput = (await h.pm(["ci", "plan", "--ci-output"])).stdout;
        deployResult = await h.pmFail(["ci", "flow", "on-deploy", "--environment", "stage"]);
        await h.writeManifest();
      });

      it("It should report has_infra=false in CI plan", () => {
        expect(planOutput).toContain("has_infra=false\n");
      });

      it("It should reject on-deploy because workspace.infra is not configured", () => {
        expect(deployResult.code).not.toBe(0);
        expect(deployResult.combined).toContain("environment CI flows require workspace.infra");
      });
    });
  });

  describe("Given a minimal 0.3 workspace with convention hooks", { tags: ["replay"] }, () => {
    describe("When deploying dev with auto-discovered hooks", () => {
      const suite = useSuiteHarness("on_deploy_minimal_03_convention", import.meta.filename, {
        env: { PM_RELEASE: "A" },
      });
      let okEvents = "";
      let healthFailCode: number | null = 0;
      let healthFailEvents = "";
      let e2eFailCode: number | null = 0;
      let e2eFailEvents = "";
      let customHookEvents = "";

      beforeAll(async () => {
        const h = suite();
        await copyScaffold(join(TESTDATA_ROOT, "workspaces/minimal-03"), h.workspace);
        await h.initGit("chore: initial minimal 0.3 workspace", "v1.0.0");
        const shimBin = await installPulumiReplayShim(h);
        const credFile = join(h.outputDir, "gcp-adc.json");
        await writeFile(credFile, '{"type":"authorized_user"}\n', { mode: 0o600 });
        const baseEnv = {
          PATH: `${shimBin}:${process.env.PATH ?? ""}`,
          GOOGLE_APPLICATION_CREDENTIALS: credFile,
        };

        const okFile = join(h.outputDir, "events-ok.log");
        await h.pm(["ci", "flow", "on-deploy", "--environment", "dev"], {
          env: { ...baseEnv, PREMISE_TEST_EVENTS: okFile },
        });
        okEvents = await readFile(okFile, "utf8");

        const healthFile = join(h.outputDir, "events-health-fail.log");
        const healthFail = await h.pmFail(["deploy", "--env", "dev"], {
          env: { ...baseEnv, PREMISE_TEST_EVENTS: healthFile, PREMISE_TEST_FAIL_TASK: "health" },
        });
        healthFailCode = healthFail.code;
        healthFailEvents = await readFile(healthFile, "utf8");

        const e2eFile = join(h.outputDir, "events-e2e-fail.log");
        const e2eFail = await h.pmFail(["deploy", "--env", "dev"], {
          env: { ...baseEnv, PREMISE_TEST_EVENTS: e2eFile, PREMISE_TEST_FAIL_TASK: "e2e" },
        });
        e2eFailCode = e2eFail.code;
        e2eFailEvents = await readFile(e2eFile, "utf8");

        const customFile = join(h.outputDir, "events-custom-e2e.log");
        await h.pm(["e2e", "web", "local", "--record"], {
          env: { ...baseEnv, PREMISE_TEST_EVENTS: customFile },
        });
        await h.pm(["run", "web:e2e", "dev", "--playback", "--filter", "auth"], {
          env: { ...baseEnv, PREMISE_TEST_EVENTS: customFile },
        });
        customHookEvents = await readFile(customFile, "utf8");
        await h.writeManifest();
      });

      it("It should run infra apply, migrate, deploy, health, and e2e in order on the direct backend", () => {
        expect(okEvents).toContain("pulumi:gs://example-state/minimal-03:up --stack dev --yes");
        const applyIdx = okEvents.indexOf("up --stack dev --yes");
        const migrateIdx = okEvents.indexOf("web:migrate:dev");
        const deployIdx = okEvents.indexOf("web:deploy:dev");
        const healthIdx = okEvents.indexOf("web:health:dev");
        const e2eIdx = okEvents.indexOf("web:e2e:dev");
        expect(applyIdx).toBeGreaterThan(-1);
        expect(migrateIdx).toBeGreaterThan(applyIdx);
        expect(deployIdx).toBeGreaterThan(migrateIdx);
        expect(healthIdx).toBeGreaterThan(deployIdx);
        expect(e2eIdx).toBeGreaterThan(healthIdx);
      });

      it("It should roll back on health failure without running e2e", () => {
        expect(healthFailCode).not.toBe(0);
        expect(healthFailEvents).toContain("web:deploy:dev");
        expect(healthFailEvents).toContain("web:health:dev");
        expect(healthFailEvents).toContain("web:rollback:dev");
        expect(healthFailEvents).not.toContain("web:e2e:dev");
      });

      it("It should stop without rollback when post-health e2e fails", () => {
        expect(e2eFailCode).not.toBe(0);
        expect(e2eFailEvents).toContain("web:health:dev");
        expect(e2eFailEvents).toContain("web:e2e:dev");
        expect(e2eFailEvents).not.toContain("web:rollback:dev");
      });

      it("It should forward environment and flags to a project custom e2e hook via pm e2e and pm run", () => {
        expect(customHookEvents).toContain("web:e2e:local:record");
        expect(customHookEvents).toContain("web:e2e:dev:playback:filter=auth");
      });
    });
  });

  describe(
    "Given a minimal 0.3 workspace where projects rely on e2e/<project> fallback suites",
    { tags: ["replay"] },
    () => {
      describe("When running pm e2e, pm run <project>:e2e, and pm deploy", () => {
        const suite = useSuiteHarness("on_deploy_minimal_03_e2e_fallback", import.meta.filename, {
          env: { PM_RELEASE: "A" },
        });
        let localWebEvents = "";
        let previewWebEvents = "";
        let libCoreEvents = "";
        let deployEvents = "";
        let deployE2EFailCode: number | null = 0;
        let deployE2EFailEvents = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(
            join(TESTDATA_ROOT, "workspaces/minimal-03-e2e-fallback"),
            h.workspace,
          );
          await h.initGit("chore: initial e2e fallback workspace", "v1.0.0");
          const shimBin = await installPulumiReplayShim(h);
          const credFile = join(h.outputDir, "gcp-adc.json");
          await writeFile(credFile, '{"type":"authorized_user"}\n', { mode: 0o600 });
          const baseEnv = {
            PATH: `${shimBin}:${process.env.PATH ?? ""}`,
            GOOGLE_APPLICATION_CREDENTIALS: credFile,
          };

          const localWebFile = join(h.outputDir, "events-local-web.log");
          await h.pm(["e2e", "web", "local", "--record", "--filter", "auth"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: localWebFile },
          });
          localWebEvents = await readFile(localWebFile, "utf8");

          const previewWebFile = join(h.outputDir, "events-preview-web.log");
          await h.pm(["run", "web:e2e", "preview", "--branch", "feature/login", "--playback"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: previewWebFile },
          });
          previewWebEvents = await readFile(previewWebFile, "utf8");

          const libCoreFile = join(h.outputDir, "events-lib-core.log");
          await h.pm(["e2e", "core", "--smoke"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: libCoreFile },
          });
          libCoreEvents = await readFile(libCoreFile, "utf8");

          const deployFile = join(h.outputDir, "events-deploy.log");
          await h.pm(["deploy", "--env", "dev"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: deployFile },
          });
          deployEvents = await readFile(deployFile, "utf8");

          const failFile = join(h.outputDir, "events-deploy-e2e-fail.log");
          const failed = await h.pmFail(["deploy", "--env", "dev"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: failFile, PREMISE_TEST_FAIL_TASK: "e2e" },
          });
          deployE2EFailCode = failed.code;
          deployE2EFailEvents = await readFile(failFile, "utf8");
          await h.writeManifest();
        });

        it("It should run install, build, test, and clean in order with forwarded flags for pm e2e", () => {
          const lines = localWebEvents.trim().split("\n");
          expect(lines[0]).toBe("e2e-web:install:local");
          expect(lines[1]).toBe("e2e-web:build:local");
          expect(lines[2]).toContain(
            "e2e-web:test:env=local:pm_env=local:branch=:stack=:backend=:record=true:playback=false:filter=auth",
          );
          expect(lines[3]).toBe("e2e-web:clean:local");
        });

        it("It should resolve remote preview infra context and flags through pm run <project>:e2e", () => {
          const lines = previewWebEvents.trim().split("\n");
          expect(lines[0]).toBe("e2e-web:install:preview");
          expect(lines[1]).toBe("e2e-web:build:preview");
          expect(lines[2]).toContain(
            "e2e-web:test:env=preview:pm_env=preview:branch=feature/login:",
          );
          expect(lines[2]).toContain("stack=preview-login-");
          expect(lines[2]).toContain(
            "backend=gs://example-state/e2e-fallback:record=false:playback=true:",
          );
          expect(lines[3]).toBe("e2e-web:clean:preview");
        });

        it("It should default env to local and skip optional build and clean tasks for libs", () => {
          expect(libCoreEvents.trim().split("\n")).toEqual([
            "e2e-core:install:local",
            "e2e-core:test:env=local:smoke=true",
          ]);
        });

        it("It should fall back to e2e/<app> after health in pm deploy and stop without rollback on failure", () => {
          const lines = deployEvents.trim().split("\n");
          expect(lines).toEqual([
            "web:deploy:dev",
            "web:health:dev",
            "e2e-web:install:dev",
            "e2e-web:build:dev",
            "e2e-web:test:env=dev:pm_env=dev:branch=:stack=dev:backend=gs://example-state/e2e-fallback:record=false:playback=false:filter=",
            "e2e-web:clean:dev",
          ]);
          expect(deployE2EFailCode).not.toBe(0);
          expect(deployE2EFailEvents).toContain("web:health:dev");
          expect(deployE2EFailEvents).toContain("e2e-web:test:env=dev");
          expect(deployE2EFailEvents).not.toContain("web:rollback:dev");
        });
      });
    },
  );

  describe(
    "Given a minimal 0.3 workspace with root mise.toml hooks and omitted workspace.infra",
    { tags: ["replay"] },
    () => {
      describe("When deploying dev with PULUMI_BACKEND_URL", () => {
        const suite = useSuiteHarness("on_deploy_minimal_03_root_hooks", import.meta.filename, {
          env: { PM_RELEASE: "A" },
        });
        let planOutput = "";
        let events = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/minimal-03-root-hooks"), h.workspace);
          await h.initGit("chore: initial root hooks workspace", "v1.0.0");
          const shimBin = await installPulumiReplayShim(h);
          const credFile = join(h.outputDir, "gcp-adc.json");
          await writeFile(credFile, '{"type":"authorized_user"}\n', { mode: 0o600 });
          const eventsFile = join(h.outputDir, "events-root.log");

          planOutput = (await h.pm(["ci", "plan", "--ci-output"])).stdout;
          await h.pm(["ci", "flow", "on-deploy", "--environment", "dev"], {
            env: {
              PATH: `${shimBin}:${process.env.PATH ?? ""}`,
              PULUMI_BACKEND_URL: "gs://root-hooks-state/app",
              GOOGLE_APPLICATION_CREDENTIALS: credFile,
              PREMISE_TEST_EVENTS: eventsFile,
            },
          });
          events = await readFile(eventsFile, "utf8");
          await h.writeManifest();
        });

        it("It should auto-detect infra/env/Pulumi.yaml and root migrations in CI plan", () => {
          expect(planOutput).toContain("mode=none\n");
          expect(planOutput).toContain("has_infra=true\n");
          expect(planOutput).toContain("has_env_infra=true\n");
          expect(planOutput).toContain("has_migrations=true\n");
        });

        it("It should execute root migrate, deploy, health, and e2e hooks in order", () => {
          expect(events).toContain("pulumi:gs://root-hooks-state/app:up --stack dev --yes");
          expect(events).toContain("root:migrate:dev");
          expect(events).toContain("root:deploy:dev");
          expect(events).toContain("root:health:dev");
          expect(events).toContain("root:e2e:dev");
        });
      });
    },
  );

  describe(
    "Given a legacy 0.2 workspace with named backends and explicit deployment applications",
    { tags: ["replay"] },
    () => {
      describe("When deploying dev and stage", () => {
        const suite = useSuiteHarness("on_deploy_legacy_02", import.meta.filename, {
          env: { PM_RELEASE: "A" },
        });
        let devEvents = "";
        let stageEvents = "";
        let failCode: number | null = 0;
        let failEvents = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/legacy-02"), h.workspace);
          await h.initGit("chore: initial legacy 0.2 workspace", "v1.0.0");
          const shimBin = await installPulumiReplayShim(h);
          const credFile = join(h.outputDir, "gcp-adc.json");
          await writeFile(credFile, '{"type":"authorized_user"}\n', { mode: 0o600 });
          const baseEnv = {
            PATH: `${shimBin}:${process.env.PATH ?? ""}`,
            GOOGLE_APPLICATION_CREDENTIALS: credFile,
          };

          const devFile = join(h.outputDir, "events-dev.log");
          await h.pm(["ci", "flow", "on-deploy", "--environment", "dev"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: devFile },
          });
          devEvents = await readFile(devFile, "utf8");

          const stageFile = join(h.outputDir, "events-stage.log");
          await h.pm(["ci", "flow", "on-deploy", "--environment", "stage"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: stageFile },
          });
          stageEvents = await readFile(stageFile, "utf8");

          const failFile = join(h.outputDir, "events-fail.log");
          const failed = await h.pmFail(["deploy", "--env", "dev"], {
            env: { ...baseEnv, PREMISE_TEST_EVENTS: failFile, PREMISE_TEST_FAIL_TASK: "health" },
          });
          failCode = failed.code;
          failEvents = await readFile(failFile, "utf8");
          await h.writeManifest();
        });

        it("It should resolve legacy named backends and run explicit tasks without implicit e2e", () => {
          expect(devEvents).toContain("pulumi:gs://legacy-state/primary:up --stack dev --yes");
          expect(devEvents).toContain("web:migrate:dev");
          expect(devEvents).toContain("web:deploy:dev");
          expect(devEvents).toContain("web:health:dev");
          expect(devEvents).not.toContain("web:e2e:dev");
          expect(stageEvents).toContain(
            "pulumi:file:///tmp/premise-legacy-local:up --stack stage --yes",
          );
        });

        it("It should trigger explicit client rollback on health failure", () => {
          expect(failCode).not.toBe(0);
          expect(failEvents).toContain("web:rollback:dev");
        });
      });
    },
  );

  describe(
    "Given a submodule-backed app with an uninitialized submodule path",
    { tags: ["replay"] },
    () => {
      describe("When planning migrations and running pm migrate and pm deploy", () => {
        const suite = useSuiteHarness("on_deploy_submodule_app", import.meta.filename, {
          env: { PM_RELEASE: "A" },
        });
        let planOutput = "";
        let lifecycleEvents = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/submodule-app"), h.workspace);
          await h.initGit("chore: initial submodule deploy workspace", "v1.0.0");
          const shimBin = await installPulumiReplayShim(h);
          const credFile = join(h.outputDir, "gcp-adc.json");
          await writeFile(credFile, '{"type":"authorized_user"}\n', { mode: 0o600 });
          const eventsFile = join(h.outputDir, "events.log");
          const baseEnv = {
            PATH: `${shimBin}:${process.env.PATH ?? ""}`,
            GOOGLE_APPLICATION_CREDENTIALS: credFile,
            PREMISE_TEST_EVENTS: eventsFile,
          };
          planOutput = (
            await h.pm(["ci", "plan", "--flow", "on-deploy", "--ci-output"], { env: baseEnv })
          ).stdout;
          await h.pm(["migrate", "--env", "dev", "--group", "web"], { env: baseEnv });
          // Remove uninitialized submodule app before running full deploy lifecycle on web.
          const manifest = await h.readFile("premise.yaml");
          await h.writeFile("premise.yaml", manifest.split("      - project: sub-service")[0]);
          await h.pm(["deploy", "--env", "dev"], { env: baseEnv });
          lifecycleEvents = await readFile(eventsFile, "utf8");
          await h.writeManifest();
        });

        it("It should tolerate uninitialized submodule directories during migration planning", () => {
          expect(planOutput).toContain("has_submodules=true\n");
          expect(planOutput).toContain("has_migrations=true\n");
          expect(planOutput).toContain("sub-service");
        });

        it("It should record migrate, deploy, health, and e2e in events.log", () => {
          const lines = lifecycleEvents
            .trim()
            .split("\n")
            .filter((line) => !line.startsWith("pulumi:"));
          expect(lines).toEqual(["migrate:dev", "deploy:dev", "health:dev", "e2e:dev"]);
        });
      });
    },
  );
});
