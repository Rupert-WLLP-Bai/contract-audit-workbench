# File metadata (manifest mirror):
# Purpose: Guards local restore verification coverage for migration tables and legacy captures.
# Author: Bai Junhao <baijunhao@cq.chinamobile.com>
# Contact: +86 13617696321
# Created: 2026-11-27
# Updated: 2026-11-27
# Revision: r1
# Copyright: See LICENSE
# End file metadata.

"""Check migration declarations against the local restore verification inventory."""

import contextlib
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import re
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location(
    "local_restore", ROOT / "deployments/scripts/restore-local.py"
)
RESTORE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(RESTORE)


def declared_tables(sql_sources):
    pattern = re.compile(
        r"\bCREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?"
        r"(?:\{\{SCHEMA\}\}\.)?([a-z_][a-z_0-9]*)",
        re.IGNORECASE,
    )
    return {name.lower() for source in sql_sources for name in pattern.findall(source)}


def migration_sources():
    return [
        path.read_text(encoding="utf-8")
        for path in sorted((ROOT / "internal/store/migrations").glob("*.sql"))
    ]


class RestoreInventoryTest(unittest.TestCase):
    def test_legacy_inventory_matches_original_head(self):
        self.assertEqual(len(RESTORE.LEGACY_TABLES), 35)
        digest = hashlib.sha256("\n".join(RESTORE.LEGACY_TABLES).encode()).hexdigest()
        self.assertEqual(digest, "71b4b824b4d96a3a1d421553ff5414fc82b83d37e39f2f3eb650f0f4c9dd94ea")

    def test_all_migration_tables_are_verified(self):
        declared = declared_tables(migration_sources())
        self.assertTrue(declared)
        self.assertEqual(declared - set(RESTORE.TABLES), set())
        # The ledger is created in Go, not by a migration file.
        self.assertEqual(set(RESTORE.TABLES) - declared, {"schema_migrations"})
        self.assertEqual(len(RESTORE.TABLES), len(set(RESTORE.TABLES)))

    def test_removing_each_migration_table_is_detected(self):
        declared = declared_tables(migration_sources())
        for table in declared:
            with self.subTest(table=table):
                self.assertEqual(declared - (set(RESTORE.TABLES) - {table}), {table})

    def test_future_migration_without_catalog_update_is_detected(self):
        declared = declared_tables([*migration_sources(), "CREATE TABLE future_business (id int);"])
        self.assertEqual(declared - set(RESTORE.TABLES), {"future_business"})

    def test_legacy_and_current_captures_verify_exact_recorded_scope(self):
        for scope, inventory in (("legacy", RESTORE.LEGACY_TABLES), ("current", RESTORE.TABLES)):
            with self.subTest(scope=scope):
                evidence = {name: {"rows": 0, "sha256": "0" * 64} for name in inventory}
                evidence["cases"] = {"absent": True}
                manifest = {
                    "source": {
                        "env": "private",
                        "dsn": {"host": "localhost", "port": "5432", "database": "source"},
                        "selected_identity": {
                            "host": "localhost",
                            "port": "5432",
                            "name": "source",
                        },
                        "snapshot": {
                            "tables": evidence,
                            "relationships": dict.fromkeys(RESTORE.ORPHAN_CHECKS, 0),
                        },
                    },
                    "destination": {"db": "restored"},
                    "objects": {"referenced": {"local": ["a" * 64], "remote": []}},
                }
                selected = {"host": "localhost", "port": "5432", "name": "source", "dsn": "dsn"}
                args = mock.Mock(postgres_image="", pg_container="")
                with (
                    mock.patch.object(Path, "read_text", return_value=json.dumps(manifest)),
                    mock.patch.object(Path, "mkdir"),
                    mock.patch.object(Path, "write_text") as write,
                    mock.patch.object(RESTORE, "load_private_env", return_value={}),
                    mock.patch.object(RESTORE, "select_source", return_value=selected),
                    mock.patch.object(RESTORE, "safe_schema", return_value="public"),
                    mock.patch.object(RESTORE, "docker_cli", return_value="docker"),
                    mock.patch.object(
                        RESTORE, "dsn_parts", return_value=("", "localhost", "5432", "u", "p")
                    ),
                    mock.patch.object(RESTORE, "resolve_pg", return_value=object()),
                    mock.patch.object(
                        RESTORE, "hash_table_set", return_value=evidence
                    ) as hash_tables,
                    mock.patch.object(
                        RESTORE,
                        "evaluate_relationships",
                        return_value=dict.fromkeys(RESTORE.ORPHAN_CHECKS, 0),
                    ),
                    mock.patch.object(RESTORE, "build_s3_client", return_value=(None, "")),
                    mock.patch.object(RESTORE, "verify_destination_bytes", return_value=([], {})),
                    mock.patch.object(RESTORE, "verify_object_layout", return_value=([], {})),
                    mock.patch.object(RESTORE, "verify_reports", return_value=([], {})),
                    mock.patch.object(RESTORE, "exercise_permissions", return_value=([], {})),
                    mock.patch.object(RESTORE.Recorder, "flush"),
                    contextlib.redirect_stdout(io.StringIO()) as stdout,
                ):
                    result = RESTORE.run_verify_only(Path("capture.json"), args)
                self.assertEqual(result, 0)
                self.assertEqual(hash_tables.call_args.args[-1], inventory)
                summary = json.loads(stdout.getvalue())
                self.assertEqual(
                    (summary["table_scope"], summary["tables_captured"]), (scope, len(inventory))
                )
                saved = json.loads(write.call_args.args[0])
                self.assertEqual(saved["checked"]["tables_compared"], len(inventory))
                self.assertEqual(saved["checked"]["table_scope"], scope)

    def test_legacy_comparison_detects_changed_row_digest(self):
        recorded = {name: {"rows": 1, "sha256": "0" * 64} for name in RESTORE.LEGACY_TABLES}
        pg = mock.Mock()
        pg.table_exists.return_value = True
        pg.hash_rows.return_value = (1, "0" * 64)
        pg.hash_rows.side_effect = lambda database, schema, table, snapshot: (
            1,
            ("1" if table == "cases" else "0") * 64,
        )
        observed = RESTORE.hash_table_set(pg, "db", "public", None, RESTORE.LEGACY_TABLES)
        self.assertEqual(len(observed), 35)
        self.assertEqual(len(RESTORE.compare_identities(recorded, observed)), 1)
        self.assertIn("cases", RESTORE.compare_identities(recorded, observed)[0])

    def test_incomplete_and_malformed_capture_is_refused(self):
        valid = {name: {"rows": 0, "sha256": "0" * 64} for name in RESTORE.LEGACY_TABLES}
        for bad in (
            {name: entry for name, entry in valid.items() if name != "cases"},
            {**valid, "cases": {}},
            {**valid, "cases": {"rows": 0, "sha256": "bad"}},
            {**valid, "cases": {"absent": False}},
            {**valid, "cases": {"absent": 1}},
        ):
            manifest = {
                "source": {
                    "env": "private",
                    "dsn": "captured",
                    "snapshot": {
                        "tables": bad,
                        "relationships": dict.fromkeys(RESTORE.ORPHAN_CHECKS, 0),
                    },
                },
                "destination": {"db": "restore"},
                "objects": {"referenced": {"local": ["a" * 64], "remote": []}},
            }
            with (
                mock.patch.object(Path, "read_text", return_value=json.dumps(manifest)),
                mock.patch.object(RESTORE, "load_private_env") as load,
                contextlib.redirect_stderr(io.StringIO()) as stderr,
            ):
                result = RESTORE.run_verify_only(Path("legacy.json"), object())
            self.assertEqual(result, 2)
            self.assertIn("REFUSED", stderr.getvalue())
            load.assert_not_called()

    def test_row_hash_stream_does_not_record_row_stdout(self):
        secret_row = b'{"contract":"private contract text"}\n'
        process = mock.Mock()
        process.stdout = mock.Mock()
        process.stderr = io.BytesIO(b"")
        process.wait.return_value = 0
        recorder = RESTORE.Recorder(None, set())
        pg = RESTORE.PgAccess(
            recorder, "docker", None, False, "", "localhost", "5432", "user", "password"
        )
        with (
            mock.patch.object(pg, "primary_key", return_value="id"),
            mock.patch.object(RESTORE.subprocess, "Popen", return_value=process),
            mock.patch.object(RESTORE.select, "select", return_value=([process.stdout], [], [])),
            mock.patch.object(RESTORE.os, "read", side_effect=[secret_row, b""]),
        ):
            count, _digest = pg.hash_rows("db", "public", "cases", None)
        self.assertEqual(count, 1)
        self.assertNotIn(secret_row.decode().strip(), json.dumps(recorder.records))
        self.assertEqual(recorder.records[0]["stdout_tail"], "")


if __name__ == "__main__":
    unittest.main()
