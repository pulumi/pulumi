# Copyright 2026, Pulumi Corporation.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Check that the executables on PATH match the canonical CI toolchain."""

import json
import re
import shutil
import subprocess
import sys
from pathlib import Path


def main():
    matrix = Path(__file__).with_name("get-job-matrix.py")
    args = [str(matrix), "generate-version-set", "--version-set", "current"]
    expected = json.loads(subprocess.check_output([sys.executable, *args]))
    commands = {
        "go": ("env", "GOVERSION"),
        "node": ("-p", "process.versions.node"),
        "python": ("-c", "import platform; print(platform.python_version())"),
        "dotnet": ("--version",),
        "bun": ("--version",),
        "java": ("-XshowSettings:properties", "-version"),
        "uv": ("--version",),
        "pnpm": ("--version",),
        "yarn": ("--version",),
        "npm": ("--version",),
    }
    failed = False
    for tool, args in commands.items():
        version = expected.get("nodejs" if tool == "node" else tool)
        path = shutil.which(tool)
        if path is None:
            print(f"{tool}: not found on PATH (expected {version})", file=sys.stderr)
            failed = True
            continue
        try:
            actual = subprocess.check_output(
                [path, *args],
                text=True,
                stderr=subprocess.STDOUT if tool == "java" else None,
            ).strip()
        except (OSError, subprocess.CalledProcessError) as exc:
            print(f"{tool}: expected {version or 'bundled'}, {exc}", file=sys.stderr)
            failed = True
            continue
        if tool == "go":
            actual = actual.removeprefix("go")
        elif tool == "java":
            match = re.search(r"java\.runtime\.version\s*=\s*(\S+)", actual)
            actual = match[1] if match else "unknown"
        elif tool == "uv":
            actual = actual.removeprefix("uv ").split(" ", 1)[0]

        if version is not None and actual != version:
            print(
                f"{tool}: expected {version}, got {actual!r} ({path})", file=sys.stderr
            )
            failed = True
        else:
            print(f"{tool}: {actual} ({path})")
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
