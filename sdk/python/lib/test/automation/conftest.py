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

import os
import tempfile
from collections.abc import Iterator

import pytest


# Read before test_backend replaces it with a file backend URL.
_CLOUD_BACKEND_URL = os.getenv("PULUMI_BACKEND_URL") or "https://api.pulumi.com"


@pytest.fixture(scope="session", autouse=True)
def test_backend() -> Iterator[None]:
    """Configure an isolated temporary file backend for every Automation API test.

    Because pytest-xdist runs a separate session per worker, each worker gets a separate backend. Tests that depend on
    Pulumi Cloud opt into it with the cloud_backend fixture.

    This also turns off go workspaces, so the test fixtures use their own modules, without interference from the
    repository's optional development go.work file.

    The fixture is automatic so every Pulumi subprocess inherits the backend and Go workspace isolation consistently.
    """
    old_go_work = os.environ.get("GOWORK")
    os.environ["GOWORK"] = "off"

    try:
        with tempfile.TemporaryDirectory(prefix="python-tests-automation-") as backend:
            old_backend_url = os.environ.get("PULUMI_BACKEND_URL")
            old_passphrase = os.environ.get("PULUMI_CONFIG_PASSPHRASE")
            os.environ["PULUMI_BACKEND_URL"] = f"file://{backend}"
            os.environ["PULUMI_CONFIG_PASSPHRASE"] = "test"
            try:
                yield
            finally:
                if old_backend_url is None:
                    os.environ.pop("PULUMI_BACKEND_URL", None)
                else:
                    os.environ["PULUMI_BACKEND_URL"] = old_backend_url
                if old_passphrase is None:
                    os.environ.pop("PULUMI_CONFIG_PASSPHRASE", None)
                else:
                    os.environ["PULUMI_CONFIG_PASSPHRASE"] = old_passphrase
    finally:
        if old_go_work is None:
            os.environ.pop("GOWORK", None)
        else:
            os.environ["GOWORK"] = old_go_work


@pytest.fixture
def cloud_backend(monkeypatch: pytest.MonkeyPatch) -> None:
    """Use Pulumi Cloud for a test that depends on Pulumi Cloud."""
    monkeypatch.setenv("PULUMI_BACKEND_URL", _CLOUD_BACKEND_URL)
