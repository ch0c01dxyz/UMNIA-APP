"""Store an encrypted PostgreSQL archive in a private GitHub release, or restore it."""
import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
import uuid
from datetime import datetime, timezone
from pathlib import Path


def run(*args):
    return subprocess.run(args, check=True, stdout=subprocess.PIPE).stdout.decode().strip()


def pipe(source, destination, stdout=None):
    with subprocess.Popen(source, stdout=subprocess.PIPE) as producer:
        try:
            result = subprocess.run(destination, stdin=producer.stdout, stdout=stdout, check=False)
        finally:
            producer.stdout.close()
        result.check_returncode()
        if producer.wait():
            raise RuntimeError("The input command did not finish successfully")


def digest(path):
    with path.open("rb") as archive:
        return hashlib.file_digest(archive, "sha256").hexdigest()


TAG = re.compile(r"business-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}")
ASSET = "business.dump.age"


def policy_days(args):
    admin = ["docker", "exec", "-i", args.admin_container] if args.admin_container else []
    value = run(*admin, "psql", "-XAtw", "-v", "ON_ERROR_STOP=1", "-h", "127.0.0.1",
                "-p", str(args.admin_port), "-U", args.admin_user, "-d", "umnia_admin",
                "-c", "SELECT admin_backup_policy.retention_days()")
    if not re.fullmatch(r"[1-9][0-9]{0,9}", value) or int(value) > 2147483647:
        raise ValueError("Invalid Admin retention policy")
    return int(value)


def backup_source(pg, login, database, recipient):
    source = run(*pg, "psql", *login, "-XAt", "-v", "ON_ERROR_STOP=1", "-d", database, "-c",
                 "SELECT system_identifier::text || ':' || oid::text FROM pg_control_system(), "
                 "pg_database WHERE datname=current_database()")
    if not re.fullmatch(r"[0-9]+:[0-9]+", source):
        raise ValueError("Cannot identify the business database")
    return {"cluster_database": source, "database": database, "recipient": recipient}


def release_asset(repo, tag, sha256):
    release = json.loads(run("gh", "api", f"repos/{repo}/releases/tags/{tag}"))
    assets = release["assets"]
    if release["tag_name"] != tag or release["draft"] or len(assets) != 1:
        return None
    asset = assets[0]
    if (asset["name"] != ASSET or asset["state"] != "uploaded" or asset.get("digest") != "sha256:" + sha256
            or type(asset["id"]) is not int or asset["id"] <= 0):
        return None
    return {"release_id": release["id"], "asset_id": asset["id"], "created_at": asset["created_at"]}


def prune(args, repo, vault, source, anchor=None):
    days = policy_days(args)
    # Both sides of an irreversible expiry comparison use GitHub's clock.
    cutoff_reference = (datetime.fromisoformat(anchor["verified_asset"]["created_at"])
                        if anchor else datetime.now(timezone.utc))
    print(f"Admin retention policy: {days} days", file=sys.stderr)
    receipts = []
    for path in vault.glob("business-*.json"):
        if not TAG.fullmatch(path.stem) or path.is_symlink():
            continue
        receipt = json.loads(path.read_text())
        if (receipt.get("repository") == repo and receipt.get("source") == source
                and receipt.get("tag") == path.stem and "verified_asset" in receipt
                and re.fullmatch(r"[0-9a-f]{64}", receipt["sha256"])):
            created = datetime.fromisoformat(receipt["verified_asset"]["created_at"])
            receipts.append((created, path.stem, receipt))
    if not receipts:
        return
    # A new upload must remain present and unexpired before each destructive call.
    # Preview protects the most recent receipt even if every backup is overdue.
    newest = max(receipts, key=lambda entry: (entry[0], entry[1]))[1]
    for created, tag, receipt in sorted(receipts, key=lambda entry: (entry[0], entry[1])):
        age_days = (cutoff_reference - created).days
        if tag == newest or age_days < days or (anchor and tag == anchor["tag"]):
            continue
        asset = release_asset(repo, tag, receipt["sha256"])
        if asset is None or asset != receipt["verified_asset"]:
            continue
        if anchor is None:
            print(tag)
            continue
        if release_asset(repo, anchor["tag"], anchor["sha256"]) != anchor["verified_asset"]:
            raise RuntimeError("Replacement backup is unavailable; cleanup stopped")
        current_days = policy_days(args)
        if age_days < current_days:
            continue
        run("gh", "api", "--method", "DELETE", f"repos/{repo}/releases/assets/{asset['asset_id']}")
        print(f"Expired encrypted asset removed: {tag}", file=sys.stderr)


def record_result(args, result):
    # One serialized writer per installation. Never publish paths, errors or receipts.
    folder = Path(args.status_dir)
    report = folder / "history.json"
    if not folder.is_absolute() or not folder.is_dir() or report.is_symlink():
        raise ValueError("Invalid status directory")
    history = {"events": [], "next": None}
    if report.exists():
        if report.stat().st_size > 16384:
            raise ValueError("Oversized history")
        history = json.loads(report.read_text(encoding="utf-8"))
    if args.action == "backup" and args.next_run is not None:
        history["next"] = args.next_run
    event = {"at": datetime.now(timezone.utc).isoformat(timespec="seconds"),
             "action": args.action, "result": result, "tag": args.tag}
    history["events"] = [event, *history["events"][:19]]
    # Inherit the status directory ACL directly, including the Windows sign-in reader.
    with tempfile.NamedTemporaryFile(dir=folder, delete=False) as stream:
        stage = Path(stream.name)
    try:
        stage.write_text(json.dumps(history), encoding="utf-8")
        stage.chmod(0o640)
        os.replace(stage, report)
    finally:
        stage.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["backup", "restore", "preview-retention"])
    parser.add_argument("--repo", required=True, help="Private GitHub repository, OWNER/NAME")
    parser.add_argument("--database", required=True, help="Source database, or a NEW database for restore")
    parser.add_argument("--user", required=True, help="PostgreSQL login")
    parser.add_argument("--container", help="Windows Compose PostgreSQL container; omit for native PostgreSQL")
    parser.add_argument("--identity", type=Path, required=True, help="Protected local age identity file")
    parser.add_argument("--tag", help="Backup identifier from the local receipt (restore only)")
    parser.add_argument("--apply-retention", action="store_true", help="Clean expired verified assets after backup")
    parser.add_argument("--admin-user", help="Local Admin database retention reader")
    parser.add_argument("--admin-container", help="Windows Compose Admin PostgreSQL container")
    parser.add_argument("--admin-port", type=int, default=5432, help="Admin PostgreSQL loopback port")
    parser.add_argument("--status-dir", type=Path, help="Separate Admin-readable local status directory")
    parser.add_argument("--next-run", help="Next scheduled backup with UTC offset (ISO 8601)")
    args = parser.parse_args()
    if args.next_run:
        if args.action != "backup" or not args.status_dir:
            parser.error("Next run requires a backup status directory")
        try:
            next_run = datetime.fromisoformat(args.next_run)
            if not next_run.tzinfo:
                raise ValueError()
            args.next_run = next_run.astimezone(timezone.utc).isoformat(timespec="seconds")
        except ValueError:
            parser.error("Expected an ISO timestamp with a timezone")
    retention = args.apply_retention or args.action == "preview-retention"
    if args.apply_retention and args.action != "backup":
        parser.error("--apply-retention is available only for backup")
    if retention and (not args.admin_user or not 1 <= args.admin_port <= 65535):
        parser.error("A local Admin retention reader and valid port are required")
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_-]{0,62}", args.database):
        parser.error("Expected a database name")
    if args.action == "restore":
        if not TAG.fullmatch(args.tag or ""):
            parser.error("Select a backup tag from the local receipts")
    elif args.tag:
        parser.error("Backup tags are generated automatically")

    args.verified = False
    completed = False
    try:
        execute(args, parser, retention)
        completed = True
    finally:
        if args.status_dir and args.action != "preview-retention":
            result = "failed"
            if completed:
                result = "verified" if args.verified else "success"
            elif args.verified:
                result = "retention_failed"
            try:
                record_result(args, result)
            except (OSError, ValueError, KeyError, TypeError):
                print("Admin status publication failed", file=sys.stderr)
                if completed:
                    raise


def execute(args, parser, retention):
    if not args.identity.is_file():
        parser.error("Local identity file missing")
    info = json.loads(run("gh", "repo", "view", args.repo, "--json", "visibility,nameWithOwner"))
    if info["visibility"] != "PRIVATE":
        parser.error("The backup destination must be private")
    repo = info["nameWithOwner"]
    pg = ["docker", "exec", "-i", args.container] if args.container else []
    login = ["-U", args.user]
    vault = args.identity.resolve().parent
    if os.name != "nt" and (vault.stat().st_mode | args.identity.stat().st_mode) & 0o077:
        parser.error("Restrict permissions on the local identity and its directory")
    if retention:
        recipient = run("age-keygen", "-y", str(args.identity))
        source = backup_source(pg, login, args.database, recipient)
        if args.action == "preview-retention":
            prune(args, repo, vault, source)
            return
    asset = ASSET
    with tempfile.TemporaryDirectory(dir=vault) as temp:
        archive = Path(temp) / asset
        if args.action == "backup":
            tag = datetime.now(timezone.utc).strftime("business-%Y%m%dT%H%M%SZ-") + uuid.uuid4().hex[:12]
            args.tag = tag
            business_schema = run(*pg, "psql", *login, "-XAt", "-v", "ON_ERROR_STOP=1",
                                  "-d", args.database, "-c",
                                  "SELECT to_regclass('public.workspaces') IS NOT NULL AND "
                                  "to_regclass('public.module_registry') IS NOT NULL AND "
                                  "to_regclass('public.rental_contracts') IS NOT NULL")
            if business_schema != "t":
                parser.error("Selected source does not have the UMNIA business schema")
            if not retention:
                recipient = run("age-keygen", "-y", str(args.identity))
            pipe(pg + ["pg_dump", *login, "-Fc", "--exclude-table-data=umnia_management.module_keys", "-d", args.database],
                 ["age", "-r", recipient, "-o", str(archive)])
            receipt = vault / (tag + ".json")
            record = {"repository": repo, "sha256": digest(archive)}
            with receipt.open("x") as f:
                json.dump(record, f)
            try:
                run("gh", "release", "create", tag, str(archive), "--repo", repo, "--title", tag,
                    "--notes", "Encrypted business database archive")
            except subprocess.CalledProcessError as error:
                raise RuntimeError(f"Upload unconfirmed. Check release {tag} before retrying") from error
            print(tag, flush=True)
            if retention:
                verified = release_asset(repo, tag, record["sha256"])
                if verified is None:
                    raise RuntimeError("Replacement upload verification failed; cleanup stopped")
                pipe(["age", "-d", "-i", str(args.identity), str(archive)],
                     pg + ["pg_restore", "--file=-"], stdout=subprocess.DEVNULL)
                if backup_source(pg, login, args.database, recipient) != source:
                    raise RuntimeError("Source database changed during backup; cleanup stopped")
                record.update(source=source, tag=tag, verified_asset=verified)
                updated = Path(temp) / "verified.json"
                updated.write_text(json.dumps(record))
                os.replace(updated, receipt)
                args.verified = True
                prune(args, repo, vault, source, record)
        else:
            tag = args.tag
            receipt = json.loads((vault / (tag + ".json")).read_text())
            if receipt["repository"] != repo:
                raise ValueError("Local receipt belongs to another repository")
            run("gh", "release", "download", tag, "--repo", repo, "--pattern", asset, "--dir", temp)
            if digest(archive) != receipt["sha256"]:
                raise ValueError("Downloaded archive differs from the local receipt")
            # Check the local identity and the entire age stream before creating a database.
            subprocess.run(["age", "-d", "-i", str(args.identity), str(archive)],
                           stdout=subprocess.DEVNULL, check=True)
            run(*pg, "createdb", *login, "-T", "template0", args.database)
            pipe(["age", "-d", "-i", str(args.identity), str(archive)],
                 pg + ["pg_restore", *login, "--exit-on-error", "--single-transaction", "-d", args.database])
            print("Restored into", args.database)


if __name__ == "__main__":
    main()
