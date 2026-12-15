/**
 * @module-tag e2e
 * @module-tag cli
 * @module-tag secrets
 */
import { chmod, readFile, stat, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { beforeAll, beforeEach, describe, expect, it } from "vitest";
import { copyScaffold, usePremiseHarness, useSuiteHarness } from "../../libs/testutils/fixtures.js";
import { isLiveOrRecordMode } from "../../libs/testutils/mode.js";
import { TESTDATA_ROOT, type PremiseHarness } from "../../libs/testutils/premise-harness.js";
import { pathExists } from "../../libs/tsutils/fs.js";
import { resolveLiveGcpConfig } from "../../libs/tsutils/gcsx.js";
import {
  assertPrivateFixtureRepo,
  deleteGithubSecret,
  deleteGithubVariable,
  fixtureGithubRepo,
  listGithubSecrets,
  listGithubVariables,
} from "../../libs/tsutils/ghx.js";

// Fixtures -------------------------------------------------------------------

const CLEAN_CI_ENV: Record<string, string | undefined> = {
  CI: "",
  GITHUB_ACTIONS: "",
  GITLAB_CI: "",
};

interface SecretProviderMatrixRow {
  name: "local-json" | "gcp-secret-manager";
  liveOnly: boolean;
  tags: string[];
  environments: readonly ("dev" | "stage" | "prod" | "preview")[];
}

const SECRET_PROVIDERS: readonly SecretProviderMatrixRow[] = [
  {
    name: "local-json",
    liveOnly: false,
    tags: ["replay"],
    environments: ["dev", "stage", "prod", "preview"],
  },
  {
    name: "gcp-secret-manager",
    liveOnly: true,
    tags: ["gcp", "live"],
    environments: ["dev"],
  },
];

// Tests ----------------------------------------------------------------------

describe("premise secrets", { tags: ["e2e", "cli", "secrets", "fnox"] }, () => {
  const harness = usePremiseHarness({ env: CLEAN_CI_ENV });

  for (const provider of SECRET_PROVIDERS) {
    describe(`Given a premise project (${provider.name})`, { tags: provider.tags }, () => {
      beforeEach(async () => {
        if (provider.liveOnly && !isLiveOrRecordMode()) return;
        await setupSecretsWorkspace(harness(), provider.name);
      });

      it.skipIf(provider.liveOnly && !isLiveOrRecordMode())(
        "It creates 0600 git-ignored .env.local based on fnox config",
        { tags: provider.liveOnly ? [] : ["smoke"] },
        async () => {
          // Arrange
          const h = harness();
          const destination = join(h.workspace, "apps/web/.env.local");

          // Act & Assert for every supported environment
          for (const env of provider.environments) {
            const args = ["secrets", "pull", "--project", "web", "--env", env];
            if (env === "preview") args.push("--branch", "feature/secrets");
            await h.pm(args);

            const expectedValue =
              provider.name === "gcp-secret-manager"
                ? "premise-e2e-gcp-secret-value"
                : `${env}-example`;
            expect(await readFile(destination, "utf8")).toContain(`APP_MESSAGE="${expectedValue}"`);
            expect((await stat(destination)).mode & 0o777).toBe(0o600);
            await h.git(["check-ignore", "--quiet", "--", destination]);
          }

          if (provider.name === "gcp-secret-manager") {
            h.updateRemoteManifest({ gcpProject: resolveLiveGcpConfig().project });
          }
          await h.writeManifest();
        },
      );

      it.skipIf(provider.liveOnly && !isLiveOrRecordMode())(
        "It redacts secret values from output and passes vars to pm run",
        async () => {
          // Arrange
          const h = harness();
          const env = provider.name === "gcp-secret-manager" ? "dev" : "stage";
          const expectedValue =
            provider.name === "gcp-secret-manager"
              ? "premise-e2e-gcp-secret-value"
              : "stage-example";

          // Act
          const pull = await h.pm(["secrets", "pull", "--project", "web", "--env", env]);
          const taskOutput = await h.pm(["run", "web:show-message"]);

          // Assert
          expect(pull.combined).not.toContain(expectedValue);
          expect(taskOutput.stdout.trim()).toBe(expectedValue);
          await h.writeManifest();
        },
      );

      it.skipIf(provider.liveOnly && !isLiveOrRecordMode())(
        "It errors out and preserves the prior .env.local when called for an invalid env",
        async () => {
          // Arrange
          const h = harness();
          const destination = join(h.workspace, "apps/web/.env.local");
          await h.pm(["secrets", "pull", "--project", "web", "--env", "dev"]);
          const before = await readFile(destination, "utf8");

          const configPath = join(h.workspace, "apps/web/fnox.toml");
          const brokenConfig = (await readFile(configPath, "utf8")).replace(
            "[profiles.stage.secrets]",
            "[profiles.unavailable.secrets]",
          );
          await writeFile(configPath, brokenConfig, { mode: 0o600 });
          await chmod(configPath, 0o600);

          // Act
          const failure = await h.pmFail(["secrets", "pull", "--project", "web", "--env", "stage"]);

          // Assert
          expect(failure.code).not.toBe(0);
          expect(await readFile(destination, "utf8")).toBe(before);
          await h.writeManifest();
        },
      );
    });
  }

  describe(
    "Given a workspace exporting secrets and dry-running CI push",
    { tags: ["replay"] },
    () => {
      describe("When pulling with --format shell, dotenv, and json", () => {
        const suite = useSuiteHarness("secrets_pull_formats", import.meta.filename, {
          env: CLEAN_CI_ENV,
        });
        let shellOut = "";
        let dotenvOut = "";
        let jsonOut = "";
        let envFileExists = true;

        beforeAll(async () => {
          const h = suite();
          await setupSecretsWorkspace(h, "local-json");
          await h.writeFile(
            "fnox.toml",
            `[providers.plain]
type = "plain"

[profiles.dev.secrets]
API_KEY = { provider = "plain", value = "dev-api-key" }
BUNDLE = { provider = "plain", value = "NEON_API_KEY=neon-dev\\nVERCEL_TOKEN=vercel-dev" }
`,
            0o600,
          );
          shellOut = (await h.pm(["secrets", "pull", "--env", "dev", "--format", "shell"])).stdout;
          dotenvOut = (await h.pm(["secrets", "pull", "--env", "dev", "--format", "dotenv"]))
            .stdout;
          jsonOut = (await h.pm(["secrets", "pull", "--env", "dev", "--format", "json"])).stdout;
          envFileExists = await pathExists(join(h.workspace, "apps/web/.env.local"));
          await h.writeManifest();
        });

        it("It should format expanded values to stdout for shell, dotenv, and json", () => {
          expect(shellOut).toContain("export API_KEY='dev-api-key'\n");
          expect(shellOut).toContain("export NEON_API_KEY='neon-dev'\n");
          expect(dotenvOut).toContain('VERCEL_TOKEN="vercel-dev"');
          const parsed = JSON.parse(jsonOut) as Record<string, string>;
          expect(parsed.API_KEY).toBe("dev-api-key");
          expect(parsed.NEON_API_KEY).toBe("neon-dev");
        });

        it("It should write no .env.local file on disk", () => {
          expect(envFileExists).toBe(false);
        });
      });

      describe("When pushing bundled CI secrets with --dry-run", () => {
        const suite = useSuiteHarness("secrets_push_dry_run", import.meta.filename, {
          env: CLEAN_CI_ENV,
        });
        let dryRunOut = "";
        let cliLogText = "";

        beforeAll(async () => {
          const h = suite();
          await setupSecretsWorkspace(h, "local-json");
          const secretFile = join(h.outputDir, "ci-secrets.env");
          await writeFile(
            secretFile,
            "VERCEL_TOKEN=super-secret-vercel\nNEON_API_KEY=super-secret-neon\n",
            {
              mode: 0o600,
            },
          );
          dryRunOut = (
            await h.pm([
              "secrets",
              "push",
              "--repo",
              "cloudvoyant/premise-e2e",
              "--secret-file",
              secretFile,
              "--var",
              "GCP_PROJECT=cloudvoyant-premise",
              "--bundle",
              "--dry-run",
            ])
          ).stdout;
          await h.writeManifest();
          cliLogText = await readFile(join(h.outputDir, "cli.log"), "utf8");
        });

        it("It should print a redacted sync plan", () => {
          expect(dryRunOut).toContain("secret PREMISE_CI_SECRETS=[REDACTED]");
          expect(dryRunOut).toContain("var GCP_PROJECT=cloudvoyant-premise");
        });

        it("It should leak zero secret values in cli.log", () => {
          expect(cliLogText).not.toContain("super-secret-vercel");
          expect(cliLogText).not.toContain("super-secret-neon");
        });
      });
    },
  );

  describe.skipIf(!isLiveOrRecordMode())(
    "Given a live GitHub fixture repository (cloudvoyant/premise-e2e)",
    { tags: ["github", "live"] },
    () => {
      describe("When pushing bundled secrets and variables to GitHub Actions", () => {
        const suite = useSuiteHarness("secrets_push_live_github", import.meta.filename, {
          env: CLEAN_CI_ENV,
          enabled: isLiveOrRecordMode(),
        });
        let bundleName = "PREMISE_CI_SECRETS";
        let secretName = "";
        let varName = "";
        let secretsAfterPush: string[] = [];
        let varsAfterPush: Record<string, string> = {};
        let secretsAfterCleanup: string[] = [];
        let varsAfterCleanup: Record<string, string> = {};
        let cliLogText = "";

        beforeAll(async () => {
          const h = suite();
          const repo = fixtureGithubRepo();
          await assertPrivateFixtureRepo(repo);

          const token = h.runId.replace(/[^a-zA-Z0-9]/g, "").toUpperCase();
          bundleName = "PREMISE_CI_SECRETS";
          secretName = `PREMISE_E2E_SECRET_${token}`;
          varName = `PREMISE_E2E_VAR_${token}`;
          const secretValue = `live-secret-${h.runId}`;
          const secretFile = join(h.outputDir, "live-ci-secrets.env");
          await writeFile(secretFile, `${secretName}=${secretValue}\n`, { mode: 0o600 });

          h.updateRemoteManifest({
            githubRepo: repo,
            githubSecrets: [bundleName, secretName],
            githubVars: [varName],
          });
          h.registerRemoteCleanup(async () => {
            await deleteGithubSecret(repo, bundleName);
            await deleteGithubSecret(repo, secretName);
            await deleteGithubVariable(repo, varName);
          });

          await h.pm([
            "secrets",
            "push",
            "--repo",
            repo,
            "--secret-file",
            secretFile,
            "--var",
            `${varName}=live-var-${h.runId}`,
          ]);
          await h.pm(["secrets", "push", "--repo", repo, "--secret-file", secretFile, "--bundle"]);

          secretsAfterPush = await listGithubSecrets(repo);
          varsAfterPush = await listGithubVariables(repo);

          await deleteGithubSecret(repo, bundleName);
          await deleteGithubSecret(repo, secretName);
          await deleteGithubVariable(repo, varName);

          secretsAfterCleanup = await listGithubSecrets(repo);
          varsAfterCleanup = await listGithubVariables(repo);

          await h.writeManifest();
          cliLogText = await readFile(join(h.outputDir, "cli.log"), "utf8");
        });

        it("It should sync the bundled secret and variable to GitHub Actions", () => {
          expect(secretsAfterPush).toContain(bundleName);
          expect(secretsAfterPush).toContain(secretName);
          expect(varsAfterPush[varName]).toContain("live-var-");
        });

        it("It should leak zero secret values in cli.log", () => {
          expect(cliLogText).not.toContain("live-secret-");
        });

        it("It should remove the ephemeral secret and variable during cleanup", () => {
          expect(secretsAfterCleanup).not.toContain(bundleName);
          expect(secretsAfterCleanup).not.toContain(secretName);
          expect(varsAfterCleanup[varName]).toBeUndefined();
        });
      });
    },
  );
});

// Private helpers ------------------------------------------------------------

async function setupSecretsWorkspace(
  h: PremiseHarness,
  provider: "local-json" | "gcp-secret-manager",
): Promise<void> {
  await copyScaffold(join(TESTDATA_ROOT, "pulumi/client"), h.workspace);
  await copyScaffold(join(TESTDATA_ROOT, "secrets"), join(h.workspace, "apps/web"));
  if (provider === "gcp-secret-manager") {
    const { project } = resolveLiveGcpConfig();
    await h.writeFile(
      "apps/web/fnox.toml",
      `[providers.gcp]
type = "gcp-sm"
project = "${project}"

[profiles.dev.secrets]
APP_CONFIG = { provider = "gcp", value = "premise-e2e-test-secret", as_file = true }

[profiles.stage.secrets]
APP_CONFIG = { provider = "gcp", value = "premise-e2e-test-secret", as_file = true }
`,
      0o600,
    );
  }
  await h.git(["init", "--quiet"]);
}
