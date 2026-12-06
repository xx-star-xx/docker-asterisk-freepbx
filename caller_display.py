#!/usr/bin/python3
"""Set the EC20 caller's display name using the offline Chinese number index."""

from pathlib import Path
import re
import sqlite3
import sys


DATABASES = (
    Path("/data/config/caller-regions.sqlite3"),
    Path("/usr/share/ec20-gateway/caller-regions.sqlite3"),
)


def chinese_number(number):
    if re.fullmatch(r"\+?86[1-9][0-9]{8,10}", number):
        return number.lstrip("+")
    if re.fullmatch(r"1[3-9][0-9]{9}", number):
        return "86" + number
    if re.fullmatch(r"0[1-9][0-9]{8,10}", number):
        return "86" + number[1:]
    return ""


def region_for(number):
    national_number = chinese_number(number)
    if not national_number:
        return ""
    database = next((path for path in DATABASES if path.is_file()), None)
    if database is None:
        return ""

    prefixes = [national_number[:length] for length in range(4, len(national_number) + 1)]
    placeholders = ",".join("?" for _ in prefixes)
    try:
        with sqlite3.connect(database.as_uri() + "?mode=ro&immutable=1") as handle:
            row = handle.execute(
                f"SELECT region FROM regions WHERE prefix IN ({placeholders}) "
                "ORDER BY length(prefix) DESC LIMIT 1",
                prefixes,
            ).fetchone()
    except sqlite3.Error:
        return ""
    if row and re.fullmatch(r"[\u3400-\u9fff·]{1,24}", row[0]):
        return row[0]
    return ""


def main():
    caller = ""
    for line in sys.stdin:
        if not line.strip():
            break
        if line.startswith("agi_callerid:"):
            caller = line.partition(":")[2].strip()
    if not re.fullmatch(r"\+?[0-9]{3,20}", caller):
        return
    region = region_for(caller)
    name = " ".join(part for part in (caller, region) if part)
    print(f'SET VARIABLE CALLERID(name) "{name}"', flush=True)
    sys.stdin.readline()


if __name__ == "__main__":
    main()
