/**
 * @module-tag e2e
 * @module-tag cli
 * @module-tag release
 */
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { chmod, mkdir, readdir, readFile, realpath, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { beforeAll, beforeEach, describe, expect, it } from "vitest";
import { HttpCassetteProxy } from "../../libs/testutils/cassette-proxy.js";
import {
  copyScaffold,
  setupPrivateCargoWorkspace,
  usePremiseHarness,
  useSuiteHarness,
} from "../../libs/testutils/fixtures.js";
import { isReplayMode } from "../../libs/testutils/mode.js";
import {
  RECORDINGS_ROOT,
  REPO_ROOT,
  TESTDATA_ROOT,
  type PremiseHarness,
} from "../../libs/testutils/premise-harness.js";
import { installSourceReleaseShims } from "../../libs/testutils/shims.js";
import { hostCIPlatform, pathExists } from "../../libs/tsutils/fs.js";
import { assertPrivateFixtureRepo, fixtureGithubRepo } from "../../libs/tsutils/ghx.js";

// Fixtures -------------------------------------------------------------------

const SOURCE_ONLY_FIXTURE = join(TESTDATA_ROOT, "workspaces/source-only");

// Tests ----------------------------------------------------------------------

describe("premise release", { tags: ["e2e", "cli", "release"] }, () => {
  const harness = usePremiseHarness();

  describe("Given a source-only project", { tags: ["github", "replay"] }, () => {
    let remote: string;
    let shimEnv: Record<string, string>;
    let captureFile: string;

    beforeEach(async () => {
      const h = harness();
      await copyScaffold(SOURCE_ONLY_FIXTURE, h.workspace);
      await h.initGit("feat: add Lua plugin");
      remote = join(h.outputDir, "origin.git");
      await h.git(["init", "--bare", "-q", remote], { cwd: h.outputDir });
      await h.git(["remote", "add", "origin", remote]);
      await h.git(["push", "-q", "origin", "HEAD"]);

      const shimBin = await installSourceReleaseShims(h);
      captureFile = join(h.outputDir, "release-capture.log");
      shimEnv = {
        PATH: `${shimBin}:${process.env.PATH ?? ""}`,
        GITHUB_TOKEN: "test-token",
        GH_TOKEN: "test-alias",
        NODE_AUTH_TOKEN: "registry-secret",
        CRATES_TOKEN: "registry-secret",
        RELEASE_CAPTURE: captureFile,
        EXPECTED_RELEASE_ROOT: await realpath(h.workspace),
      };
    });

    it(
      "It plans a stable release on --dry-run and skips artifact builds without creating tags",
      { tags: ["smoke"] },
      async () => {
        // Arrange
        const h = harness();

        // Act
        const plan = await h.pm(["release", "--dry-run"], { env: shimEnv });
        const build = await h.pm(["release", "--build"], {
          env: { ...shimEnv, GITHUB_TOKEN: "", GH_TOKEN: "" },
        });

        // Assert
        expect(plan.stdout).toContain("version=0.1.0\nshould_publish=true");
        expect(build.combined).toContain("skip: workspace has no downloadable release artifacts");
        expect((await h.git(["tag"], { cwd: remote })).stdout.trim()).toBe("");
        await h.writeManifest();
      },
    );

    it("It pushes the stable tag, recovers cleanly on retry after GoReleaser failure, and skips language packages", async () => {
      // Arrange
      const h = harness();

      // Act: first publish fails after pushing tag
      const failed = await h.pmFail(
        ["release", "publish", "--channel", "stable", "--expected-version", "v0.1.0"],
        { env: { ...shimEnv, FAIL_PUBLICATION: "true" } },
      );
      const head = (await h.git(["rev-parse", "HEAD"])).stdout.trim();
      const remoteTag = (
        await h.git(["rev-parse", "refs/tags/v0.1.0"], { cwd: remote })
      ).stdout.trim();

      // Act: retry succeeds idempotently and skips package hooks
      await h.pm(["release", "publish", "--channel", "stable", "--expected-version", "v0.1.0"], {
        env: shimEnv,
      });
      const packages = await h.pm(
        ["release", "packages", "--channel", "stable", "--expected-version", "v0.1.0"],
        { env: shimEnv },
      );
      await h.pm(["release"], { env: shimEnv });

      // Assert
      expect(failed.code).not.toBe(0);
      expect(failed.combined).toContain("run GoReleaser");
      expect(remoteTag).toBe(head);
      expect((await h.git(["tag", "-l", "v0"], { cwd: remote })).stdout.trim()).toBe("");
      expect(packages.combined).toContain(
        "skip: workspace package managers do not publish language packages",
      );
      expect((await readFile(captureFile, "utf8")).split("publish\n").length - 1).toBe(3);
      await h.writeManifest();
    });

    it("It publishes RC releases on [publish-rc] commits and rejects tags pointing away from HEAD", async () => {
      // Arrange
      const h = harness();
      await h.pm(["release", "publish", "--channel", "stable", "--expected-version", "v0.1.0"], {
        env: shimEnv,
      });
      await h.git(["commit", "--allow-empty", "-qm", "fix: next release [publish-rc]"]);
      const rc = (
        await h.pm(["version", "rc", "--identifier", "42"], { env: shimEnv })
      ).stdout.trim();

      // Act: publish RC twice idempotently, then commit and re-attempt same RC tag
      await h.pm(["release", "publish", "--channel", "rc", "--expected-version", rc], {
        env: shimEnv,
      });
      await h.pm(["release", "publish", "--channel", "rc", "--expected-version", rc], {
        env: shimEnv,
      });
      const rcTag = (await h.git(["rev-parse", `refs/tags/${rc}`], { cwd: remote })).stdout.trim();
      const rcHead = (await h.git(["rev-parse", "HEAD"])).stdout.trim();

      await h.git(["commit", "--allow-empty", "-qm", "fix: another change"]);
      const conflict = await h.pmFail(
        ["release", "publish", "--channel", "rc", "--expected-version", rc],
        { env: shimEnv },
      );

      // Assert
      expect(rc).toBe("v0.1.0-rc.42");
      expect(rcTag).toBe(rcHead);
      expect(conflict.code).not.toBe(0);
      expect(conflict.combined).toContain("exists away from HEAD");
      await h.writeManifest();
    });

    it("It executes the root GitHub Action release steps for stable and RC channels", async () => {
      // Arrange
      const h = harness();
      const scripts = await loadActionScripts();
      const ghOutput = join(h.outputDir, "github-output.txt");
      await writeFile(ghOutput, "", "utf8");

      // Act: stable plan + publish via action.yml scripts
      await runActionStep(h, scripts["Plan stable release"], "plan", "stable", "", shimEnv, {
        GITHUB_OUTPUT: ghOutput,
      });
      await runActionStep(h, scripts["Plan runner schedule"], "plan", "stable", "", shimEnv, {
        GITHUB_OUTPUT: ghOutput,
      });
      await runActionStep(
        h,
        scripts["Run Premise operation"],
        "release",
        "stable",
        "v0.1.0",
        shimEnv,
      );
      const pkgOut = await runActionStep(
        h,
        scripts["Run Premise operation"],
        "packages",
        "stable",
        "v0.1.0",
        shimEnv,
      );

      // Assert stable outputs
      const stableOutput = await readFile(ghOutput, "utf8");
      expect(stableOutput).toContain("should_publish=true");
      expect(stableOutput).toContain("native=false");
      expect(pkgOut.combined).toContain(
        "skip: workspace package managers do not publish language packages",
      );

      // Act: RC plan (unmarked vs marked)
      await h.git(["commit", "--allow-empty", "-qm", "fix: rc via action [publish-rc]"]);
      const rc = (
        await h.pm(["version", "rc", "--identifier", "42"], { env: shimEnv })
      ).stdout.trim();
      await writeFile(ghOutput, "", "utf8");
      await runActionStep(h, scripts["Plan release candidate"], "plan", "rc", rc, shimEnv, {
        GITHUB_OUTPUT: ghOutput,
        MARKED_PUSH: "false",
        GITHUB_RUN_NUMBER: "42",
      });
      expect(await readFile(ghOutput, "utf8")).toContain("should_publish_rc=false");

      await writeFile(ghOutput, "", "utf8");
      await runActionStep(h, scripts["Plan release candidate"], "plan", "rc", rc, shimEnv, {
        GITHUB_OUTPUT: ghOutput,
        MARKED_PUSH: "true",
        GITHUB_RUN_NUMBER: "42",
      });
      expect(await readFile(ghOutput, "utf8")).toContain("should_publish_rc=true");
      await h.writeManifest();
    });

    it.skipIf(!process.env.PREMISE_TEST_GORELEASER)(
      "It passes pinned GoReleaser 2.18.1 check and snapshot without checksums or tags",
      async () => {
        // Arrange
        const h = harness();
        const goreleaserBin = process.env.PREMISE_TEST_GORELEASER!;
        expect(
          (await h.run(goreleaserBin, ["--version"], { expectSuccess: true })).combined,
        ).toContain("2.18.1");
        const configPath = join(h.outputDir, "goreleaser.yml");
        const rendered = await h.pm(["release", "config"]);
        await writeFile(configPath, rendered.stdout, { mode: 0o600 });

        // Act
        await h.run(goreleaserBin, ["check", "-f", configPath], { expectSuccess: true });
        await h.run(goreleaserBin, ["release", "--snapshot", "--clean", "-f", configPath], {
          expectSuccess: true,
          env: { GITHUB_TOKEN: "", GH_TOKEN: "" },
        });

        // Assert
        const distEntries = (await pathExists(join(h.workspace, "dist")))
          ? await readdir(join(h.workspace, "dist"))
          : [];
        expect(distEntries.filter((f) => f.includes("checksums"))).toEqual([]);
        expect((await h.git(["tag"])).stdout.trim()).toBe("");
        await h.writeManifest();
      },
    );
  });

  describe(
    "Given a new repository with floating major tags [maintainer]",
    { tags: ["github", "replay"] },
    () => {
      it("when you publish v0.1.0, then @v0 points to v0.1.0", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          commitMessage: "feat: first release",
        });

        // Act
        await h.pm(["release", "publish", "--channel", "stable", "--expected-version", "v0.1.0"], {
          env: shimEnv,
        });

        // Assert
        const head = (await h.git(["rev-parse", "HEAD"])).stdout.trim();
        expect(
          (await h.git(["rev-parse", "refs/tags/v0.1.0"], { cwd: remote })).stdout.trim(),
        ).toBe(head);
        expect((await h.git(["rev-parse", "refs/tags/v0"], { cwd: remote })).stdout.trim()).toBe(
          head,
        );
        await h.writeManifest();
      });

      it("when publication fails, then @v0 is not created", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          commitMessage: "feat: first release",
        });

        // Act
        const failed = await h.pmFail(
          ["release", "publish", "--channel", "stable", "--expected-version", "v0.1.0"],
          { env: { ...shimEnv, FAIL_PUBLICATION: "true" } },
        );

        // Assert
        expect(failed.code).not.toBe(0);
        expect((await h.git(["tag", "-l", "v0"], { cwd: remote })).stdout.trim()).toBe("");
        await h.writeManifest();
      });
    },
  );

  describe(
    "Given a v0.1.0 repository with floating major tags [maintainer]",
    { tags: ["github", "replay"] },
    () => {
      it("when you publish a patch (v0.1.1), then @v0 moves to v0.1.1", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          initialTag: "v0.1.0",
          initialFloatingTag: "v0",
          commitMessage: "fix: patch fix",
        });

        // Act
        await h.pm(["release", "publish", "--channel", "stable", "--expected-version", "v0.1.1"], {
          env: shimEnv,
        });

        // Assert
        const head = (await h.git(["rev-parse", "HEAD"])).stdout.trim();
        expect((await h.git(["rev-parse", "refs/tags/v0"], { cwd: remote })).stdout.trim()).toBe(
          head,
        );
        await h.writeManifest();
      });

      it("when you publish a minor (v0.2.0), then @v0 moves to v0.2.0", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          initialTag: "v0.1.0",
          initialFloatingTag: "v0",
          commitMessage: "feat: minor feature",
        });

        // Act
        await h.pm(["release", "publish", "--channel", "stable", "--expected-version", "v0.2.0"], {
          env: shimEnv,
        });

        // Assert
        const head = (await h.git(["rev-parse", "HEAD"])).stdout.trim();
        expect((await h.git(["rev-parse", "refs/tags/v0"], { cwd: remote })).stdout.trim()).toBe(
          head,
        );
        await h.writeManifest();
      });

      it("when you publish a major (v1.0.0), then @v1 points to v1.0.0 and @v0 stays on v0.1.0", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv, initialHash } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          initialTag: "v0.1.0",
          initialFloatingTag: "v0",
          commitMessage: "feat!: breaking v1 release",
        });

        // Act
        await h.pm(["release", "publish", "--channel", "stable", "--expected-version", "v1.0.0"], {
          env: shimEnv,
        });

        // Assert
        const head = (await h.git(["rev-parse", "HEAD"])).stdout.trim();
        expect((await h.git(["rev-parse", "refs/tags/v1"], { cwd: remote })).stdout.trim()).toBe(
          head,
        );
        expect((await h.git(["rev-parse", "refs/tags/v0"], { cwd: remote })).stdout.trim()).toBe(
          initialHash,
        );
        await h.writeManifest();
      });

      it("when you publish an RC, then @v0 stays on v0.1.0", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv, initialHash } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          initialTag: "v0.1.0",
          initialFloatingTag: "v0",
          commitMessage: "feat: candidate [publish-rc]",
        });

        // Act
        await h.pm(["release", "publish", "--channel", "rc", "--expected-version", "v0.2.0-rc.1"], {
          env: shimEnv,
        });

        // Assert
        expect((await h.git(["rev-parse", "refs/tags/v0"], { cwd: remote })).stdout.trim()).toBe(
          initialHash,
        );
        await h.writeManifest();
      });

      it("when publication fails, then @v0 stays on v0.1.0", async () => {
        // Arrange
        const h = harness();
        const { remote, shimEnv, initialHash } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    floating_major_tags: true\n",
          initialTag: "v0.1.0",
          initialFloatingTag: "v0",
          commitMessage: "feat: failing minor",
        });

        // Act
        const failed = await h.pmFail(
          ["release", "publish", "--channel", "stable", "--expected-version", "v0.2.0"],
          { env: { ...shimEnv, FAIL_PUBLICATION: "true" } },
        );

        // Assert
        expect(failed.code).not.toBe(0);
        expect((await h.git(["rev-parse", "refs/tags/v0"], { cwd: remote })).stdout.trim()).toBe(
          initialHash,
        );
        await h.writeManifest();
      });
    },
  );

  describe(
    "Given a v0.1.0 repository with keep_v0 [maintainer]",
    { tags: ["github", "replay"] },
    () => {
      it("when you commit a breaking change, then next release stays on v0", async () => {
        // Arrange
        const h = harness();
        const { shimEnv } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    keep_v0: true\n",
          initialTag: "v0.1.0",
          commitMessage: "feat!: breaking pre-1.0 change",
        });

        // Act
        const plan = await h.pm(["release", "--dry-run"], { env: shimEnv });

        // Assert
        expect(plan.stdout).toContain("version=0.2.0\nshould_publish=true");
        await h.writeManifest();
      });

      it("when you bump major manually, then Premise refuses with keep_v0 guidance", async () => {
        // Arrange
        const h = harness();
        const { shimEnv } = await setupReleaseWorkspace(h, {
          releaseBlock: "  release:\n    keep_v0: true\n",
          initialTag: "v0.1.0",
          commitMessage: "feat: next change",
        });

        // Act
        const failed = await h.pmFail(["version", "bump", "major"], { env: shimEnv });

        // Assert
        expect(failed.code).not.toBe(0);
        expect(failed.combined).toContain("workspace.release.keep_v0");
        await h.writeManifest();
      });
    },
  );

  describe(
    "Given a private GitHub fixture repository (cloudvoyant/premise-e2e)",
    { tags: ["github", "replay", "live"] },
    () => {
      it("It enforces private visibility before writing via the HTTP cassette proxy", async () => {
        // Arrange
        const h = harness();
        const cassettePath = join(RECORDINGS_ROOT, "cli/release-github-fixture-visibility.json");
        const repo = fixtureGithubRepo();
        if (isReplayMode() && !(await pathExists(cassettePath))) {
          throw new Error(
            `Missing replay cassette ${cassettePath}. Run "mise run e2e:record -- release.spec.ts" locally to record it.`,
          );
        }

        const ghToken = isReplayMode()
          ? ""
          : (await h.run("gh", ["auth", "token"], { expectSuccess: true })).stdout.trim();
        const proxy = new HttpCassetteProxy({
          mode: h.mode,
          provider: "github",
          cassettePath,
          journeyKey: "github-fixture-visibility",
          upstreamBaseUrl: "https://api.github.com",
          upstreamHeaders: isReplayMode()
            ? {}
            : {
                Authorization: `Bearer ${ghToken}`,
                "User-Agent": "premise-e2e",
                Accept: "application/vnd.github+json",
              },
          forbiddenSecrets: ghToken ? [ghToken] : [],
          runId: h.runId,
          repository: repo,
        });
        await proxy.start();

        try {
          // Act
          const res = await fetch(`${proxy.url}/repos/${repo}`);
          const body = (await res.json()) as { full_name: string; private: boolean };

          // Assert
          expect(res.status).toBe(200);
          expect(body.full_name).toBe(repo);
          expect(body.private).toBe(true);

          if (!isReplayMode()) {
            await assertPrivateFixtureRepo(repo);
            h.updateRemoteManifest({ githubRepo: repo });
          }
          await h.writeManifest();
        } finally {
          await proxy.stop();
        }
      });
    },
  );

  describe("Given a project with publishable packages", () => {
    describe("When all packages are local-only", { tags: ["cargo", "replay"] }, () => {
      const suite = useSuiteHarness("release_local_only_cargo", import.meta.filename);
      let preflightStdout = "";
      let generatedWorkflow = "";

      beforeAll(async () => {
        const h = suite();
        await copyScaffold(join(TESTDATA_ROOT, "workspaces/cargo"), h.workspace);
        for (const crate of ["libs/public-lib", "libs/private-lib", "apps/cli"]) {
          const manifestPath = `${crate}/Cargo.toml`;
          const content = await h.readFile(manifestPath);
          const updated = content.includes("publish =")
            ? content.replace(/publish\s*=\s*.+$/m, "publish = false")
            : `${content.trimEnd()}\npublish = false\n`;
          await h.writeFile(manifestPath, updated);
        }
        await h.initGit("chore: local-only cargo workspace", "v1.0.0");

        preflightStdout = (
          await h.pm(["release", "preflight", "--channel", "stable"], {
            env: { CRATES_TOKEN: "", NODE_AUTH_TOKEN: "", GITHUB_TOKEN: "", GH_TOKEN: "" },
          })
        ).stdout;
        generatedWorkflow = await readFile(
          join(REPO_ROOT, "apps/premise/assets/github-workflows/on-merge.yml"),
          "utf8",
        );
        await h.writeManifest();
      });

      it("It should pass preflight without registry tokens", () => {
        expect(preflightStdout).toContain("preflight: ok (stable");
      });

      it("It should omit unconditional CRATES_TOKEN checks and build-mode premise installs in generated on-merge workflows", () => {
        expect(generatedWorkflow).not.toContain("CRATES_TOKEN is unavailable before release");
        expect(generatedWorkflow).toContain("NODE_AUTH_TOKEN: ${{ secrets.NPM_TOKEN }}");
        expect(generatedWorkflow).not.toContain("install-premise: build");
      });
    });

    describe(
      "When a publishable package depends on a local-only sibling",
      { tags: ["bun", "cargo", "replay"] },
      () => {
        const suite = useSuiteHarness("release_local_only_dep", import.meta.filename);
        let exitCode: number | null = 0;
        let combined = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/bun"), h.workspace);
          const pubPkg = JSON.parse(await h.readFile("libs/public-lib/package.json"));
          pubPkg.dependencies = { "@premise-e2e/local-lib": "workspace:*" };
          await h.writeFile("libs/public-lib/package.json", JSON.stringify(pubPkg, null, 2));
          await h.initGit("chore: bun local-only dep violation", "v1.0.0");

          const failed = await h.pmFail(["release", "preflight", "--channel", "stable"], {
            env: { NODE_AUTH_TOKEN: "dummy-token" },
          });
          exitCode = failed.code;
          combined = failed.combined;
          await h.writeManifest();
        });

        it("It should fail preflight before tagging", () => {
          expect(exitCode).not.toBe(0);
        });

        it("It should report the local-only workspace dependency", () => {
          expect(combined).toContain("local-only workspace package @premise-e2e/local-lib");
        });
      },
    );

    describe(
      "When building GitHub Release archives for a Go workspace",
      { tags: ["github", "go", "cargo", "replay"] },
      () => {
        const suite = useSuiteHarness("release_go_github_archives", import.meta.filename);
        let plan = "";
        let stagedText = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/go"), h.workspace);
          await h.initGit("feat: release go workspace", "v1.0.0");

          plan = (await h.pm(["ci", "plan", "--flow", "on-merge", "--ci-output"])).stdout;
          const stagedDir = join(h.outputDir, "staged-go");
          await mkdir(stagedDir, { recursive: true });
          await h.pm([
            "ci",
            "flow",
            "on-merge",
            "--release",
            "none",
            "--project",
            "cli",
            "--platform",
            hostCIPlatform(),
            "--channel",
            "stable",
            "--version",
            "v1.1.0",
            "--output-dir",
            stagedDir,
          ]);
          stagedText = await readFile(join(stagedDir, "cli.txt"), "utf8");
          await h.writeManifest();
        });

        it("It should plan both GitHub Release and registry package outputs", () => {
          expect(plan).toContain("has_github_release=true\n");
          expect(plan).toContain("has_publishable_packages=true\n");
        });

        it("It should stage the stable CLI binary artifact", () => {
          expect(stagedText).toContain("go-cli:stable:1.1.0");
        });
      },
    );

    describe(
      "When publishing private-only Cargo crates without a GitHub Release",
      { tags: ["gcp", "cargo", "bun", "replay"] },
      () => {
        const suite = useSuiteHarness("release_private_cargo_only", import.meta.filename);
        let plan = "";
        let missingTokenCode: number | null = 0;
        let missingTokenOutput = "";
        let publishedStdout = "";

        beforeAll(async () => {
          const h = suite();
          await setupPrivateCargoWorkspace(h);
          await h.initGit("feat: private cargo crates", "v1.0.0");
          await h.git(["commit", "--allow-empty", "-m", "feat: bump to 1.1.0"]);
          await h.git(["tag", "v1.1.0"]);

          plan = (await h.pm(["ci", "plan", "--flow", "on-merge", "--ci-output"])).stdout;
          const missingToken = await h.pmFail(
            ["release", "preflight", "--channel", "stable", "--expected-version", "v1.1.0"],
            { env: { CRATES_TOKEN: "", CARGO_REGISTRIES_PREMISE_PRIVATE_TOKEN: "" } },
          );
          missingTokenCode = missingToken.code;
          missingTokenOutput = missingToken.combined;
          publishedStdout = (
            await h.pm(
              ["release", "packages", "--channel", "stable", "--expected-version", "v1.1.0"],
              { env: { CARGO_REGISTRIES_PREMISE_PRIVATE_TOKEN: "test-private-token" } },
            )
          ).stdout;
          await h.writeManifest();
        });

        it("It should skip GitHub Release creation while enabling registry publication", () => {
          expect(plan).toContain("has_github_release=false\n");
          expect(plan).toContain("has_publishable_packages=true\n");
        });

        it("It should require the alternate registry token during preflight", () => {
          expect(missingTokenCode).not.toBe(0);
          expect(missingTokenOutput).toContain("CARGO_REGISTRIES_PREMISE_PRIVATE_TOKEN");
        });

        it("It should publish crates in topological dependency order to the private registry", () => {
          const privIdx = publishedStdout.indexOf("publish: private-lib 1.1.0");
          const depIdx = publishedStdout.indexOf("publish: public-lib 1.1.0");
          expect(privIdx).toBeGreaterThanOrEqual(0);
          expect(depIdx).toBeGreaterThan(privIdx);
          expect(publishedStdout).toContain("cargo:publish:private-lib:1.1.0:premise-private");
        });
      },
    );

    describe(
      "When publishing both GitHub Releases and Artifact Registry packages for a Go workspace",
      { tags: ["github", "gcp", "go", "replay"] },
      () => {
        const suite = useSuiteHarness("release_go_dual_publication", import.meta.filename);
        let plan = "";
        let preflightStdout = "";
        let publishedStdout = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/go"), h.workspace);
          await h.initGit("chore: initial go workspace", "v1.0.0");
          await h.git(["commit", "--allow-empty", "-m", "feat: add dual publication"]);
          await h.git(["tag", "v1.1.0"]);

          plan = (await h.pm(["ci", "plan", "--flow", "on-merge", "--ci-output"])).stdout;
          preflightStdout = (
            await h.pm([
              "release",
              "preflight",
              "--channel",
              "stable",
              "--expected-version",
              "v1.1.0",
            ])
          ).stdout;
          publishedStdout = (
            await h.pm([
              "release",
              "packages",
              "--channel",
              "stable",
              "--expected-version",
              "v1.1.0",
            ])
          ).stdout;
          await h.writeManifest();
        });

        it("It should plan both GitHub Release and registry outputs", () => {
          expect(plan).toContain("has_github_release=true\n");
          expect(plan).toContain("has_publishable_packages=true\n");
        });

        it("It should pass release preflight for the tagged version", () => {
          expect(preflightStdout).toContain("preflight: ok (stable v1.1.0)");
        });

        it("It should publish both public and private Artifact Registry Go packages", () => {
          expect(publishedStdout).toContain("go:publish:public-lib:1.1.0");
          expect(publishedStdout).toContain(
            "go:publish:private-lib:1.1.0:https://us-central1-go.pkg.dev/cloudvoyant-premise/premise-e2e-go",
          );
        });
      },
    );

    describe(
      "When a schema 0.3 Cargo workspace omits package_managers with [[bin]] and native release_platforms",
      { tags: ["cargo", "replay"] },
      () => {
        const suite = useSuiteHarness("release_cargo_bin_and_autodiscovery", import.meta.filename);
        let planOutput = "";
        let goreleaserConfig = "";

        beforeAll(async () => {
          const h = suite();
          await copyScaffold(join(TESTDATA_ROOT, "workspaces/cargo-bin-release"), h.workspace);
          await h.initGit("feat: add cargo apps and lib", "v1.0.0");

          planOutput = (await h.pm(["ci", "plan", "--flow", "on-merge", "--ci-output"])).stdout;

          const shimBin = join(h.outputDir, "release-shim-bin");
          const capturedConfig = join(h.outputDir, "captured-goreleaser.yaml");
          await mkdir(shimBin, { recursive: true });
          const miseShim = join(shimBin, "mise");
          await writeFile(
            miseShim,
            `#!/usr/bin/env bash
set -euo pipefail
case "$*" in
  *"-- env -0") /usr/bin/env -0 ;;
  *) exit 0 ;;
esac
`,
          );
          await chmod(miseShim, 0o755);
          const goreleaserShim = join(shimBin, "goreleaser");
          await writeFile(
            goreleaserShim,
            `#!/usr/bin/env bash
set -euo pipefail
cfg=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --config=*) cfg="\${1#--config=}"; shift ;;
    --config|-f) cfg="$2"; shift 2 ;;
    *) shift ;;
  esac
done
if [[ -n "$cfg" && -f "$cfg" ]]; then
  cp "$cfg" "${capturedConfig}"
fi
exit 0
`,
          );
          await chmod(goreleaserShim, 0o755);
          const cargoShim = join(shimBin, "cargo");
          await writeFile(cargoShim, "#!/usr/bin/env bash\nexit 0\n");
          await chmod(cargoShim, 0o755);

          await h.pm(["release", "--build"], {
            env: { PATH: `${shimBin}:${process.env.PATH ?? ""}` },
          });
          goreleaserConfig = await readFile(capturedConfig, "utf8");
          await h.writeManifest();
        });

        it("It should auto-discover Cargo publication targets without workspace.package_managers", () => {
          expect(planOutput).toContain("has_publishable_packages=true\n");
          expect(planOutput).toContain("has_github_release=true\n");
        });

        it("It should emit the [[bin]] binary name and skip apps with native release_platforms", () => {
          expect(goreleaserConfig).toContain("id: agent-cli");
          expect(goreleaserConfig).toContain("binary: agent");
          expect(goreleaserConfig).toContain("-p=agent-cli");
          expect(goreleaserConfig).not.toContain("native-cli");
        });
      },
    );
  });

  describe("Given the Premise installer script and composite action", { tags: ["replay"] }, () => {
    describe("When resolving the latest release with PREMISE_GITHUB_TOKEN", () => {
      const suite = useSuiteHarness("release_install_script_auth", import.meta.filename);
      let capturedAuthHeader = "";
      let capturedApiVersion = "";
      let installedOutput = "";
      let actionScripts: Record<string, string> = {};

      beforeAll(async () => {
        const h = suite();
        const stageDir = join(h.outputDir, "installer-stage");
        const installDir = join(h.outputDir, "installed-bin");
        await mkdir(stageDir, { recursive: true });
        await writeFile(join(stageDir, "premise"), "#!/usr/bin/env bash\necho installed-ok\n");
        await chmod(join(stageDir, "premise"), 0o755);

        const arch = process.arch === "arm64" ? "aarch64" : "x86_64";
        const osName = process.platform === "darwin" ? "macos" : "linux";
        const assetName = `premise-v0.99.0-${arch}-${osName}.tar.gz`;
        const archivePath = join(stageDir, assetName);
        await h.run("tar", ["-czf", archivePath, "-C", stageDir, "premise"], {
          expectSuccess: true,
        });
        const archiveBytes = await readFile(archivePath);

        const server = createServer((req, res) => {
          if (req.url === "/releases/latest") {
            capturedAuthHeader = String(req.headers.authorization ?? "");
            capturedApiVersion = String(req.headers["x-github-api-version"] ?? "");
            res.writeHead(200, { "content-type": "application/json" });
            res.end(JSON.stringify({ tag_name: "v0.99.0" }));
            return;
          }
          if (req.url === `/download/v0.99.0/${assetName}`) {
            res.writeHead(200, { "content-type": "application/gzip" });
            res.end(archiveBytes);
            return;
          }
          res.writeHead(404);
          res.end();
        });
        await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", () => resolve()));
        const port = (server.address() as AddressInfo).port;

        try {
          await h.run("bash", [join(REPO_ROOT, "install.sh")], {
            expectSuccess: true,
            env: {
              VERSION: "",
              GITHUB_TOKEN: "",
              GH_TOKEN: "",
              PREMISE_GITHUB_TOKEN: "test-scoped-token",
              PREMISE_RELEASE_API_URL: `http://127.0.0.1:${port}/releases/latest`,
              PREMISE_DOWNLOAD_BASE_URL: `http://127.0.0.1:${port}/download`,
              INSTALL_DIR: installDir,
            },
          });
          installedOutput = (
            await h.run(join(installDir, "pm"), [], { expectSuccess: true })
          ).stdout.trim();
        } finally {
          await new Promise<void>((resolve) => server.close(() => resolve()));
        }

        actionScripts = await loadActionScripts();
        await h.writeManifest();
      });

      it("It should authenticate /releases/latest with Bearer PREMISE_GITHUB_TOKEN and install pm", () => {
        expect(capturedAuthHeader).toBe("Bearer test-scoped-token");
        expect(capturedApiVersion).toBe("2022-11-28");
        expect(installedOutput).toBe("installed-ok");
      });

      it("It should prepare unzip on Windows and fall back to building pm.exe in pre-built mode", () => {
        expect(actionScripts["Ensure unzip on Windows"]).toContain("choco install unzip");
        expect(actionScripts["Install premise"]).toContain("MISE_NO_CONFIG=1 MISE_AUTO_INSTALL=1");
        expect(actionScripts["Install premise"]).toContain('PREMISE_GITHUB_TOKEN="$INSTALL_TOKEN"');
      });
    });
  });
});

// Private helpers ------------------------------------------------------------

async function setupReleaseWorkspace(
  h: PremiseHarness,
  options: {
    releaseBlock: string;
    initialTag?: string;
    initialFloatingTag?: string;
    commitMessage: string;
  },
) {
  await copyScaffold(SOURCE_ONLY_FIXTURE, h.workspace);
  const manifest = await h.readFile("premise.yaml");
  await h.writeFile("premise.yaml", `${manifest.trimEnd()}\n${options.releaseBlock}`);

  const remote = join(h.outputDir, "origin.git");
  await h.git(["init", "--bare", "-q", remote], { cwd: h.outputDir });

  let initialHash = "";
  if (options.initialTag) {
    await h.initGit("feat: initial release", options.initialTag);
    initialHash = (await h.git(["rev-parse", "HEAD"])).stdout.trim();
    if (options.initialFloatingTag) {
      await h.git(["tag", options.initialFloatingTag]);
    }
    await h.git(["remote", "add", "origin", remote]);
    await h.git(["push", "-q", "origin", "HEAD", "--tags"]);
    await h.writeFile("libs/lua-plugin/lua/init.lua", `-- ${options.commitMessage}\nreturn {}\n`);
    await h.git(["add", "libs/lua-plugin/lua/init.lua"]);
    await h.git(["commit", "-qm", options.commitMessage]);
    await h.git(["push", "-q", "origin", "HEAD"]);
  } else {
    await h.initGit(options.commitMessage);
    await h.git(["remote", "add", "origin", remote]);
    await h.git(["push", "-q", "origin", "HEAD"]);
  }

  const shimBin = await installSourceReleaseShims(h);
  const captureFile = join(h.outputDir, "release-capture.log");
  const shimEnv: Record<string, string> = {
    PATH: `${shimBin}:${process.env.PATH ?? ""}`,
    GITHUB_TOKEN: "test-token",
    GH_TOKEN: "test-alias",
    NODE_AUTH_TOKEN: "registry-secret",
    CRATES_TOKEN: "registry-secret",
    RELEASE_CAPTURE: captureFile,
    EXPECTED_RELEASE_ROOT: await realpath(h.workspace),
  };
  return { remote, shimEnv, initialHash };
}

async function runActionStep(
  h: PremiseHarness,
  script: string,
  operation: string,
  channel: string,
  version: string,
  baseEnv: Record<string, string>,
  extraEnv: Record<string, string> = {},
) {
  return h.run("bash", ["-c", script], {
    expectSuccess: true,
    env: {
      ...baseEnv,
      COMMAND: operation,
      FLOW: channel === "rc" ? "on-commit" : "on-merge",
      RELEASE_MODE: "auto",
      CHANNEL: channel,
      VERSION: version,
      DEPLOY_ENVIRONMENT: "",
      PREVIEW_BRANCH: "",
      PROJECT: "",
      PLATFORM: "",
      OUTPUT_DIR: "",
      FILES_DIR: "",
      ROOT_ONLY: "",
      SKIP_ROOT: "",
      ...extraEnv,
    },
  });
}

async function loadActionScripts(): Promise<Record<string, string>> {
  const raw = await readFile(join(REPO_ROOT, "action.yml"), "utf8");
  const lines = raw.split("\n");
  const scripts: Record<string, string> = {};
  let currentName = "";
  let collectingRun = false;
  let runIndent = 0;
  let runLines: string[] = [];

  const flush = () => {
    if (collectingRun && currentName) {
      scripts[currentName] = `${runLines.join("\n")}\n`;
    }
    collectingRun = false;
    runLines = [];
  };

  for (const line of lines) {
    if (collectingRun) {
      if (line.trim() === "") {
        runLines.push("");
        continue;
      }
      const indent = line.length - line.trimStart().length;
      if (indent >= runIndent) {
        runLines.push(line.slice(runIndent));
        continue;
      }
      flush();
    }
    const nameMatch = line.match(/^\s+-\s+name:\s*(.+)$/);
    if (nameMatch) {
      currentName = nameMatch[1].trim().replace(/^["']|["']$/g, "");
      continue;
    }
    const runMatch = line.match(/^(\s+)run:\s*\|$/);
    if (runMatch && currentName) {
      collectingRun = true;
      runIndent = runMatch[1].length + 2;
      runLines = [];
    }
  }
  flush();
  return scripts;
}
