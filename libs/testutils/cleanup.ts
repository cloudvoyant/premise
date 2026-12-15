import { readFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import type { ArtifactManifest } from "./premise-harness.js";
import { deleteGcsBucketRecursive, destroyPulumiStack } from "../tsutils/gcsx.js";
import {
  deleteGithubBranch,
  deleteGithubReleaseAndTag,
  deleteGithubSecret,
  deleteGithubVariable,
} from "../tsutils/ghx.js";

async function main() {
  const target = process.argv[2];
  if (!target) {
    console.error("Usage: bun common/cleanup.ts <path/to/artifacts.json>");
    process.exit(1);
  }
  const manifestPath = resolve(target);
  const manifest = JSON.parse(await readFile(manifestPath, "utf8")) as ArtifactManifest;
  const { remote, workspaceDir } = manifest;

  if (remote.githubRepo && remote.tag) {
    console.log(`Deleting GitHub release/tag ${remote.tag} in ${remote.githubRepo}...`);
    await deleteGithubReleaseAndTag(remote.githubRepo, remote.tag);
  }
  if (remote.githubRepo && remote.branch) {
    console.log(`Deleting GitHub branch ${remote.branch} in ${remote.githubRepo}...`);
    await deleteGithubBranch(remote.githubRepo, remote.branch);
  }
  if (remote.githubRepo) {
    for (const secret of remote.githubSecrets ?? []) {
      console.log(`Deleting GitHub secret ${secret} in ${remote.githubRepo}...`);
      await deleteGithubSecret(remote.githubRepo, secret);
    }
    for (const variable of remote.githubVars ?? []) {
      console.log(`Deleting GitHub variable ${variable} in ${remote.githubRepo}...`);
      await deleteGithubVariable(remote.githubRepo, variable);
    }
  }
  for (const stack of remote.pulumiStacks ?? []) {
    console.log(`Destroying Pulumi stack ${stack.stack} (${stack.backendUrl})...`);
    await destroyPulumiStack({
      infraDir: join(workspaceDir, "infra"),
      stack: stack.stack,
      backendUrl: stack.backendUrl,
      env: process.env,
    });
  }
  for (const bucket of remote.gcsBuckets ?? []) {
    console.log(`Deleting GCS bucket ${bucket}...`);
    await deleteGcsBucketRecursive(bucket, workspaceDir);
  }
  console.log(`Cleanup complete for ${manifest.testName}.`);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
