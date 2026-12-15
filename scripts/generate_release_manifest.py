import argparse
import base64
import hashlib
import json
import struct


def files_hash(paths: list[str]) -> str:
    h = hashlib.new("sha256")
    for p in paths:
        h.update(struct.pack("Q", len(p)))
        h.update(p.encode("utf-8"))
        with open(p, "rb") as f:
            data = f.read()
        h.update(struct.pack("Q", len(data)))
        h.update(data)
    return base64.b64encode(h.digest()).decode("ascii")

if __name__ == "__main__":
    argp = argparse.ArgumentParser("generate_manifest")
    argp.add_argument("scripts")
    argp.add_argument("resources")
    argp.add_argument("--values", action="extend", nargs="+", type=str)
    args = argp.parse_args()
    assert isinstance(args.scripts, str)
    assert isinstance(args.resources, str)
    assert isinstance(args.values, list)

    with open("release-manifest.json", "w") as f:
        data = {
            "ScriptsHash":          files_hash(args.scripts.splitlines()),
            "ScriptResourcesHash":  files_hash(args.resources.splitlines()),
        }
        for value in args.values:
            assert isinstance(value, str)
            sp = value.split("=", maxsplit=2)
            if len(sp) != 2:
                print(f"Skipping invalid value {value!r}")
            data[sp[0]] = sp[1]
        json.dump(data, f)