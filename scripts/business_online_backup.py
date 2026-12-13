"""Store an encrypted PostgreSQL archive in a private GitHub release, or restore it."""
import argparse
import hashlib
import json
import os
import re
import subprocess
import tempfile
import uuid
from datetime import datetime, timezone
from pathlib import Path


def run(*args):
    return subprocess.run(args, check=True, stdout=subprocess.PIPE).stdout.decode().strip()


def pipe(source, destination):
    with subprocess.Popen(source, stdout=subprocess.PIPE) as producer:
        try:
            result = subprocess.run(destination, stdin=producer.stdout, check=False)
        finally:
            producer.stdout.close()
        result.check_returncode()
        if producer.wait():
            raise RuntimeError("The input command did not finish successfully")


def digest(path):
    with path.open("rb") as archive:
        return hashlib.file_digest(archive, "sha256").hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["backup", "restore"])
    parser.add_argument("--repo", required=True, help="Private GitHub repository, OWNER/NAME")
    parser.add_argument("--database", required=True, help="Source database, or a NEW database for restore")
    parser.add_argument("--user", required=True, help="PostgreSQL login")
    parser.add_argument("--container", help="Windows Compose PostgreSQL container; omit for native PostgreSQL")
    parser.add_argument("--identity", type=Path, required=True, help="Protected local age identity file")
    parser.add_argument("--tag", help="Backup identifier from the local receipt (restore only)")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_-]{0,62}", args.database):
        parser.error("Expected a database name")
    if not args.identity.is_file():
        parser.error("Local identity file missing")
    if args.action == "restore":
        if not re.fullmatch(r"business-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}", args.tag or ""):
            parser.error("Select a backup tag from the local receipts")
    elif args.tag:
        parser.error("Backup tags are generated automatically")

    info = json.loads(run("gh", "repo", "view", args.repo, "--json", "visibility,nameWithOwner"))
    if info["visibility"] != "PRIVATE":
        parser.error("The backup destination must be private")
    repo = info["nameWithOwner"]
    pg = ["docker", "exec", "-i", args.container] if args.container else []
    login = ["-U", args.user]
    vault = args.identity.resolve().parent
    if os.name != "nt" and (vault.stat().st_mode | args.identity.stat().st_mode) & 0o077:
        parser.error("Restrict permissions on the local identity and its directory")
    asset = "business.dump.age"
    with tempfile.TemporaryDirectory(dir=vault) as temp:
        archive = Path(temp) / asset
        if args.action == "backup":
            tag = datetime.now(timezone.utc).strftime("business-%Y%m%dT%H%M%SZ-") + uuid.uuid4().hex[:12]
            business_schema = run(*pg, "psql", *login, "-XAt", "-v", "ON_ERROR_STOP=1",
                                  "-d", args.database, "-c",
                                  "SELECT to_regclass('public.workspaces') IS NOT NULL AND "
                                  "to_regclass('public.module_registry') IS NOT NULL AND "
                                  "to_regclass('public.rental_contracts') IS NOT NULL")
            if business_schema != "t":
                parser.error("Selected source does not have the UMNIA business schema")
            recipient = run("age-keygen", "-y", str(args.identity))
            pipe(pg + ["pg_dump", *login, "-Fc", "-d", args.database],
                 ["age", "-r", recipient, "-o", str(archive)])
            receipt = vault / (tag + ".json")
            with receipt.open("x") as f:
                json.dump({"repository": repo, "sha256": digest(archive)}, f)
            try:
                run("gh", "release", "create", tag, str(archive), "--repo", repo, "--title", tag,
                    "--notes", "Encrypted business database archive")
            except subprocess.CalledProcessError as error:
                raise RuntimeError(f"Upload unconfirmed. Check release {tag} before retrying") from error
            print(tag)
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
