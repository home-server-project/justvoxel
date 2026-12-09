#!/usr/bin/env python3

import copy
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("release_notes", ROOT / "build_files/generate-release-notes.py")
notes = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(notes)


def metadata_for(source):
    short = source[:7]
    tag = f"stable-20261206-{short}-1234-2"
    metadata = {
        "release_id": tag,
        "publication_date": "20261206",
        "source_revision": source,
        "short_revision": short,
        "base_image": "ghcr.io/home-server-project/home-server-base-10@sha256:" + "b" * 64,
        "run_url": f"{notes.GITHUB}/actions/runs/1234",
    }
    for edition, digest in (("vm", "a"), ("hws", "c")):
        metadata[edition] = {
            "image": f"{notes.IMAGE_PREFIX}-{edition}:{tag}",
            "digest": "sha256:" + digest * 64,
            "upstream_id": "almalinux",
            "upstream_version": "10.7",
            "webui_version": "1.2.3-rc.4",
            "management_api": "v1",
            "packages": {
                "kernel": ["0:6.12.0-11.el10.x86_64", "0:6.12.0-9.el10.x86_64"],
                "bootc": ["0:1.15.0-1.el10.x86_64"],
                "podman": ["2:5.8.0-1.el10.x86_64"],
                "systemd": ["0:257-2.el10.x86_64"],
            },
        }
    return metadata


def release(tag, day=6, release_id=1, **fields):
    return {
        "tag_name": tag,
        "id": release_id,
        "published_at": f"2026-12-{day:02d}T19:20:21Z",
        "draft": False,
        "prerelease": False,
        **fields,
    }


class InstalledComponentTests(unittest.TestCase):
    def test_shared_versions_are_listed_once_without_epochs(self):
        metadata = metadata_for("a" * 40)
        metadata["hws"]["packages"]["kernel"].reverse()
        rows = notes.render_metadata(metadata)
        self.assertIn("| Component | JustVoxel (VM/HWS) |", rows)
        for row in (
            "| WebUI | `1.2.3-rc.4` |",
            "| Management API | `v1` |",
            "| kernel (installed RPMs) | `6.12.0-11.el10.x86_64`, `6.12.0-9.el10.x86_64` |",
            "| bootc | `1.15.0-1.el10.x86_64` |",
            "| podman | `5.8.0-1.el10.x86_64` |",
            "| systemd | `257-2.el10.x86_64` |",
        ):
            with self.subTest(row=row):
                self.assertIn(row, rows)

    def test_different_versions_are_labeled_by_edition(self):
        metadata = metadata_for("a" * 40)
        hws = metadata["hws"]
        hws["webui_version"] = "1.2.3"
        hws["management_api"] = "v2"
        hws["packages"]["kernel"].append("0:6.12.0-19.el10.x86_64")
        hws["packages"]["bootc"] = ["0:1.16.0-1.el10.x86_64"]
        hws["packages"]["podman"] = ["7:6.1.4-1.el10_3.alma.1.x86_64"]
        hws["packages"]["systemd"] = ["0:258-2.el10.x86_64"]
        output = notes.render_metadata(metadata)
        for component, vm, hws in (
            ("WebUI", "`1.2.3-rc.4`", "`1.2.3`"),
            ("Management API", "`v1`", "`v2`"),
            ("kernel (installed RPMs)", "`6.12.0-11.el10.x86_64`, `6.12.0-9.el10.x86_64`",
             "`6.12.0-11.el10.x86_64`, `6.12.0-19.el10.x86_64`, `6.12.0-9.el10.x86_64`"),
            ("bootc", "`1.15.0-1.el10.x86_64`", "`1.16.0-1.el10.x86_64`"),
            ("podman", "`5.8.0-1.el10.x86_64`", "`6.1.4-1.el10_3.alma.1.x86_64`"),
            ("systemd", "`257-2.el10.x86_64`", "`258-2.el10.x86_64`"),
        ):
            with self.subTest(component=component):
                self.assertIn(f"| {component} | **VM:** {vm}<br>**HWS:** {hws} |", output)

    def test_epochs_are_retained_only_to_distinguish_versions(self):
        metadata = metadata_for("a" * 40)
        metadata["hws"]["packages"]["kernel"][0] = "1:6.12.0-11.el10.x86_64"
        metadata["hws"]["packages"]["podman"] = ["3:5.8.0-1.el10.x86_64"]
        original = copy.deepcopy(metadata)
        output = notes.render_metadata(metadata)
        self.assertIn(
            "| kernel (installed RPMs) | **VM:** `0:6.12.0-11.el10.x86_64`, `6.12.0-9.el10.x86_64`"
            "<br>**HWS:** `6.12.0-9.el10.x86_64`, `1:6.12.0-11.el10.x86_64` |",
            output,
        )
        self.assertIn(
            "| podman | **VM:** `2:5.8.0-1.el10.x86_64`<br>**HWS:** `3:5.8.0-1.el10.x86_64` |",
            output,
        )
        self.assertEqual(metadata, original)


class ClassificationTests(unittest.TestCase):
    def test_conventional_types_and_scopes(self):
        expected = {
            "feat": "New features",
            "improve": "Improvements",
            "fix": "Bug fixes",
            "security": "Security",
            "perf": "Performance",
            "docs": "Documentation and translations",
            "i18n": "Documentation and translations",
            "refactor": "Maintenance",
            "deps": "Maintenance",
            "build": "Maintenance",
            "ci": "Maintenance",
            "test": "Maintenance",
            "chore": "Maintenance",
            "revert": "Reverted changes",
        }
        for kind, category in expected.items():
            for scope in ("", "(network)"):
                with self.subTest(kind=kind, scope=scope):
                    self.assertEqual(notes.categorize(f"{kind}{scope}: change", ""), category)

    def test_breaking_changes(self):
        for subject, body in (
            ("fix!: change", ""),
            ("feat(network)!: change", ""),
            ("chore: change", "Details.\n\nBREAKING CHANGE: clients must upgrade"),
            ("Change client support", "BREAKING-CHANGE: clients must upgrade"),
        ):
            with self.subTest(subject=subject, body=body):
                self.assertEqual(notes.categorize(subject, body), "Breaking changes")
        self.assertEqual(notes.categorize("fix: change", "mentions BREAKING CHANGE: somewhere"), "Bug fixes")

    def test_legacy_and_unknown_subjects(self):
        for subject, category in (
            ("Add managed forwarding", "New features"),
            ("Fix startup", "Bug fixes"),
            ("Improve notifications", "Improvements"),
            ("Refactor updates", "Maintenance"),
            ("Update documentation for backups", "Documentation and translations"),
            ("Update the documentation", "Documentation and translations"),
            ("Update package inventory", "Other changes"),
            ("Additional backup details", "Other changes"),
            ("misc(network): improve forwarding", "Other changes"),
            ("Synchronization changes", "Other changes"),
        ):
            with self.subTest(subject=subject):
                self.assertEqual(notes.categorize(subject, ""), category)


class RepositoryTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repo = Path(temporary.name)
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Release Tests")
        self.git("config", "user.email", "tests@example.test")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "tag.gpgsign", "false")
        self.baseline = self.commit("feat: historical baseline")

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.repo, text=True).strip()

    def commit(self, subject, body=None):
        command = ["commit", "-q", "--allow-empty", "-m", subject]
        if body:
            command += ["-m", body]
        self.git(*command)
        return self.git("rev-parse", "HEAD")

    def stable_tag(self, revision, date="20261206"):
        tag = f"stable-{date}-{revision[:7]}"
        self.git("tag", "-a", tag, revision, "-m", "Stable")
        return tag

    def test_complete_range_through_promotion_merge(self):
        self.git("checkout", "-q", "-b", "testing")
        feature = self.commit("feat(network): add forwarding")
        fixed = self.commit("Fix [links](https://example.test) and <b>*format*</b> @name [skip ci] [no ci]")
        other = self.commit("Sync validated WebUI UX fix [ci skip]")
        self.commit("Automatically sync testing after main promotion [skip actions]")
        breaking = self.commit("fix(api): require new API", "BREAKING CHANGE: clients must upgrade")
        self.git("checkout", "-q", "main")
        self.git("merge", "-q", "--no-ff", "testing", "-m", "Promotion merge")
        current = self.git("rev-parse", "HEAD")
        output = notes.generate_notes(metadata_for(current), self.baseline, current, self.repo)
        for revision in (feature, fixed, other, breaking):
            self.assertEqual(output.count(f"{notes.GITHUB}/commit/{revision}"), 1)
        self.assertNotIn("historical baseline", output)
        self.assertNotIn("Promotion merge", output)
        self.assertNotIn("Automatically sync", output)
        self.assertNotRegex(output, r"skip ci|no ci|ci skip|skip actions")
        self.assertIn(r"\[links\]\(https\:\/\/example\.test\)", output)
        self.assertIn(r"\<b\>\*format\*\<\/b\> \@name", output)
        self.assertIn(f"{notes.GITHUB}/compare/{self.baseline}...{current}", output)
        headings = [line for line in output.splitlines() if line.startswith("### ")]
        self.assertEqual(headings, [
            "### Breaking changes", "### New features", "### Bug fixes", "### Other changes",
        ])

    def test_identical_source_and_metadata_format(self):
        metadata = metadata_for(self.baseline)
        output = notes.generate_notes(metadata, self.baseline, self.baseline, self.repo)
        self.assertIn("Stable appliance rebuild. No JustVoxel source changes since the previous release.", output)
        self.assertNotIn("/compare/", output)
        self.assertNotIn("### ", output)
        for value in (
            metadata["base_image"], metadata["run_url"], metadata["release_id"],
            metadata["vm"]["image"], metadata["hws"]["image"],
            metadata["vm"]["digest"], metadata["hws"]["digest"],
            f"{notes.IMAGE_PREFIX}-vm:stable", f"{notes.IMAGE_PREFIX}-hws:stable",
            f"/blob/{self.baseline}/docs/INSTALLER.md", f"/blob/{self.baseline}/docs/SYSTEM.md#os-update",
        ):
            with self.subTest(value=value):
                self.assertIn(value, output)

    def test_title_and_body_use_verified_upstream_version(self):
        for upstream in ("10.7", "10.12"):
            with self.subTest(upstream=upstream):
                metadata = metadata_for(self.baseline)
                for edition in notes.EDITIONS:
                    metadata[edition]["upstream_version"] = upstream
                output = notes.generate_notes(metadata, self.baseline, self.baseline, self.repo)
                self.assertIn(f"- Upstream: AlmaLinux OS {upstream}", output.splitlines())
                self.assertEqual(
                    notes.release_title(metadata),
                    f"JustVoxel Stable 20261206 (based on AlmaLinux OS {upstream}, #{self.baseline[:7]})",
                )

    def test_invalid_and_inconsistent_revisions(self):
        current = self.commit("Fix notifications")
        self.git("checkout", "-q", "-b", "unrelated", self.baseline)
        unrelated = self.commit("Unrelated commit")
        with self.assertRaisesRegex(ValueError, "ancestor"):
            notes.source_changes(unrelated, current, self.repo)
        with self.assertRaises(ValueError):
            notes.source_changes("HEAD", current, self.repo)
        with self.assertRaises(subprocess.CalledProcessError):
            notes.source_changes("0" * 40, current, self.repo)
        with self.assertRaisesRegex(ValueError, "metadata source revision"):
            notes.generate_notes(metadata_for(unrelated), self.baseline, current, self.repo)

    def test_missing_baseline_does_not_traverse_history(self):
        with patch.object(notes, "git") as git:
            with self.assertRaisesRegex(ValueError, "previous Stable release"):
                notes.generate_notes(metadata_for(self.baseline), None, self.baseline, self.repo)
            git.assert_not_called()

    def test_invalid_required_metadata(self):
        metadata = metadata_for(self.baseline)
        for field in metadata:
            with self.subTest(field=field):
                missing = dict(metadata)
                del missing[field]
                with self.assertRaises(ValueError):
                    notes.validate_metadata(missing)
        for field, value in (
            ("digest", "sha256:b"), ("upstream_id", "rhel"), ("upstream_version", "10.2"),
            ("webui_version", ""), ("management_api", None), ("packages", {"kernel": []}),
            ("image", f"{notes.IMAGE_PREFIX}-hws:stable"),
        ):
            with self.subTest(field=field):
                invalid = copy.deepcopy(metadata)
                invalid["hws"][field] = value
                with self.assertRaises(ValueError):
                    notes.validate_metadata(invalid)

    def test_first_release_and_invalid_inventory(self):
        metadata = metadata_for(self.baseline)
        unrelated = release("v1.0.0")
        draft = release("stable-20261201-abcdef0", draft=True, published_at=None)
        preview = release("stable-20261201-abcdef1", prerelease=True)
        for pages in ([[]], [[unrelated, draft], [preview]]):
            self.assertEqual(notes.publication_plan(metadata, self.baseline, pages, self.repo), {"action": "first"})
        with self.assertRaises(ValueError):
            notes.publication_plan(metadata, self.baseline, {"message": "API denied"}, self.repo)
        with self.assertRaisesRegex(ValueError, "publication timestamp"):
            pages = [[release("stable-20261201-abcdef1", published_at=None)]]
            notes.publication_plan(metadata, self.baseline, pages, self.repo)

    def test_first_release_cli_writes_verified_build_summary(self):
        metadata = metadata_for(self.baseline)
        metadata_file = self.repo / "metadata.json"
        metadata_file.write_text(json.dumps(metadata), encoding="utf-8")
        inventory_file = self.repo / "releases.json"
        inventory_file.write_text("[[]]", encoding="utf-8")
        title_file = self.repo / "title"
        notes_file = self.repo / "notes.md"
        result = subprocess.check_output([
            sys.executable, SPEC.origin, "--repo", str(self.repo),
            "--metadata", str(metadata_file), "--current", self.baseline,
            "--release-inventory", str(inventory_file), "--title-file", str(title_file),
            "--notes-file", str(notes_file),
        ], text=True)
        self.assertEqual(result.strip(), "first")
        summary = notes_file.read_text(encoding="utf-8")
        self.assertIn("first public Stable release requires manual maintainer publication", summary)
        self.assertIn(title_file.read_text(encoding="utf-8").strip(), summary)
        self.assertIn(metadata["vm"]["image"], summary)
        self.assertIn(metadata["hws"]["digest"], summary)
        self.assertNotIn("historical baseline", summary)
        self.assertEqual(self.git("tag", "--list"), "")

    def test_baseline_uses_publication_timestamp_across_pages(self):
        middle = self.commit("feat: middle")
        current = self.commit("fix: later")
        earlier_published = self.stable_tag(middle)
        later_published = self.stable_tag(self.baseline, date="20261202")
        pages = [[release(earlier_published, day=4)], [release(later_published, day=5, release_id=2)]]
        plan = notes.publication_plan(metadata_for(current), current, pages, self.repo)
        self.assertEqual(plan, {"action": "publish", "previous": self.baseline})

    def test_missing_or_inconsistent_baseline_tag_fails(self):
        current = self.commit("fix: later")
        missing = f"stable-20261206-{self.baseline[:7]}"
        with self.assertRaisesRegex(ValueError, "Cannot resolve Git tag"):
            notes.publication_plan(metadata_for(current), current, [[release(missing)]], self.repo)
        self.git("tag", missing, current)
        with self.assertRaisesRegex(ValueError, "disagrees"):
            notes.publication_plan(metadata_for(current), current, [[release(missing)]], self.repo)

    def test_protect_exact_release_and_orphan_tag(self):
        current = self.commit("fix: later")
        metadata = metadata_for(current)
        tag = metadata["release_id"]
        for status in ("draft", "prerelease"):
            with self.subTest(status=status), self.assertRaisesRegex(ValueError, "draft or prerelease"):
                notes.publication_plan(metadata, current, [[release(tag, **{status: True})]], self.repo)
        with self.assertRaisesRegex(ValueError, "Cannot resolve Git tag"):
            notes.publication_plan(metadata, current, [[release(tag)]], self.repo)
        self.git("tag", tag, self.baseline)
        with self.assertRaisesRegex(ValueError, "disagrees"):
            notes.publication_plan(metadata, current, [[release(tag)]], self.repo)
        with self.assertRaisesRegex(ValueError, "already exists without"):
            notes.publication_plan(metadata, current, [[]], self.repo)

    def test_existing_release_for_same_revision_is_a_noop(self):
        metadata = metadata_for(self.baseline)
        tag = metadata["release_id"]
        self.git("tag", tag, self.baseline)
        pages = [[release(tag, target_commitish="main")]]
        self.assertEqual(notes.publication_plan(metadata, self.baseline, pages, self.repo), {"action": "existing"})


class PublicationIdentityTests(unittest.TestCase):
    def test_stable_and_testing_identifiers(self):
        # Execute the actual identity step with a fixed UTC date and local output file.
        action = (ROOT / ".github/actions/publish-products/action.yml").read_text(encoding="utf-8")
        step = action.split("    - name: Determine publication tag\n", 1)[1].split("\n    - name:", 1)[0]
        shell = "\n".join(line[8:] for line in step.split("      run: |\n", 1)[1].splitlines())
        shell = "date() { [[ \"$*\" == '-u +%Y%m%d' ]] && printf '20261206\\n'; }\n" + shell
        with tempfile.TemporaryDirectory() as temp:
            output = Path(temp) / "output"
            for channel, run, attempt, expected in (
                ("stable", "12", "1", "stable-20261206-abcdef0-12-1"),
                ("stable", "12", "2", "stable-20261206-abcdef0-12-2"),
                ("stable", "13", "1", "stable-20261206-abcdef0-13-1"),
                ("testing", "12", "2", "testing-20261206-abcdef0-12-2"),
            ):
                with self.subTest(channel=channel, run=run, attempt=attempt):
                    output.write_text("", encoding="utf-8")
                    subprocess.run(["bash", "-c", shell], check=True, env={
                        **os.environ, "GITHUB_OUTPUT": str(output), "CURRENT_TAG": channel,
                        "GITHUB_SHA": "abcdef0" + "1" * 33, "GITHUB_RUN_ID": run,
                        "GITHUB_RUN_ATTEMPT": attempt,
                    })
                    self.assertEqual(output.read_text(encoding="utf-8"),
                                     f"tag={expected}\npublication-date=20261206\n")


if __name__ == "__main__":
    unittest.main()
