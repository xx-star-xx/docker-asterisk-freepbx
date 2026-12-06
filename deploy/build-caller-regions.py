"""Import libphonenumber's Chinese prefix geocoding data into SQLite."""

import argparse
import hashlib
from pathlib import Path
import re
import sqlite3


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("data", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--commit", required=True)
    args = parser.parse_args()
    original = args.data.read_bytes()
    rows = []
    copyright_header = []
    for line in original.decode("utf-8").splitlines():
        if line.startswith("#"):
            copyright_header.append(line)
        prefix, separator, region = line.strip().partition("|")
        if separator and re.fullmatch(r"86[0-9]{2,11}", prefix):
            region = region.removeprefix("中国")
            if re.fullmatch(r"[\u3400-\u9fff·]{1,24}", region):
                rows.append((prefix, region))

    if not rows or args.output.exists():
        parser.error("Provide a nonempty Chinese index and an unused output path")
    with sqlite3.connect(args.output) as handle:
        handle.execute("CREATE TABLE regions (prefix TEXT PRIMARY KEY, region TEXT NOT NULL) WITHOUT ROWID")
        handle.executemany("INSERT INTO regions VALUES (?, ?)", rows)
        handle.execute("CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID")
        handle.executemany("INSERT INTO metadata VALUES (?, ?)", (
            ("source", f"https://github.com/google/libphonenumber/blob/{args.commit}/resources/geocoding/zh/86.txt"),
            ("sha256", hashlib.sha256(original).hexdigest()),
            ("license", "Apache-2.0"),
            ("notice", "\n".join(copyright_header)),
        ))
    print(f"Imported {len(rows)} Chinese phone prefixes")


if __name__ == "__main__":
    main()
