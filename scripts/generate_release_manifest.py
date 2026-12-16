import argparse
import hashlib
import json
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import TypeVar


def file_hash(path: str | Path) -> str:
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()

T = TypeVar("T")

def parse_assigns(assigns: list, vtyp: Callable[[str], T]) -> Iterator[tuple[str, T]]:
    for assign in assigns:
        if not isinstance(assign, str):
            raise TypeError(f"expected list[str], but got element of type {type(assign)}")
        sp = assign.split("=", maxsplit=2)
        if len(sp) != 2:
            raise ValueError(f"expected <key>=<value>, but got {assign!r}")
        yield (sp[0], vtyp(sp[1]))

if __name__ == "__main__":
    argp = argparse.ArgumentParser("generate_manifest")
    argp.add_argument("--hashfiles", action="extend", nargs="+", type=str)
    argp.add_argument("--values", action="extend", nargs="+", type=str)
    args = argp.parse_args()
    assert isinstance(args.hashfiles, list)
    assert isinstance(args.values, list)

    with open("release-manifest.json", "w") as f:
        data = {k: file_hash(v) for k, v in parse_assigns(args.hashfiles, Path)}
        data.update({k: v for k, v in parse_assigns(args.values, str)})
        json.dump(data, f)