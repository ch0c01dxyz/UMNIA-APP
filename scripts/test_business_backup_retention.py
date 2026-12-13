import contextlib
import hashlib
import io
import json
import tempfile
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import business_online_backup as backup


class RetentionTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.vault = Path(temp.name)
        self.repo = "test/qa"
        self.source = {"cluster_database": "123:45", "database": "qa", "recipient": "key"}
        self.args = SimpleNamespace(admin_user="reader", admin_container=None, admin_port=5432)
        self.releases = {}
        self.deleted = []
        self.days = "7"
        self.run = self.enterContext(patch.object(backup, "run", side_effect=self.command))
        self.output = self.enterContext(contextlib.redirect_stdout(io.StringIO()))
        self.enterContext(contextlib.redirect_stderr(io.StringIO()))

    def command(self, *args):
        if args[0] == "psql":
            self.assertIn("127.0.0.1", args)
            self.assertIn("SELECT admin_backup_policy.retention_days()", args)
            return self.days
        if "--method" in args:
            self.assertEqual(args[:4], ("gh", "api", "--method", "DELETE"))
            self.deleted.append(args[-1])
            return ""
        tag = args[-1].split("/")[-1]
        return json.dumps(self.releases[tag])

    def receipt(self, days, source=None):
        created = datetime.now(timezone.utc) - timedelta(days=days)
        asset_id = len(self.releases) + 1
        tag = created.strftime("business-%Y%m%dT%H%M%SZ-") + f"{asset_id:012x}"
        sha = hashlib.sha256(tag.encode()).hexdigest()
        asset = {"id": asset_id, "name": backup.ASSET, "state": "uploaded", "digest": "sha256:" + sha,
                 "created_at": created.isoformat()}
        self.releases[tag] = {"tag_name": tag, "draft": False, "id": asset_id + 100, "assets": [asset]}
        record = {"tag": tag, "repository": self.repo, "source": source or self.source, "sha256": sha,
                  "verified_asset": backup.release_asset(self.repo, tag, sha)}
        (self.vault / (tag + ".json")).write_text(json.dumps(record))
        return record

    def test_only_matching_expired_asset_removed(self):
        old = self.receipt(10)
        self.receipt(1)
        foreign = self.receipt(20, dict(self.source, recipient="other"))
        changed = self.receipt(30)
        self.releases[changed["tag"]]["assets"][0]["digest"] = "other"
        extra = self.receipt(8)
        self.releases[extra["tag"]]["assets"].append({})
        missing = self.receipt(22)
        self.releases[missing["tag"]]["assets"] = []
        # A pre-retention receipt has no source scope or verified GitHub asset.
        (self.vault / (foreign["tag"] + ".json")).write_text(json.dumps({"repository": self.repo, "sha256": "a"*64}))
        self.receipt(9, dict(self.source, cluster_database="333:40"))
        anchor = self.receipt(0)
        backup.prune(self.args, self.repo, self.vault, self.source)
        self.assertEqual(self.output.getvalue().strip(), old["tag"])
        self.assertFalse(self.deleted)
        backup.prune(self.args, self.repo, self.vault, self.source, anchor)
        self.assertEqual(self.deleted, [f"repos/{self.repo}/releases/assets/1"])
        self.assertTrue((self.vault / (old["tag"] + ".json")).exists())

    def test_policy_change_or_anchor_loss_protects_existing_assets(self):
        self.receipt(10)
        anchor = self.receipt(0)
        with patch.object(backup, "policy_days", side_effect=[7, 90]):
            backup.prune(self.args, self.repo, self.vault, self.source, anchor)
        self.releases[anchor["tag"]]["assets"] = []
        with self.assertRaises(RuntimeError):
            backup.prune(self.args, self.repo, self.vault, self.source, anchor)
        self.assertFalse(self.deleted)

    def test_policy_failure_or_recent_interval_protects_all(self):
        self.receipt(14)
        # Even if the host clock runs ten days ahead of GitHub, the two assets
        # are only four days apart and the older one is within the policy.
        anchor = self.receipt(10)
        backup.prune(self.args, self.repo, self.vault, self.source, anchor)
        self.days = "0"
        with self.assertRaises(ValueError):
            backup.prune(self.args, self.repo, self.vault, self.source, anchor)
        self.assertFalse(self.deleted)
