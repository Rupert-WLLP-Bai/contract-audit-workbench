# File metadata (manifest mirror):
# Purpose: 验证 test_real_manifest_is_valid_under_current_strict_schema, test_real_schema_not_condition_rejects_unknown_with_nonunknown_source, test_supported_schema_semantics_not_ref_siblings_and_false, test_unknown_keyword_and_invalid_schema_shape_fail_closed 等场景，覆盖该模块的授权、错误或数据边界。
# Author: Bai Junhao <baijunhao@cq.chinamobile.com>
# Contact: +86 13617696321
# Created: 2026-11-02
# Updated: 2026-11-28
# Revision: r3
# Copyright: See LICENSE
# End file metadata.

"""Targeted safety fixtures for manifest validation (source checkout is read-only)."""

from copy import deepcopy
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import manifest_tool as mt  # noqa: E402
from git_inventory import (  # noqa: E402
    GitRepo,
    compare_manifest_coverage,
    manifest_self_updated,
    GitInventoryError,
)
from metadata_core import STYLES, insert_header  # noqa: E402

REPO = HERE.parents[1]


class ManifestPrototypeTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = mt.load_json(REPO / "scripts/file_metadata/schema.json")
        cls.manifest = mt.load_json(REPO / "scripts/file_metadata/manifest.json")
        cls.policy_data = mt.load_json(REPO / "scripts/file_metadata/policy.json")
        cls.policy = mt.Policy(cls.policy_data)

    def test_real_manifest_is_valid_under_current_strict_schema(self):
        mt.validate_schema(self.manifest, self.schema)

    def test_real_schema_not_condition_rejects_unknown_with_nonunknown_source(self):
        bad = json.loads(json.dumps(self.manifest))
        bad["files"]["README.md"]["created"]["value"] = "unknown"
        with self.assertRaisesRegex(mt.ManifestError, "schema validation failed"):
            mt.validate_schema(bad, self.schema)

    def test_supported_schema_semantics_not_ref_siblings_and_false(self):
        with self.assertRaises(mt.ManifestError):
            mt.validate_schema("not-a-number", {"not": {"type": "string"}})
        sibling_ref = {
            "$defs": {"text": {"type": "string"}},
            "$ref": "#/$defs/text",
            "minLength": 4,
        }
        with self.assertRaises(mt.ManifestError):
            mt.validate_schema("abc", sibling_ref)
        false_child = {"type": "object", "properties": {"blocked": False}}
        with self.assertRaises(mt.ManifestError):
            mt.validate_schema({"blocked": "x"}, false_child)

    def test_unknown_keyword_and_invalid_schema_shape_fail_closed(self):
        with self.assertRaisesRegex(mt.ManifestError, "unsupported JSON Schema keyword"):
            mt.validate_schema({}, {"type": "object", "maxProperties": 3})
        with self.assertRaisesRegex(mt.ManifestError, "invalid required list"):
            mt.validate_schema({}, {"required": "not-an-array"})

    def test_real_policy_record_samples_and_docker_directive_guard(self):
        for path in (
            "README.md",
            "internal/store/migrations/0001_legacy_core.sql",
            "internal/documentparse/docx_symbol.go",
            "web/src/api/wire.generated.ts",
        ):
            mt.validate_record(path, self.manifest["files"][path], self.policy)
        docker = json.loads(json.dumps(self.manifest["files"]["deploy/app/Dockerfile"]))
        docker["handling"] = "header-and-manifest"
        self.assertEqual(self.policy.classify("deploy/app/Dockerfile")["handling"], "manifest-only")
        with self.assertRaisesRegex(mt.ManifestError, "handling differs from policy"):
            mt.validate_record("deploy/app/Dockerfile", docker, self.policy)

    def test_self_record_requires_canonical_unknown_and_is_not_reusable(self):
        path = "scripts/file_metadata/manifest.json"
        rec = json.loads(json.dumps(self.manifest["files"][path]))
        rec["updated"] = json.loads(json.dumps(self.manifest["files"]["README.md"]["updated"]))
        with self.assertRaisesRegex(mt.ManifestError, "exact canonical self-reference"):
            mt.validate_record(path, rec, self.policy)
        other = json.loads(json.dumps(self.manifest["files"]["README.md"]))
        other["updated"] = {"value": "unknown", "source": manifest_self_updated().source}
        with self.assertRaisesRegex(mt.ManifestError, "cannot be reused"):
            mt.validate_record("README.md", other, self.policy)

    def test_real_manifest_entrypoint_rejects_explicit_baseline_override(self):
        with self.assertRaisesRegex(mt.ManifestError, "does not match manifest"):
            mt.validate_manifest(
                REPO, self.manifest, self.schema, self.policy_data, "f" * 40, baseline="0" * 40
            )

    def test_missing_and_extra_path_coverage(self):
        missing, extra = compare_manifest_coverage({"a.py", "b.json"}, {"a.py", "stale.py"})
        self.assertEqual(missing, ["b.json"])
        self.assertEqual(extra, ["stale.py"])

    def test_unknown_author_and_rights_need_explicit_reasons(self):
        rec = json.loads(json.dumps(self.manifest["files"]["README.md"]))
        rec["authors"] = [
            {
                "name": "unknown",
                "role": "unknown",
                "source": "No trustworthy author evidence is available.",
            }
        ]
        rec["copyright"] = [
            {
                "holder": "unknown",
                "notice": "unknown",
                "source": "No trustworthy rights evidence is available.",
            }
        ]
        mt.validate_record("README.md", rec, self.policy)
        rec["authors"][0]["source"] = ""
        with self.assertRaisesRegex(mt.ManifestError, "explicit reason"):
            mt.validate_record("README.md", rec, self.policy)
        rec["authors"] = [
            {"name": "forged", "role": "project-author", "source": "Invented project attribution."}
        ]
        with self.assertRaisesRegex(mt.ManifestError, "project author"):
            mt.validate_record("README.md", rec, self.policy)

    def test_unknown_rights_preserve_descriptive_notice_and_require_source(self):
        rec = json.loads(json.dumps(self.manifest["files"]["README.md"]))
        notice = "No per-file copyright or license declaration was found; project ownership is not inferred."
        rec["copyright"] = [
            {
                "holder": "unknown",
                "notice": notice,
                "source": "Asset metadata inspection requires rights-source follow-up.",
            }
        ]
        mt.validate_record("README.md", rec, self.policy)
        self.assertEqual(rec["copyright"][0]["notice"], notice)
        rec["copyright"][0]["source"] = ""
        with self.assertRaisesRegex(mt.ManifestError, "copyright requires"):
            mt.validate_record("README.md", rec, self.policy)

    def test_unknown_date_requires_reason(self):
        rec = json.loads(json.dumps(self.manifest["files"]["README.md"]))
        rec["created"] = {"value": "unknown", "source": {"kind": "unknown", "reason": ""}}
        with self.assertRaisesRegex(mt.ManifestError, "unknown created requires explicit reason"):
            mt.validate_record("README.md", rec, self.policy)

    def test_two_snapshot_windows_anchor_prior_blob_and_verify_netzero(self):
        with tempfile.TemporaryDirectory(prefix="file-meta-git-fixture-") as td:
            repo = Path(td)

            def git(*args):
                subprocess.run(
                    ["git", "-C", str(repo), *args],
                    check=True,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                )

            def head():
                return subprocess.check_output(
                    ["git", "-C", str(repo), "rev-parse", "HEAD"], text=True
                ).strip()

            def commit_manifest(manifest, message):
                mp = repo / "scripts" / "file_metadata" / "manifest.json"
                mp.parent.mkdir(parents=True, exist_ok=True)
                mp.write_text(
                    json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
                )
                git("add", "scripts/file_metadata/manifest.json")
                git("commit", "-qm", message)

            git("init", "-q")
            git("config", "user.name", "Fixture")
            git("config", "user.email", "fixture@example.invalid")
            (repo / "README.md").write_text("fixture root\n", encoding="utf-8")
            git("add", "README.md")
            git("commit", "-qm", "root baseline")
            root_sha = head()
            (repo / "src").mkdir()
            (repo / "src" / "a.py").write_bytes(b"print(1)\n")

            # A first manifest commit records the future source as unknown; a
            # follow-up commit can then cite the real introduction SHA.
            def record(
                path,
                purpose,
                created,
                updated,
                handling="header-and-manifest",
                state="pending-header-application",
                exception=None,
            ):
                r = json.loads(json.dumps(self.manifest["files"]["README.md"]))
                r.update(
                    {
                        "purpose": purpose,
                        "created": created,
                        "updated": updated,
                        "handling": handling,
                        "header_state": state,
                        "revision": "r1",
                    }
                )
                if exception is not None:
                    r["exception"] = exception
                return r

            unknown = {
                "value": "unknown",
                "source": {
                    "kind": "unknown",
                    "reason": "Fixture commit identity not available until after the commit is created.",
                },
            }
            self_rec = record(
                "scripts/file_metadata/manifest.json",
                "Canonical registry for the isolated fixture file metadata and its Git evidence.",
                unknown,
                {"value": "unknown", "source": manifest_self_updated().source},
                "manifest-only",
                "manifest-only",
                {
                    "rule_id": "strict-json",
                    "source": "scripts/file_metadata/manifest.json",
                    "reason": "Strict JSON fixture registry remains byte-for-byte valid and is authoritative for the isolated fixture.",
                },
            )
            initial = {
                "schema_version": 1,
                "inventory": {
                    "baseline_head": root_sha,
                    "baseline_timestamp": self.manifest["inventory"]["baseline_timestamp"],
                    "tracked_file_count": 1,
                    "explicit_additions": ["scripts/file_metadata/manifest.json", "src/a.py"],
                    "excluded_untracked_paths": [],
                },
                "files": {
                    "README.md": record(
                        "README.md",
                        "Fixture root note records the isolated test repository purpose and baseline boundary.",
                        unknown,
                        unknown,
                    ),
                    "src/a.py": record(
                        "src/a.py",
                        "Fixture Python module prints one literal value and supplies a tracked body for metadata window verification.",
                        unknown,
                        unknown,
                    ),
                    "scripts/file_metadata/manifest.json": self_rec,
                },
            }
            git("add", "src/a.py")
            commit_manifest(initial, "add canonical fixture manifest and source")
            head()
            py = repo / "src" / "a.py"
            py.write_bytes(b"print(9)\n")
            git("add", "src/a.py")
            git("commit", "-qm", "pre-baseline body change")
            prebaseline_edit = head()
            py.write_bytes(b"print(1)\n")
            git("add", "src/a.py")
            git("commit", "-qm", "pre-baseline body revert")
            (repo / "src" / "copy.py").write_bytes(b"print(1)\n")
            git("add", "src/copy.py")
            git("commit", "-qm", "add unrelated identical-body path")
            copy_commit = head()
            history_head = head()
            # Now populate true Git provenance in a later snapshot. This commit
            # is the baseline manifest blob for two tested consecutive windows.
            base_manifest = json.loads(json.dumps(initial))
            for path in ("README.md", "src/a.py"):
                rule = self.policy.classify(path)
                kind, style, _ = mt._native(rule, path)
                ev = GitRepo(repo).path_provenance(
                    path,
                    subject=history_head,
                    style=style,
                    handling=rule["handling"],
                    file_kind=kind,
                )
                base_manifest["files"][path]["created"] = {
                    "value": ev.created.value,
                    "source": ev.created.source,
                }
                base_manifest["files"][path]["updated"] = {
                    "value": ev.updated.value,
                    "source": ev.updated.source,
                }
            copy_rule = self.policy.classify("src/copy.py")
            copy_kind, copy_style, _ = mt._native(copy_rule, "src/copy.py")
            copy_ev = GitRepo(repo).path_provenance(
                "src/copy.py",
                subject=history_head,
                style=copy_style,
                handling=copy_rule["handling"],
                file_kind=copy_kind,
            )
            base_manifest["files"]["src/copy.py"] = record(
                "src/copy.py",
                "Second fixture Python module has the same literal body but a separate Git identity for source-path rejection.",
                {"value": copy_ev.created.value, "source": copy_ev.created.source},
                {"value": copy_ev.updated.value, "source": copy_ev.updated.source},
            )
            base_manifest["inventory"]["explicit_additions"] = [
                "scripts/file_metadata/manifest.json",
                "src/a.py",
                "src/copy.py",
            ]
            self_kind, self_style, _ = mt._native(
                self.policy.classify("scripts/file_metadata/manifest.json"),
                "scripts/file_metadata/manifest.json",
            )
            self_ev = GitRepo(repo).path_provenance(
                "scripts/file_metadata/manifest.json",
                subject=history_head,
                style=self_style,
                handling="manifest-only",
                file_kind=self_kind,
            )
            base_manifest["files"]["scripts/file_metadata/manifest.json"]["created"] = {
                "value": self_ev.created.value,
                "source": self_ev.created.source,
            }
            commit_manifest(base_manifest, "record fixture provenance after introduction")
            baseline = head()
            previous, previous_oid, previous_raw = mt.load_anchored_previous(repo, baseline)
            self.assertEqual(previous, base_manifest)
            base_repo = GitRepo(repo)
            base_entry = base_repo.tree_inventory(baseline)["src/a.py"]
            py_rule = self.policy.classify("src/a.py")
            _, py_style, _ = mt._native(py_rule, "src/a.py")
            mt._verify_recorded_updated(
                base_repo,
                "src/a.py",
                previous["files"]["src/a.py"],
                base_entry,
                target_commit=baseline,
                rule=py_rule,
                kind="python",
                style=py_style,
            )
            bad_date = json.loads(json.dumps(previous["files"]["src/a.py"]))
            bad_date["updated"]["value"] = "2000-01-01"
            with self.assertRaisesRegex(mt.ManifestError, "UTC date"):
                mt._verify_recorded_updated(
                    base_repo,
                    "src/a.py",
                    bad_date,
                    base_entry,
                    target_commit=baseline,
                    rule=py_rule,
                    kind="python",
                    style=py_style,
                )
            bad_path = json.loads(json.dumps(previous["files"]["src/a.py"]))
            bad_path["updated"]["source"]["path"] = "README.md"
            with self.assertRaisesRegex(mt.ManifestError, "verified rename/history chain"):
                mt._verify_recorded_updated(
                    base_repo,
                    "src/a.py",
                    bad_path,
                    base_entry,
                    target_commit=baseline,
                    rule=py_rule,
                    kind="python",
                    style=py_style,
                )
            same_body_other_file = json.loads(json.dumps(previous["files"]["src/a.py"]))
            copy_date = subprocess.check_output(
                ["git", "-C", str(repo), "show", "-s", "--format=%cI", copy_commit], text=True
            ).strip()
            from datetime import datetime, timezone

            same_body_other_file["updated"] = {
                "value": datetime.fromisoformat(copy_date)
                .astimezone(timezone.utc)
                .date()
                .isoformat(),
                "source": {
                    "kind": "git-last-content-change",
                    "commit": copy_commit,
                    "path": "src/copy.py",
                    "reason": "same bytes at an unrelated path must not establish file identity",
                },
            }
            with self.assertRaisesRegex(
                mt.ManifestError, "not in Git follow history|verified rename/history chain"
            ):
                mt._verify_recorded_updated(
                    base_repo,
                    "src/a.py",
                    same_body_other_file,
                    base_entry,
                    target_commit=baseline,
                    rule=py_rule,
                    kind="python",
                    style=py_style,
                )
            tree_oid = subprocess.check_output(
                ["git", "-C", str(repo), "write-tree"], text=True
            ).strip()
            orphan = subprocess.check_output(
                ["git", "-C", str(repo), "commit-tree", tree_oid, "-m", "unrelated fixture source"],
                text=True,
            ).strip()
            nonancestor = json.loads(json.dumps(previous["files"]["src/a.py"]))
            nonancestor["updated"]["source"]["commit"] = orphan
            nonancestor["updated"]["source"]["path"] = "src/a.py"
            with self.assertRaisesRegex(mt.ManifestError, "not an ancestor"):
                mt._verify_recorded_updated(
                    base_repo,
                    "src/a.py",
                    nonancestor,
                    base_entry,
                    target_commit=baseline,
                    rule=py_rule,
                    kind="python",
                    style=py_style,
                )
            wrong_body_source = json.loads(json.dumps(previous["files"]["src/a.py"]))
            edit_date = subprocess.check_output(
                ["git", "-C", str(repo), "show", "-s", "--format=%cI", prebaseline_edit], text=True
            ).strip()
            from datetime import datetime, timezone

            wrong_body_source["updated"] = {
                "value": datetime.fromisoformat(edit_date)
                .astimezone(timezone.utc)
                .date()
                .isoformat(),
                "source": {
                    "kind": "git-last-content-change",
                    "commit": prebaseline_edit,
                    "path": "src/a.py",
                    "reason": "synthetic ancestor body edit with differing blob",
                },
            }
            with self.assertRaisesRegex(mt.ManifestError, "source body differs"):
                mt._verify_recorded_updated(
                    base_repo,
                    "src/a.py",
                    wrong_body_source,
                    base_entry,
                    target_commit=baseline,
                    rule=py_rule,
                    kind="python",
                    style=py_style,
                )

            # Window 1 has edit then revert. Commit an actual candidate registry
            # blob, then rebuild from that fixed subject and verify full history.
            py = repo / "src" / "a.py"
            py.write_bytes(b"print(2)\n")
            git("add", "src/a.py")
            git("commit", "-qm", "window one intermediate edit")
            intermediate = head()
            GitRepo(repo).tree_inventory(intermediate)["src/a.py"]
            py.write_bytes(b"print(1)\n")
            git("add", "src/a.py")
            git("commit", "-qm", "window one revert")
            provisional = mt.build_candidate_manifest(
                repo,
                previous,
                self.schema,
                self.policy_data,
                baseline=baseline,
                subject=head(),
                reviewed_additions={},
            )
            provisional["files"]["scripts/file_metadata/manifest.json"]["revision"] = "r2"
            commit_manifest(provisional, "window one candidate manifest")
            subject_one = head()
            candidate_one = mt.build_candidate_manifest(
                repo,
                previous,
                self.schema,
                self.policy_data,
                baseline=baseline,
                subject=subject_one,
                reviewed_additions={},
            )
            self.assertEqual(
                candidate_one["files"]["src/a.py"]["revision"],
                previous["files"]["src/a.py"]["revision"],
            )
            self.assertEqual(
                candidate_one["files"]["src/a.py"]["updated"],
                previous["files"]["src/a.py"]["updated"],
            )
            self.assertEqual(
                candidate_one,
                json.loads(
                    (repo / "scripts/file_metadata/manifest.json").read_text(encoding="utf-8")
                ),
            )
            mt.validate_manifest(
                repo, candidate_one, self.schema, self.policy_data, subject_one, verify_history=True
            )

            # Window 2 has no source change. The previous manifest is anchored
            # by the canonical blob in subject_one even though its own embedded
            # baseline_head describes the older initialization snapshot.
            second_previous, second_oid, second_raw = mt.load_anchored_previous(repo, subject_one)
            self.assertNotEqual(second_previous["inventory"]["baseline_head"], subject_one)
            provisional_two = mt.build_candidate_manifest(
                repo,
                second_previous,
                self.schema,
                self.policy_data,
                baseline=subject_one,
                subject=subject_one,
                reviewed_additions={},
            )
            provisional_two["files"]["scripts/file_metadata/manifest.json"]["revision"] = "r3"
            commit_manifest(provisional_two, "window two candidate manifest")
            subject_two = head()
            candidate_two = mt.build_candidate_manifest(
                repo,
                second_previous,
                self.schema,
                self.policy_data,
                baseline=subject_one,
                subject=subject_two,
                reviewed_additions={},
            )
            self.assertEqual(
                candidate_two["files"]["src/a.py"]["updated"],
                second_previous["files"]["src/a.py"]["updated"],
            )
            self.assertEqual(
                candidate_two["files"]["src/a.py"]["revision"],
                second_previous["files"]["src/a.py"]["revision"],
            )
            self.assertEqual(
                candidate_two,
                json.loads(
                    (repo / "scripts/file_metadata/manifest.json").read_text(encoding="utf-8")
                ),
            )
            mt.validate_manifest(
                repo, candidate_two, self.schema, self.policy_data, subject_two, verify_history=True
            )

            # A regular-file chmod increments the independent revision while
            # retaining the validated body update evidence.
            third_previous, _, _ = mt.load_anchored_previous(repo, subject_two)
            py.chmod(0o755)
            git("add", "src/a.py")
            git("commit", "-qm", "window three chmod only")
            provisional_three = mt.build_candidate_manifest(
                repo,
                third_previous,
                self.schema,
                self.policy_data,
                baseline=subject_two,
                subject=head(),
                reviewed_additions={},
            )
            provisional_three["files"]["scripts/file_metadata/manifest.json"]["revision"] = (
                f"r{int(third_previous['files']['scripts/file_metadata/manifest.json']['revision'][1:]) + 1}"
            )
            commit_manifest(provisional_three, "window three candidate manifest")
            subject_three = head()
            candidate_three = mt.build_candidate_manifest(
                repo,
                third_previous,
                self.schema,
                self.policy_data,
                baseline=subject_two,
                subject=subject_three,
                reviewed_additions={},
            )
            self.assertEqual(candidate_three["files"]["src/a.py"]["revision"], "r2")
            self.assertEqual(
                candidate_three["files"]["src/a.py"]["updated"],
                third_previous["files"]["src/a.py"]["updated"],
            )
            mt.validate_manifest(
                repo,
                candidate_three,
                self.schema,
                self.policy_data,
                subject_three,
                verify_history=True,
            )

            # Caller-supplied prior JSON cannot replace the baseline blob.
            forged = json.loads(json.dumps(second_previous))
            forged["files"]["src/a.py"]["updated"]["source"]["path"] = "README.md"
            with self.assertRaisesRegex(
                mt.ManifestError, "differs from canonical baseline Git blob"
            ):
                mt.validate_manifest(
                    repo,
                    candidate_two,
                    self.schema,
                    self.policy_data,
                    subject_two,
                    verify_history=True,
                    previous_manifest=forged,
                )
            fake_file = repo.parent / (repo.name + "-forged-previous.json")
            try:
                fake_file.write_bytes(second_raw + b" ")
                with self.assertRaisesRegex(
                    mt.ManifestError, "bytes differ from canonical baseline Git blob"
                ):
                    mt.validate_manifest(
                        repo,
                        candidate_two,
                        self.schema,
                        self.policy_data,
                        subject_two,
                        verify_history=True,
                        previous_manifest_path=fake_file,
                    )
            finally:
                fake_file.unlink(missing_ok=True)

    def test_manifest_self_helper_is_exact(self):
        self.assertEqual(manifest_self_updated().value, "unknown")
        with self.assertRaises(GitInventoryError):
            manifest_self_updated("other.json")


class MetadataRefreshTests(unittest.TestCase):
    SOURCE = "scripts/fixture source.py"
    DATA = "scripts/fixture-data.json"
    DELETED = "scripts/deleted.py"
    MANIFEST = "scripts/file_metadata/manifest.json"
    SCHEMA = "scripts/file_metadata/schema.json"
    POLICY = "scripts/file_metadata/policy.json"

    def setUp(self):
        fixture = tempfile.TemporaryDirectory(prefix="file-meta-refresh-")
        self.addCleanup(fixture.cleanup)
        self.repo = Path(fixture.name)
        self.git("init", "-q")
        self.git("config", "user.name", "Fixture")
        self.git("config", "user.email", "fixture@example.invalid")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.autocrlf", "false")
        (self.repo / self.MANIFEST).parent.mkdir(parents=True)
        for path in (self.SCHEMA, self.POLICY):
            (self.repo / path).write_bytes((REPO / path).read_bytes())
        self.source = self.repo / self.SOURCE
        self.source.write_bytes(
            b"#!/usr/bin/env python3\r\n# coding: utf-8\r\n"
            b"print('initial')\r\n# Updated: 2025-01-01\r\n# Revision: r1\r\n"
        )
        (self.repo / self.DATA).write_bytes(b'{"value":1}\n')
        (self.repo / self.DELETED).write_bytes(b"print('only in baseline')\n")
        (self.repo / self.MANIFEST).write_bytes(b"{}\n")
        introduction = self.commit("Introduce fixture files", "2025-01-01")

        reviewed = mt.load_json(REPO / self.MANIFEST)["files"]
        policy = mt.Policy(mt.load_json(self.repo / self.POLICY))
        inventory = GitRepo(self.repo)
        files = {}
        for path in (self.SOURCE, self.DATA, self.DELETED, self.MANIFEST, self.SCHEMA, self.POLICY):
            record = deepcopy(
                reviewed.get(path, reviewed["scripts/file_metadata/test_manifest_tool.py"])
            )
            if path in (self.SOURCE, self.DELETED):
                record["purpose"] = (
                    f"Provides the tracked Python fixture for refresh testing at {path}."
                )
            if path == self.DATA:
                record = deepcopy(reviewed[self.SCHEMA])
                record["purpose"] = (
                    "Stores a strict JSON fixture to exercise manifest-only metadata refresh."
                )
                record["exception"].update(
                    source=path, reason=f"{path} must remain valid strict JSON."
                )
            rule = policy.classify(path)
            kind, style, _ = mt._native(rule, path)
            evidence = inventory.path_provenance(
                path, subject=introduction, style=style, handling=rule["handling"], file_kind=kind
            )
            updated = manifest_self_updated() if path == self.MANIFEST else evidence.updated
            record.update(
                created={"value": evidence.created.value, "source": evidence.created.source},
                updated={"value": updated.value, "source": updated.source},
                revision="r1",
            )
            files[path] = record

        self.original_manifest = {
            "schema_version": 1,
            "inventory": {
                "baseline_head": introduction,
                "baseline_timestamp": "2025-01-01T12:00:00+00:00",
                "tracked_file_count": len(files),
                "explicit_additions": [],
                "excluded_untracked_paths": [],
            },
            "files": files,
        }
        (self.repo / self.MANIFEST).write_text(
            json.dumps(self.original_manifest, ensure_ascii=False, indent=2) + "\n",
            encoding="utf-8",
        )
        self.source.write_bytes(
            insert_header(
                self.source.read_bytes(),
                files[self.SOURCE],
                style=STYLES["hash"],
                handling="header-and-manifest",
                file_kind="python",
                mode="100644",
            )
        )
        self.base = self.commit("Review fixture attribution and install the mirror", "2025-01-02")
        self.subject_source = self.source.read_bytes().replace(
            b"print('initial')", b"print('edited')"
        )
        self.source.write_bytes(self.subject_source)
        (self.repo / self.DATA).write_bytes(b'{"value":2}\n')
        self.content_commit = self.commit("Edit the Python and JSON fixtures", "2025-02-03")
        (self.repo / self.DELETED).unlink()
        self.subject = self.commit("Remove the old source", "2025-02-04")

    def git(self, *args, data=None, env=None):
        return subprocess.run(
            ["git", "-C", str(self.repo), *args],
            input=data,
            env=env,
            check=True,
            capture_output=True,
        ).stdout

    def commit(self, message, day):
        stamp = f"{day}T12:00:00+00:00"
        self.git("add", "-A")
        self.git(
            "commit",
            "-qm",
            message,
            env={**os.environ, "GIT_AUTHOR_DATE": stamp, "GIT_COMMITTER_DATE": stamp},
        )
        return self.git("rev-parse", "HEAD").decode("ascii").strip()

    def test_refresh_preview_uses_pinned_commits_without_writing(self):
        patch = mt.refresh_metadata(self.repo, self.base, self.subject)
        self.assertTrue(patch)
        self.git("apply", "--check", "-", data=patch)
        self.assertEqual(self.git("status", "--porcelain"), b"")

        self.git("checkout", "--quiet", "--detach", self.base)
        local_edit = b"print('dirty worktree')\n"
        self.source.write_bytes(local_edit)
        before = self.git("status", "--porcelain")
        self.assertEqual(mt.refresh_metadata(self.repo, self.base, self.subject), patch)
        self.assertEqual(self.git("status", "--porcelain"), before)
        self.assertEqual(self.source.read_bytes(), local_edit)

    def test_refresh_apply_updates_body_provenance_and_existing_mirror(self):
        patch = mt.refresh_metadata(self.repo, self.base, self.subject)
        self.assertEqual(mt.refresh_metadata(self.repo, self.base, self.subject, apply=True), patch)
        self.assertEqual(self.git("rev-parse", "HEAD").decode("ascii").strip(), self.subject)
        self.assertEqual(self.git("diff", "--cached", "--name-only"), b"")
        self.assertEqual(
            set(self.git("diff", "--name-only", "-z").decode("utf-8").split("\0")[:-1]),
            {self.MANIFEST, self.SOURCE},
        )
        self.assertEqual(
            self.source.read_bytes(),
            self.subject_source.replace(
                b"# Updated: 2025-01-01\r\n", b"# Updated: 2025-02-03\r\n", 1
            ).replace(b"# Revision: r1\r\n", b"# Revision: r2\r\n", 1),
        )
        self.assertEqual((self.repo / self.DATA).read_bytes(), b'{"value":2}\n')

        manifest = mt.load_json(self.repo / self.MANIFEST)
        mt.validate_schema(manifest, mt.load_json(self.repo / self.SCHEMA))
        for path in (self.SOURCE, self.DATA):
            record = manifest["files"][path]
            self.assertEqual(record["revision"], "r2")
            self.assertEqual(record["updated"]["value"], "2025-02-03")
            self.assertEqual(record["updated"]["source"]["kind"], "git-last-content-change")
            self.assertEqual(record["updated"]["source"]["commit"], self.content_commit)
            self.assertEqual(record["updated"]["source"]["path"], path)
            self.assertEqual(
                {key: value for key, value in record.items() if key not in {"revision", "updated"}},
                {
                    key: value
                    for key, value in self.original_manifest["files"][path].items()
                    if key not in {"revision", "updated"}
                },
            )
        self.assertNotIn(self.DELETED, manifest["files"])

    def test_refresh_apply_rejects_a_clean_wrong_head(self):
        self.git("checkout", "--quiet", "--detach", self.base)
        with self.assertRaises(mt.ManifestError):
            mt.refresh_metadata(self.repo, self.base, self.subject, apply=True)
        self.assertEqual(self.git("status", "--porcelain"), b"")

    def test_refresh_apply_rejects_uncommitted_changes(self):
        untracked = self.repo / "local.txt"
        untracked.write_bytes(b"keep local work\n")
        before = self.git("status", "--porcelain")
        with self.assertRaises(mt.ManifestError):
            mt.refresh_metadata(self.repo, self.base, self.subject, apply=True)
        self.assertEqual(self.git("status", "--porcelain"), before)
        self.assertEqual(untracked.read_bytes(), b"keep local work\n")

    def test_refresh_rejects_mode_changes_hidden_by_git_status(self):
        self.git("config", "core.filemode", "false")
        self.source.chmod(0o755)
        self.assertEqual(self.git("status", "--porcelain"), b"")
        with self.assertRaisesRegex(mt.ManifestError, "worktree bytes or mode"):
            mt.refresh_metadata(self.repo, self.base, self.subject, apply=True)
        self.assertTrue(self.source.stat().st_mode & 0o111)

    def test_refresh_rejects_body_changes_hidden_by_assume_unchanged(self):
        self.git("update-index", "--assume-unchanged", "--", self.SOURCE)
        local = self.subject_source.replace(b"print('edited')", b"print('local')")
        self.source.write_bytes(local)
        self.assertEqual(self.git("status", "--porcelain"), b"")
        with self.assertRaisesRegex(mt.ManifestError, "worktree bytes or mode"):
            mt.refresh_metadata(self.repo, self.base, self.subject, apply=True)
        self.assertEqual(self.source.read_bytes(), local)

    def test_refresh_rejects_same_name_recreated_in_history(self):
        self.source.unlink()
        self.commit("Delete the old source identity", "2025-02-05")
        self.source.write_bytes(self.subject_source.replace(b"print('edited')", b"print('new')"))
        subject = self.commit("Create a different source with the same name", "2025-02-06")
        with self.assertRaisesRegex(mt.ManifestError, "interrupted file identity"):
            mt.refresh_metadata(self.repo, self.base, subject)

    def test_refresh_rejects_a_new_path_without_a_reviewed_record(self):
        new_path = "scripts/unreviewed path.py"
        (self.repo / new_path).write_bytes(b"print('new unreviewed code')\n")
        subject = self.commit("Track an unreviewed path", "2025-02-05")
        with self.assertRaises(mt.ManifestError) as rejected:
            mt.refresh_metadata(self.repo, self.base, subject, apply=True)
        self.assertIn(new_path, str(rejected.exception))
        self.assertEqual(self.git("status", "--porcelain"), b"")

    def test_refresh_updates_a_reviewed_addition_edited_again_before_merge(self):
        path = "scripts/reviewed addition.py"
        source = self.repo / path
        body = b"print('initial addition')\n"
        source.write_bytes(body)
        introduced = self.commit("Introduce the added source", "2025-02-05")
        provenance = GitRepo(self.repo).path_provenance(path, subject=introduced)
        manifest_path = self.repo / self.MANIFEST
        manifest = mt.load_json(manifest_path)
        record = deepcopy(manifest["files"][self.SOURCE])
        record.update(
            created=provenance.created.__dict__, updated=provenance.updated.__dict__, revision="r1"
        )
        manifest["files"][path] = record
        manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n")
        source.write_bytes(
            insert_header(
                body,
                record,
                style=STYLES["hash"],
                handling="header-and-manifest",
                file_kind="python",
                mode="100644",
            )
        )
        self.commit("Record reviewed attribution", "2025-02-06")
        edited = source.read_bytes().replace(b"'initial addition'", b"'edited addition'")
        source.write_bytes(edited)
        subject = self.commit("Edit the published candidate addition", "2025-02-07")

        mt.refresh_metadata(self.repo, self.base, subject, apply=True)
        refreshed = mt.load_json(manifest_path)["files"][path]
        self.assertEqual(refreshed["created"], record["created"])
        self.assertEqual(refreshed["updated"]["source"]["commit"], subject)
        self.assertEqual(refreshed["revision"], "r1")
        self.assertEqual(
            source.read_bytes(), edited.replace(b"Updated: 2025-02-05", b"Updated: 2025-02-07")
        )

    def test_refresh_is_idempotent_after_committing_the_patch(self):
        mt.refresh_metadata(self.repo, self.base, self.subject, apply=True)
        refreshed = self.commit("Apply metadata refresh", "2025-02-05")
        self.assertEqual(mt.refresh_metadata(self.repo, self.base, refreshed, apply=True), b"")
        self.assertEqual(self.git("status", "--porcelain"), b"")

    def test_refresh_mode_change_preserves_reviewed_updated_provenance(self):
        mt.refresh_metadata(self.repo, self.base, self.subject, apply=True)
        refreshed = self.commit("Apply metadata refresh", "2025-02-05")
        reviewed = mt.load_json(self.repo / self.MANIFEST)["files"][self.SOURCE]
        body = self.source.read_bytes()
        self.source.write_bytes(body.replace(b"print('edited')", b"print('temporary')"))
        self.commit("Temporarily edit the source", "2025-02-06")
        self.source.write_bytes(body)
        self.commit("Revert the temporary edit", "2025-02-07")
        self.source.chmod(0o755)
        subject = self.commit("Change only the executable bit", "2025-02-08")

        mt.refresh_metadata(self.repo, refreshed, subject, apply=True)
        record = mt.load_json(self.repo / self.MANIFEST)["files"][self.SOURCE]
        self.assertEqual(record["revision"], "r3")
        self.assertEqual(record["updated"], reviewed["updated"])
        self.assertEqual(
            self.source.read_bytes(), body.replace(b"# Revision: r2\r\n", b"# Revision: r3\r\n", 1)
        )


if __name__ == "__main__":
    unittest.main(verbosity=2)
