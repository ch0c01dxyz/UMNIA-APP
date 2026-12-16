import base64
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch
import uuid

import umnia_management_broker as broker


class BrokerTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name).resolve()
        (self.root / "in").mkdir()
        (self.root / "out").mkdir()
        mock = patch.object(subprocess, "run")
        self.run_db = mock.start()
        self.addCleanup(mock.stop)
        self.argv = broker.command("business", "umnia_broker_pilot", "business-db")
        self.rid = str(uuid.uuid4())
        self.req = dict(request_id=self.rid, actor=str(uuid.uuid4()), action="list_users", page=1)
        self.input = self.root / "in" / (self.rid + ".json")
        self.output = self.root / "out" / self.input.name

    def submit(self, raw=None, age=0):
        self.output.unlink(missing_ok=True)
        self.input.write_bytes(json.dumps(self.req).encode() if raw is None else raw)
        t = time.time() - age
        os.utime(self.input, (t, t))
        broker.poll(self.root, self.argv)
        self.assertFalse(self.input.exists())
        self.assertEqual(list(self.output.parent.iterdir()), [self.output])
        return json.loads(self.output.read_bytes())

    def test_review_order(self):
        del self.req["page"]
        self.req.update(action="review_order", target=str(uuid.uuid4()), reason="QA proof",
                        payload=dict(id=str(uuid.uuid4()), revision="a"*32, decision="approve"))
        self.run_db.return_value.stdout = b'{"ok":true}'
        self.assertEqual(self.submit(), {"ok": True})
        self.req["payload"]["amount"] = "1"
        self.assertEqual(self.submit(), {"error": True})
        self.assertEqual(self.run_db.call_count, 1)

    def test_subscription_report(self):
        del self.req["page"]
        self.req.update(action="store",payload=dict(kind="subscriptions",page="1",days="30",as_of="2026-12-17T00:00:00Z"))
        row = dict(module="finance.basic",label="QA",customer="qa@example.test",valid_until="2026-12-18T00:00:00Z")
        report = dict(active=1,expiring=1,sales=[dict(module="finance.basic",purchases=2,income="19000")])
        reply = dict(subscriptions=report,records=[row],more=False)
        self.run_db.return_value.stdout = json.dumps(reply).encode()
        self.assertEqual(self.submit(),reply)
        row["key_ref"]="invalid"
        self.run_db.return_value.stdout = json.dumps(reply).encode()
        self.assertEqual(self.submit(),{"error":True})

    def test_analytics(self):
        del self.req["page"]
        self.req.update(action="analytics", days=1)
        item = dict(category="ai", feature="", events=4, businesses=2)
        model = dict(model="test:free",service="managed",requests=4,businesses=2,reported=2,tokens="200")
        reply = dict(models=[model],usage=[item], as_of="2026-12-16T00:00:00Z", businesses=2, daily=[dict(day="2026-12-16",ai_requests=4,events=4,businesses=2,receipts=1,income="10000")])
        self.run_db.return_value.stdout = json.dumps(reply).encode()
        self.assertEqual(self.submit(), reply)
        for patch in (dict(prompt="hidden"),dict(model="sk-private"),dict(reported=5),dict(tokens=-1)):
            self.run_db.return_value.stdout = json.dumps(dict(reply,models=[dict(model,**patch)])).encode()
            self.assertEqual(self.submit(), {"error": True})
        self.req["days"] = 0
        self.assertEqual(self.submit(), {"error": True})
        self.req["days"] = 1
        item["workspace_id"] = self.rid
        self.run_db.return_value.stdout = json.dumps(reply).encode()
        self.assertEqual(self.submit(), {"error": True})

    def test_transport(self):
        self.req["search"] = "Nur' Aini"
        reply = dict(items=[dict(id=self.rid, label="Nur", version="a"*32,
                                 blocked=False, sessions=1)], more=False)
        self.run_db.return_value.stdout = json.dumps(reply).encode()
        self.assertEqual(self.submit(), reply)
        args, kwargs = self.run_db.call_args
        self.assertEqual(args[0][:3], ["docker", "exec", "-i"])
        self.assertIn("business-db", args[0])
        self.assertNotIn("Nur", str(args))
        self.assertNotIn(b"Nur", kwargs["input"])
        self.assertIn(base64.b64encode(json.dumps(self.req).encode()), kwargs["input"])
        self.assertIn(b"statement_timeout", kwargs["input"])
        self.assertFalse(kwargs.get("shell"))
        self.assertEqual(kwargs["timeout"], 3)
        self.assertEqual(kwargs["stderr"], subprocess.DEVNULL)
        self.input.write_text(json.dumps(self.req))
        broker.poll(self.root, self.argv)
        self.run_db.assert_called_once()
        self.assertFalse(self.input.exists())
        os.utime(self.output, (1, 1))
        broker.poll(self.root, self.argv)
        self.assertFalse(self.output.exists())

    def test_commerce(self):
        del self.req["page"]
        self.req.update(action="store", payload={"kind":"catalog","page":"1"})
        self.run_db.return_value.stdout=b'{"records":[],"more":false}'
        self.assertEqual(self.submit(), {"records":[], "more":False})
        self.req.update(action="register_module", reason="QA review", payload={"module":"salon.basic"})
        self.run_db.return_value.stdout=b'{"ok":true}'
        self.assertEqual(self.submit(), {"ok":True})
        self.req.update(action="pay")
        self.assertEqual(self.submit(), {"error":True})
        self.req.update(target=self.rid,payload={"amount":"9000","revision":"a"*32})
        self.assertEqual(self.submit(), {"ok":True})

    def test_actions(self):
        self.run_db.return_value.stdout = b'{"items":[],"more":false}'
        self.req["action"] = "list_apps"
        self.assertEqual(self.submit(), dict(items=[], more=False))
        del self.req["page"]
        self.req.update(target=self.rid, reason="Account review", version="a"*32)
        for action in broker.USERS | broker.MODULES:
            self.req["action"] = action
            if action in broker.MODULES:
                self.req["module"] = "rental"
            else:
                self.req.pop("module", None)
            self.run_db.return_value.stdout = b'{"ok":false}'
            self.assertEqual(self.submit(), {"ok": False})

    def test_rejection(self):
        for change in [dict(request_id="x"), dict(actor="x"), dict(page=True),
                       dict(module="x"), dict(search="a\n"), dict(search="a"*129),
                       dict(page=0), dict(action="pause_module"), dict(extra=True)]:
            self.assertEqual(self.submit(json.dumps(self.req | change).encode()), {"error": True})
        for bad in [b"{", b"x"*4097, b'{"page":1,' + json.dumps(self.req).encode()[1:]]:
            self.assertEqual(self.submit(bad), {"error": True})
        for age in (5, -10):
            self.assertEqual(self.submit(age=age), {"error": True})
        self.run_db.assert_not_called()

    def test_offline_and_invalid_result(self):
        for exc in [FileNotFoundError(), subprocess.TimeoutExpired("psql", 3),
                    subprocess.CalledProcessError(1, "psql", stderr=b"private")]:
            self.run_db.side_effect = exc
            self.assertEqual(self.submit(), {"error": True})
        self.run_db.side_effect = None
        for bad in [b"{", b"x"*32769, b'{"ok":true}', b'{"items":[{}],"more":false}',
                    b'{"items":[],"more":false,"private":true}']:
            self.run_db.return_value.stdout = bad
            self.assertEqual(self.submit(), {"error": True})
        self.assertEqual(self.run_db.call_count, 8)

    def test_ignore_invalid_names_and_hardlinks(self):
        other = self.root / "in" / "other.json"
        other.write_text(json.dumps(self.req))
        os.link(other, self.input)
        broker.poll(self.root, self.argv)
        self.assertTrue(other.exists())
        self.assertEqual(self.output.read_bytes(), broker.ERROR)
        self.run_db.assert_not_called()

    def test_link(self):
        try:
            self.input.symlink_to(self.root / "other")
        except OSError as error:
            self.skipTest(str(error))
        broker.poll(self.root, self.argv)
        self.run_db.assert_not_called()
        self.assertFalse(self.output.exists())

    def test_arguments(self):
        user = "umnia_broker_pilot"
        self.assertEqual(broker.command("business", user, None)[0], "psql")
        for args in [("business", "postgres", None), ("host=example", user, None),
                     ("business", user, "-e")]:
            with self.assertRaises(ValueError):
                broker.command(*args)
        with self.assertRaises(ValueError):
            broker.directories(Path("."))


if __name__ == "__main__":
    unittest.main()
