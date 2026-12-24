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

import json
import os
import shutil
import tempfile
import unittest
from typing import List, Optional
import asyncio
from semver import VersionInfo

import pytest

from pulumi import Config, export
from pulumi.automation import (
    create_stack,
    create_or_select_stack,
    CommandError,
    ConfigMap,
    ConfigValue,
    Deployment,
    EngineEvent,
    InvalidVersionError,
    InlineSourceRuntimeError,
    LocalWorkspace,
    LocalWorkspaceOptions,
    OpType,
    PluginInfo,
    ProjectSettings,
    PulumiCommand,
    CommandResult,
    StackSummary,
    Stack,
    StackSettings,
    StackAlreadyExistsError,
    StackNotFoundError,
    fully_qualified_stack_name,
)
from pulumi.resource import (
    ComponentResource,
    CustomResource,
    ResourceOptions,
)

from .test_utils import (
    get_cloud_test_org,
    get_test_org,
    get_test_suffix,
    require_secret,
    stack_cleanup,
    stack_namer,
)

extensions = ["json", "yaml", "yml"]


def get_test_path(*paths):
    return os.path.join(os.path.dirname(os.path.abspath(__file__)), *paths)


def normalize_config_key(key: str, project_name: str):
    parts = key.split(":")
    if len(parts) < 2:
        return f"{project_name}:{key}"


def found_plugin(plugin_list: List[PluginInfo], name: str, version: str) -> bool:
    for plugin in plugin_list:
        if plugin.name == name and plugin.version == version:
            return True
    return False


def get_stack(stack_list: List[StackSummary], name: str) -> Optional[StackSummary]:
    for stack in stack_list:
        if stack.name == name:
            return stack
    return None


class TestLocalWorkspace(unittest.TestCase):
    def test_project_settings(self):
        for ext in extensions:
            ws = LocalWorkspace(work_dir=get_test_path("data", ext))
            settings = ws.project_settings()
            self.assertEqual(settings.name, "testproj")
            self.assertEqual(settings.runtime, "go")
            self.assertEqual(settings.description, "A minimal Go Pulumi program")

    def test_stack_settings(self):
        for ext in extensions:
            ws = LocalWorkspace(work_dir=get_test_path("data", ext))
            settings = ws.stack_settings("dev")
            self.assertEqual(settings.secrets_provider, "abc")
            self.assertEqual(settings.encryption_salt, "blahblah")
            self.assertEqual(settings.encrypted_key, "thisiskey")
            self.assertEqual(settings.config["plain"], "plain")
            self.assertEqual(settings.config["secure"].secure, "secret")

        settings_with_no_config = StackSettings(
            secrets_provider="blah", encrypted_key="thisiskey", encryption_salt="salty"
        )
        self.assertEqual(
            settings_with_no_config._serialize(),
            {
                "secretsprovider": "blah",
                "encryptedkey": "thisiskey",
                "encryptionsalt": "salty",
            },
        )

        config = {
            "cool": "sup",
            "foo": {"secure": "thisisasecret"},
        }
        settings_with_only_config = StackSettings(config=config)
        self.assertEqual(settings_with_only_config._serialize(), {"config": config})

    def test_stack_settings_reject_path_segments(self):
        with tempfile.TemporaryDirectory() as work_dir:
            ws = LocalWorkspace(work_dir=work_dir)
            settings = StackSettings(secrets_provider="abc")
            ws.save_stack_settings("org/project/dev..blue", settings)
            self.assertEqual(ws.stack_settings("dev..blue").secrets_provider, "abc")

            for name in (r"a\..\..\x", r"org/project/a\b", ".."):
                with self.subTest(name=name):
                    with self.assertRaises(ValueError):
                        ws.stack_settings(name)
                    with self.assertRaises(ValueError):
                        ws.save_stack_settings(name, settings)
                    with self.assertRaises(ValueError):
                        LocalWorkspace(
                            work_dir=work_dir, stack_settings={name: settings}
                        )

    def test_plugin_functions(self):
        ws = LocalWorkspace()
        # Install aws 6.1.0 plugin
        ws.install_plugin("aws", "v6.1.0")
        # Check the plugin is present
        plugin_list = ws.list_plugins()
        self.assertTrue(found_plugin(plugin_list, "aws", "6.1.0"))

        # Remove the plugin
        ws.remove_plugin("aws", "6.1.0")
        # Check that the plugin has been removed
        plugin_list = ws.list_plugins()
        self.assertFalse(found_plugin(plugin_list, "aws", "6.1.0"))

    @pytest.mark.usefixtures("cloud_backend")
    def test_stack_functions(self):
        require_secret("PULUMI_ACCESS_TOKEN")
        project_settings = ProjectSettings(name="python_test", runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_1_name = get_cloud_test_org() + "/" + f"first_{get_test_suffix()}"
        stack_2_name = get_cloud_test_org() + "/" + f"second_{get_test_suffix()}"

        # Create a stack
        ws.create_stack(stack_1_name)
        try:
            stacks = ws.list_stacks()
            stack_1 = get_stack(stacks, stack_1_name)

            # Check the stack exists
            self.assertIsNotNone(stack_1)
            # Check that it's current
            self.assertTrue(stack_1.current)

            # Create another stack
            ws.create_stack(stack_2_name)
            try:
                stacks = ws.list_stacks()
                stack_1 = get_stack(stacks, stack_1_name)
                stack_2 = get_stack(stacks, stack_2_name)

                # Check the second stack exists
                self.assertIsNotNone(stack_2)
                # Check that second stack is current but the first is not
                self.assertFalse(stack_1.current)
                self.assertTrue(stack_2.current)

                # Select the first stack again
                ws.select_stack(stack_1_name)
                stacks = ws.list_stacks()
                stack_1 = get_stack(stacks, stack_1_name)

                # Check the first stack is now current
                self.assertTrue(stack_1.current)

                # Get the current stack info
                current_stack = ws.stack()

                # Check that the name matches stack 1
                self.assertEqual(current_stack.name, stack_1_name)
            finally:
                ws.remove_stack(stack_2_name, force=True)
        finally:
            ws.remove_stack(stack_1_name, force=True)

        stacks = ws.list_stacks()
        stack_1 = get_stack(stacks, stack_1_name)
        stack_2 = get_stack(stacks, stack_2_name)

        # Check that they were both removed
        self.assertIsNone(stack_1)
        self.assertIsNone(stack_2)

    def test_who_am_i(self):
        ws = LocalWorkspace()
        result = ws.who_am_i()
        self.assertIsNotNone(result.user)
        self.assertIsNotNone(result.url)

    @pytest.mark.usefixtures("cloud_backend")
    def test_org_get_set_default_integration(self):
        # The local backend does not support organizations.
        require_secret("PULUMI_ACCESS_TOKEN")
        ws = LocalWorkspace()

        # Save the current default so we can restore it.
        original = ws.org_get_default()

        # Set a new default and verify.
        ws.org_set_default("definitely-not-pulumi")
        self.assertEqual(ws.org_get_default(), "definitely-not-pulumi")

        # Restore the original default.
        ws.org_set_default(original)

    def test_stack_init(self):
        project_name = "python_test"
        project_settings = ProjectSettings(name=project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)

        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            # Trying to create the stack again throws an error
            self.assertRaises(StackAlreadyExistsError, Stack.create, stack_name, ws)
            # Stack.select succeeds
            self.assertEqual(Stack.select(stack_name, ws).name, stack_name)
            # Stack.create_or_select succeeds
            self.assertEqual(Stack.create_or_select(stack_name, ws).name, stack_name)

    # If we rename a stack, we should be able to delete the stack by using the
    # new name.
    def test_stack_rename(self):
        project_name = "python_rename_test"
        project_settings = ProjectSettings(name=project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)

        stack = Stack.create(stack_name, ws)
        stack.rename(stack_name + "_renamed")

        # This will throw if the renamed stack doesn't exist.
        ws.remove_stack(stack_name + "_renamed")

    @pytest.mark.usefixtures("cloud_backend")
    def test_config_env_functions(self):
        require_secret("PULUMI_ACCESS_TOKEN")
        if get_cloud_test_org() != "moolumi":
            self.skipTest(
                "Skipping test because the required environments are in the moolumi org."
            )
        project_name = "python_env_test"
        project_settings = ProjectSettings(name=project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name, get_cloud_test_org())
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            # Ensure an env that doesn't exist errors
            self.assertRaises(CommandError, stack.add_environments, "non-existent-env")

            # Ensure envs that do exist can be added
            stack.add_environments(
                "automation-api-test-env", "automation-api-test-env-2"
            )

            # Ensure envs can be listed
            envs = stack.list_environments()
            self.assertListEqual(
                envs, ["automation-api-test-env", "automation-api-test-env-2"]
            )

            # Check that we can access config from each env.
            config = stack.get_all_config()
            self.assertEqual(config[f"{project_name}:new_key"].value, "test_value")
            self.assertEqual(config[f"{project_name}:also"].value, "business")

            # Ensure envs can be removed
            stack.remove_environment("automation-api-test-env-2")

            # Check that only one env remains
            envs = stack.list_environments()
            self.assertListEqual(envs, ["automation-api-test-env"])

            # Check that we can still access config from the remaining env,
            # and that the config from the removed env is no longer present.
            self.assertEqual(stack.get_config("new_key").value, "test_value")
            self.assertRaises(CommandError, stack.get_config, "also")

            stack.remove_environment("automation-api-test-env")
            self.assertRaises(CommandError, stack.get_config, "new_key")

            # Check that no envs remain
            envs = stack.list_environments()
            self.assertEqual(len(envs), 0)

    def test_config_functions(self):
        project_name = "python_test"
        project_settings = ProjectSettings(project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            config: ConfigMap = {
                "plain": ConfigValue(value="abc"),
                "secret": ConfigValue(value="def", secret=True),
            }

            plain_key = normalize_config_key("plain", project_name)
            secret_key = normalize_config_key("secret", project_name)

            self.assertRaises(CommandError, stack.get_config, plain_key)

            values = stack.get_all_config()
            self.assertEqual(len(values), 0)

            stack.set_all_config(config)
            values = stack.get_all_config()
            self.assertEqual(values[plain_key].value, "abc")
            self.assertFalse(values[plain_key].secret)
            self.assertEqual(values[secret_key].value, "def")
            self.assertTrue(values[secret_key].secret)

            stack.remove_config("plain")
            values = stack.get_all_config()
            self.assertEqual(len(values), 1)

            stack.set_config("foo", ConfigValue(value="bar"))
            values = stack.get_all_config()
            self.assertEqual(len(values), 2)

    def test_config_functions_path(self):
        project_name = "python_test"
        project_settings = ProjectSettings(project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            # test backward compatibility
            stack.set_config("key1", ConfigValue(value="value1"))
            # test new flag without subPath
            stack.set_config("key2", ConfigValue(value="value2"), path=False)
            # test new flag with subPath
            stack.set_config("key3.subKey1", ConfigValue(value="value3"), path=True)
            # test secret
            stack.set_config("key4", ConfigValue(value="value4", secret=True))
            # test subPath and key as secret
            stack.set_config(
                "key5.subKey1", ConfigValue(value="value5", secret=True), path=True
            )
            # test string with dots
            stack.set_config("key6.subKey1", ConfigValue(value="value6", secret=True))
            # test string with dots
            stack.set_config(
                "key7.subKey1", ConfigValue(value="value7", secret=True), path=False
            )
            # test subPath
            stack.set_config("key7.subKey2", ConfigValue(value="value8"), path=True)
            # test subPath
            stack.set_config("key7.subKey3", ConfigValue(value="value9"), path=True)

            # test backward compatibility
            cv1 = stack.get_config("key1")
            self.assertEqual(cv1.value, "value1")
            self.assertFalse(cv1.secret)

            # test new flag without subPath
            cv2 = stack.get_config("key2", path=False)
            self.assertEqual(cv2.value, "value2")
            self.assertFalse(cv2.secret)

            # test new flag with subPath
            cv3 = stack.get_config("key3.subKey1", path=True)
            self.assertEqual(cv3.value, "value3")
            self.assertFalse(cv3.secret)

            # test secret
            cv4 = stack.get_config("key4")
            self.assertEqual(cv4.value, "value4")
            self.assertTrue(cv4.secret)

            # test subPath and key as secret
            cv5 = stack.get_config("key5.subKey1", path=True)
            self.assertEqual(cv5.value, "value5")
            self.assertTrue(cv5.secret)

            # test string with dots
            cv6 = stack.get_config("key6.subKey1")
            self.assertEqual(cv6.value, "value6")
            self.assertTrue(cv6.secret)

            # test string with dots
            cv7 = stack.get_config("key7.subKey1", path=False)
            self.assertEqual(cv7.value, "value7")
            self.assertTrue(cv7.secret)

            # test string with dots
            cv8 = stack.get_config("key7.subKey2", path=True)
            self.assertEqual(cv8.value, "value8")
            self.assertFalse(cv8.secret)

            # test string with dots
            cv9 = stack.get_config("key7.subKey3", path=True)
            self.assertEqual(cv9.value, "value9")
            self.assertFalse(cv9.secret)

            stack.remove_config("key1")
            stack.remove_config("key2", path=False)
            stack.remove_config("key3", path=False)
            stack.remove_config("key4", path=False)
            stack.remove_config("key5", path=False)
            stack.remove_config("key6.subKey1", path=False)
            stack.remove_config("key7.subKey1", path=False)

            cfg = stack.get_all_config()
            self.assertEqual(
                cfg["python_test:key7"].value, '{"subKey2":"value8","subKey3":"value9"}'
            )

    def test_import_resources(self):
        ws = LocalWorkspace(
            work_dir=get_test_path("data", "import"),
            env_vars={"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION": "false"},
        )
        stack_name = stack_namer("import")
        stack = Stack.create(stack_name, ws)
        random_plugin_version = "4.16.3"
        ws.install_plugin("random", random_plugin_version)
        with stack_cleanup(stack, destroy=False):
            result = stack.import_resources(
                protect=False,
                resources=[
                    {
                        "type": "random:index/randomPassword:RandomPassword",
                        "name": "randomPassword",
                        "id": "supersecret",
                    }
                ],
            )

            self.assertEqual(result.summary.result, "succeeded")
            expected_generated_code_path = get_test_path(
                "data", "import", "expected_generated_code.yaml"
            )
            expected_generated_code = ""
            with open(expected_generated_code_path, "r") as codeFile:
                expected_generated_code = codeFile.read()
            self.assertEqual(result.generated_code, expected_generated_code)
            stack.destroy()
        ws.remove_plugin("random", random_plugin_version)

    def test_config_all_functions_path(self):
        project_name = "python_test"
        project_settings = ProjectSettings(project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            stack.set_all_config(
                {
                    "key1": ConfigValue(value="value1", secret=False),
                    "key2": ConfigValue(value="value2", secret=True),
                    "key3.subKey1": ConfigValue(value="value3", secret=False),
                    "key3.subKey2": ConfigValue(value="value4", secret=False),
                    "key3.subKey3": ConfigValue(value="value5", secret=False),
                    "key4.subKey1": ConfigValue(value="value6", secret=True),
                },
                path=True,
            )

            # test the SetAllConfigWithOptions configured the first item
            cv1 = stack.get_config("key1")
            self.assertEqual(cv1.value, "value1")
            self.assertFalse(cv1.secret)

            # test the SetAllConfigWithOptions configured the second item
            cv2 = stack.get_config("key2", path=False)
            self.assertEqual(cv2.value, "value2")
            self.assertTrue(cv2.secret)

            # test the SetAllConfigWithOptions configured the third item
            cv3 = stack.get_config("key3.subKey1", path=True)
            self.assertEqual(cv3.value, "value3")
            self.assertFalse(cv3.secret)

            # test the SetAllConfigWithOptions configured the third item
            cv4 = stack.get_config("key3.subKey2", path=True)
            self.assertEqual(cv4.value, "value4")
            self.assertFalse(cv4.secret)

            # test the SetAllConfigWithOptions configured the fourth item
            cv5 = stack.get_config("key4.subKey1", path=True)
            self.assertEqual(cv5.value, "value6")
            self.assertTrue(cv5.secret)

            stack.remove_all_config(
                ["key1", "key2", "key3.subKey1", "key3.subKey2", "key4"], path=True
            )

            cfg = stack.get_all_config()
            self.assertEqual(cfg["python_test:key3"].value, '{"subKey3":"value5"}')

    def test_bulk_config_ops(self):
        project_name = "python_test"
        project_settings = ProjectSettings(project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            config: ConfigMap = {
                "one": ConfigValue(value="one"),
                "two": ConfigValue(value="two"),
                "three": ConfigValue(value="three", secret=True),
                "four": ConfigValue(value="four", secret=True),
                "five": ConfigValue(value="five"),
                "six": ConfigValue(value="six"),
                "seven": ConfigValue(value="seven", secret=True),
                "eight": ConfigValue(value="eight", secret=True),
                "nine": ConfigValue(value="nine"),
                "ten": ConfigValue(value="ten"),
            }
            stack.set_all_config(config)
            stack.remove_all_config(list(config))

    def test_config_flag_like(self):
        project_name = "python_test"
        project_settings = ProjectSettings(project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            stack.set_config("key", ConfigValue(value="-value"))
            stack.set_config("secret-key", ConfigValue(value="-value", secret=True))
            all_config = stack.get_all_config()
            self.assertFalse(all_config["python_test:key"].secret)
            self.assertEqual(all_config["python_test:key"].value, "-value")
            self.assertTrue(all_config["python_test:secret-key"].secret)
            self.assertEqual(all_config["python_test:secret-key"].value, "-value")

    def test_set_all_config_json(self):
        project_name = "python_config_json_test"
        project_settings = ProjectSettings(project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            # Set config using JSON format
            config_json = json.dumps(
                {
                    f"{project_name}:plainKey": {
                        "value": "plainValue",
                        "secret": False,
                    },
                    f"{project_name}:secretKey": {
                        "value": "secretValue",
                        "secret": True,
                    },
                    f"{project_name}:numberKey": {
                        "value": "42",
                        "secret": False,
                    },
                }
            )

            stack.set_all_config_json(config_json)

            # Verify the config was set correctly
            all_config = stack.get_all_config()

            self.assertEqual(all_config[f"{project_name}:plainKey"].value, "plainValue")
            self.assertFalse(all_config[f"{project_name}:plainKey"].secret)

            self.assertTrue(all_config[f"{project_name}:secretKey"].secret)

            self.assertEqual(all_config[f"{project_name}:numberKey"].value, "42")
            self.assertFalse(all_config[f"{project_name}:numberKey"].secret)

    # This test requires a Pulumi.dev.yaml file because it reads nested config
    # from the file. Work on a copy because Pulumi may update the stack config.
    # We should also not include secrets in this config, because the secret encryption is only valid within
    # the context of a stack and org, and running this test in different orgs will fail if there are secrets.
    def test_nested_config(self):
        project_name = "nested_config"
        stack_name = fully_qualified_stack_name(get_test_org(), project_name, "dev")
        source_project_dir = get_test_path("data", project_name)
        project_dir = tempfile.mkdtemp()
        shutil.copytree(source_project_dir, project_dir, dirs_exist_ok=True)
        stack = create_or_select_stack(stack_name, work_dir=project_dir)

        all_config = stack.get_all_config()
        outer_val = all_config["nested_config:outer"]
        self.assertFalse(outer_val.secret)
        self.assertEqual(
            outer_val.value, '{"inner":"my_value","other":"something_else"}'
        )

        list_val = all_config["nested_config:myList"]
        self.assertFalse(list_val.secret)
        self.assertEqual(list_val.value, '["one","two","three"]')

        outer = stack.get_config("outer")
        self.assertFalse(outer.secret)
        self.assertEqual(
            outer_val.value, '{"inner":"my_value","other":"something_else"}'
        )

        arr = stack.get_config("myList")
        self.assertFalse(arr.secret)
        self.assertEqual(arr.value, '["one","two","three"]')

        # We're intentionally skipping removing this particular stack at the end of the test,
        # because it requires the Pulumi.dev.yaml file to be present, and we'll re-use this stack
        # name in other tests.

    @pytest.mark.usefixtures("cloud_backend")
    def test_tag_methods(self):
        # Tag methods are only supported in the cloud backend.
        require_secret("PULUMI_ACCESS_TOKEN")
        project_name = "python_test"
        runtime = "python"
        project_settings = ProjectSettings(name=project_name, runtime=runtime)
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name, get_cloud_test_org())
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            # Lists tag values
            result = ws.list_tags(stack_name)
            self.assertEqual(result["pulumi:project"], project_name)
            self.assertEqual(result["pulumi:runtime"], runtime)

            # Sets tag values
            ws.set_tag(stack_name, "foo", "bar")
            result = ws.list_tags(stack_name)
            self.assertEqual(result["foo"], "bar")

            # Removes tag values
            ws.remove_tag(stack_name, "foo")
            result = ws.list_tags(stack_name)
            self.assertTrue("foo" not in result)

            # Gets a single tag value
            result = ws.get_tag(stack_name, "pulumi:project")
            self.assertEqual(result, project_name)

    def test_list_stacks(self):
        mock_with_returned_stacks = PulumiCommand()
        mock_with_returned_stacks.run = lambda *args, **kwargs: CommandResult(
            stdout=json.dumps(
                [
                    {
                        "name": "testorg1/testproj1/teststack1",
                        "current": False,
                        "url": "https://app.pulumi.com/testorg1/testproj1/teststack1",
                    },
                    {
                        "name": "testorg1/testproj1/teststack2",
                        "current": False,
                        "url": "https://app.pulumi.com/testorg1/testproj1/teststack2",
                    },
                ]
            ),
            stderr="",
            code=0,
        )
        ws = LocalWorkspace(pulumi_command=mock_with_returned_stacks)
        stacks = ws.list_stacks()
        self.assertEqual(len(stacks), 2)
        self.assertEqual(stacks[0].name, "testorg1/testproj1/teststack1")
        self.assertEqual(stacks[0].current, False)
        self.assertEqual(
            stacks[0].url, "https://app.pulumi.com/testorg1/testproj1/teststack1"
        )
        self.assertEqual(stacks[1].name, "testorg1/testproj1/teststack2")
        self.assertEqual(stacks[1].current, False)
        self.assertEqual(
            stacks[1].url, "https://app.pulumi.com/testorg1/testproj1/teststack2"
        )

    def test_list_stacks_with_correct_params(self):
        captured_args = []
        mock_with_returned_stacks = PulumiCommand()
        mock_with_returned_stacks.run = lambda *args, **kwargs: (
            captured_args.append(args[0]),
            CommandResult(
                stdout=json.dumps(
                    [
                        {
                            "name": "testorg1/testproj1/teststack1",
                            "current": False,
                            "url": "https://app.pulumi.com/testorg1/testproj1/teststack1",
                        },
                        {
                            "name": "testorg1/testproj2/teststack2",
                            "current": False,
                            "url": "https://app.pulumi.com/testorg1/testproj2/teststack2",
                        },
                    ]
                ),
                stderr="",
                code=0,
            ),
        )[1]
        ws = LocalWorkspace(pulumi_command=mock_with_returned_stacks)
        ws.list_stacks()
        self.assertEqual(captured_args[0], ["stack", "ls", "--json"])

    def test_list_all_stacks(self):
        mock_with_returned_stacks = PulumiCommand()
        mock_with_returned_stacks.run = lambda *args, **kwargs: CommandResult(
            stdout=json.dumps(
                [
                    {
                        "name": "testorg1/testproj1/teststack1",
                        "current": False,
                        "url": "https://app.pulumi.com/testorg1/testproj1/teststack1",
                    },
                    {
                        "name": "testorg1/testproj2/teststack2",
                        "current": False,
                        "url": "https://app.pulumi.com/testorg1/testproj2/teststack2",
                    },
                ]
            ),
            stderr="",
            code=0,
        )
        ws = LocalWorkspace(pulumi_command=mock_with_returned_stacks)
        stacks = ws.list_stacks(include_all=True)
        self.assertEqual(len(stacks), 2)
        self.assertEqual(stacks[0].name, "testorg1/testproj1/teststack1")
        self.assertEqual(stacks[0].current, False)
        self.assertEqual(
            stacks[0].url, "https://app.pulumi.com/testorg1/testproj1/teststack1"
        )
        self.assertEqual(stacks[1].name, "testorg1/testproj2/teststack2")
        self.assertEqual(stacks[1].current, False)
        self.assertEqual(
            stacks[1].url, "https://app.pulumi.com/testorg1/testproj2/teststack2"
        )

    def test_list_all_stacks_with_correct_params(self):
        captured_args = []
        mock_with_returned_stacks = PulumiCommand()
        mock_with_returned_stacks.run = lambda *args, **kwargs: (
            captured_args.append(args[0]),
            CommandResult(
                stdout=json.dumps(
                    [
                        {
                            "name": "testorg1/testproj1/teststack1",
                            "current": False,
                            "url": "https://app.pulumi.com/testorg1/testproj1/teststack1",
                        },
                        {
                            "name": "testorg1/testproj2/teststack2",
                            "current": False,
                            "url": "https://app.pulumi.com/testorg1/testproj2/teststack2",
                        },
                    ]
                ),
                stderr="",
                code=0,
            ),
        )[1]
        ws = LocalWorkspace(pulumi_command=mock_with_returned_stacks)
        ws.list_stacks(include_all=True)
        self.assertEqual(captured_args[0], ["stack", "ls", "--json", "--all"])

    def test_stack_status_methods(self):
        project_name = "python_test"
        project_settings = ProjectSettings(name=project_name, runtime="python")
        ws = LocalWorkspace(project_settings=project_settings)
        stack_name = stack_namer(project_name)
        stack = Stack.create(stack_name, ws)
        with stack_cleanup(stack, destroy=False):
            history = stack.history()
            self.assertEqual(len(history), 0)
            info = stack.info()
            self.assertIsNone(info)

    def test_stack_lifecycle_local_program(self):
        project_name = "testproj"
        stack_name = stack_namer(project_name)
        work_dir = get_test_path("data", project_name)
        stack = create_stack(stack_name, work_dir=work_dir)
        self.assertIsNone(print(stack))
        with stack_cleanup(stack):
            config: ConfigMap = {
                "bar": ConfigValue(value="abc"),
                "buzz": ConfigValue(value="secret", secret=True),
            }
            stack.set_all_config(config)

            # pulumi up
            up_res = stack.up()
            self.assertEqual(len(up_res.outputs), 3)
            self.assertEqual(up_res.outputs["exp_static"].value, "foo")
            self.assertFalse(up_res.outputs["exp_static"].secret)
            self.assertEqual(up_res.outputs["exp_cfg"].value, "abc")
            self.assertFalse(up_res.outputs["exp_cfg"].secret)
            self.assertEqual(up_res.outputs["exp_secret"].value, "secret")
            self.assertTrue(up_res.outputs["exp_secret"].secret)
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi preview
            preview_result = stack.preview()
            self.assertEqual(preview_result.change_summary.get(OpType.SAME), 1)

            # pulumi refresh
            refresh_res = stack.refresh()
            self.assertEqual(refresh_res.summary.kind, "refresh")
            self.assertEqual(refresh_res.summary.result, "succeeded")

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_stack_lifecycle_inline_program(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        stack_config: ConfigMap = {
            "bar": ConfigValue(value="abc"),
            "buzz": ConfigValue(value="secret", secret=True),
        }

        with stack_cleanup(stack):
            stack.set_all_config(stack_config)

            # pulumi up
            up_res = stack.up()
            self.assertEqual(len(up_res.outputs), 3)
            self.assertEqual(up_res.outputs["exp_static"].value, "foo")
            self.assertFalse(up_res.outputs["exp_static"].secret)
            self.assertEqual(up_res.outputs["exp_cfg"].value, "abc")
            self.assertFalse(up_res.outputs["exp_cfg"].secret)
            self.assertEqual(up_res.outputs["exp_secret"].value, "secret")
            self.assertTrue(up_res.outputs["exp_secret"].secret)
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi preview
            preview_result = stack.preview()
            self.assertEqual(preview_result.change_summary.get(OpType.SAME), 1)

            # pulumi refresh
            refresh_res = stack.refresh()
            self.assertEqual(refresh_res.summary.kind, "refresh")
            self.assertEqual(refresh_res.summary.result, "succeeded")

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_stack_lifecycle_inline_program_run_program(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        stack_config: ConfigMap = {
            "bar": ConfigValue(value="abc"),
            "buzz": ConfigValue(value="secret", secret=True),
        }

        with stack_cleanup(stack):
            stack.set_all_config(stack_config)

            # pulumi up
            up_res = stack.up(run_program=True)
            self.assertEqual(len(up_res.outputs), 3)
            self.assertEqual(up_res.outputs["exp_static"].value, "foo")
            self.assertFalse(up_res.outputs["exp_static"].secret)
            self.assertEqual(up_res.outputs["exp_cfg"].value, "abc")
            self.assertFalse(up_res.outputs["exp_cfg"].secret)
            self.assertEqual(up_res.outputs["exp_secret"].value, "secret")
            self.assertTrue(up_res.outputs["exp_secret"].secret)
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi preview
            preview_result = stack.preview(run_program=True)
            self.assertEqual(preview_result.change_summary.get(OpType.SAME), 1)

            # pulumi refresh
            refresh_res = stack.refresh(run_program=True)
            self.assertEqual(refresh_res.summary.kind, "refresh")
            self.assertEqual(refresh_res.summary.result, "succeeded")

            # pulumi refresh --preview-only
            preview_refresh_res = stack.preview_refresh(run_program=True)
            self.assertEqual(preview_refresh_res.change_summary, {"same": 1})

            # pulumi destroy --preview-only
            preview_destroy_res = stack.preview_destroy(run_program=True)
            self.assertEqual(preview_destroy_res.change_summary.get("delete"), 1)

            # pulumi destroy
            destroy_res = stack.destroy(run_program=True)
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_on_error(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        with stack_cleanup(stack):
            error = ""

            def logger(e):
                nonlocal error
                error += e

            try:
                stack.up(color="vibrant grey", on_error=logger)
            except:
                self.assertNotEqual(error, "")

            self.assertIn("error: unsupported color", error)
            error = ""

            up_res = stack.up()
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi preview
            try:
                stack.preview(color="plum yellow", on_error=logger)
            except:
                self.assertNotEqual(error, "")

            self.assertIn("error: unsupported color", error)
            error = ""

            # pulumi refresh
            try:
                stack.refresh(color="inquisitive heliotrope", on_error=logger)
            except:
                self.assertNotEqual(error, "")

            self.assertIn("error: unsupported color", error)
            error = ""

            refresh_res = stack.refresh()
            self.assertEqual(refresh_res.summary.kind, "refresh")
            self.assertEqual(refresh_res.summary.result, "succeeded")

            # pulumi destroy
            try:
                stack.refresh(color="violent orange", on_error=logger)
            except:
                self.assertNotEqual(error, "")

            self.assertIn("error: unsupported color", error)
            error = ""

            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_preview_refresh(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_or_select_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        with stack_cleanup(stack):
            # pulumi up
            stack.up()

            # pulumi refresh
            refresh_res = stack.preview_refresh()
            self.assertEqual(refresh_res.change_summary, {"same": 1})

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_preview_refresh_with_resource(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_or_select_stack(
            stack_name, program=pulumi_program_with_resource, project_name=project_name
        )

        with stack_cleanup(stack):
            # pulumi up
            stack.up()

            # pulumi refresh
            refresh_res = stack.preview_refresh(expect_no_changes=True)
            self.assertEqual(refresh_res.change_summary, {"same": 2})

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_preview_destroy(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_or_select_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        with stack_cleanup(stack):
            # pulumi up
            stack.up()

            # pulumi destroy
            destroy_res = stack.preview_destroy()
            self.assertEqual(destroy_res.change_summary, {"delete": 1})

    def test_preview_destroy_with_resource(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_or_select_stack(
            stack_name, program=pulumi_program_with_resource, project_name=project_name
        )

        with stack_cleanup(stack):
            # pulumi up
            stack.up()

            # pulumi destroy
            destroy_res = stack.preview_destroy()
            self.assertEqual(destroy_res.change_summary, {"delete": 2})

            # a second preview should produce the same result
            destroy_res = stack.preview_destroy()
            self.assertEqual(destroy_res.change_summary, {"delete": 2})

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_preview_with_json(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_or_select_stack(
            stack_name, program=pulumi_program_with_resource, project_name=project_name
        )

        with stack_cleanup(stack):
            # pulumi up
            stack.up()

            # pulumi preview
            preview_res = stack.preview(json=True)

            result = json.loads(preview_res.stdout)

            # Check that the JSON output could be parsed.
            assert result is not None

            # pulumi destroy to clean up
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_stack_lifecycle_inline_program_remove_without_destroy(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program_with_resource, project_name=project_name
        )

        stack.up()

        # we shouldn't be able to remove the stack without force
        # since the stack has an active resource
        with self.assertRaises(CommandError):
            stack.workspace.remove_stack(stack_name)

        stack.workspace.remove_stack(stack_name, force=True)

        # we shouldn't be able to select the stack after it's been removed
        # we expect this error
        with self.assertRaises(StackNotFoundError):
            stack.workspace.select_stack(stack_name)

    def test_stack_lifecycle_inline_program_destroy_with_remove(self):
        # Arrange.
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program_with_resource, project_name=project_name
        )

        stack.up()

        # Act.
        stack.destroy(remove=True)

        # Assert.
        with self.assertRaises(StackNotFoundError):
            stack.workspace.select_stack(stack_name)

    def test_stack_lifecycle_async_inline_program(self):
        project_name = "async_inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=async_pulumi_program, project_name=project_name
        )

        stack_config: ConfigMap = {
            "bar": ConfigValue(value="abc"),
            "buzz": ConfigValue(value="secret", secret=True),
        }

        with stack_cleanup(stack):
            stack.set_all_config(stack_config)

            # pulumi up
            up_res = stack.up()
            self.assertEqual(len(up_res.outputs), 3)
            self.assertEqual(up_res.outputs["exp_static"].value, "foo")
            self.assertFalse(up_res.outputs["exp_static"].secret)
            self.assertEqual(up_res.outputs["exp_cfg"].value, "abc")
            self.assertFalse(up_res.outputs["exp_cfg"].secret)
            self.assertEqual(up_res.outputs["exp_secret"].value, "secret")
            self.assertTrue(up_res.outputs["exp_secret"].secret)
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi preview
            preview_result = stack.preview()
            self.assertEqual(preview_result.change_summary.get(OpType.SAME), 1)

            # pulumi refresh
            refresh_res = stack.refresh()
            self.assertEqual(refresh_res.summary.kind, "refresh")
            self.assertEqual(refresh_res.summary.result, "succeeded")

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_stack_lifecycle_inline_program_with_exclude_protected(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)

        def destroy_program():
            class MyComponentResource(ComponentResource):
                def __init__(
                    self,
                    name: str,
                    opts: Optional[ResourceOptions] = None,
                ):
                    super(MyComponentResource, self).__init__(
                        "my:module:MyResource", name, None, opts
                    )

            config = Config()
            protect = config.get_bool("protect", False)

            MyComponentResource("protected", opts=ResourceOptions(protect=protect))
            MyComponentResource("unprotected")

        stack = create_stack(
            stack_name, program=destroy_program, project_name=project_name
        )

        with stack_cleanup(stack):
            # pulumi up
            stack.set_all_config({"protect": ConfigValue(value="true")})
            up_res = stack.up()
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi destroy with exclude protected
            destroy_res = stack.destroy(exclude_protected=True)
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")
            self.assertRegex(
                destroy_res.stdout, "All unprotected resources were destroyed"
            )

            # unprotect resources
            stack.remove_config("protect")
            up_res = stack.up()
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi destroy without exclude protected
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    def test_supports_stack_outputs(self):
        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        stack_config: ConfigMap = {
            "bar": ConfigValue(value="abc"),
            "buzz": ConfigValue(value="secret", secret=True),
        }

        def assert_outputs(outputs):
            self.assertEqual(len(outputs), 3)
            self.assertEqual(outputs["exp_static"].value, "foo")
            self.assertFalse(outputs["exp_static"].secret)
            self.assertEqual(outputs["exp_cfg"].value, "abc")
            self.assertFalse(outputs["exp_cfg"].secret)
            self.assertEqual(outputs["exp_secret"].value, "secret")
            self.assertTrue(outputs["exp_secret"].secret)

        with stack_cleanup(stack):
            stack.set_all_config(stack_config)

            initial_outputs = stack.outputs()
            self.assertEqual(len(initial_outputs), 0)

            # pulumi up
            up_res = stack.up()
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")
            assert_outputs(up_res.outputs)

            outputs_after_up = stack.outputs()
            assert_outputs(outputs_after_up)

            # pulumi destroy
            destroy_res = stack.destroy()
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

            outputs_after_destroy = stack.outputs()
            self.assertEqual(len(outputs_after_destroy), 0)

    def test_stack_outputs_nested_secret(self):
        def program():
            export("exp_nested", {"inner": Config().get_secret("buzz")})

        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(stack_name, program=program, project_name=project_name)

        with stack_cleanup(stack):
            stack.set_config("buzz", ConfigValue(value="secret", secret=True))

            up_res = stack.up()
            self.assertEqual(up_res.outputs["exp_nested"].value, {"inner": "secret"})
            self.assertTrue(up_res.outputs["exp_nested"].secret)

    def test_pulumi_version(self):
        ws = LocalWorkspace()
        self.assertIsNotNone(ws.pulumi_version)
        self.assertRegex(ws.pulumi_version, r"(\d+\.)(\d+\.)(\d+)(-.*)?")

    def test_refresh(self):
        ws = LocalWorkspace()

        project_name = "testrefresh"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )
        with stack_cleanup(stack):
            # pulumi up
            stack.up()

            # preview with refresh
            pre_res = stack.preview(refresh=True)
            self.assertRegex(pre_res.stdout, r".*refreshing.*")

            # up with refresh
            up_res = stack.up(refresh=True)
            self.assertRegex(up_res.stdout, r".*refreshing.*")

            # destroy with refresh
            destroy_res = stack.destroy(refresh=True)
            self.assertRegex(destroy_res.stdout, r".*refreshing.*")

    def test_pulumi_command(self):
        p = PulumiCommand()
        ws = LocalWorkspace(pulumi_command=p)
        self.assertIsNotNone(ws.pulumi_version)
        self.assertRegex(ws.pulumi_version, r"(\d+\.)(\d+\.)(\d+)(-.*)?")
        self.assertEqual(p.version, ws.pulumi_command.version)

    def test_project_settings_respected(self):
        project_name = "correct_project"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name,
            program=pulumi_program,
            project_name=project_name,
            opts=LocalWorkspaceOptions(work_dir=get_test_path("data", project_name)),
        )
        with stack_cleanup(stack, destroy=False):
            project_settings = stack.workspace.project_settings()
            self.assertEqual(project_settings.description, "This is a description")

    def test_project_settings_populates_main(self):
        main_cases = [
            ("none", None, os.getcwd()),
            ("blank", "", ""),
            ("string", "foo", "foo"),
        ]

        for case_name, initial_main, expected_main in main_cases:
            project_name = f"project_populates_main_with_{case_name}"
            stack_name = stack_namer(project_name)
            project_settings = ProjectSettings(
                name=project_name, runtime="python", main=initial_main
            )
            stack = create_stack(
                stack_name,
                program=pulumi_program,
                project_name=project_name,
                opts=LocalWorkspaceOptions(project_settings=project_settings),
            )
            with stack_cleanup(stack, destroy=False):
                project_settings = stack.workspace.project_settings()
                self.assertEqual(expected_main, project_settings.main)

    def test_structured_events(self):
        project_name = "structured_events"
        stack_name = stack_namer(project_name)
        stack = create_stack(
            stack_name, program=pulumi_program, project_name=project_name
        )

        stack_config: ConfigMap = {
            "bar": ConfigValue(value="abc"),
            "buzz": ConfigValue(value="secret", secret=True),
        }

        with stack_cleanup(stack):
            stack.set_all_config(stack_config)

            # can't mutate a bool from the callback, so use a single-item list
            seen_summary_event = [False]

            def find_summary_event(event: EngineEvent):
                if event.summary_event:
                    seen_summary_event[0] = True

            # pulumi up
            up_res = stack.up(on_event=find_summary_event)
            self.assertEqual(seen_summary_event[0], True, "No SummaryEvent for `up`")
            self.assertEqual(up_res.summary.kind, "update")
            self.assertEqual(up_res.summary.result, "succeeded")

            # pulumi preview
            seen_summary_event[0] = False
            pre_res = stack.preview(on_event=find_summary_event)
            self.assertEqual(
                seen_summary_event[0], True, "No SummaryEvent for `preview`"
            )
            self.assertEqual(pre_res.change_summary.get(OpType.SAME), 1)

            # pulumi refresh
            seen_summary_event[0] = False
            refresh_res = stack.refresh(on_event=find_summary_event)
            self.assertEqual(
                seen_summary_event[0], True, "No SummaryEvent for `refresh`"
            )
            self.assertEqual(refresh_res.summary.kind, "refresh")
            self.assertEqual(refresh_res.summary.result, "succeeded")

            # pulumi destroy
            seen_summary_event[0] = False
            destroy_res = stack.destroy(on_event=find_summary_event)
            self.assertEqual(
                seen_summary_event[0], True, "No SummaryEvent for `destroy`"
            )
            self.assertEqual(destroy_res.summary.kind, "destroy")
            self.assertEqual(destroy_res.summary.result, "succeeded")

    # TODO[pulumi/pulumi#7127]: Re-enabled the warning.
    @unittest.skip(
        "Temporarily skipping test until we've re-enabled the warning - pulumi/pulumi#7127"
    )
    def test_secret_config_warnings(self):
        def program():
            config = Config()

            config.get("plainstr1")
            config.require("plainstr2")
            config.get_secret("plainstr3")
            config.require_secret("plainstr4")

            config.get_bool("plainbool1")
            config.require_bool("plainbool2")
            config.get_secret_bool("plainbool3")
            config.require_secret_bool("plainbool4")

            config.get_int("plainint1")
            config.require_int("plainint2")
            config.get_secret_int("plainint3")
            config.require_secret_int("plainint4")

            config.get_float("plainfloat1")
            config.require_float("plainfloat2")
            config.get_secret_float("plainfloat3")
            config.require_secret_float("plainfloat4")

            config.get_object("plainobj1")
            config.require_object("plainobj2")
            config.get_secret_object("plainobj3")
            config.require_secret_object("plainobj4")

            config.get("str1")
            config.require("str2")
            config.get_secret("str3")
            config.require_secret("str4")

            config.get_bool("bool1")
            config.require_bool("bool2")
            config.get_secret_bool("bool3")
            config.require_secret_bool("bool4")

            config.get_int("int1")
            config.require_int("int2")
            config.get_secret_int("int3")
            config.require_secret_int("int4")

            config.get_float("float1")
            config.require_float("float2")
            config.get_secret_float("float3")
            config.require_secret_float("float4")

            config.get_object("obj1")
            config.require_object("obj2")
            config.get_secret_object("obj3")
            config.require_secret_object("obj4")

        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(stack_name, program=program, project_name=project_name)

        stack_config: ConfigMap = {
            "plainstr1": ConfigValue(value="1"),
            "plainstr2": ConfigValue(value="2"),
            "plainstr3": ConfigValue(value="3"),
            "plainstr4": ConfigValue(value="4"),
            "plainbool1": ConfigValue(value="true"),
            "plainbool2": ConfigValue(value="true"),
            "plainbool3": ConfigValue(value="true"),
            "plainbool4": ConfigValue(value="true"),
            "plainint1": ConfigValue(value="1"),
            "plainint2": ConfigValue(value="2"),
            "plainint3": ConfigValue(value="3"),
            "plainint4": ConfigValue(value="4"),
            "plainfloat1": ConfigValue(value="1.1"),
            "plainfloat2": ConfigValue(value="2.2"),
            "plainfloat3": ConfigValue(value="3.3"),
            "plainfloat4": ConfigValue(value="4.3"),
            "plainobj1": ConfigValue(value="{}"),
            "plainobj2": ConfigValue(value="{}"),
            "plainobj3": ConfigValue(value="{}"),
            "plainobj4": ConfigValue(value="{}"),
            "str1": ConfigValue(value="1", secret=True),
            "str2": ConfigValue(value="2", secret=True),
            "str3": ConfigValue(value="3", secret=True),
            "str4": ConfigValue(value="4", secret=True),
            "bool1": ConfigValue(value="true", secret=True),
            "bool2": ConfigValue(value="true", secret=True),
            "bool3": ConfigValue(value="true", secret=True),
            "bool4": ConfigValue(value="true", secret=True),
            "int1": ConfigValue(value="1", secret=True),
            "int2": ConfigValue(value="2", secret=True),
            "int3": ConfigValue(value="3", secret=True),
            "int4": ConfigValue(value="4", secret=True),
            "float1": ConfigValue(value="1.1", secret=True),
            "float2": ConfigValue(value="2.2", secret=True),
            "float3": ConfigValue(value="3.3", secret=True),
            "float4": ConfigValue(value="4.4", secret=True),
            "obj1": ConfigValue(value="{}", secret=True),
            "obj2": ConfigValue(value="{}", secret=True),
            "obj3": ConfigValue(value="{}", secret=True),
            "obj4": ConfigValue(value="{}", secret=True),
        }

        with stack_cleanup(stack):
            stack.set_all_config(stack_config)

            events: List[str] = []

            def find_diagnostic_events(event: EngineEvent):
                if (
                    event.diagnostic_event
                    and event.diagnostic_event.severity == "warning"
                ):
                    events.append(event.diagnostic_event.message)

            expected_warnings = [
                "Configuration 'inline_python:str1' value is a secret; use `get_secret` instead of `get`",
                "Configuration 'inline_python:str2' value is a secret; use `require_secret` instead of `require`",
                "Configuration 'inline_python:bool1' value is a secret; use `get_secret_bool` instead of `get_bool`",
                "Configuration 'inline_python:bool2' value is a secret; use `require_secret_bool` instead of `require_bool`",
                "Configuration 'inline_python:int1' value is a secret; use `get_secret_int` instead of `get_int`",
                "Configuration 'inline_python:int2' value is a secret; use `require_secret_int` instead of `require_int`",
                "Configuration 'inline_python:float1' value is a secret; use `get_secret_float` instead of `get_float`",
                "Configuration 'inline_python:float2' value is a secret; use `require_secret_float` instead of `require_float`",
                "Configuration 'inline_python:obj1' value is a secret; use `get_secret_object` instead of `get_object`",
                "Configuration 'inline_python:obj2' value is a secret; use `require_secret_object` instead of `require_object`",
            ]

            # These keys should not be in any warning messages.
            unexpected_warnings = [
                "plainstr1",
                "plainstr2",
                "plainstr3",
                "plainstr4",
                "plainbool1",
                "plainbool2",
                "plainbool3",
                "plainbool4",
                "plainint1",
                "plainint2",
                "plainint3",
                "plainint4",
                "plainfloat1",
                "plainfloat2",
                "plainfloat3",
                "plainfloat4",
                "plainobj1",
                "plainobj2",
                "plainobj3",
                "plainobj4",
                "str3",
                "str4",
                "bool3",
                "bool4",
                "int3",
                "int4",
                "float3",
                "float4",
                "obj3",
                "obj4",
            ]

            def validate(warnings: List[str]):
                for expected in expected_warnings:
                    found = False
                    for warning in warnings:
                        if expected in warning:
                            found = True
                            break
                    self.assertTrue(found, "expected warning not found")
                for unexpected in unexpected_warnings:
                    for warning in warnings:
                        self.assertFalse(
                            unexpected in warning,
                            f"Unexpected ${unexpected}' found in warning",
                        )

            # pulumi preview
            stack.preview(on_event=find_diagnostic_events)
            validate(events)

            # pulumi up
            events = []
            stack.up(on_event=find_diagnostic_events)
            validate(events)

    def test_install(self):
        class MockCmd(PulumiCommand):
            # high enough to support --use-language-version-tools
            version = VersionInfo(3, 130, 0)

            def run(self, *args, **kwargs):
                self.args = args
                self.kwars = kwargs
                return CommandResult(stdout="", stderr="", code=0)

        mock_cmd = MockCmd()
        ws = LocalWorkspace(pulumi_command=mock_cmd)
        ws.install()
        self.assertEqual(mock_cmd.args[0], ["install"])
        ws.install(no_dependencies=True)
        self.assertEqual(mock_cmd.args[0], ["install", "--no-dependencies"])
        ws.install(no_plugins=True)
        self.assertEqual(mock_cmd.args[0], ["install", "--no-plugins"])
        ws.install(reinstall=True)
        self.assertEqual(mock_cmd.args[0], ["install", "--reinstall"])
        ws.install(use_language_version_tools=True)
        self.assertEqual(mock_cmd.args[0], ["install", "--use-language-version-tools"])
        ws.install(
            no_dependencies=True,
            no_plugins=True,
            reinstall=True,
            use_language_version_tools=True,
        )
        self.assertEqual(
            mock_cmd.args[0],
            [
                "install",
                "--use-language-version-tools",
                "--no-plugins",
                "--no-dependencies",
                "--reinstall",
            ],
        )

        # not high enough to support --use-language-version-tools
        mock_cmd.version = VersionInfo(3, 100, 0)
        self.assertRaises(
            InvalidVersionError, ws.install, use_language_version_tools=True
        )

        # not high enough to support install
        mock_cmd.version = VersionInfo(3, 90)
        self.assertRaises(InvalidVersionError, ws.install)

    def test_new(self):
        class MockCmd(PulumiCommand):
            version = VersionInfo(3, 130, 0)

            def run(self, *args, **kwargs):
                self.args = args
                self.kwargs = kwargs
                return CommandResult(stdout="", stderr="", code=0)

        mock_cmd = MockCmd()
        ws = LocalWorkspace(pulumi_command=mock_cmd)

        # The generated interface emits flags in alphabetical order and adds a
        # ``--`` separator before positional arguments.
        #
        # Basic call with no options.
        ws.new()
        self.assertEqual(mock_cmd.args[0], ["new", "--yes"])

        # With template.
        ws.new("typescript")
        self.assertEqual(mock_cmd.args[0], ["new", "--yes", "--", "typescript"])

        # With name and generate-only.
        ws.new(name="my-project", generate_only=True, force=True)
        self.assertEqual(
            mock_cmd.args[0],
            ["new", "--yes", "--force", "--generate-only", "--name", "my-project"],
        )

        # With config and template.
        ws.new(
            "aws-typescript",
            config=["aws:region=us-east-1", "project:env=dev"],
            config_path=True,
            description="A test project",
            stack="dev",
        )
        self.assertEqual(
            mock_cmd.args[0],
            [
                "new",
                "--yes",
                "--config",
                "aws:region=us-east-1",
                "--config",
                "project:env=dev",
                "--config-path",
                "--description",
                "A test project",
                "--stack",
                "dev",
                "--",
                "aws-typescript",
            ],
        )

        # With all boolean flags.
        ws.new(
            "yaml",
            config_path=True,
            force=True,
            generate_only=True,
            list_templates=True,
            offline=True,
            remote_stack_config=True,
            template_mode=True,
        )
        self.assertEqual(
            mock_cmd.args[0],
            [
                "new",
                "--yes",
                "--config-path",
                "--force",
                "--generate-only",
                "--list-templates",
                "--offline",
                "--remote-stack-config",
                "--template-mode",
                "--",
                "yaml",
            ],
        )

    def test_new_generate_only(self):
        template_dir = os.path.join(os.path.dirname(__file__), "data", "new_template")
        with tempfile.TemporaryDirectory() as tmp_dir:
            ws = LocalWorkspace(
                work_dir=tmp_dir,
                env_vars={"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION": "false"},
            )
            result = ws.new(
                template_dir,
                name="test-new-project",
                generate_only=True,
                force=True,
            )
            self.assertIsNotNone(result)

            # Verify a Pulumi.yaml was created with the correct project name.
            proj_path = os.path.join(tmp_dir, "Pulumi.yaml")
            self.assertTrue(os.path.isfile(proj_path))
            with open(proj_path) as f:
                contents = f.read()
            self.assertIn("name: test-new-project", contents)

    def test_new_generate_only_in_sub_dir(self):
        template_dir = os.path.join(os.path.dirname(__file__), "data", "new_template")
        with tempfile.TemporaryDirectory() as tmp_dir:
            ws = LocalWorkspace(
                work_dir=tmp_dir,
                env_vars={"PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION": "false"},
            )
            sub_dir = os.path.join(tmp_dir, "subproject")
            result = ws.new(
                template_dir,
                name="sub-project",
                description="A sub-project for testing",
                dir=sub_dir,
                generate_only=True,
                force=True,
            )
            self.assertIsNotNone(result)

            # Verify the project was created in the subdirectory.
            proj_path = os.path.join(sub_dir, "Pulumi.yaml")
            self.assertTrue(os.path.isfile(proj_path))
            with open(proj_path) as f:
                contents = f.read()
            self.assertIn("name: sub-project", contents)
            self.assertIn("description: A sub-project for testing", contents)

    @pytest.mark.timeout(20)  # This test will hang indefinitely if the bug is present
    def test_pytest_raises_does_not_hang(self):
        # This inline program is itself a test, just as a user could write using the
        # automation API for writing their tests.
        # This test is a regression test for
        # https://github.com/pulumi/pulumi/issues/17133 where a test failure
        # should cause `stack.preview()` to fail, but would instead hang
        # indefinitely.
        def program():
            with pytest.raises(ValueError):
                _a = 1 + 2  # No error here, pytest.raises should fail

        project_name = "inline_python"
        stack_name = stack_namer(project_name)
        stack = create_stack(stack_name, program=program, project_name=project_name)
        with stack_cleanup(stack, destroy=False):
            # We expect the above program to fail.
            with pytest.raises(InlineSourceRuntimeError):
                stack.preview()


def pulumi_program():
    config = Config()
    export("exp_static", "foo")
    export("exp_cfg", config.get("bar"))
    export("exp_secret", config.get_secret("buzz"))


def pulumi_program_with_resource():
    class MyComponentResource(ComponentResource):
        def __init__(
            self,
            name: str,
            opts: Optional[ResourceOptions] = None,
        ):
            super(MyComponentResource, self).__init__(
                "my:module:MyResource", name, None, opts
            )

    MyComponentResource("res")


async def async_pulumi_program():
    await asyncio.sleep(1)
    config = Config()
    export("exp_static", "foo")
    export("exp_cfg", config.get("bar"))
    export("exp_secret", config.get_secret("buzz"))


@pytest.mark.parametrize(
    "key,default", [("string", None), ("bar", "baz"), ("doesnt-exist", None)]
)
def test_config_get_with_defaults(key, default, mock_config, config_settings):
    assert mock_config.get(key, default) == config_settings.get(
        f"test-config:{key}", default
    )


def test_config_get_int(mock_config, config_settings):
    assert mock_config.get_int("int") == int(config_settings.get("test-config:int"))


def test_config_get_bool(mock_config):
    assert mock_config.get_bool("bool") is False


def test_config_get_object(mock_config, config_settings):
    assert mock_config.get_object("object") == json.loads(
        config_settings.get("test-config:object")
    )


def test_config_get_float(mock_config, config_settings):
    assert mock_config.get_float("float") == float(
        config_settings.get("test-config:float")
    )


def test_no_logs(caplog):
    """
    A simple inline program should not be logging messages
    Regression test for https://github.com/pulumi/pulumi/issues/21378
    """
    project_name = "inline_python"
    stack_name = stack_namer(project_name)
    stack = create_stack(
        stack_name, program=pulumi_program_with_resource, project_name=project_name
    )

    with stack_cleanup(stack, destroy=False):
        stack.preview()
        assert len(caplog.records) == 0, "Nothing should be logged"


def test_import_stack_removes_temp_file_on_failure():
    workspace = LocalWorkspace.__new__(LocalWorkspace)
    paths = []

    def fail(args):
        path = args[args.index("--file") + 1]
        assert os.path.exists(path)
        paths.append(path)
        raise RuntimeError("import failed")

    workspace._run_pulumi_cmd_sync = fail

    with pytest.raises(RuntimeError, match="import failed"):
        workspace.import_stack("dev", Deployment(version=3, deployment={}))

    assert len(paths) == 1
    assert not os.path.exists(paths[0])
