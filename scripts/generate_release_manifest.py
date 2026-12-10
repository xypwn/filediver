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
    args = argp.parse_args()
    assert isinstance(args.scripts, str)
    assert isinstance(args.resources, str)

    with open("release-manifest.json", "w") as f:
        json.dump({
            "ScriptsHash":         files_hash(args.scripts.splitlines()),
            "ScriptResourcesHash": files_hash(args.resources.splitlines()),
        }, f)