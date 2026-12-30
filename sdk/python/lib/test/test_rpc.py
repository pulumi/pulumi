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

import asyncio
import os
import unittest
from typing import Optional
from unittest import mock

from semver import Version

from pulumi.output import Unknown, UNKNOWN
from pulumi.resource import ComponentResource, CustomResource
from pulumi.runtime import rpc


class TestContainsUnknowns(unittest.TestCase):
    """Test suite for the contains_unknowns function."""

    def test_unknown_value(self):
        self.assertTrue(rpc.contains_unknowns(UNKNOWN))
        self.assertTrue(rpc.contains_unknowns(Unknown()))

    def test_known_primitives(self):
        self.assertFalse(rpc.contains_unknowns(None))
        self.assertFalse(rpc.contains_unknowns(True))
        self.assertFalse(rpc.contains_unknowns(False))
        self.assertFalse(rpc.contains_unknowns(42))
        self.assertFalse(rpc.contains_unknowns(3.14))
        self.assertFalse(rpc.contains_unknowns("hello"))
        self.assertFalse(rpc.contains_unknowns(b"bytes"))

    def test_empty_collections(self):
        self.assertFalse(rpc.contains_unknowns([]))
        self.assertFalse(rpc.contains_unknowns({}))
        self.assertFalse(rpc.contains_unknowns(()))

    def test_list(self):
        self.assertFalse(rpc.contains_unknowns([1, 2, 3]))
        self.assertFalse(rpc.contains_unknowns(["a", "b", "c"]))
        self.assertFalse(rpc.contains_unknowns([None, True, False]))
        self.assertFalse(rpc.contains_unknowns([[1, 2], [3, 4]]))
        self.assertFalse(rpc.contains_unknowns([[[1]], [[2]], [[3]]]))

        self.assertTrue(rpc.contains_unknowns([UNKNOWN]))
        self.assertTrue(rpc.contains_unknowns([1, 2, UNKNOWN]))
        self.assertTrue(rpc.contains_unknowns([1, 2, 3, UNKNOWN, 4, 5]))
        self.assertTrue(rpc.contains_unknowns([[UNKNOWN]]))
        self.assertTrue(rpc.contains_unknowns([1, [2, [3, UNKNOWN]]]))
        self.assertTrue(rpc.contains_unknowns([[1, 2], [3, [4, UNKNOWN]]]))

    def test_dict_with_unknown_value(self):
        self.assertTrue(rpc.contains_unknowns({"key": UNKNOWN}))
        self.assertTrue(rpc.contains_unknowns({"a": 1, "b": UNKNOWN}))
        self.assertTrue(rpc.contains_unknowns({"known": "value", "unknown": UNKNOWN}))
        self.assertTrue(rpc.contains_unknowns({"outer": {"inner": UNKNOWN}}))
        self.assertTrue(rpc.contains_unknowns({"a": {"b": {"c": {"d": UNKNOWN}}}}))
        self.assertTrue(
            rpc.contains_unknowns(
                {"known": {"values": [1, 2, 3]}, "unknown": {"value": UNKNOWN}}
            )
        )

        self.assertFalse(rpc.contains_unknowns({"a": 1, "b": 2}))
        self.assertFalse(rpc.contains_unknowns({"name": "test", "value": 42}))
        self.assertFalse(rpc.contains_unknowns({"outer": {"inner": "value"}}))
        self.assertFalse(rpc.contains_unknowns({"a": {"b": {"c": {"d": 42}}}}))

    def test_mixed_nested_structures_with_unknown(self):
        self.assertTrue(rpc.contains_unknowns({"list": [1, 2, {"nested": UNKNOWN}]}))
        self.assertTrue(rpc.contains_unknowns([{"a": 1}, {"b": [2, 3, UNKNOWN]}]))
        self.assertTrue(
            rpc.contains_unknowns(
                {
                    "config": {
                        "servers": [
                            {"host": "localhost", "port": 8080},
                            {"host": "remote", "port": UNKNOWN},
                        ]
                    }
                }
            )
        )
        self.assertFalse(rpc.contains_unknowns({"list": [1, 2, {"nested": "value"}]}))
        self.assertFalse(rpc.contains_unknowns([{"a": 1}, {"b": [2, 3, 4]}]))

    def test_circular_reference_list(self):
        """Test that circular references in lists are handled."""
        lst = [1, 2, 3]
        lst.append(lst)  # Create circular reference
        self.assertFalse(rpc.contains_unknowns(lst))

        lst_with_unknown = [1, 2, UNKNOWN]
        lst_with_unknown.append(lst_with_unknown)
        self.assertTrue(rpc.contains_unknowns(lst_with_unknown))

    def test_circular_reference_dict(self):
        """Test that circular references in dicts are handled."""
        d = {"a": 1, "b": 2}
        d["self"] = d  # Create circular reference
        self.assertFalse(rpc.contains_unknowns(d))

        d_with_unknown = {"a": 1, "b": UNKNOWN}
        d_with_unknown["self"] = d_with_unknown
        self.assertTrue(rpc.contains_unknowns(d_with_unknown))

    def test_circular_reference_mixed(self):
        """Test circular references between dicts and lists."""
        d = {"list": []}
        lst = [d]
        d["list"] = lst  # Create circular reference
        self.assertFalse(rpc.contains_unknowns(d))

        d_unknown = {"list": [], "value": UNKNOWN}
        lst_unknown = [d_unknown]
        d_unknown["list"] = lst_unknown
        self.assertTrue(rpc.contains_unknowns(d_unknown))

    def test_shared_reference(self):
        shared = {"shared": "value"}
        container = {"ref1": shared, "ref2": shared}
        self.assertFalse(rpc.contains_unknowns(container))

        shared_unknown = {"shared": UNKNOWN}
        container_unknown = {"ref1": shared_unknown, "ref2": shared_unknown}
        self.assertTrue(rpc.contains_unknowns(container_unknown))

    def test_deeply_nested_structure(self):
        deep = {"value": 42}
        for i in range(100):
            deep = {"level": deep}
        self.assertFalse(rpc.contains_unknowns(deep))

        deep_unknown = {"value": UNKNOWN}
        for i in range(100):
            deep_unknown = {"level": deep_unknown}
        self.assertTrue(rpc.contains_unknowns(deep_unknown))

    def test_wide_structure(self):
        wide_dict = {f"key_{i}": i for i in range(1000)}
        self.assertFalse(rpc.contains_unknowns(wide_dict))

        wide_dict["key_500"] = UNKNOWN
        self.assertTrue(rpc.contains_unknowns(wide_dict))

        wide_list = list(range(1000))
        self.assertFalse(rpc.contains_unknowns(wide_list))

        wide_list[500] = UNKNOWN
        self.assertTrue(rpc.contains_unknowns(wide_list))

    def test_pulumi_structure(self):
        resource_props = {
            "name": "my-bucket",
            "arn": "arn:aws:s3:::my-bucket",
            "region": "us-west-2",
            "tags": {
                "Environment": "production",
                "Team": "platform",
            },
            "versioning": {
                "enabled": True,
                "mfaDelete": False,
            },
            "cors": [
                {
                    "allowedHeaders": ["*"],
                    "allowedMethods": ["GET", "POST"],
                    "allowedOrigins": ["https://example.com"],
                    "maxAgeSeconds": 3600,
                }
            ],
        }
        self.assertFalse(rpc.contains_unknowns(resource_props))

        resource_props_preview = resource_props.copy()
        resource_props_preview["arn"] = UNKNOWN
        self.assertTrue(rpc.contains_unknowns(resource_props_preview))


class _NeverResolvingUrn:
    def future(self):
        return asyncio.get_event_loop().create_future()


class _FakeCustomResource(CustomResource):
    def __init__(self, name: str):
        self.__dict__["_type"] = "test:index:custom"
        self.__dict__["_name"] = name
        self.__dict__["urn"] = _NeverResolvingUrn()


class _FakeComponentResource(ComponentResource):
    def __init__(self, name: str, children: list):
        self.__dict__["_type"] = "test:index:component"
        self.__dict__["_name"] = name
        self.__dict__["_remote"] = False
        self.__dict__["_childResources"] = children
        self.__dict__["urn"] = _NeverResolvingUrn()


class TestAddDependency(unittest.IsolatedAsyncioTestCase):
    """Regression test for https://github.com/pulumi/pulumi/issues/13551"""

    async def test_cycle_through_parent_is_reported(self):
        cyclic_child = _FakeCustomResource("cyclic-child")
        sibling = _FakeCustomResource("sibling")
        parent = _FakeComponentResource("parent", [sibling, cyclic_child])

        env = {rpc.ERROR_ON_DEPENDENCY_CYCLES_VAR: "true"}
        with mock.patch.dict(os.environ, env), self.assertRaises(RuntimeError):
            await asyncio.wait_for(
                rpc._add_dependency({}, parent, cyclic_child), timeout=30
            )


class TestCheckVersion(unittest.TestCase):
    def test_check_version(self):
        cases = [
            # (want, have, expected)
            (None, None, True),
            (None, "1.2.3", True),
            ("1.2.3", None, True),
            ("1.2.3", "1.2.3", True),
            ("1.2.3", "1.2.4", True),
            ("1.2.3", "1.3.0", True),
            ("6.9.5", "6.10.0", True),
            ("1.2.3", "1.2.2", False),
            ("1.2.3", "1.1.9", False),
            ("6.10.0", "6.9.5", False),
            ("1.2.3", "2.2.3", False),
            ("2.0.0", "1.9.9", False),
            ("1.0.0", "1.0.0-beta1", True),
        ]
        for want, have, expected in cases:
            with self.subTest(want=want, have=have):
                self.assertEqual(
                    rpc.check_version(
                        Version.parse(want) if want else None,
                        Version.parse(have) if have else None,
                    ),
                    expected,
                )


class _VersionedModule(rpc.ResourceModule):
    def __init__(self, version: Optional[str]):
        self._version = Version.parse(version) if version else None

    def version(self) -> Optional[Version]:
        return self._version

    def construct(self, name: str, typ: str, urn: str):
        raise NotImplementedError()


class TestGetResourceModule(unittest.TestCase):
    def test_newer_minor_with_lower_patch_is_found(self):
        module = _VersionedModule("6.10.0")
        with mock.patch.dict(rpc._RESOURCE_MODULES, clear=True):
            rpc.register_resource_module("aws", "s3", module)
            self.assertIs(rpc.get_resource_module("aws", "s3", "6.9.5"), module)
            self.assertIsNone(rpc.get_resource_module("aws", "s3", "6.10.1"))
            self.assertIsNone(rpc.get_resource_module("aws", "s3", "7.0.0"))
