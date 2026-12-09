#!/usr/bin/env python3
"""Generate JustVoxel Stable release notes from local Git and verified build metadata."""

import argparse
from collections import Counter
from datetime import datetime
import json
from pathlib import Path
import re
import string
import subprocess


REPOSITORY = "home-server-project/justvoxel"
GITHUB = f"https://github.com/{REPOSITORY}"
IMAGE_PREFIX = f"ghcr.io/{REPOSITORY}"
EDITIONS = ("vm", "hws")
PACKAGES = ("kernel", "bootc", "podman", "systemd")
REVISION = r"[0-9a-f]{40}"
DIGEST = r"sha256:[0-9a-f]{64}"
STABLE_TAG = re.compile(
    r"stable-([0-9]{8})-([0-9a-f]{7})(?:-([1-9][0-9]*)-([1-9][0-9]*))?"
)
CATEGORIES = (
    "Breaking changes", "New features", "Improvements", "Bug fixes", "Security",
    "Performance", "Documentation and translations", "Maintenance",
    "Reverted changes", "Other changes",
)
COMMIT_TYPES = {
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
CONVENTIONAL_SUBJECT = re.compile(r"^([a-z][a-z0-9-]*)(?:\([^()\r\n]+\))?(!)?:\s+")
BREAKING_FOOTER = re.compile(r"^BREAKING[ -]CHANGE: [^\s]", re.MULTILINE)
LEGACY_SUBJECTS = {
    r"Add\s+": "New features",
    r"Improve\s+": "Improvements",
    r"Fix\s+": "Bug fixes",
    r"Update (?:the )?documentation\b": "Documentation and translations",
    r"Refactor\s+": "Maintenance",
}
CI_SKIP = re.compile(r"(?:\s*\[(?:skip ci|ci skip|no ci|skip actions|actions skip)\])+\s*$", re.I)
PROMOTION_SYNC_SUBJECTS = {
    "Automatically sync testing after main promotion",
    "Sync testing after main promotion",
}


def require_match(value, pattern, name):
    if not isinstance(value, str) or not re.fullmatch(pattern, value):
        raise ValueError(f"Missing or invalid {name}")
    return value


def validate_metadata(metadata):
    if not isinstance(metadata, dict):
        raise ValueError("Build metadata must be a JSON object")
    source = require_match(metadata.get("source_revision"), REVISION, "source revision")
    short = require_match(metadata.get("short_revision"), source[:7], "short revision")
    date = require_match(metadata.get("publication_date"), r"[0-9]{8}", "UTC publication date")
    datetime.strptime(date, "%Y%m%d")
    tag = require_match(
        metadata.get("release_id"),
        rf"stable-{date}-{short}-[1-9][0-9]*-[1-9][0-9]*",
        "Stable release identifier",
    )
    run_id = tag.split("-")[-2]
    require_match(metadata.get("run_url"), re.escape(f"{GITHUB}/actions/runs/{run_id}"), "workflow run URL")
    require_match(
        metadata.get("base_image"),
        rf"ghcr\.io/home-server-project/home-server-base-10@{DIGEST}",
        "verified Home Server Base reference",
    )
    for edition in EDITIONS:
        image = metadata.get(edition)
        if not isinstance(image, dict):
            raise ValueError(f"Missing or invalid {edition.upper()} metadata")
        require_match(image.get("image"), re.escape(f"{IMAGE_PREFIX}-{edition}:{tag}"), f"{edition} image reference")
        require_match(image.get("digest"), DIGEST, f"{edition} digest")
        require_match(image.get("upstream_id"), "almalinux", f"{edition} upstream ID")
        require_match(image.get("upstream_version"), r"10(?:\.[0-9]+)*", f"{edition} AlmaLinux version")
        require_match(image.get("webui_version"), r"[0-9]+\.[0-9]+\.[0-9]+(?:-(?:beta|rc)\.[0-9]+)?", f"{edition} WebUI version")
        require_match(image.get("management_api"), r"v[1-9][0-9]*", f"{edition} Management API")
        packages = image.get("packages")
        if not isinstance(packages, dict):
            raise ValueError(f"Missing {edition.upper()} installed RPM metadata")
        for package in PACKAGES:
            versions = packages.get(package)
            if not isinstance(versions, list) or not versions:
                raise ValueError(f"Missing {edition.upper()} {package} RPM versions")
            for version in versions:
                require_match(
                    version, r"[0-9]+:[A-Za-z0-9._+~^]+-[A-Za-z0-9._+~^]+\.[A-Za-z0-9_]+",
                    f"{edition} {package} RPM version",
                )
    if metadata["vm"]["upstream_version"] != metadata["hws"]["upstream_version"]:
        raise ValueError("VM and HWS identify different AlmaLinux upstream versions")


def git(*args, cwd):
    result = subprocess.run(
        ["git", "--no-replace-objects", *args], cwd=cwd, check=True,
        capture_output=True, text=True, encoding="utf-8", errors="replace",
    )
    return result.stdout


def validate_revision(revision, cwd):
    require_match(revision, REVISION, "full Git revision")
    if git("rev-parse", "--verify", f"{revision}^{{commit}}", cwd=cwd).strip() != revision:
        raise ValueError(f"Revision {revision} is not a commit")


def validate_range(previous, current, cwd):
    if not previous:
        raise ValueError("A previous Stable release revision is required to generate a changelog")
    validate_revision(previous, cwd)
    validate_revision(current, cwd)
    if git("rev-parse", "--is-shallow-repository", cwd=cwd).strip() != "false":
        raise ValueError("Complete Git history is required")
    try:
        git("merge-base", "--is-ancestor", previous, current, cwd=cwd)
    except subprocess.CalledProcessError as exc:
        if exc.returncode == 1:
            raise ValueError("Previous Stable release is not an ancestor of the current build") from exc
        raise


def categorize(subject, body):
    conventional = CONVENTIONAL_SUBJECT.match(subject)
    if (conventional and conventional[2]) or BREAKING_FOOTER.search(body):
        return "Breaking changes"
    if conventional:
        return COMMIT_TYPES.get(conventional[1], "Other changes")
    for pattern, category in LEGACY_SUBJECTS.items():
        if re.match(pattern, subject, re.I):
            return category
    return "Other changes"


def markdown_escape(subject):
    # Escape CommonMark punctuation as well as GitHub mentions and autolinks.
    return "".join(f"\\{character}" if character in string.punctuation else character
                   for character in subject)


def source_changes(previous, current, cwd):
    validate_range(previous, current, cwd)
    if previous == current:
        return ["Stable appliance rebuild. No JustVoxel source changes since the previous release.", ""]

    categories = {category: [] for category in CATEGORIES}
    log = git(
        "log", "--no-merges", "--no-show-signature", "--no-notes", "--topo-order",
        "-z", "--format=%H%x00%s%x00%b", f"{previous}..{current}", cwd=cwd,
    )
    if log and not log.endswith("\0"):
        raise ValueError("Git returned an incomplete changelog record")
    records = log.split("\0")[:-1]
    for index in range(0, len(records), 3):
        revision, subject, body = records[index:index + 3]
        require_match(revision, REVISION, "changelog commit revision")
        subject = CI_SKIP.sub("", subject).rstrip()
        if subject in PROMOTION_SYNC_SUBJECTS:
            continue
        category = categorize(subject, body)
        categories[category].append(
            f"- {markdown_escape(subject or '(no subject)')} ([{revision[:7]}]({GITHUB}/commit/{revision}))"
        )

    lines = ["## Source changes", ""]
    for category, entries in categories.items():
        if entries:
            lines.extend([f"### {category}", "", *entries, ""])
    if not any(categories.values()):
        lines.extend(["No source changes to list.", ""])
    lines.extend([f"[Full changelog]({GITHUB}/compare/{previous}...{current})", ""])
    return lines


def render_component(vm_versions, hws_versions, *, rpm=False):
    identical = vm_versions == hws_versions
    versions = set(vm_versions) | set(hws_versions)
    display = {version: version.split(":", 1)[1] if rpm else version for version in versions}
    counts = Counter(display.values())

    def render_versions(edition_versions):
        # Keep the epoch when stripping it would make distinct RPMs look identical.
        return ", ".join(
            f"`{display[version] if counts[display[version]] == 1 else version}`"
            for version in edition_versions
        )

    if identical:
        return render_versions(vm_versions)
    vm_display = render_versions(vm_versions)
    hws_display = render_versions(hws_versions)
    return f"**VM:** {vm_display}<br>**HWS:** {hws_display}"


def render_metadata(metadata):
    vm, hws = (metadata[edition] for edition in EDITIONS)
    upstream = vm["upstream_version"]
    source = metadata["source_revision"]
    short = metadata["short_revision"]
    lines = [
        "## Build metadata", "",
        f'- Release identifier: `{metadata["release_id"]}`',
        f'- UTC publication date: `{metadata["publication_date"]}`',
        f"- Source revision: [`{source}`]({GITHUB}/commit/{source}) (short revision `{short}`)",
        f"- Upstream: AlmaLinux OS {upstream}",
        f'- Verified Home Server Base image: `{metadata["base_image"]}`',
        f'- [Stable workflow run]({metadata["run_url"]})',
        "", "## Installed components", "",
        "| Component | JustVoxel (VM/HWS) |", "| --- | --- |",
    ]
    for name, key in (("WebUI", "webui_version"), ("Management API", "management_api")):
        lines.append(f"| {name} | {render_component([vm[key]], [hws[key]])} |")
    for package in PACKAGES:
        vm_versions, hws_versions = (sorted(set(image["packages"][package])) for image in (vm, hws))
        name = "kernel (installed RPMs)" if package == "kernel" else package
        lines.append(f"| {name} | {render_component(vm_versions, hws_versions, rpm=True)} |")
    lines.extend(["", "## Exact release images", ""])
    for edition in EDITIONS:
        image = metadata[edition]
        lines.append(f'- {edition.upper()} — `{image["image"]}` at `{image["digest"]}`')
    lines.extend(["", "## Moving Stable channels", ""])
    for edition in EDITIONS:
        lines.append(f"- {edition.upper()} — `{IMAGE_PREFIX}-{edition}:stable`")
    docs = f"{GITHUB}/blob/{source}/docs"
    lines.extend([
        "", f"[Installation guide]({docs}/INSTALLER.md) · [Appliance updates]({docs}/SYSTEM.md#os-update)", "",
    ])
    return lines


def release_title(metadata):
    date = metadata["publication_date"]
    upstream = metadata["vm"]["upstream_version"]
    short = metadata["short_revision"]
    return f"JustVoxel Stable {date} (based on AlmaLinux OS {upstream}, #{short})"


def generate_notes(metadata, previous, current, cwd):
    validate_metadata(metadata)
    if metadata["source_revision"] != current:
        raise ValueError("Build metadata source revision does not match the current revision")
    return "\n".join(source_changes(previous, current, cwd) + render_metadata(metadata))


def release_candidates(pages, exact_tag):
    """Validate the paginated release inventory before choosing a baseline."""
    if not isinstance(pages, list) or not pages or any(not isinstance(page, list) for page in pages):
        raise ValueError("Invalid paginated GitHub release inventory")
    candidates = {}
    for page in pages:
        for release in page:
            if not isinstance(release, dict):
                raise ValueError("Invalid GitHub release record")
            tag = release.get("tag_name")
            draft = release.get("draft")
            prerelease = release.get("prerelease")
            if not isinstance(tag, str) or type(draft) is not bool or type(prerelease) is not bool:
                raise ValueError("Invalid GitHub release tag or publication status")
            if draft or prerelease:
                if tag == exact_tag:
                    raise ValueError("Exact build identifier is already used by a draft or prerelease")
                continue
            match = STABLE_TAG.fullmatch(tag)
            if not match:
                continue
            datetime.strptime(match[1], "%Y%m%d")
            if tag in candidates:
                raise ValueError(f"Duplicate published release records for {tag}")
            published = require_match(
                release.get("published_at"), r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z",
                "GitHub release publication timestamp",
            )
            release_id = release.get("id")
            if type(release_id) is not int or release_id < 1:
                raise ValueError("Invalid GitHub release ID")
            candidates[tag] = (datetime.strptime(published, "%Y-%m-%dT%H:%M:%SZ"), release_id)
    return candidates


def tag_commit(tag, cwd):
    try:
        commit = git("rev-parse", "--verify", f"refs/tags/{tag}^{{commit}}", cwd=cwd).strip()
    except subprocess.CalledProcessError as exc:
        raise ValueError(f"Cannot resolve Git tag {tag} to a commit") from exc
    if not commit.startswith(STABLE_TAG.fullmatch(tag)[2]):
        raise ValueError(f"Git tag {tag} disagrees with the source revision encoded in its name")
    return commit


def has_release_eligible_changes(previous, current, cwd):
    # Treat renames as deletions and additions so both paths are considered.
    paths = git(
        "diff", "--name-only", "-z", "--no-renames", "--no-relative",
        "--no-ext-diff", "--ignore-submodules=none", previous, current, "--", cwd=cwd,
    )
    if paths and not paths.endswith("\0"):
        raise ValueError("Git returned an incomplete changed path record")
    excluded_dirs = ("docs/", "readme_i18n/", ".github/workflows/", "tests/")
    return any(
        not path.lower().endswith((".md", ".markdown"))
        and not path.startswith(excluded_dirs)
        and path != "build_files/generate-release-notes.py"
        for path in paths.split("\0")[:-1]
    )


def publication_plan(metadata, current, pages, cwd):
    validate_metadata(metadata)
    if metadata["source_revision"] != current:
        raise ValueError("Build metadata source revision does not match the current revision")
    validate_revision(current, cwd)
    tag = metadata["release_id"]
    candidates = release_candidates(pages, tag)
    if tag in candidates:
        if tag_commit(tag, cwd) != current:
            raise ValueError("Existing Stable release tag points at a different source revision")
        return {"action": "existing"}
    if git("tag", "--list", tag, cwd=cwd).strip():
        raise ValueError(f"Git tag {tag} already exists without a published release")
    if not candidates:
        return {"action": "first"}
    previous_tag = max(candidates, key=candidates.get)
    previous = tag_commit(previous_tag, cwd)
    validate_range(previous, current, cwd)
    if not has_release_eligible_changes(previous, current, cwd):
        return {"action": "skip"}
    return {"action": "publish", "previous": previous}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=Path.cwd())
    parser.add_argument("--metadata", type=Path, required=True)
    parser.add_argument("--current", required=True, help="Full source commit for the successful build")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--previous", help="Full source commit for the previous Stable release")
    mode.add_argument("--release-inventory", type=Path, help="Paginated GitHub release JSON for offline planning")
    parser.add_argument("--notes-file", type=Path, required=True)
    parser.add_argument("--title-file", type=Path, required=True)
    args = parser.parse_args()

    try:
        metadata = json.loads(args.metadata.read_text(encoding="utf-8"))
        if args.release_inventory:
            pages = json.loads(args.release_inventory.read_text(encoding="utf-8"))
            plan = publication_plan(metadata, args.current, pages, args.repo)
            if plan["action"] in ("existing", "skip"):
                print(plan["action"])
                return
            if plan["action"] == "first":
                notes = "\n".join([
                    "The first public Stable release requires manual maintainer publication.",
                    "", f"**Suggested release title**  \n{release_title(metadata)}", "",
                    *render_metadata(metadata),
                ])
            else:
                notes = generate_notes(metadata, plan["previous"], args.current, args.repo)
        else:
            plan = {"action": "notes"}
            notes = generate_notes(metadata, args.previous, args.current, args.repo)
        args.notes_file.write_text(notes, encoding="utf-8")
        args.title_file.write_text(release_title(metadata) + "\n", encoding="utf-8")
        print(plan["action"])
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"Stable release notes: {error}\n")


if __name__ == "__main__":
    main()
