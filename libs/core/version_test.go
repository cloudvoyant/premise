package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateRCIdentifier(t *testing.T) {
	for _, identifier := range []string{"1", "5", "0", "10", "rc1", "beta", "build-42", "a1b2c3"} {
		if err := ValidateRCIdentifier(identifier); err != nil {
			t.Errorf("ValidateRCIdentifier(%q) = %v, want nil", identifier, err)
		}
	}
	for _, identifier := range []string{"", "05", "00", "rc.1", "has space", "a_b", "a+b", "é"} {
		if err := ValidateRCIdentifier(identifier); err == nil {
			t.Errorf("ValidateRCIdentifier(%q) = nil, want error", identifier)
		}
	}
}

func TestValidatePackagePublicationVersion(t *testing.T) {
	for _, test := range []struct {
		version string
		task    string
		want    string
		valid   bool
	}{
		{version: "v1.2.3", task: "publish", want: "1.2.3", valid: true},
		{version: "1.2.3-rc.1", task: "publish:rc", want: "1.2.3-rc.1", valid: true},
		{version: "1.2.3-rc.1", task: "publish"},
		{version: "1.2.3", task: "publish:rc"},
		{version: "1.2.3+build", task: "publish"},
		{version: "bad", task: "publish"},
		{version: "1.2.3", task: "deploy"},
	} {
		got, err := ValidatePackagePublicationVersion(test.version, test.task)
		if test.valid && (err != nil || got != test.want) {
			t.Errorf("ValidatePackagePublicationVersion(%q, %q) = %q, %v", test.version, test.task, got, err)
		}
		if !test.valid && err == nil {
			t.Errorf("ValidatePackagePublicationVersion(%q, %q) accepted invalid input", test.version, test.task)
		}
	}
}

func TestParseVersionBump(t *testing.T) {
	for _, value := range []string{"patch", "minor", "major"} {
		bump, err := ParseVersionBump(value)
		if err != nil {
			t.Fatalf("ParseVersionBump(%q): %v", value, err)
		}
		if string(bump) != value {
			t.Fatalf("ParseVersionBump(%q) = %q", value, bump)
		}
	}
	for _, value := range []string{"", "Patch", "hotfix", "patch minor"} {
		if _, err := ParseVersionBump(value); err == nil {
			t.Errorf("ParseVersionBump(%q) = nil, want error", value)
		}
	}
}

func TestRepositoryVersionsUseVirtualBaselineWithoutTags(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repository := t.TempDir()
	runGit := func(arguments ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\\n%s", arguments, err, output)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	tracked := filepath.Join(repository, "README.md")
	if err := os.WriteFile(tracked, []byte("feature\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "feat: first release")
	if err := os.WriteFile(tracked, []byte("feature\ncleanup\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "chore: cleanup")

	if got, err := CurrentVersion(repository); err != nil || got != "v0.0.0" {
		t.Fatalf("CurrentVersion() = %q, %v; want v0.0.0", got, err)
	}
	if got, err := NextVersion(repository); err != nil || got != "v0.1.0" {
		t.Fatalf("NextVersion() = %q, %v; want v0.1.0", got, err)
	}
	if got, err := BumpedVersion(repository, VersionBumpMajor); err != nil || got != "v1.0.0" {
		t.Fatalf("BumpedVersion(major) = %q, %v; want v1.0.0", got, err)
	}
	if got, err := BumpedVersion(repository, VersionBumpPatch); err != nil || got != "v0.0.1" {
		t.Fatalf("BumpedVersion(patch) = %q, %v; want v0.0.1", got, err)
	}
}

func TestTaglessChoreOnlyRepositoryKeepsZeroVersion(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repository := t.TempDir()
	runGit := func(arguments ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\\n%s", arguments, err, output)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	tracked := filepath.Join(repository, "README.md")
	if err := os.WriteFile(tracked, []byte("bootstrap\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "chore: bootstrap")

	if got, err := NextVersion(repository); err != nil || got != "v0.0.0" {
		t.Fatalf("NextVersion() = %q, %v; want v0.0.0", got, err)
	}
	if got, err := ReleaseCandidateVersion(repository, "1"); err != nil || got != "v0.0.0-rc.1" {
		t.Fatalf("ReleaseCandidateVersion() = %q, %v; want v0.0.0-rc.1", got, err)
	}
}

func TestRepositoryVersionsIgnoreUnrelatedTagsWithoutStableBaseline(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repository := t.TempDir()
	runGit := func(arguments ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\\n%s", arguments, err, output)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	tracked := filepath.Join(repository, "README.md")
	if err := os.WriteFile(tracked, []byte("bootstrap\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "chore: bootstrap")
	runGit("tag", "bootstrap")
	if err := os.WriteFile(tracked, []byte("bootstrap\\nfeature\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "feat: add feature")
	if err := os.WriteFile(tracked, []byte("bootstrap\\nfeature\\ncleanup\\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "chore: cleanup")

	if got, err := CurrentVersion(repository); err != nil || got != "v0.0.0" {
		t.Fatalf("CurrentVersion() = %q, %v; want v0.0.0", got, err)
	}
	if got, err := NextVersion(repository); err != nil || got != "v0.1.0" {
		t.Fatalf("NextVersion() = %q, %v; want v0.1.0", got, err)
	}
}

func TestRepositoryVersionsUseSvuSDK(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repository := t.TempDir()
	runGit := func(arguments ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", arguments, err, output)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	tracked := filepath.Join(repository, "README.md")
	if err := os.WriteFile(tracked, []byte("bootstrap\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "chore: bootstrap")
	runGit("tag", "v0.1.0")
	if err := os.WriteFile(tracked, []byte("bootstrap\nfeature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-q", "-m", "feat: add release feature")
	runGit("tag", "pre-squash/feature/test")
	runGit("tag", "v9.9.9-rc.1")
	runGit("tag", "v8.8.8+build")
	runGit("tag", "v01.99.99")

	assertVersion := func(name, want string, calculate func(string) (string, error)) {
		t.Helper()
		got, err := calculate(repository)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}

	assertVersion("CurrentVersion", "v0.1.0", CurrentVersion)
	assertVersion("NextVersion", "v0.2.0", NextVersion)
	assertVersion("ReleaseCandidateVersion", "v0.2.0-rc.42", func(root string) (string, error) {
		return ReleaseCandidateVersion(root, "42")
	})
	assertVersion("BumpedVersion", "v1.0.0", func(root string) (string, error) {
		return BumpedVersion(root, VersionBumpMajor)
	})
}

func TestKeepV0EdgeCases(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	t.Run("when a tagless repository has keep_v0 enabled and a breaking change", func(t *testing.T) {
		repository := t.TempDir()
		manifest := NewManifest("keep-v0-tagless")
		manifest.Workspace.Release = &Release{
			KeepV0: true,
		}
		if err := SaveManifest(filepath.Join(repository, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		runGit := func(arguments ...string) {
			t.Helper()
			command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", arguments, err, output)
			}
		}
		runGit("init", "-q")
		runGit("config", "user.email", "test@example.com")
		runGit("config", "user.name", "test")
		if err := os.WriteFile(filepath.Join(repository, "README.md"), []byte("breaking\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-q", "-m", "feat!: breaking initial API")

		next, nextErr := NextVersion(repository)
		_, majorErr := BumpedVersion(repository, VersionBumpMajor)

		t.Run("it keeps the next version on v0.1.0", func(t *testing.T) {
			if nextErr != nil || next != "v0.1.0" {
				t.Fatalf("NextVersion() = %q, %v; want v0.1.0", next, nextErr)
			}
		})
		t.Run("it blocks manual major bump with guidance", func(t *testing.T) {
			if majorErr == nil || !strings.Contains(majorErr.Error(), "workspace.release.keep_v0") {
				t.Fatalf("BumpedVersion(major) error = %v, want keep_v0 guidance", majorErr)
			}
		})
	})

	t.Run("when a v1.0.0 repository has keep_v0 enabled and a breaking change", func(t *testing.T) {
		repository := t.TempDir()
		manifest := NewManifest("keep-v0-v1")
		manifest.Workspace.Release = &Release{
			KeepV0: true,
		}
		if err := SaveManifest(filepath.Join(repository, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		runGit := func(arguments ...string) {
			t.Helper()
			command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", arguments, err, output)
			}
		}
		runGit("init", "-q")
		runGit("config", "user.email", "test@example.com")
		runGit("config", "user.name", "test")
		tracked := filepath.Join(repository, "README.md")
		if err := os.WriteFile(tracked, []byte("v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-q", "-m", "feat: v1 release")
		runGit("tag", "v1.0.0")
		if err := os.WriteFile(tracked, []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-q", "-m", "feat!: breaking v2 change")

		next, nextErr := NextVersion(repository)
		major, majorErr := BumpedVersion(repository, VersionBumpMajor)

		t.Run("it advances to v2.0.0", func(t *testing.T) {
			if nextErr != nil || next != "v2.0.0" {
				t.Fatalf("NextVersion() = %q, %v; want v2.0.0", next, nextErr)
			}
			if majorErr != nil || major != "v2.0.0" {
				t.Fatalf("BumpedVersion(major) = %q, %v; want v2.0.0", major, majorErr)
			}
		})
	})
}
