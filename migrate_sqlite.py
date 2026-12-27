"""Copy a stopped Lite v1 or v2 database to a new v3 file. Never overwrite either file."""
import os
import sqlite3
import sys
import uuid
from datetime import datetime, timezone, timedelta
from contextlib import closing
from pathlib import Path


def schema(db, name):
    statement = ""
    for line in Path(__file__).with_name(name).read_text().splitlines(True):
        statement += line
        if sqlite3.complete_statement(statement):
            db.execute(statement)
            statement = ""
    if statement.strip():
        raise ValueError("Incomplete SQL")


def millis(value):
    dt = datetime.strptime(value, "%Y-%m-%dT%H:%M:%S.%fZ").replace(tzinfo=timezone.utc)
    if dt.microsecond % 1000:
        raise ValueError("Sub-millisecond timestamp")
    return (dt - datetime(1970, 1, 1, tzinfo=timezone.utc)) // timedelta(milliseconds=1)


def copy(db, source):
    db.create_function("uuid_bytes", 1, lambda value: uuid.UUID(value).bytes)
    db.create_function("millis", 1, millis)
    run = db.execute
    run("attach database ? as old", (source.resolve().as_uri() + "?mode=ro",))
    run("pragma main.cache_size=-65536")
    run("pragma old.cache_size=-65536")
    run("begin")
    version = run("pragma old.user_version").fetchone()[0]
    if version not in (1, 2):
        raise ValueError("Expected Lite v1 or v2")
    fast = run("select 1 from old.sqlite_master where name='lite_revision'").fetchone()
    schema(db, "sqlite.sql")
    for table in ("user", "app_setting", "website", "session", "visit", "website_event",
                  "event_data", "session_data", "session_link"):
        if table == "visit" and version == 1:
            continue
        fields = {r[1]: 'o."' + r[1] + '"' for r in run(f"pragma main.table_info({table})")}
        joins = ""
        if "created_at" in fields:
            fields["created_at"] = "millis(o.created_at)"
        if version == 2:
            if "public_id" in fields:
                fields["public_id"] = "uuid_bytes(o.public_id)"
        else:
            if table == "website":
                fields["site_key"] = "o.rowid"
            elif "website_id" in fields:
                fields["website_id"] = "w.site_key"
                joins += " join main.website w on w.website_id=o.website_id"
            if table == "session":
                fields.update(session_id="o.rowid", public_id="uuid_bytes(o.session_id)")
            elif "session_id" in fields:
                fields["session_id"] = "s.session_id"
                joins += " join main.session s on s.public_id=uuid_bytes(o.session_id) and s.website_id=w.site_key"
            if table == "website_event":
                run("insert into main.visit(public_id) select distinct uuid_bytes(visit_id) from old.website_event")
                fields.update(event_id="o.rowid", visit_id="v.visit_id")
                joins += " join main.visit v on v.public_id=uuid_bytes(o.visit_id)"
            if table == "event_data":
                fields["website_event_id"] = "e.rowid"
                joins += " join old.website_event e on e.event_id=o.website_event_id and e.website_id=o.website_id"
        run(f"insert into main.{table} select {','.join(fields.values())} from old.{table} o{joins}")
        count = run(f"select count(*) from main.{table}").fetchone()[0]
        if count != run(f"select count(*) from old.{table}").fetchone()[0]:
            raise ValueError(f"Unmatched references in {table}")
        print(table, count, flush=True)
    if fast:
        schema(db, "overview.sql")
        if run("select (select count(*) from main.lite_overview) != (select count(*) from main.website_event)").fetchone()[0]:
            raise ValueError("Incomplete overview")
    if run("pragma main.foreign_key_check").fetchone():
        raise ValueError("Foreign key violation")
    if run("pragma main.integrity_check").fetchall() != [("ok",)]:
        raise ValueError("Integrity check failed")
    db.commit()


def migrate(source, target):
    os.close(os.open(target, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600))
    try:
        with closing(sqlite3.connect(target.resolve().as_uri(), uri=True)) as db:
            copy(db, source)
    except BaseException:
        target.unlink()
        raise
    print("Verified bytes:", target.stat().st_size)


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit("Usage: python3 migrate_sqlite.py SOURCE.db NEW.db")
    migrate(Path(sys.argv[1]), Path(sys.argv[2]))
