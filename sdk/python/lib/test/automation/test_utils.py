# Copyright 2016, Pulumi Corporation.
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
import uuid
from contextlib import contextmanager
from typing import Optional

import pytest

from pulumi.automation import Stack, fully_qualified_stack_name


@contextmanager
def stack_cleanup(stack: Stack, destroy: bool = True):
    """Context manager that ensures a stack is destroyed and removed after use.

    Usage:
        stack = create_stack(stack_name, work_dir=work_dir)
        with stack_cleanup(stack):
            stack.up()
            # ... assertions ...

    Set destroy=False to skip the destroy step.
    """
    try:
        yield stack
    finally:
        try:
            if destroy:
                stack.destroy()
        finally:
            stack.workspace.remove_stack(stack.name, force=True)


def require_secret(name: str) -> str:
    """Returns the value of the environment variable `name`, which holds a secret that CI provides.

    If the variable is empty, outside of CI (`CI` is not "true") the test is skipped. In CI, the test is
    skipped only when PULUMI_CI_SECRETS_UNAVAILABLE is "true", and fails otherwise, so that a missing
    secret cannot silently disable a test.
    """
    value = os.getenv(name)
    if value:
        return value
    if os.getenv("CI") != "true":
        pytest.skip(f"{name} is not set")
    unavailable = os.getenv("PULUMI_CI_SECRETS_UNAVAILABLE", "")
    if unavailable == "true":
        pytest.skip(f"{name} is not set (PULUMI_CI_SECRETS_UNAVAILABLE=true)")
    if unavailable in ("", "false"):
        pytest.fail(
            f"{name} is not set; set PULUMI_CI_SECRETS_UNAVAILABLE=true if CI cannot provide secrets"
        )
    pytest.fail(
        f'PULUMI_CI_SECRETS_UNAVAILABLE must be "true" or "false", got "{unavailable}"'
    )


def get_test_org() -> str:
    """Return the organization for stacks in the file backend, which accepts only this name."""
    return "organization"


def get_cloud_test_org() -> str:
    return os.getenv("PULUMI_TEST_ORG", "moolumi")


def get_test_suffix() -> str:
    return str(uuid.uuid4())


def stack_namer(project_name: str, org: Optional[str] = None) -> str:
    return fully_qualified_stack_name(
        org or get_test_org(), project_name, f"int_test_{get_test_suffix()}"
    )
