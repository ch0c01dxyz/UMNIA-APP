"""Local Admin queue worker. Run one instance from a protected service account."""
import argparse
import base64
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile
import time
import uuid

ID = re.compile(r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}")
MODULE = re.compile(r"[a-z][a-z0-9_.-]{0,79}")
VERSION = re.compile(r"[0-9a-f]{32}")
CONTROL = re.compile(r"[\x00-\x1f\x7f-\x9f\ud800-\udfff]")
SHOP = {"review_order", "register_module", "store", "quote", "pay", "set_vip", "create_offer", "toggle_offer"}
LISTS = {"list_users", "list_apps"}
USERS = {"suspend_user", "resume_user", "revoke_sessions"}
MODULES = {"pause_module", "resume_module"}
ERROR = b'{"error":true}'


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError
    return obj


def validate(data, request_id):
    req = json.loads(data.decode("utf-8"), object_pairs_hook=unique)
    if not isinstance(req, dict) or req.get("request_id") != request_id:
        raise ValueError
    if isinstance(req.get("action"), str) and req["action"] in SHOP:
        data = req.pop("payload", None)
        if not isinstance(data, dict) or not data or any(not isinstance(v, str) or CONTROL.search(v) or len(v.encode())>512 for v in data.values()):
            raise ValueError
        if req.keys() - {"action","actor","request_id","reason","target"}:
            raise ValueError
    for key, value in req.items():
        if key not in ("page", "days") and (not isinstance(value, str) or CONTROL.search(value)):
            raise ValueError
    if not ID.fullmatch(req.get("actor", "")):
        raise ValueError
    action = req.get("action")
    if action in SHOP:
        if ("target" in req or action in {"pay","quote","set_vip","review_order"}) and not ID.fullmatch(req.get("target", "")):
            raise ValueError
        if action not in {"store","quote"} and not 3 <= len(req.get("reason","").strip()) <= 256:
            raise ValueError
        if action == "review_order" and (
                data.keys() != {"id", "revision", "decision"} or not ID.fullmatch(data["id"])
                or not VERSION.fullmatch(data["revision"]) or data["decision"] not in {"approve", "reject"}):
            raise ValueError
        return action
    fields = req.keys() - {"actor", "request_id", "action"}
    if action == "analytics":
        if fields != {"days"} or type(req["days"]) is not int or req["days"] not in (1, 7, 30, 90):
            raise ValueError
    elif action in LISTS:
        page = req.get("page")
        if (fields - {"page", "search"} or type(page) is not int
                or not 1 <= page <= 1000000 or len(req.get("search", "")) > 128):
            raise ValueError
    else:
        if action in MODULES and MODULE.fullmatch(req.get("module", "")):
            fields.remove("module")
        elif action not in USERS:
            raise ValueError
        if (fields != {"target", "reason", "version"} or not ID.fullmatch(req["target"])
                or not VERSION.fullmatch(req["version"]) or not 3 <= len(req["reason"].strip()) <= 256):
            raise ValueError
    return action


def command(database, user, container):
    if not re.fullmatch(r"[A-Za-z_][A-Za-z_0-9-]{0,62}", database) or user != "umnia_broker_pilot":
        raise ValueError
    prefix = []
    if container is not None:
        if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,127}", container):
            raise ValueError
        prefix = ["docker", "exec", "-i", "-e", "PGPASSFILE=/run/secrets/umnia_broker.pgpass", container]
    return prefix + ["psql", "-h", "127.0.0.1", "-p", "5432", "-XAtwq", "-v", "ON_ERROR_STOP=1",
                     "-U", user, "-d", database]


def dispatch(argv, data, action):
    sql = (b"SET statement_timeout='1500ms'; SET client_encoding='UTF8';\n"
           b"SELECT umnia_management.dispatch(convert_from(decode('"
           + base64.b64encode(data) + b"','base64'),'UTF8')::jsonb);\n")
    raw = subprocess.run(argv, input=sql, timeout=3, check=True, stdout=subprocess.PIPE,
                         stderr=subprocess.DEVNULL).stdout.strip()
    if len(raw) > 32768:
        raise ValueError
    obj = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    if not isinstance(obj, dict):
        raise ValueError
    if action == "store" and json.loads(data)["payload"].get("kind") == "subscriptions":
        report = obj.get("subscriptions")
        if (obj.keys() != {"records","more","subscriptions"} or type(obj["more"]) is not bool
                or not isinstance(obj["records"],list) or len(obj["records"])>10
                or not isinstance(report,dict) or report.keys() != {"active","expiring","sales"}
                or type(report["active"]) is not int or type(report["expiring"]) is not int
                or not 0 <= report["expiring"] <= report["active"]
                or not isinstance(report["sales"],list) or len(report["sales"])>10):
            raise ValueError
        for sale in report["sales"]:
            if (not isinstance(sale,dict) or sale.keys() != {"module","purchases","income"}
                    or not MODULE.fullmatch(sale["module"]) or type(sale["purchases"]) is not int
                    or sale["purchases"]<1 or not re.fullmatch("[0-9]{1,32}",sale["income"])):
                raise ValueError
        for row in obj["records"]:
            if (not isinstance(row,dict) or row.keys() != {"customer","module","label","valid_until"}
                    or any(not isinstance(v,str) or not v for v in row.values())
                    or not MODULE.fullmatch(row["module"]) or not re.fullmatch(r"[0-9T:Z.+-]{20,35}",row["valid_until"])):
                raise ValueError
    elif action in {"store","quote"} and "records" in obj:
        if (obj.keys() - {"records","more"} or type(obj.get("more",False)) is not bool
                or not isinstance(obj["records"],list) or len(obj["records"])>10):
            raise ValueError
    elif action == "analytics":
        if (obj.keys() != {"usage", "daily", "businesses","as_of","models"}
                or not isinstance(obj["as_of"],str) or not re.fullmatch(r"[0-9T:Z.+-]{20,35}",obj["as_of"])
                or type(obj["businesses"]) is not int
                or obj["businesses"] < 0 or not isinstance(obj["daily"], list) or not 1 <= len(obj["daily"]) <= 90
                or not isinstance(obj["usage"], list) or len(obj["usage"]) > 128):
            raise ValueError
        if not isinstance(obj["models"], list) or len(obj["models"]) > 10:
            raise ValueError
        for model in obj["models"]:
            if (not isinstance(model, dict) or model.keys() != {"model","service","requests","businesses","reported","tokens"}
                    or model["service"] not in ("managed","openai","deepseek","unknown")
                    or not isinstance(model["model"], str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._:/-]{0,159}", model["model"])
                    or model["model"].lower().startswith("sk-")
                    or not isinstance(model["tokens"], str) or not re.fullmatch("[0-9]{1,32}", model["tokens"])
                    or any(type(model[k]) is not int for k in ("requests","businesses","reported"))
                    or not 1 <= model["businesses"] <= min(model["requests"],obj["businesses"])
                    or not 0 <= model["reported"] <= model["requests"]
                    or not model["reported"] and model["tokens"] != "0"):
                raise ValueError
        for day in obj["daily"]:
            if (not isinstance(day, dict) or day.keys() != {"day","events","businesses","receipts","income","ai_requests"}
                    or not isinstance(day["day"], str) or not re.fullmatch("[0-9]{4}-[0-9]{2}-[0-9]{2}", day["day"])
                    or not isinstance(day["income"], str) or not re.fullmatch("[0-9]{1,32}", day["income"])
                    or any(type(day[k]) is not int or day[k] < 0 for k in ("events","businesses","receipts","ai_requests"))
                    or day["ai_requests"] > day["events"]
                    or day["businesses"] > min(day["events"],obj["businesses"])):
                raise ValueError
        if len(obj["daily"]) != json.loads(data)["days"]:
            raise ValueError
        for item in obj["usage"]:
            if (not isinstance(item, dict) or item.keys() != {"category", "feature", "events", "businesses"}
                    or not isinstance(item["category"], str) or not MODULE.fullmatch(item["category"])
                    or not isinstance(item["feature"], str) or (item["feature"] and not MODULE.fullmatch(item["feature"]))
                    or type(item["events"]) is not int or type(item["businesses"]) is not int
                    or not 0 < item["businesses"] <= item["events"]):
                raise ValueError
    elif action in LISTS:
        if (obj.keys() != {"items", "more"} or type(obj["more"]) is not bool
                or not isinstance(obj["items"], list) or len(obj["items"]) > 10):
            raise ValueError
        for item in obj["items"]:
            if (not isinstance(item, dict) or item.keys() - {"id", "version", "label", "blocked",
                                                            "pending_orders", "sessions", "module", "active", "vip", "vip_until", "vip_revision", "updated", "expires"}
                    or not ID.fullmatch(item.get("id", "")) or not VERSION.fullmatch(item.get("version", ""))
                    or not isinstance(item.get("label"), str) or len(item["label"].encode()) > 1024
                    or type(item.get("blocked")) is not bool or type(item.get("active", False)) is not bool
                    or type(item.get("pending_orders", 0)) is not int or item.get("pending_orders", 0) < 0
                    or type(item.get("sessions", 0)) is not int or item.get("sessions", 0) < 0
                    or (action == "list_apps" and not MODULE.fullmatch(item.get("module", "")))
                    or (action == "list_users" and "module" in item)):
                raise ValueError
    elif obj.keys() != {"ok"} or type(obj["ok"]) is not bool:
        raise ValueError
    return raw


def linked(info):
    return stat.S_ISLNK(info.st_mode) or getattr(info, "st_file_attributes", 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT


def directories(root):
    if not root.is_absolute() or ".." in root.parts or root.drive.startswith("\\\\"):
        raise ValueError
    incoming, outgoing = root / "in", root / "out"
    for path in (*reversed(root.parents), root, incoming, outgoing):
        info = path.lstat()
        if linked(info) or not stat.S_ISDIR(info.st_mode):
            raise ValueError
    if incoming.stat().st_dev != outgoing.stat().st_dev:
        raise ValueError
    return incoming, outgoing


def publish(path, body):
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".reply-", delete=False) as tmp:
        tmp.write(body)
    pending = Path(tmp.name)
    try:
        pending.chmod(0o640)
        pending.replace(path)
    finally:
        pending.unlink(missing_ok=True)


def process(path, outgoing, argv):
    reply = outgoing / path.name
    claimed = outgoing / (".claim-" + uuid.uuid4().hex)
    if linked(info := path.lstat()) or not stat.S_ISREG(info.st_mode):
        return
    path.rename(claimed)
    try:
        if reply.exists():
            return
        body = ERROR
        try:
            info = claimed.lstat()
            if (linked(info) or not stat.S_ISREG(info.st_mode) or info.st_nlink != 1
                    or info.st_size > 4096 or not 0 <= time.time() - info.st_mtime <= 4):
                raise ValueError
            with claimed.open("rb") as stream:
                data = stream.read(4097)
            if len(data) != info.st_size:
                raise ValueError
            action = validate(data, path.stem)
            body = dispatch(argv, data, action)
        except (OSError, ValueError, TypeError, RecursionError, subprocess.SubprocessError):
            pass
        publish(reply, body)
    finally:
        claimed.unlink(missing_ok=True)


def poll(root, argv):
    incoming, outgoing = directories(root)
    for path in outgoing.iterdir():
        if not (path.name.startswith((".claim-", ".reply-"))
                or (path.suffix == ".json" and ID.fullmatch(path.stem))):
            continue
        try:
            info = path.lstat()
            if not linked(info) and stat.S_ISREG(info.st_mode) and time.time() - info.st_mtime >= 60:
                path.unlink()
        except FileNotFoundError:
            continue
    for path in incoming.iterdir():
        if path.suffix == ".json" and ID.fullmatch(path.stem):
            try:
                process(path, outgoing, argv)
            except FileNotFoundError:
                continue


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", required=True, type=Path)
    parser.add_argument("--database", required=True)
    parser.add_argument("--container", required=os.name == "nt")
    parser.add_argument("--user", required=True)
    args = parser.parse_args()
    try:
        if os.name != "nt" and args.container is not None:
            raise ValueError
        argv = command(args.database, args.user, args.container)
        while True:
            poll(args.directory, argv)
            time.sleep(0.1)
    except (OSError, ValueError):
        raise SystemExit("Broker configuration or queue unavailable.") from None


if __name__ == "__main__":
    main()
