/**
 * @module-tag e2e
 * @module-tag cli
 * @module-tag infra
 */
import { chmod, mkdir, readFile, stat, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { beforeAll, beforeEach, describe, expect, it } from "vitest";
import {
  configureLiveInfraWorkspace,
  copyScaffold,
  usePremiseHarness,
  useSuiteHarness,
  type LiveInfraContext,
} from "../../libs/testutils/fixtures.js";
import { isLiveOrRecordMode, isReplayMode } from "../../libs/testutils/mode.js";
import { TESTDATA_ROOT, type PremiseHarness } from "../../libs/testutils/premise-harness.js";
import { installGcloudOidcReplayShim } from "../../libs/testutils/shims.js";
import {
  assertGcsBucketDeleted,
  assertSavedPulumiState,
  deleteGcsBucketRecursive,
  describeGcsBucket,
  destroyPulumiStack,
  readGcsBucketLabel,
  resolveLiveGcpConfig,
  type GcsBucketMetadata,
} from "../../libs/tsutils/gcsx.js";
import { execProcess } from "../../libs/tsutils/process.js";

// Fixtures -------------------------------------------------------------------

const PULUMI_SETUP_LANGUAGES = [
  { lang: "typescript", runtime: "nodejs" },
  { lang: "go", runtime: "go" },
  { lang: "python", runtime: "python" },
  { lang: "yaml", runtime: "yaml" },
] as const;

// Tests ----------------------------------------------------------------------

describe("premise infra", { tags: ["e2e", "cli", "infra", "pulumi"] }, () => {
  const harness = usePremiseHarness();

  describe(
    "Given pm is running in CI and env vars are missing",
    { tags: ["gcp", "replay"] },
    () => {
      describe("When authenticating providers", () => {
        it("It fails fast with an actionable GCP WIF error", async () => {
          // Arrange
          const h = harness();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/minimal-03"), h.workspace);
          const envFile = join(h.outputDir, "missing-ci.env");
          await writeFile(envFile, "", "utf8");

          // Act
          const result = await h.pmFail(["infra", "auth", "--ci", "--env-file", envFile], {
            env: {
              GOOGLE_APPLICATION_CREDENTIALS: "",
              CI_OIDC_TOKEN_FILE: "",
              GCP_WORKLOAD_IDENTITY_PROVIDER: "",
              GCP_SERVICE_ACCOUNT: "",
              PM_CI_VARS: "",
              PREMISE_CI_SECRETS: "",
            },
          });

          // Assert
          expect(result.code).not.toBe(0);
          expect(result.combined).toContain("GCP_WORKLOAD_IDENTITY_PROVIDER");
          await h.writeManifest();
        });
      });
    },
  );

  describe(
    "Given pm is running in CI and env vars are present",
    { tags: ["gcp", "replay"] },
    () => {
      describe("When authenticating providers", () => {
        beforeEach(async () => {
          await harness().pm(["init"]);
        });

        it(
          "It writes GCP WIF OIDC credential paths to env-file without leaking raw tokens",
          { tags: ["smoke"] },
          async () => {
            // Arrange
            const h = harness();
            const manifest = await h.readFile("premise.yaml");
            await h.writeFile(
              "premise.yaml",
              `${manifest.trimEnd()}\n    infra:\n        providers:\n            - gcp\n`,
            );

            const tokenFile = join(h.outputDir, "oidc-token");
            const envFile = join(h.outputDir, "ci.env");
            const rawOidcToken = "eyJhbGciOiJSUzI1NiJ9.super-secret-oidc-payload.sig";
            await writeFile(tokenFile, rawOidcToken, { mode: 0o600 });
            await writeFile(envFile, "", "utf8");

            const env: Record<string, string | undefined> = {
              GOOGLE_APPLICATION_CREDENTIALS: "",
              CI_OIDC_TOKEN_FILE: tokenFile,
              GCP_WORKLOAD_IDENTITY_PROVIDER:
                "projects/547304404433/locations/global/workloadIdentityPools/github/providers/premise",
              GCP_SERVICE_ACCOUNT: "premise-ci@cloudvoyant-premise.iam.gserviceaccount.com",
            };

            if (isReplayMode()) {
              const shimBin = await installGcloudOidcReplayShim(h);
              env.PATH = `${shimBin}:${process.env.PATH ?? ""}`;
            }

            // Act
            const result = await h.pm(["infra", "auth", "--ci", "--env-file", envFile], { env });

            // Assert
            const envContent = await readFile(envFile, "utf8");
            expect(envContent).toContain("GOOGLE_APPLICATION_CREDENTIALS=");
            expect(envContent).toContain("CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE=");
            expect(envContent).not.toContain(rawOidcToken);
            expect(result.combined).not.toContain(rawOidcToken);
            const match = envContent.match(/^GOOGLE_APPLICATION_CREDENTIALS=(.+)$/m);
            expect(match).toBeTruthy();
            expect((await stat(match![1].trim())).mode & 0o777).toBe(0o600);
            await h.writeManifest();
          },
        );

        it(
          "It runs native auth first and root ci:auth afterward for Azure or unsupported providers",
          { tags: ["azure"] },
          async () => {
            // Arrange
            const h = harness();
            const manifest = await h.readFile("premise.yaml");
            await h.writeFile(
              "premise.yaml",
              `${manifest.trimEnd()}\n    infra:\n        providers:\n            - gcp\n            - azure\n`,
            );

            const credFile = join(h.outputDir, "gcp-adc.json");
            await writeFile(credFile, '{"type":"authorized_user"}\n', { mode: 0o600 });
            const authOrderLog = join(h.outputDir, "auth-order.log");
            const miseContent = await h.readFile("mise.toml");
            await h.writeFile(
              "mise.toml",
              `${miseContent}\n[tasks."ci:auth"]\nrun = 'printf "azure-ci-auth:%s\\n" "$GOOGLE_APPLICATION_CREDENTIALS" >> "${authOrderLog}"'\n`,
            );
            const envFile = join(h.outputDir, "azure-ci.env");
            await writeFile(envFile, "", "utf8");

            // Act
            await h.pm(["infra", "auth", "--ci", "--env-file", envFile], {
              env: { GOOGLE_APPLICATION_CREDENTIALS: credFile },
            });

            // Assert
            expect((await readFile(authOrderLog, "utf8")).trim()).toBe(`azure-ci-auth:${credFile}`);
            expect(await readFile(envFile, "utf8")).toContain(
              `GOOGLE_APPLICATION_CREDENTIALS=${credFile}`,
            );
            await h.writeManifest();
          },
        );

        it(
          "It infers gcp WIF auth from a direct gs:// backend when infra.providers is omitted",
          { tags: ["smoke"] },
          async () => {
            // Arrange
            const h = harness();
            await copyScaffold(join(TESTDATA_ROOT, "workspaces/minimal-03"), h.workspace);
            const tokenFile = join(h.outputDir, "oidc-token");
            const envFile = join(h.outputDir, "inferred-ci.env");
            await writeFile(tokenFile, "eyJhbGciOiJSUzI1NiJ9.inferred-gcp-oidc.sig", {
              mode: 0o600,
            });
            await writeFile(envFile, "", "utf8");

            const env: Record<string, string | undefined> = {
              GOOGLE_APPLICATION_CREDENTIALS: "",
              CI_OIDC_TOKEN_FILE: tokenFile,
              GCP_WORKLOAD_IDENTITY_PROVIDER:
                "projects/547304404433/locations/global/workloadIdentityPools/github/providers/premise",
              GCP_SERVICE_ACCOUNT: "premise-ci@cloudvoyant-premise.iam.gserviceaccount.com",
            };
            if (isReplayMode()) {
              const shimBin = await installGcloudOidcReplayShim(h);
              env.PATH = `${shimBin}:${process.env.PATH ?? ""}`;
            }

            // Act
            await h.pm(["infra", "auth", "--ci", "--env-file", envFile], { env });

            // Assert
            const envContent = await readFile(envFile, "utf8");
            expect(envContent).toContain("GOOGLE_APPLICATION_CREDENTIALS=");
            expect(envContent).toContain("CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE=");
            await h.writeManifest();
          },
        );
      });

      describe("When authenticating with PM_CI_VARS, PREMISE_CI_SECRETS, and GitHub OIDC URL", () => {
        const suite = useSuiteHarness("infra_auth_url_oidc_and_secrets", import.meta.filename);
        let authStdout = "";
        let envFileContent = "";
        let credContent = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/minimal-03"), h.workspace);
          const envFile = join(h.outputDir, "ci-url.env");
          await writeFile(envFile, "", "utf8");
          const env: Record<string, string | undefined> = {
            GOOGLE_APPLICATION_CREDENTIALS: "",
            CI_OIDC_TOKEN_FILE: "",
            GCP_WORKLOAD_IDENTITY_PROVIDER: "",
            GCP_SERVICE_ACCOUNT: "",
            ACTIONS_ID_TOKEN_REQUEST_URL: "https://token.actions.githubusercontent.com/id",
            ACTIONS_ID_TOKEN_REQUEST_TOKEN: "gh-oidc-bearer-secret",
            PM_CI_VARS: JSON.stringify({
              GCP_WORKLOAD_IDENTITY_PROVIDER:
                "projects/547304404433/locations/global/workloadIdentityPools/github/providers/premise",
              GCP_SERVICE_ACCOUNT: "premise-ci@cloudvoyant-premise.iam.gserviceaccount.com",
              VERCEL_TEAM_ID: "team_e2e_123",
            }),
            PREMISE_CI_SECRETS: JSON.stringify({
              OPENBASE: "VERCEL_TOKEN=tok-vercel-e2e\nNEON_API_KEY=tok-neon-e2e",
              SESSION_SECRET: "sess-e2e-secret",
            }),
          };
          if (isReplayMode()) {
            const shimBin = await installGcloudOidcReplayShim(h);
            env.PATH = `${shimBin}:${process.env.PATH ?? ""}`;
          }
          const res = await h.pm(
            ["infra", "auth", "--ci", "--env", "preview", "--env-file", envFile],
            { env },
          );
          authStdout = res.stdout;
          envFileContent = await readFile(envFile, "utf8");
          const match = envFileContent.match(/^GOOGLE_APPLICATION_CREDENTIALS=(.+)$/m);
          if (match) {
            credContent = await readFile(match[1].trim(), "utf8");
          }
          await h.writeManifest();
        });

        it("It should write a URL-sourced external_account credential file", () => {
          expect(credContent).toContain("external_account");
          expect(credContent).toContain("https://token.actions.githubusercontent.com/id");
        });

        it("It should write expanded CI vars and secrets into the env file", () => {
          expect(envFileContent).toContain("VERCEL_TEAM_ID=team_e2e_123\n");
          expect(envFileContent).toContain("VERCEL_TOKEN=tok-vercel-e2e\n");
          expect(envFileContent).toContain("NEON_API_KEY=tok-neon-e2e\n");
          expect(envFileContent).toContain("SESSION_SECRET=sess-e2e-secret\n");
        });

        it("It should emit ::add-mask:: for secrets without masking non-secret CI vars", () => {
          expect(authStdout).toContain("::add-mask::tok-vercel-e2e\n");
          expect(authStdout).toContain("::add-mask::tok-neon-e2e\n");
          expect(authStdout).toContain("::add-mask::sess-e2e-secret\n");
          expect(authStdout).not.toContain("::add-mask::team_e2e_123");
        });
      });
    },
  );

  describe("Given no prior infra", () => {
    describe("Given global Premise configuration", { tags: ["replay"] }, () => {
      describe("When running pm config set and pm config show", () => {
        const suite = useSuiteHarness("global_config_set_show", import.meta.filename);
        let configPath = "";
        let configFileText = "";
        let showOutput = "";

        beforeAll(async () => {
          const h = suite();
          configPath = join(h.outputDir, "premise-config.yaml");
          const env = {
            PREMISE_CONFIG: configPath,
            PM_BACKEND_PROVIDER: "",
            PM_BACKEND_GCP_PROJECT: "",
            GCP_PROJECT: "",
            PM_BACKEND_GCP_ACCOUNT: "",
            PM_BACKEND_GCP_LOCATION: "",
            PM_BACKEND_GCP_CI_SERVICE_ACCOUNT: "",
            GCP_SERVICE_ACCOUNT: "",
          };
          await h.pm(["config", "set", "backend.provider", "gcp"], { env });
          await h.pm(["config", "set", "backend.gcp.account", "ops@cloudvoyant.com"], { env });
          await h.pm(["config", "set", "backend.gcp.project", "cloudvoyant-premise"], { env });
          showOutput = (await h.pm(["config", "show"], { env })).stdout;
          configFileText = await readFile(configPath, "utf8");
          await h.writeManifest();
        });

        it("It should write backend provider, account, and project to global configuration", () => {
          expect(configFileText).toContain("provider: gcp");
          expect(configFileText).toContain("account: ops@cloudvoyant.com");
          expect(configFileText).toContain("project: cloudvoyant-premise");
        });

        it("It should print the saved configuration", () => {
          expect(showOutput).toContain("provider: gcp");
          expect(showOutput).toContain("project: cloudvoyant-premise");
        });
      });

      describe.skipIf(!isLiveOrRecordMode())(
        "When provisioning a live convention GCS workspace backend via global config",
        { tags: ["gcp", "live"] },
        () => {
          const suite = useSuiteHarness("live_global_convention_bucket", import.meta.filename, {
            enabled: isLiveOrRecordMode(),
          });
          let conventionBucket = "";
          let existsBeforeBucket = "";
          let bucketMeta: GcsBucketMetadata = {};
          let setupEnvLog = "";
          let repeatApplyCode = -1;
          let deletedVerified = false;

          beforeAll(async () => {
            const h = suite();
            const { project } = resolveLiveGcpConfig();
            const workspaceSlug = `e2e-state-${h.runId.toLowerCase().replace(/[^a-z0-9]/g, "")}`;
            conventionBucket = `gs://${project}-premise-${workspaceSlug}`;
            const configPath = join(h.outputDir, "global-premise.yaml");
            const setupProbePath = join(h.outputDir, "setup-env.log");

            const liveConfigEnv: Record<string, string | undefined> = {
              PREMISE_CONFIG: configPath,
              PULUMI_BACKEND_URL: "",
              PULUMI_CONFIG_PASSPHRASE: "",
              PM_BACKEND_PROVIDER: "",
              PM_BACKEND_GCP_PROJECT: "",
              GCP_PROJECT: "",
              PM_BACKEND_GCP_ACCOUNT: "",
              PM_BACKEND_GCP_LOCATION: "",
              PM_BACKEND_GCP_CI_SERVICE_ACCOUNT: "",
              GCP_SERVICE_ACCOUNT: "",
              PM_BRANCH: "",
            };

            await h.pm(["config", "set", "backend.provider", "gcp"], { env: liveConfigEnv });
            await h.pm(["config", "set", "backend.gcp.project", project], { env: liveConfigEnv });
            await h.pm(["config", "set", "backend.gcp.location", "US"], { env: liveConfigEnv });

            await h.pm(["init"], { env: liveConfigEnv });
            const initialManifest = await h.readFile("premise.yaml");
            await h.writeFile(
              "premise.yaml",
              initialManifest.replace(/^(\s*name:\s*).+$/m, `$1${workspaceSlug}`),
            );
            // Scaffold infra without global config first so we can verify pm infra exists on a missing bucket.
            const noGlobalEnv = {
              ...liveConfigEnv,
              PREMISE_CONFIG: join(h.outputDir, "missing.yaml"),
            };
            await h.pm(["infra", "setup", "--pulumi-lang", "go"], { env: noGlobalEnv });
            await h.writeFile(
              "infra/env/mise.toml",
              `[tasks.setup]\nrun = '''\nprintf "PM_ENV=%s\\nPM_BRANCH=%s\\nPM_STACK=%s\\nPULUMI_BACKEND_URL=%s\\n" "$PM_ENV" "$PM_BRANCH" "$PM_STACK" "$PULUMI_BACKEND_URL" > "${setupProbePath}"\nmise exec -- pulumi install --non-interactive\n'''\n`,
            );
            await h.initGit("chore: init convention backend workspace", "v1.0.0");

            h.updateRemoteManifest({
              gcpProject: project,
              gcsBuckets: [conventionBucket],
            });
            h.registerRemoteCleanup(async () => {
              await deleteGcsBucketRecursive(conventionBucket, h.workspace);
            });

            existsBeforeBucket = (
              await h.pm(["infra", "exists", "--env", "dev"], { env: liveConfigEnv })
            ).stdout.trim();

            await h.pm(["infra", "setup", "--env", "dev"], { env: liveConfigEnv });
            bucketMeta = await describeGcsBucket(conventionBucket, h.workspace);
            setupEnvLog = await readFile(setupProbePath, "utf8");

            await h.pm(["infra", "apply", "--env", "dev", "--yes"], { env: liveConfigEnv });
            const secondApply = await h.pm(["infra", "apply", "--env", "dev", "--yes"], {
              env: liveConfigEnv,
            });
            repeatApplyCode = secondApply.code ?? -1;

            await destroyPulumiStack({
              infraDir: join(h.workspace, "infra/env"),
              stack: "dev",
              backendUrl: conventionBucket,
              env: h.env,
            });
            await deleteGcsBucketRecursive(conventionBucket, h.workspace);
            await assertGcsBucketDeleted(conventionBucket, h.workspace);
            deletedVerified = true;
            await h.writeManifest();
          });

          it("It should report false from pm infra exists before the convention bucket exists", () => {
            expect(existsBeforeBucket).toBe("false");
          });

          it("It should provision and harden the convention GCS bucket derived from workspace.name", () => {
            expect(bucketMeta.versioning_enabled).toBe(true);
            expect(bucketMeta.uniform_bucket_level_access).toBe(true);
            expect(bucketMeta.public_access_prevention).toBe("enforced");
          });

          it("It should forward PM_ENV, PM_BRANCH, PM_STACK, and PULUMI_BACKEND_URL to the infra setup task", () => {
            expect(setupEnvLog).toContain("PM_ENV=dev\n");
            expect(setupEnvLog).toContain("PM_STACK=dev\n");
            expect(setupEnvLog).toContain(`PULUMI_BACKEND_URL=${conventionBucket}\n`);
          });

          it("It should reuse the convention bucket cleanly on repeat apply and delete it in cleanup", () => {
            expect(repeatApplyCode).toBe(0);
            expect(deletedVerified).toBe(true);
          });
        },
      );
    });

    describe.skipIf(!isLiveOrRecordMode())(
      "Given root fnox.toml backed by GCP Secret Manager locally",
      { tags: ["gcp", "live"] },
      () => {
        describe("When running pm infra plan locally", () => {
          const suite = useSuiteHarness("live_local_infra_fnox_redaction", import.meta.filename, {
            enabled: isLiveOrRecordMode(),
          });
          let planCombined = "";
          let cliLogText = "";

          beforeAll(async () => {
            const h = suite();
            const ctx = await setupLiveInfraClient(h);

            h.registerRemoteCleanup(async () => {
              await execProcess(
                "mise",
                ["exec", "--", "pulumi", "stack", "rm", "--stack", "dev", "--yes", "--force"],
                {
                  cwd: join(h.workspace, "infra/env"),
                  env: {
                    ...h.env,
                    PULUMI_BACKEND_URL: ctx.primaryBackend,
                    PULUMI_CONFIG_PASSPHRASE: "",
                  },
                  timeoutMs: 60_000,
                },
              );
            });

            await h.writeFile(
              "fnox.toml",
              `[providers.gcp]
type = "gcp-sm"
project = "${ctx.gcpProject}"

[providers.plain]
type = "plain"

[profiles.dev.secrets]
GCP_LIVE_SECRET = { provider = "gcp", value = "premise-e2e-test-secret" }
LOCAL_BUNDLE = { provider = "plain", value = "PREMISE_LOCAL_SECRET=local-fnox-super-secret\\nPREMISE_LOCAL_TAG=from-live-fnox" }
`,
              0o600,
            );

            // Log an injected diagnostic via Pulumi's logger to prove both live fnox injection and output redaction.
            const mainGo = await h.readFile("infra/env/main.go");
            await h.writeFile(
              "infra/env/main.go",
              mainGo.replace(
                "pulumi.Run(func(ctx *pulumi.Context) error {",
                'pulumi.Run(func(ctx *pulumi.Context) error {\n\t\t_ = ctx.Log.Info(fmt.Sprintf("FNOX_PROBE secret=%s gcp_len=%d gcp_raw=%s tag_len=%d tag=%s", os.Getenv("PREMISE_LOCAL_SECRET"), len(os.Getenv("GCP_LIVE_SECRET")), os.Getenv("GCP_LIVE_SECRET"), len(os.Getenv("PREMISE_LOCAL_TAG")), os.Getenv("PREMISE_LOCAL_TAG")), nil)',
              ),
            );

            await h.pm(["infra", "setup", "--env", "dev"], {
              env: { CI: "", GITHUB_ACTIONS: "", GITLAB_CI: "" },
            });
            const planRes = await h.pm(["infra", "plan", "--env", "dev"], {
              env: { CI: "", GITHUB_ACTIONS: "", GITLAB_CI: "" },
            });
            planCombined = planRes.combined;
            h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
            await h.writeManifest();
            cliLogText = await readFile(join(h.outputDir, "cli.log"), "utf8");
          });

          it("It should inject root fnox GCP Secret Manager and expanded bundle values into local Pulumi", () => {
            expect(planCombined).toContain("tag_len=14");
            expect(planCombined).toMatch(/gcp_len=[1-9]\d*/);
          });

          it("It should redact injected secret values from local pm infra plan output", () => {
            expect(planCombined).toContain("secret=[REDACTED]");
            expect(planCombined).toContain("gcp_raw=[REDACTED]");
            expect(planCombined).toContain("tag=[REDACTED]");
            expect(planCombined).not.toContain("local-fnox-super-secret");
            expect(planCombined).not.toContain("from-live-fnox");
            expect(cliLogText).not.toContain("local-fnox-super-secret");
          });
        });
      },
    );

    describe("When setting up", () => {
      for (const { lang, runtime } of PULUMI_SETUP_LANGUAGES) {
        it(
          `It configures ${runtime} runtime in Pulumi.yaml for ${lang}`,
          { tags: ["replay"] },
          async () => {
            // Arrange
            const h = harness();
            await h.pm(["init"]);

            // Act
            await h.pm(["infra", "setup", "--pulumi-lang", lang]);

            // Assert
            const envPulumiYaml = await h.readFile("infra/env/Pulumi.yaml");
            const sharedPulumiYaml = await h.readFile("infra/shared/Pulumi.yaml");
            expect(envPulumiYaml).toContain("runtime:");
            expect(envPulumiYaml).toContain(runtime);
            expect(sharedPulumiYaml).toContain(runtime);
            await h.writeManifest();
          },
        );
      }

      it.skipIf(!isLiveOrRecordMode())(
        "It prepares empty Go starter state via pm init --infra without provisioning resources",
        { tags: ["gcp", "live"] },
        async () => {
          // Arrange
          const h = harness();
          const registry = join(h.outputDir, "registry");
          await mkdir(registry, { recursive: true });
          await h.pm(["init", "--kind", "template-registry"], { cwd: registry });
          await h.pm(["template", "init", "app"], { cwd: registry });
          await copyScaffold(join(TESTDATA_ROOT, "scaffold/app"), join(registry, "templates/app"));
          await h.pm(["init", "--infra", "--pulumi-lang", "go"]);
          await h.pm(["generate", `${registry}:app`, "--answer", "name=example"]);
          const ctx = await configureLiveInfraManifest(h);
          ctx.touched.add("dev");
          ctx.touched.add("shared");

          // Act
          await h.pm(["infra", "setup", "--env", "dev"]);
          await h.pm(["infra", "plan", "--env", "dev"]);
          await h.pm(["infra", "apply", "--env", "dev", "--yes"]);
          const output = (await h.pm(["infra", "output", "--env", "dev"])).stdout.trim();
          await h.pm(["infra", "setup", "--env", "shared"]);
          await h.pm(["infra", "plan", "--env", "shared"]);
          await h.pm(["infra", "apply", "--env", "shared", "--yes"]);

          // Assert
          expect(await h.readFile("infra/env/Pulumi.yaml")).toContain("runtime: go");
          expect(await h.readFile("infra/shared/Pulumi.yaml")).toContain("runtime: go");
          expect(output).toBe("{}");
          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });

    describe("When planning", { tags: ["gcp", "live"] }, () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It previews bucket creation and leaves resource state unchanged",
        async () => {
          // Arrange
          const h = harness();
          const ctx = await setupLiveInfraClient(h);
          ctx.touched.add("dev");
          await h.pm(["infra", "setup", "--env", "dev"]);

          // Act
          const existsBefore = (await h.pm(["infra", "exists", "--env", "dev"])).stdout.trim();
          const plan = (await h.pm(["infra", "plan", "--env", "dev"])).stdout;
          const existsAfter = (await h.pm(["infra", "exists", "--env", "dev"])).stdout.trim();

          // Assert
          expect(existsBefore).toBe("false");
          expect(plan).toContain("gcp:storage:Bucket");
          expect(existsAfter).toBe("false");
          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });

    describe("When applying", { tags: ["gcp", "live"] }, () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It provisions initial resources across dev, stage, prod, and preview on their configured backends",
        async () => {
          // Arrange
          const h = harness();
          const ctx = await setupLiveInfraClient(h);

          // Act & Assert
          for (const env of ["shared", "dev", "stage", "prod", "preview"] as const) {
            ctx.touched.add(env);
            await h.pm(["infra", "setup", ...envScopeArgs(ctx, env)]);
            await h.pm(["infra", "apply", ...envScopeArgs(ctx, env), "--yes"], {
              env: { PREMISE_TEST_REVISION: "a" },
            });
            const bucket = await queryBucket(h, ctx, env);
            const expectedPrefix =
              env === "preview" ? `storage-${ctx.branch.split("/").at(1)}-` : `storage-${env}-`;
            expect(bucket.startsWith(expectedPrefix)).toBe(true);
            await assertSavedBackend(h, ctx, env);
          }

          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });

    describe("When destroying", { tags: ["gcp", "live"] }, () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It succeeds idempotently when no preview stack has been provisioned",
        async () => {
          // Arrange
          const h = harness();
          const ctx = await setupLiveInfraClient(h);

          // Act & Assert
          await h.pm(["infra", "destroy", ...envScopeArgs(ctx, "preview"), "--yes"]);
          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });
  });

  describe("Given existing infra", { tags: ["gcp", "live"] }, () => {
    let ctx: LiveInfraContext;

    beforeEach(async () => {
      if (!isLiveOrRecordMode()) return;
      ctx = await setupLiveInfraClient(harness());
    });

    describe("When planning", () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It previews in-place label updates without mutating remote state",
        async () => {
          // Arrange
          const h = harness();
          ctx.touched.add("dev");
          await h.pm(["infra", "setup", "--env", "dev"]);
          await h.pm(["infra", "apply", "--env", "dev", "--yes"], {
            env: { PREMISE_TEST_REVISION: "a" },
          });
          const bucket = await queryBucket(h, ctx, "dev");

          // Act
          const plan = (
            await h.pm(["infra", "plan", "--env", "dev"], {
              env: { PREMISE_TEST_REVISION: "b" },
            })
          ).stdout;

          // Assert
          expect(plan).toContain("gcp:storage:Bucket");
          expect(await queryBucket(h, ctx, "dev")).toBe(bucket);
          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });

    describe("When applying", () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It mutates existing resources in-place (rev a -> b) and preserves them on apply failure",
        async () => {
          // Arrange
          const h = harness();
          ctx.touched.add("dev");
          await h.pm(["infra", "setup", "--env", "dev"]);
          await h.pm(["infra", "apply", "--env", "dev", "--yes"], {
            env: { PREMISE_TEST_REVISION: "a" },
          });
          const bucket = await queryBucket(h, ctx, "dev");

          // Act: update in-place to rev b
          await h.pm(["infra", "apply", "--env", "dev", "--yes"], {
            env: { PREMISE_TEST_REVISION: "b" },
          });

          // Assert in-place update
          expect(await queryBucket(h, ctx, "dev")).toBe(bucket);
          expect(await readGcsBucketLabel(bucket, "revision", h.workspace)).toBe("b");

          // Act: failing apply preserves bucket
          const failed = await h.pmFail(["infra", "apply", "--env", "dev", "--yes"], {
            env: { PREMISE_TEST_FAIL_INFRA: "1" },
          });
          expect(failed.code).not.toBe(0);
          expect(failed.combined).toContain("requested infrastructure failure");
          expect(await queryBucket(h, ctx, "dev")).toBe(bucket);
          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });

    describe("When querying", () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It returns exported stack outputs and resource properties from local and fresh checkouts",
        async () => {
          // Arrange
          const h = harness();
          ctx.touched.add("stage");
          await h.pm(["infra", "setup", "--env", "stage"]);
          await h.pm(["infra", "apply", "--env", "stage", "--yes"]);
          const bucket = await queryBucket(h, ctx, "stage");

          // Act
          const byOutput = (
            await h.pm(["infra", "query", "--env", "stage", "--output", "bucketName"])
          ).stdout.trim();
          const byResource = (
            await h.pm([
              "infra",
              "query",
              "--env",
              "stage",
              "--resource",
              "storage-stage",
              "--property",
              "name",
            ])
          ).stdout.trim();
          const fresh = join(h.outputDir, "fresh-checkout");
          await copyScaffold(h.workspace, fresh);
          const fromFresh = (
            await h.pm(["infra", "query", "--env", "stage", "--output", "bucketName"], {
              cwd: fresh,
            })
          ).stdout.trim();

          // Assert
          expect(byOutput).toBe(bucket);
          expect(byResource).toBe(bucket);
          expect(fromFresh).toBe(bucket);
          h.updateRemoteManifest({
            gcpProject: ctx.gcpProject,
            pulumiStacks: [
              { env: "stage", stack: "stage", backendUrl: ctx.primaryBackend, bucket },
            ],
          });
          await h.writeManifest();
        },
      );
    });

    describe("When destroying", () => {
      it.skipIf(!isLiveOrRecordMode())(
        "It deletes the preview bucket and succeeds when repeated idempotently",
        async () => {
          // Arrange
          const h = harness();
          ctx.touched.add("preview");
          await h.pm(["infra", "setup", ...envScopeArgs(ctx, "preview")]);
          await h.pm(["infra", "apply", ...envScopeArgs(ctx, "preview"), "--yes"]);
          const bucket = await queryBucket(h, ctx, "preview");

          // Act
          await h.pm(["infra", "destroy", ...envScopeArgs(ctx, "preview"), "--yes"]);
          await assertGcsBucketDeleted(bucket, h.workspace);
          await h.pm(["infra", "destroy", ...envScopeArgs(ctx, "preview"), "--yes"]);
          const sharedDestroy = await h.pmFail(["infra", "destroy", "--env", "shared", "--yes"]);

          // Assert
          expect(sharedDestroy.code).not.toBe(0);
          expect(sharedDestroy.combined).toContain("interactive confirmation");
          ctx.touched.delete("preview");
          ctx.buckets.delete("preview");
          h.updateRemoteManifest({ gcpProject: ctx.gcpProject });
          await h.writeManifest();
        },
      );
    });
  });

  describe(
    "Given a shared-only infrastructure workspace with a custom stack override",
    { tags: ["replay"] },
    () => {
      describe("When planning shared infrastructure and validating preview stack overrides", () => {
        const suite = useSuiteHarness("infra_shared_stack_override", import.meta.filename);
        let pulumiCalls = "";
        let previewOverrideFailure = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(
            join(TESTDATA_ROOT, "workspaces/shared-only-stack-override"),
            h.workspace,
          );
          const shimBin = join(h.outputDir, "pulumi-shim-bin");
          const captureLog = join(h.outputDir, "pulumi-calls.log");
          await mkdir(shimBin, { recursive: true });
          const pulumiShim = join(shimBin, "pulumi");
          await writeFile(
            pulumiShim,
            `#!/usr/bin/env bash
set -euo pipefail
printf '%s\\n' "$*" >> "${captureLog}"
exit 0
`,
          );
          await chmod(pulumiShim, 0o755);

          const adcFile = join(h.outputDir, "adc.json");
          await writeFile(adcFile, '{"type":"service_account"}\n');
          const replayEnv = {
            PATH: `${shimBin}:${process.env.PATH ?? ""}`,
            GOOGLE_APPLICATION_CREDENTIALS: adcFile,
          };

          await h.pm(["infra", "setup", "--env", "shared"], {
            env: replayEnv,
          });
          await h.pm(["infra", "plan", "--env", "shared"], {
            env: replayEnv,
          });
          pulumiCalls = await readFile(captureLog, "utf8");

          const manifest = await h.readFile("premise.yaml");
          await h.writeFile(
            "premise.yaml",
            `${manifest.trimEnd()}\n      preview:\n        stack: custom-preview\n`,
          );
          const failed = await h.pmFail([
            "infra",
            "plan",
            "--env",
            "preview",
            "--branch",
            "feature/demo",
          ]);
          previewOverrideFailure = failed.combined;
          await h.writeManifest();
        });

        it("It should select and preview the configured platform stack instead of shared", () => {
          expect(pulumiCalls).toContain("login gs://premise-pulumi-backend --non-interactive");
          expect(pulumiCalls).toContain("stack select platform --non-interactive --create");
          expect(pulumiCalls).toContain(
            "config set premise:stack platform --stack platform --non-interactive",
          );
          expect(pulumiCalls).toContain("preview --stack platform --non-interactive");
          expect(pulumiCalls).not.toContain("--stack shared");
        });

        it("It should reject stack overrides on preview environments", () => {
          expect(previewOverrideFailure).toContain(
            "environment preview cannot override stack name",
          );
        });
      });
    },
  );
});

// Private helpers ------------------------------------------------------------

function setupLiveInfraClient(h: PremiseHarness): Promise<LiveInfraContext> {
  return configureLiveInfraWorkspace(h, { copyFixture: true, initGit: true });
}

function configureLiveInfraManifest(h: PremiseHarness): Promise<LiveInfraContext> {
  return configureLiveInfraWorkspace(h, { copyFixture: false, initGit: true });
}

function envScopeArgs(ctx: LiveInfraContext, env: string): string[] {
  return env === "preview" ? ["--env", env, "--branch", ctx.branch] : ["--env", env];
}

async function queryBucket(h: PremiseHarness, ctx: LiveInfraContext, env: string): Promise<string> {
  const res = await h.pm(["infra", "query", ...envScopeArgs(ctx, env), "--output", "bucketName"]);
  const bucket = res.stdout.trim();
  expect(bucket).toBeTruthy();
  ctx.buckets.set(env, bucket);
  return bucket;
}

function assertSavedBackend(
  h: PremiseHarness,
  ctx: LiveInfraContext,
  env: "shared" | "dev" | "stage" | "prod" | "preview",
): Promise<void> {
  return assertSavedPulumiState({
    backendUrl: env === "prod" || env === "preview" ? ctx.alternateBackend : ctx.primaryBackend,
    env,
    branch: ctx.branch,
    cwd: h.workspace,
  });
}
