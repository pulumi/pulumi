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

import base64
import pickle
import sys
from abc import ABCMeta, abstractmethod

import dill
import dill._dill
import pytest

from pulumi.dynamic import ResourceProvider
from pulumi.dynamic.dynamic import serialize_provider


class SettingsProvider(ResourceProvider):
    serialize_modules_by_value = True

    def __init__(self, settings):
        self.settings = settings


class Unpicklable:
    def __reduce__(self):
        raise TypeError("cannot pickle Unpicklable")


def test_serialize_provider_restores_pickler():
    pickler = pickle.Pickler
    batch_setitems = pickle._Pickler._batch_setitems
    save_dict = pickle._Pickler.save_dict

    serialize_provider(SettingsProvider({"b": 2, "a": 1}))

    assert pickle.Pickler is pickler
    assert pickle._Pickler._batch_setitems is batch_setitems
    assert pickle._Pickler.save_dict is save_dict


def test_serialize_provider_restores_pickler_when_pickling_fails():
    pickler = pickle.Pickler
    batch_setitems = pickle._Pickler._batch_setitems
    save_dict = pickle._Pickler.save_dict

    with pytest.raises(TypeError, match="cannot pickle Unpicklable"):
        serialize_provider(SettingsProvider({"value": Unpicklable()}))

    assert pickle.Pickler is pickler
    assert pickle._Pickler._batch_setitems is batch_setitems
    assert pickle._Pickler.save_dict is save_dict


def test_serialize_provider_many_times_does_not_exhaust_recursion():
    provider = SettingsProvider({"a": {"b": {"c": {"d": {"e": 1}}}}})

    for _ in range(sys.getrecursionlimit()):
        serialize_provider(provider)


def test_serialize_provider_sorts_dicts():
    first = serialize_provider(SettingsProvider({"a": 1, "b": 2, "c": 3}))
    second = serialize_provider(SettingsProvider({"c": 3, "b": 2, "a": 1}))

    assert first == second


def _loads(serialized: str):
    return dill.loads(base64.b64decode(serialized))


def test_serialize_provider_defined_outside_main_is_by_value():
    """
    Providers defined outside `__main__` must be serialized by value so that
    deserialization in the provider subprocess does not re-import the user's
    module (which would re-run module-level code and fail without the engine).
    Regression test for https://github.com/pulumi/pulumi/issues/7453.
    """
    # SettingsProvider is defined in this test module, not __main__.
    assert SettingsProvider.__module__ != "__main__"

    serialized = serialize_provider(SettingsProvider({"a": 1}))

    # Remove the class from its defining module to confirm no re-import is
    # needed. Capture the module reference first so we can restore it after.
    module = sys.modules[SettingsProvider.__module__]
    saved = module.__dict__.pop("SettingsProvider")
    try:
        restored = _loads(serialized)
        assert restored.settings == {"a": 1}
        # The restored class is reconstructed from the pickle, not re-imported.
        assert type(restored).__name__ == "SettingsProvider"
    finally:
        module.__dict__["SettingsProvider"] = saved


class _BaseAbstractProvider(ResourceProvider, metaclass=ABCMeta):
    serialize_modules_by_value = True

    @abstractmethod
    def _tag(self) -> str: ...


class _ConcreteAbstractProvider(_BaseAbstractProvider):
    def _tag(self) -> str:
        return "concrete"


def test_serialize_provider_handles_abc_hierarchy():
    """
    Providers that inherit from an abstract base defined in user code must
    serialize without the `cannot pickle '_abc._abc_data' object` error that
    killed the previous attempt at this fix (see pulumi/pulumi#7795).
    """
    serialized = serialize_provider(_ConcreteAbstractProvider())
    restored = _loads(serialized)
    assert restored._tag() == "concrete"


def test_serialize_provider_leaves_pulumi_classes_by_reference():
    """
    Our by-value override must only apply to user code; pulumi's own classes
    should remain by reference to keep the serialized payload small.
    """
    serialized = serialize_provider(SettingsProvider({}))
    raw = base64.b64decode(serialized)
    # The ResourceProvider base class should appear as a module+name reference,
    # not as inlined bytecode. "pulumi.dynamic.dynamic" is the module string
    # that would be written for a GLOBAL pickle op.
    assert b"pulumi.dynamic.dynamic" in raw


def test_serialize_provider_restores_dill_patches():
    """
    serialize_provider monkey-patches dill._dill internals; they must be
    restored on both the success and failure paths.
    """
    orig_locate = dill._dill._locate_function
    orig_builtin = dill._dill._is_builtin_module

    serialize_provider(SettingsProvider({}))
    assert dill._dill._locate_function is orig_locate
    assert dill._dill._is_builtin_module is orig_builtin

    with pytest.raises(TypeError, match="cannot pickle Unpicklable"):
        serialize_provider(SettingsProvider({"value": Unpicklable()}))
    assert dill._dill._locate_function is orig_locate
    assert dill._dill._is_builtin_module is orig_builtin
