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
import tempfile
import time
import threading
from concurrent import futures
from enum import Enum
from datetime import datetime
from typing import (
    Any,
    Optional,
    TypedDict,
)
from collections.abc import Callable
from collections.abc import Mapping
import grpc
from semver import VersionInfo

from ._cmd import CommandResult, OnOutput
from ._config import ConfigValue, ConfigMap
from .errors import StackNotFoundError, InvalidVersionError
from .events import OpMap, EngineEvent, SummaryEvent
from ._output import OutputMap
from ._server import LanguageServer
from ._workspace import Workspace, PulumiFn, Deployment
from ..runtime._grpc_auth import process_run_token, server_interceptors
from ..runtime._grpc_settings import _GRPC_CHANNEL_OPTIONS
from ..runtime.proto import language_pb2_grpc
from ..runtime.proto import events_pb2_grpc
from google.protobuf import empty_pb2
from ._representable import _Representable
from ._tag import TagMap

_DATETIME_FORMAT = "%Y-%m-%dT%H:%M:%S.%fZ"

OnEvent = Callable[[EngineEvent], Any]


def _automation_server_interceptors() -> list[grpc.ServerInterceptor]:
    """
    The CLIs this process starts and the inline programs it runs pick up the process run token from the environment.
    """
    process_run_token()
    return server_interceptors()


class ExecKind(str, Enum):
    LOCAL = "auto.local"
    INLINE = "auto.inline"


class StackInitMode(Enum):
    CREATE = "create"
    SELECT = "select"
    CREATE_OR_SELECT = "create_or_select"


class UpdateSummary:
    def __init__(
        self,
        # pre-update info
        kind: str,
        start_time: datetime,
        message: str,
        environment: Mapping[str, str],
        config: Mapping[str, dict],
        # post-update info
        result: str,
        end_time: Optional[datetime] = None,
        version: Optional[int] = None,
        deployment: Optional[str] = None,
        resource_changes: Optional[OpMap] = None,
    ):
        self.kind = kind
        self.start_time = start_time
        self.end_time = end_time
        self.message = message
        self.environment = environment
        self.result = result
        self.Deployment = deployment
        self.resource_changes = resource_changes
        self.version = version
        self.config: ConfigMap = {}
        for key in config:
            config_value = config[key]
            secret = config_value["secret"]
            # If it is a secret, and we're not showing secrets, the value is excluded from the JSON results.
            # In that case, we'll just use the sentinal `[secret]` value. Otherwise, we expect to get a value.
            value = (
                config_value.get("value", "[secret]")
                if secret
                else config_value["value"]
            )
            self.config[key] = ConfigValue(value=value, secret=secret)

    def __repr__(self):
        return (
            f"UpdateSummary(result={self.result!r}, version={self.version!r}, "
            f"start_time={self.start_time!r}, end_time={self.end_time!r}, kind={self.kind!r}, "
            f"message={self.message!r}, environment={self.environment!r}, "
            f"resource_changes={self.resource_changes!r}, config={self.config!r}, Deployment={self.Deployment!r})"
        )


class ImportResource(TypedDict, total=False):
    """
    ImportResource represents a resource to import into a stack.

      - id: The import ID of the resource. The format is specific to resource type.
      - type: The type token of the Pulumi resource
      - name: The name of the resource
      - logicalName: The logical name of the resource in the generated program
      - parent: The name of an optional parent resource
      - provider: The name of the provider resource
      - version: The version of the provider plugin, if any is specified
      - pluginDownloadUrl: The URL to download the provider plugin from
      - properties: Specified which input properties to import with
      - component: Whether the resource is a component resource
      - remote: Whether the resource is a remote resource

    If a resource does not specify any properties the default behaviour is to
    import using all required properties.

    If the resource is declared as a "component" (and optionally as "remote"). These resources
    don't have an id set and instead just create an empty placeholder component resource in the Pulumi state.
    """

    id: str
    type: str
    name: str
    logicalName: str
    parent: str
    provider: str
    version: str
    pluginDownloadUrl: str
    properties: str
    component: bool
    remote: bool


class BaseResult(_Representable):
    def __init__(self, stdout: str, stderr: str):
        self.stdout = stdout
        self.stderr = stderr


class PreviewResult(BaseResult):
    def __init__(self, stdout: str, stderr: str, change_summary: OpMap):
        super().__init__(stdout, stderr)
        self.change_summary = change_summary


class UpResult(BaseResult):
    def __init__(
        self, stdout: str, stderr: str, summary: UpdateSummary, outputs: OutputMap
    ):
        super().__init__(stdout, stderr)
        self.outputs = outputs
        self.summary = summary


class ImportResult(BaseResult):
    def __init__(
        self, stdout: str, stderr: str, summary: UpdateSummary, generated_code: str
    ):
        super().__init__(stdout, stderr)
        self.summary = summary
        self.generated_code = generated_code


class RefreshResult(BaseResult):
    def __init__(self, stdout: str, stderr: str, summary: UpdateSummary):
        super().__init__(stdout, stderr)
        self.summary = summary


class RenameResult(BaseResult):
    def __init__(self, stdout: str, stderr: str, summary: Optional[UpdateSummary]):
        super().__init__(stdout, stderr)
        self.summary = summary


class DestroyResult(BaseResult):
    def __init__(self, stdout: str, stderr: str, summary: UpdateSummary):
        super().__init__(stdout, stderr)
        self.summary = summary


class Stack:
    """
    Stack is an isolated, independently configurable instance of a Pulumi program.
    Stack exposes methods for the full pulumi lifecycle (up/preview/refresh/destroy), as well as managing configuration.
    Multiple Stacks are commonly used to denote different phases of development
    (such as development, staging and production) or feature branches (such as feature-x-dev, jane-feature-x-dev).
    """

    @classmethod
    def create(cls, stack_name: str, workspace: Workspace) -> "Stack":
        """
        Creates a new stack using the given workspace, and stack name.
        It fails if a stack with that name already exists.

        :param stack_name: The name identifying the Stack
        :param workspace: The Workspace the Stack was created from.
        :return: Stack
        """
        return Stack(stack_name, workspace, StackInitMode.CREATE)

    @classmethod
    def select(cls, stack_name: str, workspace: Workspace) -> "Stack":
        """
        Selects stack using the given workspace, and stack name.
        It returns an error if the given Stack does not exist.

        :param stack_name: The name identifying the Stack
        :param workspace: The Workspace the Stack was created from.
        :return: Stack
        """
        return Stack(stack_name, workspace, StackInitMode.SELECT)

    @classmethod
    def create_or_select(cls, stack_name: str, workspace: Workspace) -> "Stack":
        """
        Tries to create a new stack using the given workspace and stack name if the stack does not already exist,
        or falls back to selecting the existing stack. If the stack does not exist,
        it will be created and selected.

        :param stack_name: The name identifying the Stack
        :param workspace: The Workspace the Stack was created from.
        :return: Stack
        """
        return Stack(stack_name, workspace, StackInitMode.CREATE_OR_SELECT)

    def __init__(self, name: str, workspace: Workspace, mode: StackInitMode) -> None:
        """
        :param name: The name of the stack.
        :param workspace: The workspace the Stack was created from.
        :param mode: Whether to create, select or create and select the stack.
        """
        self.name = name
        self.workspace = workspace
        self._mode = mode

        if not isinstance(name, str):
            raise TypeError("name must be of type 'str'")
        if not isinstance(workspace, Workspace):
            raise TypeError("workspace must be of type 'Workspace'")
        if not isinstance(mode, StackInitMode):
            raise TypeError("mode must be of type 'StackInitMode'")

        if mode is StackInitMode.CREATE:
            workspace.create_stack(name)
        elif mode is StackInitMode.SELECT:
            workspace.select_stack(name)
        elif mode is StackInitMode.CREATE_OR_SELECT:
            try:
                workspace.select_stack(name)
            except StackNotFoundError:
                workspace.create_stack(name)

    def __repr__(self):
        return f"Stack(stack_name={self.name!r}, workspace={self.workspace!r}, mode={self._mode!r})"

    def __str__(self):
        return f"Stack(stack_name={self.name!r}, workspace={self.workspace!r})"

    def _setup_event_log(
        self,
        command: str,
        on_event: OnEvent,
        pulumi_version: str,
    ) -> tuple[
        str,
        Optional[threading.Thread],
        Optional[threading.Event],
        Optional[tempfile.TemporaryDirectory],
        Optional[grpc.Server],
    ]:
        """
        Set up event logging, either via gRPC or file-based depending on Pulumi version.

        Returns:
            A tuple of (log_file_path, thread, stop_event, temp_dir, grpc_server)
        """
        try:
            ver = VersionInfo.parse(pulumi_version)
        except (ValueError, TypeError):
            ver = VersionInfo(3, 0, 0)

        use_grpc = ver > VersionInfo(3, 205, 0)

        if use_grpc:
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )

            servicer = _EventsServicer(on_event)
            events_pb2_grpc.add_EventsServicer_to_server(servicer, server)

            port = server.add_insecure_port("127.0.0.1:0")
            server.start()

            log_file = f"tcp://127.0.0.1:{port}"
            return (log_file, None, None, None, server)
        else:
            log_file, temp_dir = _create_log_file(command)
            stop_event = threading.Event()
            log_watcher_thread = threading.Thread(
                target=_watch_logs, args=(log_file, on_event, stop_event)
            )
            log_watcher_thread.start()
            return (log_file, log_watcher_thread, stop_event, temp_dir, None)

    def up(
        self,
        parallel: Optional[int] = None,
        message: Optional[str] = None,
        target: Optional[list[str]] = None,
        exclude: Optional[list[str]] = None,
        policy_packs: Optional[list[str]] = None,
        policy_pack_configs: Optional[list[str]] = None,
        expect_no_changes: Optional[bool] = None,
        diff: Optional[bool] = None,
        target_dependents: Optional[bool] = None,
        exclude_dependents: Optional[bool] = None,
        replace: Optional[list[str]] = None,
        color: Optional[str] = None,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        on_event: Optional[OnEvent] = None,
        program: Optional[PulumiFn] = None,
        plan: Optional[str] = None,
        show_secrets: bool = True,
        log_flow: Optional[bool] = None,
        log_verbosity: Optional[int] = None,
        log_to_std_err: Optional[bool] = None,
        tracing: Optional[str] = None,
        debug: Optional[bool] = None,
        suppress_outputs: Optional[bool] = None,
        suppress_progress: Optional[bool] = None,
        continue_on_error: Optional[bool] = None,
        attach_debugger: Optional[bool] = None,
        refresh: Optional[bool] = None,
        config_file: Optional[str] = None,
        run_program: Optional[bool] = None,
    ) -> UpResult:
        """
        Creates or updates the resources in a stack by executing the program in the Workspace.
        https://www.pulumi.com/docs/cli/commands/pulumi_up/

        :param parallel: Parallel is the number of resource operations to run in parallel at once.
                         (1 for no parallelism). Defaults to unbounded (2147483647).
        :param message: Message (optional) to associate with the update operation.
        :param target: Specify an exclusive list of resource URNs to destroy.
        :param exclude: Specify an exclusive list of resource URNs to ignore.
        :param expect_no_changes: Return an error if any changes occur during this update.
        :param policy_packs: Run one or more policy packs as part of this update.
        :param policy_pack_configs: Path to JSON file containing the config for the policy pack of the corresponding "--policy-pack" flag.
        :param diff: Display operation as a rich diff showing the overall change.
        :param target_dependents: Allows updating of dependent targets discovered but not specified in the Target list.
        :param exclude_dependents: Allows ignoring of dependent targets discovered but not specified in the Exclude list.
        :param replace: Specify resources to replace.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param on_event: A function to process structured events from the Pulumi event stream.
        :param program: The inline program.
        :param color: Colorize output. Choices are: always, never, raw, auto (default "auto")
        :param plan: Plan specifies the path to an update plan to use for the update.
        :param show_secrets: Include config secrets in the UpResult summary.
        :param log_flow: Flow log settings to child processes (like plugins)
        :param log_verbosity: Enable verbose logging (e.g., v=3); anything >3 is very verbose
        :param log_to_std_err: Log to stderr instead of to files
        :param tracing: Emit tracing to the specified endpoint. Use the file: scheme to write tracing data to a local file
        :param debug: Print detailed debugging output during resource operations
        :param suppress_outputs: Suppress display of stack outputs (in case they contain sensitive values)
        :param suppress_progress: Suppress display of periodic progress dots
        :param continue_on_error: Continue to perform the update operation despite the occurrence of errors
        :param attach_debugger: Run the process under a debugger, and pause until a debugger is attached
        :param refresh: Refresh the state of the stack's resources against the cloud provider before running up.
        :param config_file: Path to a Pulumi config file to use for this update.
        :returns: UpResult
        """
        program = program or self.workspace.program
        extra_args = _parse_extra_args(**locals())
        args = ["up", "--yes", "--skip-preview"]
        args.extend(extra_args)

        if plan is not None:
            args.append("--plan")
            args.append(plan)

        if run_program is not None:
            if run_program:
                args.append("--run-program=true")
            else:
                args.append("--run-program=false")

        args.extend(self._remote_args())

        kind = ExecKind.LOCAL.value
        on_exit = None

        if program:
            kind = ExecKind.INLINE.value
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )
            language_server = LanguageServer(program)
            language_pb2_grpc.add_LanguageRuntimeServicer_to_server(
                language_server, server
            )

            port = server.add_insecure_port(address="127.0.0.1:0")
            server.start()

            def on_exit_fn():
                server.stop(0)

            on_exit = on_exit_fn

            args.append(f"--client=127.0.0.1:{port}")

        args.extend(["--exec-kind", kind])

        log_watcher_thread = None
        temp_dir = None
        stop_event = None
        grpc_server = None
        if on_event:
            log_file, log_watcher_thread, stop_event, temp_dir, grpc_server = (
                self._setup_event_log("up", on_event, self.workspace.pulumi_version)
            )
            args.extend(["--event-log", log_file])

        try:
            up_result = self._run_pulumi_cmd_sync(
                args, on_output, on_error, positionals=self._remote_url_args()
            )
            outputs = self.outputs()
            # If it's a remote workspace, explicitly set show_secrets to False to prevent attempting to
            # load the project file.
            summary = self.info(show_secrets and not self._remote)
            assert summary is not None
        finally:
            _cleanup(temp_dir, log_watcher_thread, stop_event, on_exit, grpc_server)

        return UpResult(
            stdout=up_result.stdout,
            stderr=up_result.stderr,
            summary=summary,
            outputs=outputs,
        )

    def preview(
        self,
        parallel: Optional[int] = None,
        message: Optional[str] = None,
        target: Optional[list[str]] = None,
        exclude: Optional[list[str]] = None,
        policy_packs: Optional[list[str]] = None,
        policy_pack_configs: Optional[list[str]] = None,
        expect_no_changes: Optional[bool] = None,
        diff: Optional[bool] = None,
        target_dependents: Optional[bool] = None,
        exclude_dependents: Optional[bool] = None,
        replace: Optional[list[str]] = None,
        color: Optional[str] = None,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        on_event: Optional[OnEvent] = None,
        program: Optional[PulumiFn] = None,
        plan: Optional[str] = None,
        log_flow: Optional[bool] = None,
        log_verbosity: Optional[int] = None,
        log_to_std_err: Optional[bool] = None,
        tracing: Optional[str] = None,
        debug: Optional[bool] = None,
        suppress_outputs: Optional[bool] = None,
        suppress_progress: Optional[bool] = None,
        import_file: Optional[str] = None,
        attach_debugger: Optional[bool] = None,
        refresh: Optional[bool] = None,
        config_file: Optional[str] = None,
        run_program: Optional[bool] = None,
        json: Optional[bool] = None,
    ) -> PreviewResult:
        """
        Performs a dry-run update to a stack, returning pending changes.
        https://www.pulumi.com/docs/cli/commands/pulumi_preview/

        :param parallel: Parallel is the number of resource operations to run in parallel at once.
                         (1 for no parallelism). Defaults to unbounded (2147483647).
        :param message: Message to associate with the preview operation.
        :param target: Specify an exclusive list of resource URNs to update.
        :param exclude: Specify an exclusive list of resource URNs to ignore.
        :param policy_packs: Run one or more policy packs as part of this update.
        :param policy_pack_configs: Path to JSON file containing the config for the policy pack of the corresponding "--policy-pack" flag.
        :param expect_no_changes: Return an error if any changes occur during this update.
        :param diff: Display operation as a rich diff showing the overall change.
        :param target_dependents: Allows updating of dependent targets discovered but not specified in the Target list.
        :param exclude_dependents: Allows ignoring of dependent targets discovered but not specified in the Exclude list.
        :param replace: Specify resources to replace.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param on_event: A function to process structured events from the Pulumi event stream.
        :param program: The inline program.
        :param color: Colorize output. Choices are: always, never, raw, auto (default "auto")
        :param plan: Plan specifies the path where the update plan should be saved.
        :param log_flow: Flow log settings to child processes (like plugins)
        :param log_verbosity: Enable verbose logging (e.g., v=3); anything >3 is very verbose
        :param log_to_std_err: Log to stderr instead of to files
        :param tracing: Emit tracing to the specified endpoint. Use the file: scheme to write tracing data to a local file
        :param debug: Print detailed debugging output during resource operations
        :param suppress_outputs: Suppress display of stack outputs (in case they contain sensitive values)
        :param suppress_progress: Suppress display of periodic progress dots
        :param import_file: Save any creates seen during the preview into an import file to use with pulumi import
        :param attach_debugger: Run the process under a debugger, and pause until a debugger is attached
        :param refresh: Refresh the state of the stack's resources against the cloud provider before running preview.
        :param config_file: Path to a Pulumi config file to use for this update.
        :param json: Output the preview in JSON format.
        :returns: PreviewResult
        """
        program = program or self.workspace.program
        extra_args = _parse_extra_args(**locals())
        args = ["preview"]
        args.extend(extra_args)

        if import_file is not None:
            args.append("--import-file")
            args.append(import_file)

        if plan is not None:
            args.append("--save-plan")
            args.append(plan)

        if run_program is not None:
            if run_program:
                args.append("--run-program=true")
            else:
                args.append("--run-program=false")

        args.extend(self._remote_args())

        kind = ExecKind.LOCAL.value
        on_exit = None

        if program:
            kind = ExecKind.INLINE.value
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )
            language_server = LanguageServer(program)
            language_pb2_grpc.add_LanguageRuntimeServicer_to_server(
                language_server, server
            )

            port = server.add_insecure_port(address="127.0.0.1:0")
            server.start()

            def on_exit_fn():
                server.stop(0)

            on_exit = on_exit_fn

            args.append(f"--client=127.0.0.1:{port}")
        args.extend(["--exec-kind", kind])

        summary_events: list[SummaryEvent] = []

        if json:
            args.extend(["--json"])

        def on_event_callback(event: EngineEvent) -> None:
            if event.summary_event:
                summary_events.append(event.summary_event)
            if on_event:
                on_event(event)

        log_file, log_watcher_thread, stop_event, temp_dir, grpc_server = (
            self._setup_event_log(
                "preview", on_event_callback, self.workspace.pulumi_version
            )
        )
        args.extend(["--event-log", log_file])

        try:
            preview_result = self._run_pulumi_cmd_sync(
                args, on_output, on_error, positionals=self._remote_url_args()
            )
        finally:
            _cleanup(temp_dir, log_watcher_thread, stop_event, on_exit, grpc_server)

        if not summary_events:
            raise RuntimeError("summary event never found")

        return PreviewResult(
            stdout=preview_result.stdout,
            stderr=preview_result.stderr,
            change_summary=summary_events[0].resource_changes,
        )

    def _check_inline_support(self) -> None:
        """
        Check the installed version of the Pulumi CLI supports inline programs for refresh and destroy operations.
        """
        # Assume an old version. Doesn't really matter what this is as long as it's pre-3.181.
        ver = VersionInfo(3)
        if self.workspace.pulumi_command.version is not None:
            ver = self.workspace.pulumi_command.version

        # 3.181 added support for --client (https://github.com/pulumi/pulumi/releases/tag/v3.181.0)
        if not (ver >= VersionInfo(3, 181)):
            raise InvalidVersionError(
                "The installed version of the CLI does not support this operation. Please "
                "upgrade to at least version 3.181.0."
            )

    def refresh(
        self,
        parallel: Optional[int] = None,
        message: Optional[str] = None,
        preview_only: Optional[bool] = None,
        target: Optional[list[str]] = None,
        exclude: Optional[list[str]] = None,
        target_dependents: Optional[bool] = None,
        exclude_dependents: Optional[bool] = None,
        expect_no_changes: Optional[bool] = None,
        clear_pending_creates: Optional[bool] = None,
        color: Optional[str] = None,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        on_event: Optional[OnEvent] = None,
        show_secrets: bool = True,
        log_flow: Optional[bool] = None,
        log_verbosity: Optional[int] = None,
        log_to_std_err: Optional[bool] = None,
        tracing: Optional[str] = None,
        debug: Optional[bool] = None,
        suppress_outputs: Optional[bool] = None,
        suppress_progress: Optional[bool] = None,
        run_program: Optional[bool] = None,
        config_file: Optional[str] = None,
        program: Optional[PulumiFn] = None,
        diff: Optional[bool] = None,
    ) -> RefreshResult:
        """
        Compares the current stack’s resource state with the state known to exist in the actual
        cloud provider. Any such changes are adopted into the current stack.

        :param parallel: Parallel is the number of resource operations to run in parallel at once.
                         (1 for no parallelism). Defaults to unbounded (2147483647).
        :param message: Message (optional) to associate with the refresh operation.
        :param preview_only: Deprecated, use `preview_refresh` instead. Only show a preview of the refresh, but don't perform the refresh itself.
        :param target: Specify an exclusive list of resource URNs to refresh.
        :param exclude: Specify an exclusive list of resource URNs to ignore.
        :param target_dependents: Allows updating of dependent targets discovered but not specified in the Target list.
        :param exclude_dependents: Allows ignoring of dependent targets discovered but not specified in the Exclude list.
        :param expect_no_changes: Return an error if any changes occur during this update.
        :param clear_pending_creates: Clear all pending creates, dropping them from the state.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param on_event: A function to process structured events from the Pulumi event stream.
        :param color: Colorize output. Choices are: always, never, raw, auto (default "auto")
        :param show_secrets: Include config secrets in the RefreshResult summary.
        :param log_flow: Flow log settings to child processes (like plugins)
        :param log_verbosity: Enable verbose logging (e.g., v=3); anything >3 is very verbose
        :param log_to_std_err: Log to stderr instead of to files
        :param tracing: Emit tracing to the specified endpoint. Use the file: scheme to write tracing data to a local file
        :param debug: Print detailed debugging output during resource operations
        :param suppress_outputs: Suppress display of stack outputs (in case they contain sensitive values)
        :param suppress_progress: Suppress display of periodic progress dots
        :param run_program: Run the program in the workspace to refresh the stack
        :param config_file: Path to a Pulumi config file to use for this update.
        :param program: The inline program.
        :param diff: Display operation as a rich diff showing the overall change.
        :returns: RefreshResult
        """
        program = program or self.workspace.program
        extra_args = _parse_extra_args(**locals())
        args = ["refresh"]

        if preview_only:
            args.append("--preview-only")
        else:
            args.append("--skip-preview")
            args.append("--yes")

        if run_program is not None:
            if run_program:
                args.append("--run-program=true")
            else:
                args.append("--run-program=false")

        args.extend(extra_args)
        args.extend(self._remote_args())

        kind = ExecKind.LOCAL.value
        on_exit = None

        if program:
            self._check_inline_support()

            kind = ExecKind.INLINE.value
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )
            language_server = LanguageServer(program)
            language_pb2_grpc.add_LanguageRuntimeServicer_to_server(
                language_server, server
            )

            port = server.add_insecure_port(address="127.0.0.1:0")
            server.start()

            def on_exit_fn():
                server.stop(0)

            on_exit = on_exit_fn

            args.append(f"--client=127.0.0.1:{port}")

        args.extend(["--exec-kind", kind])

        log_watcher_thread = None
        stop_event = None
        temp_dir = None
        grpc_server = None
        if on_event:
            log_file, log_watcher_thread, stop_event, temp_dir, grpc_server = (
                self._setup_event_log(
                    "refresh", on_event, self.workspace.pulumi_version
                )
            )
            args.extend(["--event-log", log_file])

        try:
            refresh_result = self._run_pulumi_cmd_sync(
                args, on_output, on_error, positionals=self._remote_url_args()
            )
        finally:
            _cleanup(temp_dir, log_watcher_thread, stop_event, on_exit, grpc_server)

        # If it's a remote workspace, explicitly set show_secrets to False to prevent attempting to
        # load the project file.
        summary = self.info(show_secrets and not self._remote)
        assert summary is not None
        return RefreshResult(
            stdout=refresh_result.stdout, stderr=refresh_result.stderr, summary=summary
        )

    def preview_refresh(
        self,
        parallel: Optional[int] = None,
        message: Optional[str] = None,
        target: Optional[list[str]] = None,
        exclude: Optional[list[str]] = None,
        target_dependents: Optional[bool] = None,
        exclude_dependents: Optional[bool] = None,
        expect_no_changes: Optional[bool] = None,
        clear_pending_creates: Optional[bool] = None,
        color: Optional[str] = None,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        on_event: Optional[OnEvent] = None,
        show_secrets: bool = True,
        log_flow: Optional[bool] = None,
        log_verbosity: Optional[int] = None,
        log_to_std_err: Optional[bool] = None,
        tracing: Optional[str] = None,
        debug: Optional[bool] = None,
        suppress_outputs: Optional[bool] = None,
        suppress_progress: Optional[bool] = None,
        run_program: Optional[bool] = None,
        config_file: Optional[str] = None,
        program: Optional[PulumiFn] = None,
        diff: Optional[bool] = None,
    ) -> PreviewResult:
        """
        Performs a dry-run refresh of the stack, returning pending changes.

        :param parallel: Parallel is the number of resource operations to run in parallel at once.
                         (1 for no parallelism). Defaults to unbounded (2147483647).
        :param message: Message (optional) to associate with the refresh operation.
        :param target: Specify an exclusive list of resource URNs to refresh.
        :param exclude: Specify an exclusive list of resource URNs to ignore.
        :param target_dependents: Allows updating of dependent targets discovered but not specified in the Target list.
        :param exclude_dependents: Allows ignoring of dependent targets discovered but not specified in the Exclude list.
        :param expect_no_changes: Return an error if any changes occur during this update.
        :param clear_pending_creates: Clear all pending creates, dropping them from the state.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param on_event: A function to process structured events from the Pulumi event stream.
        :param color: Colorize output. Choices are: always, never, raw, auto (default "auto")
        :param show_secrets: Include config secrets in the RefreshResult summary.
        :param log_flow: Flow log settings to child processes (like plugins)
        :param log_verbosity: Enable verbose logging (e.g., v=3); anything >3 is very verbose
        :param log_to_std_err: Log to stderr instead of to files
        :param tracing: Emit tracing to the specified endpoint. Use the file: scheme to write tracing data to a local file
        :param debug: Print detailed debugging output during resource operations
        :param suppress_outputs: Suppress display of stack outputs (in case they contain sensitive values)
        :param suppress_progress: Suppress display of periodic progress dots
        :param run_program: Run the program in the workspace to refresh the stack
        :param config_file: Path to a Pulumi config file to use for this update.
        :param program: The inline program.
        :param diff: Display operation as a rich diff showing the overall change.
        :returns: PreviewResult
        """
        program = program or self.workspace.program
        extra_args = _parse_extra_args(**locals())
        args = ["refresh", "--preview-only"]

        if run_program is not None:
            if run_program:
                args.append("--run-program=true")
            else:
                args.append("--run-program=false")

        args.extend(extra_args)
        args.extend(self._remote_args())

        kind = ExecKind.LOCAL.value
        on_exit = None

        if program:
            self._check_inline_support()

            kind = ExecKind.INLINE.value
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )
            language_server = LanguageServer(program)
            language_pb2_grpc.add_LanguageRuntimeServicer_to_server(
                language_server, server
            )

            port = server.add_insecure_port(address="127.0.0.1:0")
            server.start()

            def on_exit_fn():
                server.stop(0)

            on_exit = on_exit_fn

            args.append(f"--client=127.0.0.1:{port}")

        args.extend(["--exec-kind", kind])

        summary_events: list[SummaryEvent] = []

        def on_event_callback(event: EngineEvent) -> None:
            if event.summary_event:
                summary_events.append(event.summary_event)
            if on_event:
                on_event(event)

        log_file, log_watcher_thread, stop_event, temp_dir, grpc_server = (
            self._setup_event_log(
                "preview-refresh", on_event_callback, self.workspace.pulumi_version
            )
        )
        args.extend(["--event-log", log_file])

        try:
            preview_result = self._run_pulumi_cmd_sync(
                args, on_output, on_error, positionals=self._remote_url_args()
            )
        finally:
            _cleanup(temp_dir, log_watcher_thread, stop_event, on_exit, grpc_server)

        if not summary_events:
            raise RuntimeError("summary event never found")

        return PreviewResult(
            stdout=preview_result.stdout,
            stderr=preview_result.stderr,
            change_summary=summary_events[0].resource_changes,
        )

    def rename(
        self,
        stack_name: str,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        show_secrets: bool = False,
    ) -> RenameResult:
        """
        Renames the current stack.

        :param stack_name: The new name for the stack.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param show_secrets: Include config secrets in the RefreshResult summary.
        :returns: RenameResult
        """
        extra_args = _parse_extra_args(**locals())
        args = ["stack", "rename", *extra_args, *self._remote_args()]

        if self._remote and show_secrets:
            raise RuntimeError("can't enable `showSecrets` for remote workspaces")

        rename_result = self._run_pulumi_cmd_sync(
            args, on_output, on_error, positionals=[stack_name]
        )

        # https://github.com/pulumi/pulumi/issues/20020
        # After the rename is successful in the backend, the internal state of this
        # Stack object MUST be updated to reflect the new name
        self.name = stack_name

        # Summary can be None, this case can happen if the stack was empty and had no history.
        summary = self.info(show_secrets and not self._remote)

        return RenameResult(
            stdout=rename_result.stdout, stderr=rename_result.stderr, summary=summary
        )

    def destroy(
        self,
        parallel: Optional[int] = None,
        message: Optional[str] = None,
        target: Optional[list[str]] = None,
        target_dependents: Optional[bool] = None,
        color: Optional[str] = None,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        on_event: Optional[OnEvent] = None,
        show_secrets: bool = True,
        log_flow: Optional[bool] = None,
        log_verbosity: Optional[int] = None,
        log_to_std_err: Optional[bool] = None,
        tracing: Optional[str] = None,
        exclude_protected: Optional[bool] = None,
        debug: Optional[bool] = None,
        suppress_outputs: Optional[bool] = None,
        suppress_progress: Optional[bool] = None,
        continue_on_error: Optional[bool] = None,
        remove: Optional[bool] = None,
        refresh: Optional[bool] = None,
        preview_only: Optional[bool] = None,
        run_program: Optional[bool] = None,
        config_file: Optional[str] = None,
        program: Optional[PulumiFn] = None,
        diff: Optional[bool] = None,
    ) -> DestroyResult:
        """
        Destroy deletes all resources in a stack, leaving all history and configuration intact.

        :param parallel: Parallel is the number of resource operations to run in parallel at once.
                         (1 for no parallelism). Defaults to unbounded (2147483647).
        :param message: Message (optional) to associate with the destroy operation.
        :param target: Specify an exclusive list of resource URNs to destroy.
        :param target_dependents: Allows updating of dependent targets discovered but not specified in the Target list.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param on_event: A function to process structured events from the Pulumi event stream.
        :param color: Colorize output. Choices are: always, never, raw, auto (default "auto")
        :param show_secrets: Include config secrets in the DestroyResult summary.
        :param log_flow: Flow log settings to child processes (like plugins)
        :param log_verbosity: Enable verbose logging (e.g., v=3); anything >3 is very verbose
        :param log_to_std_err: Log to stderr instead of to files
        :param tracing: Emit tracing to the specified endpoint. Use the file: scheme to write tracing data to a local file
        :param exclude_protected: Do not destroy protected resources. Destroy all other resources.
        :param debug: Print detailed debugging output during resource operations
        :param suppress_outputs: Suppress display of stack outputs (in case they contain sensitive values)
        :param suppress_progress: Suppress display of periodic progress dots
        :param continue_on_error: Continue to perform the destroy operation despite the occurrence of errors
        :param remove: Remove the stack and its configuration after all resources in the stack have been deleted.
        :param refresh: Refresh the state of the stack's resources against the cloud provider before running destroy.
        :param preview_only: Deprecated, use `preview_destroy` instead. Only show a preview of the destroy, but don't perform the destroy itself
        :param run_program: Run the program in the workspace to destroy the stack
        :param config_file: Path to a Pulumi config file to use for this update.
        :param program: The inline program.
        :param diff: Display operation as a rich diff showing the overall change.
        :returns: DestroyResult
        """
        program = program or self.workspace.program
        extra_args = _parse_extra_args(**locals())
        args = ["destroy"]

        if preview_only:
            args.append("--preview-only")
        else:
            args.extend(["--skip-preview", "--yes"])

        if run_program is not None:
            if run_program:
                args.append("--run-program=true")
            else:
                args.append("--run-program=false")

        args.extend(extra_args)
        args.extend(self._remote_args())

        kind = ExecKind.LOCAL.value
        on_exit = None

        if program:
            self._check_inline_support()

            kind = ExecKind.INLINE.value
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )
            language_server = LanguageServer(program)
            language_pb2_grpc.add_LanguageRuntimeServicer_to_server(
                language_server, server
            )

            port = server.add_insecure_port(address="127.0.0.1:0")
            server.start()

            def on_exit_fn():
                server.stop(0)

            on_exit = on_exit_fn

            args.append(f"--client=127.0.0.1:{port}")

        args.extend(["--exec-kind", kind])

        log_watcher_thread = None
        stop_event = None
        temp_dir = None
        grpc_server = None
        if on_event:
            log_file, log_watcher_thread, stop_event, temp_dir, grpc_server = (
                self._setup_event_log(
                    "destroy", on_event, self.workspace.pulumi_version
                )
            )
            args.extend(["--event-log", log_file])

        try:
            destroy_result = self._run_pulumi_cmd_sync(
                args, on_output, on_error, positionals=self._remote_url_args()
            )
        finally:
            _cleanup(temp_dir, log_watcher_thread, stop_event, on_exit, grpc_server)

        # If it's a remote workspace, explicitly set show_secrets to False to prevent attempting to
        # load the project file.
        summary = self.info(show_secrets and not self._remote)
        assert summary is not None

        # If `remove` was set, remove the stack now. We take this approach
        # rather than passing `--remove` to `pulumi destroy` because the latter
        # would make it impossible for us to retrieve a summary of the operation
        # above for returning to the caller.
        if remove:
            self.workspace.remove_stack(self.name)

        return DestroyResult(
            stdout=destroy_result.stdout, stderr=destroy_result.stderr, summary=summary
        )

    def preview_destroy(
        self,
        parallel: Optional[int] = None,
        message: Optional[str] = None,
        target: Optional[list[str]] = None,
        target_dependents: Optional[bool] = None,
        color: Optional[str] = None,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        on_event: Optional[OnEvent] = None,
        show_secrets: bool = True,
        log_flow: Optional[bool] = None,
        log_verbosity: Optional[int] = None,
        log_to_std_err: Optional[bool] = None,
        tracing: Optional[str] = None,
        exclude_protected: Optional[bool] = None,
        debug: Optional[bool] = None,
        suppress_outputs: Optional[bool] = None,
        suppress_progress: Optional[bool] = None,
        continue_on_error: Optional[bool] = None,
        remove: Optional[bool] = None,
        refresh: Optional[bool] = None,
        run_program: Optional[bool] = None,
        config_file: Optional[str] = None,
        program: Optional[PulumiFn] = None,
        diff: Optional[bool] = None,
    ) -> PreviewResult:
        """
        Performs a dry-run deletion of resources in a stack, leaving all history and configuration intact.

        :param parallel: Parallel is the number of resource operations to run in parallel at once.
                         (1 for no parallelism). Defaults to unbounded (2147483647).
        :param message: Message (optional) to associate with the destroy operation.
        :param target: Specify an exclusive list of resource URNs to destroy.
        :param target_dependents: Allows updating of dependent targets discovered but not specified in the Target list.
        :param on_output: A function to process the stdout stream.
        :param on_error: A function to process the stderr stream.
        :param on_event: A function to process structured events from the Pulumi event stream.
        :param color: Colorize output. Choices are: always, never, raw, auto (default "auto")
        :param show_secrets: Include config secrets in the DestroyResult summary.
        :param log_flow: Flow log settings to child processes (like plugins)
        :param log_verbosity: Enable verbose logging (e.g., v=3); anything >3 is very verbose
        :param log_to_std_err: Log to stderr instead of to files
        :param tracing: Emit tracing to the specified endpoint. Use the file: scheme to write tracing data to a local file
        :param exclude_protected: Do not destroy protected resources. Destroy all other resources.
        :param debug: Print detailed debugging output during resource operations
        :param suppress_outputs: Suppress display of stack outputs (in case they contain sensitive values)
        :param suppress_progress: Suppress display of periodic progress dots
        :param continue_on_error: Continue to perform the destroy operation despite the occurrence of errors
        :param remove: Remove the stack and its configuration after all resources in the stack have been deleted.
        :param refresh: Refresh the state of the stack's resources against the cloud provider before running destroy.
        :param run_program: Run the program in the workspace to destroy the stack
        :param config_file: Path to a Pulumi config file to use for this update.
        :param program: The inline program.
        :param diff: Display operation as a rich diff showing the overall change.
        :returns: DestroyResult
        """
        program = program or self.workspace.program
        extra_args = _parse_extra_args(**locals())
        args = ["destroy", "--preview-only"]

        if run_program is not None:
            if run_program:
                args.append("--run-program=true")
            else:
                args.append("--run-program=false")

        args.extend(extra_args)
        args.extend(self._remote_args())

        kind = ExecKind.LOCAL.value
        on_exit = None

        if program:
            self._check_inline_support()

            kind = ExecKind.INLINE.value
            server = grpc.server(
                futures.ThreadPoolExecutor(max_workers=4),
                options=_GRPC_CHANNEL_OPTIONS,
                interceptors=_automation_server_interceptors(),
            )
            language_server = LanguageServer(program)
            language_pb2_grpc.add_LanguageRuntimeServicer_to_server(
                language_server, server
            )

            port = server.add_insecure_port(address="127.0.0.1:0")
            server.start()

            def on_exit_fn():
                server.stop(0)

            on_exit = on_exit_fn

            args.append(f"--client=127.0.0.1:{port}")

        args.extend(["--exec-kind", kind])

        summary_events: list[SummaryEvent] = []

        def on_event_callback(event: EngineEvent) -> None:
            if event.summary_event:
                summary_events.append(event.summary_event)
            if on_event:
                on_event(event)

        log_file, log_watcher_thread, stop_event, temp_dir, grpc_server = (
            self._setup_event_log(
                "preview-destroy", on_event_callback, self.workspace.pulumi_version
            )
        )
        args.extend(["--event-log", log_file])

        try:
            preview_result = self._run_pulumi_cmd_sync(
                args, on_output, on_error, positionals=self._remote_url_args()
            )
        finally:
            _cleanup(temp_dir, log_watcher_thread, stop_event, on_exit, grpc_server)

        if not summary_events:
            raise RuntimeError("summary event never found")

        return PreviewResult(
            stdout=preview_result.stdout,
            stderr=preview_result.stderr,
            change_summary=summary_events[0].resource_changes,
        )

    def import_resources(
        self,
        message: Optional[str] = None,
        resources: Optional[list[ImportResource]] = None,
        name_table: Optional[dict[str, str]] = None,
        protect: Optional[bool] = None,
        generate_code: Optional[bool] = None,
        converter: Optional[str] = None,
        converter_args: Optional[list[str]] = None,
        on_output: Optional[OnOutput] = None,
        show_secrets: bool = True,
    ) -> ImportResult:
        """
        Imports resources into the stack.

        :param message: Message to associate with the import operation.
        :param resources: The resources to import.
        :param nameTable:
            The name table maps language names to parent and provider URNs.
            These names are used in the generated definitions,
            and should match the corresponding declarations
            in the source program. This table is required if any parents or providers are \
            specified by the resources to import.
        :param protect: Whether to protect the imported resources so that they are not deleted
        :param generate_code: Whether to generate code for the imported resources
        :param converter: The converter plugin to use for the import operation
        :param converter_args: Additional arguments to pass to the converter plugin
        :param on_output: A function to process the stdout stream.
        :param show_secrets: Include config secrets in the ImportResult summary.
        """
        args = ["import", "--yes", "--skip-preview"]
        if message is not None:
            args.extend(["--message", message])

        with tempfile.TemporaryDirectory(prefix="pulumi-import-") as temp_dir:
            if resources is not None:
                import_file_path = os.path.join(temp_dir, "import.json")
                with open(import_file_path, mode="w", encoding="utf-8") as import_file:
                    contents = {"resources": resources, "nameTable": name_table}
                    json.dump(contents, import_file)
                    args.extend(["--file", import_file_path])

            if protect is not None:
                value = "true" if protect else "false"
                args.append(f"--protect={value}")

            generated_code_path = os.path.join(temp_dir, "generated_code.txt")
            if generate_code is False:
                args.append("--generate-code=false")
            else:
                args.append(f"--out={generated_code_path}")

            if converter is not None:
                args.extend(["--from", converter])

            import_result = self._run_pulumi_cmd_sync(
                args,
                on_output,
                positionals=converter_args if converter is not None else None,
            )
            summary = self.info(show_secrets and not self._remote)
            generated_code = ""
            if generate_code is not False:
                with open(generated_code_path, encoding="utf-8") as codeFile:
                    generated_code = codeFile.read()

            assert summary is not None
            return ImportResult(
                stdout=import_result.stdout,
                stderr=import_result.stderr,
                generated_code=generated_code,
                summary=summary,
            )

    def add_environments(self, *environment_names: str) -> None:
        """
        Adds environments to the end of a stack's import list. Imported environments are merged in order
        per the ESC merge rules. The list of environments behaves as if it were the import list in an anonymous
        environment.

        :param environment_names: The names of the environments to add.
        """
        return self.workspace.add_environments(self.name, *environment_names)

    def list_environments(self) -> list[str]:
        """
        Returns the list of environments specified in a stack's configuration.
        """
        return self.workspace.list_environments(self.name)

    def remove_environment(self, environment_name: str) -> None:
        """
        Removes an environment from a stack's import list.
        """
        return self.workspace.remove_environment(self.name, environment_name)

    def get_config(self, key: str, *, path: bool = False) -> ConfigValue:
        """
        Returns the config value associated with the specified key.

        :param key: The key for the config item to get.
        :param path: The key contains a path to a property in a map or list to get.
        :returns: ConfigValue
        """
        return self.workspace.get_config(self.name, key, path=path)

    def get_all_config(self) -> ConfigMap:
        """
        Returns the full config map associated with the stack in the Workspace.

        :returns: ConfigMap
        """
        return self.workspace.get_all_config(self.name)

    def set_config(self, key: str, value: ConfigValue, *, path: bool = False) -> None:
        """
        Sets a config key-value pair on the Stack in the associated Workspace.

        :param key: The config key to add.
        :param value: The config value to add.
        :param path: The key contains a path to a property in a map or list to set.
        """
        self.workspace.set_config(self.name, key, value, path=path)

    def set_all_config(self, config: ConfigMap, *, path: bool = False) -> None:
        """
        Sets all specified config values on the stack in the associated Workspace.

        :param config: A mapping of key to ConfigValue to set to config.
        :param path: The keys contain a path to a property in a map or list to set.
        """
        self.workspace.set_all_config(self.name, config, path=path)

    def set_all_config_json(self, config_json: str) -> None:
        """
        Sets all config values from a JSON string for the Stack in the associated Workspace.
        The JSON string should be in the format produced by "pulumi config --json".

        :param config_json: A JSON string containing the configuration values to set.
        """
        self.workspace.set_all_config_json(self.name, config_json)

    def remove_config(self, key: str, *, path: bool = False) -> None:
        """
        Removes the specified config key from the Stack in the associated Workspace.

        :param key: The key to remove from config.
        :param path: The key contains a path to a property in a map or list to remove.
        """
        self.workspace.remove_config(self.name, key, path=path)

    def remove_all_config(self, keys: list[str], *, path: bool = False) -> None:
        """
        Removes the specified config keys from the Stack in the associated Workspace.

        :param keys: The keys to remove from config.
        :param path: The keys contain a path to a property in a map or list to remove.
        """
        self.workspace.remove_all_config(self.name, keys, path=path)

    def refresh_config(self) -> None:
        """Gets and sets the config map used with the last update."""
        self.workspace.refresh_config(self.name)

    def get_tag(self, key: str) -> str:
        """
        Returns the tag value associated with specified key.

        :param key: The key to use for the tag lookup.
        :returns: str
        """
        return self.workspace.get_tag(self.name, key)

    def set_tag(self, key: str, value: str) -> None:
        """
        Sets a tag key-value pair on the Stack in the associated Workspace.

        :param key: The tag key to set.
        :param value: The tag value to set.
        """
        self.workspace.set_tag(self.name, key, value)

    def remove_tag(self, key: str) -> None:
        """
        Removes the specified key-value pair on the provided stack name.

        :param stack_name: The name of the stack.
        :param key: The tag key to remove.
        """
        self.workspace.remove_tag(self.name, key)

    def list_tags(self) -> TagMap:
        """
        Returns the tag map for the specified tag name, scoped to the Workspace.

        :param stack_name: The name of the stack.
        :returns: TagMap
        """
        return self.workspace.list_tags(self.name)

    def outputs(self) -> OutputMap:
        """
        Gets the current set of Stack outputs from the last Stack.up().

        :returns: OutputMap
        """
        return self.workspace.stack_outputs(self.name)

    def history(
        self,
        page_size: Optional[int] = None,
        page: Optional[int] = None,
        show_secrets: bool = True,
    ) -> list[UpdateSummary]:
        """
        Returns a list summarizing all previous and current results from Stack lifecycle operations
        (up/preview/refresh/destroy).

        :param page_size: Paginate history entries (used in combination with page), defaults to all.
        :param page: Paginate history entries (used in combination with page_size), defaults to all.
        :param show_secrets: Show config secrets when they appear in history.

        :returns: List[UpdateSummary]
        """
        args = ["stack", "history", "--json"]
        if show_secrets:
            args.append("--show-secrets")
        if page_size is not None:
            # default page=1 when page_size is set
            if page is None:
                page = 1
            args.extend(["--page-size", str(page_size), "--page", str(page)])
        result = self._run_pulumi_cmd_sync(args)
        summary_list = json.loads(result.stdout)

        summaries: list[UpdateSummary] = []
        for summary_json in summary_list:
            summary = UpdateSummary(
                kind=summary_json["kind"],
                start_time=datetime.strptime(
                    summary_json["startTime"], _DATETIME_FORMAT
                ),
                message=summary_json["message"],
                environment=summary_json["environment"],
                config=summary_json["config"],
                result=summary_json["result"],
                end_time=(
                    datetime.strptime(summary_json["endTime"], _DATETIME_FORMAT)
                    if "endTime" in summary_json
                    else None
                ),
                version=summary_json["version"] if "version" in summary_json else None,
                deployment=(
                    summary_json["Deployment"] if "Deployment" in summary_json else None
                ),
                resource_changes=(
                    summary_json["resourceChanges"]
                    if "resourceChanges" in summary_json
                    else None
                ),
            )
            summaries.append(summary)
        return summaries

    def info(self, show_secrets=True) -> Optional[UpdateSummary]:
        """
        Returns the current results from Stack lifecycle operations.

        :returns: Optional[UpdateSummary]
        """
        history = self.history(page_size=1, show_secrets=show_secrets)
        if not history:
            return None
        return history[0]

    def cancel(self) -> None:
        """
        Cancel stops a stack's currently running update. It returns an error if no update is currently running.
        Note that this operation is **very dangerous**, and may leave the stack in an inconsistent state
        if a resource operation was pending when the update was canceled.
        """
        self._run_api(lambda api, **kwargs: api.cancel(stack=self.name, **kwargs))

    def _base_kwargs(
        self,
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
    ) -> dict[str, Any]:
        """
        Build the shared low-level CLI kwargs for this stack, mirroring the
        environment setup done by ``_run_pulumi_cmd_sync``.
        """
        envs: dict[str, str] = {"PULUMI_DEBUG_COMMANDS": "true"}
        if self._remote:
            envs["PULUMI_EXPERIMENTAL"] = "true"
        if self.workspace.pulumi_home is not None:
            envs["PULUMI_HOME"] = self.workspace.pulumi_home
        envs = {**envs, **self.workspace.env_vars}

        kwargs: dict[str, Any] = {
            "cwd": self.workspace.work_dir,
            "additional_env": envs,
        }
        if on_output is not None:
            kwargs["on_output"] = on_output
        if on_error is not None:
            kwargs["on_error"] = on_error
        return kwargs

    def _run_api(
        self,
        build: Callable[..., CommandResult],
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
    ) -> CommandResult:
        """
        Invoke a low-level CLI operation with shared wiring and the
        post-command callback. ``build`` receives the ``API`` along with the
        base kwargs (``cwd``, ``additional_env``, optionally ``on_output`` and
        ``on_error``) and is responsible for calling the right method with any
        extra command-specific kwargs.
        """
        kwargs = self._base_kwargs(on_output, on_error)
        result = build(self.workspace.cli_api, **kwargs)
        self.workspace.post_command_callback(self.name)
        return result

    def export_stack(self) -> Deployment:
        """
        export_stack exports the deployment state of the stack.
        This can be combined with Stack.import_state to edit a stack's state (such as recovery from failed deployments).

        :returns: Deployment
        """
        return self.workspace.export_stack(self.name)

    def import_stack(self, state: Deployment) -> None:
        """
        import_stack imports the specified deployment state into a pre-existing stack.
        This can be combined with Stack.export_state to edit a stack's state (such as recovery from failed deployments).

        :param state: The deployment state to import.
        """
        return self.workspace.import_stack(self.name, state)

    def _run_pulumi_cmd_sync(
        self,
        args: list[str],
        on_output: Optional[OnOutput] = None,
        on_error: Optional[OnOutput] = None,
        *,
        positionals: Optional[list[str]] = None,
    ) -> CommandResult:
        envs = {"PULUMI_DEBUG_COMMANDS": "true"}
        if self._remote:
            envs = {**envs, "PULUMI_EXPERIMENTAL": "true"}
        if self.workspace.pulumi_home is not None:
            envs = {**envs, "PULUMI_HOME": self.workspace.pulumi_home}
        envs = {**envs, **self.workspace.env_vars}

        additional_args = self.workspace.serialize_args_for_op(self.name)
        args = [*args, *additional_args, "--stack", self.name]
        if positionals is not None:
            args.extend(["--", *positionals])

        result = self.workspace.pulumi_command.run(
            args, self.workspace.work_dir, envs, on_output, on_error
        )
        self.workspace.post_command_callback(self.name)
        return result

    @property
    def _remote(self) -> bool:
        from pulumi.automation._local_workspace import LocalWorkspace

        return (
            self.workspace._remote
            if isinstance(self.workspace, LocalWorkspace)
            else False
        )

    def _remote_url_args(self) -> Optional[list[str]]:
        from pulumi.automation._local_workspace import LocalWorkspace

        if isinstance(self.workspace, LocalWorkspace) and self._remote:
            url = self.workspace._remote_git_url
            if url:
                return [url]
        return None

    def _remote_args(self) -> list[str]:
        from pulumi.automation._local_workspace import LocalWorkspace

        return (
            self.workspace._remote_args()
            if isinstance(self.workspace, LocalWorkspace)
            else []
        )


def _parse_extra_args(**kwargs) -> list[str]:
    extra_args: list[str] = []

    message: Optional[str] = kwargs.get("message")
    expect_no_changes: Optional[bool] = kwargs.get("expect_no_changes")
    clear_pending_creates: Optional[bool] = kwargs.get("clear_pending_creates")
    diff: Optional[bool] = kwargs.get("diff")
    replace: Optional[list[str]] = kwargs.get("replace")
    target: Optional[list[str]] = kwargs.get("target")
    exclude: Optional[list[str]] = kwargs.get("exclude")
    policy_packs: Optional[list[str]] = kwargs.get("policy_packs")
    policy_pack_configs: Optional[list[str]] = kwargs.get("policy_pack_configs")
    target_dependents: Optional[bool] = kwargs.get("target_dependents")
    exclude_dependents: Optional[bool] = kwargs.get("exclude_dependents")
    parallel: Optional[int] = kwargs.get("parallel")
    color: Optional[str] = kwargs.get("color")
    log_flow: Optional[bool] = kwargs.get("log_flow")
    log_verbosity: Optional[int] = kwargs.get("log_verbosity")
    log_to_std_err: Optional[bool] = kwargs.get("log_to_std_err")
    tracing: Optional[str] = kwargs.get("tracing")
    exclude_protected: Optional[bool] = kwargs.get("exclude_protected")
    debug: Optional[bool] = kwargs.get("debug")
    suppress_outputs: Optional[bool] = kwargs.get("suppress_outputs")
    suppress_progress: Optional[bool] = kwargs.get("suppress_progress")
    continue_on_error: Optional[bool] = kwargs.get("continue_on_error")
    attach_debugger: Optional[bool] = kwargs.get("attach_debugger")
    refresh: Optional[bool] = kwargs.get("refresh")
    config_file: Optional[str] = kwargs.get("config_file")

    if message:
        extra_args.extend(["--message", message])
    if expect_no_changes:
        extra_args.append("--expect-no-changes")
    if clear_pending_creates:
        extra_args.append("--clear-pending-creates")
    if diff:
        extra_args.append("--diff")
    if replace:
        for r in replace:
            extra_args.extend(["--replace", r])
    if target:
        for t in target:
            extra_args.extend(["--target", t])
    if exclude:
        for e in exclude:
            extra_args.extend(["--exclude", e])
    if policy_packs:
        for p in policy_packs:
            extra_args.extend(["--policy-pack", p])
    if policy_pack_configs:
        for p in policy_pack_configs:
            extra_args.extend(["--policy-pack-config", p])
    if target_dependents:
        extra_args.append("--target-dependents")
    if exclude_dependents:
        extra_args.append("--exclude-dependents")
    if parallel:
        extra_args.extend(["--parallel", str(parallel)])
    if color:
        extra_args.extend(["--color", color])
    if log_flow:
        extra_args.extend(["--logflow"])
    if log_verbosity:
        extra_args.extend(["--verbose", str(log_verbosity)])
    if log_to_std_err:
        extra_args.extend(["--logtostderr"])
    if tracing:
        extra_args.extend(["--tracing", tracing])
    if exclude_protected:
        extra_args.extend(["--exclude-protected"])
    if debug:
        extra_args.extend(["--debug"])
    if suppress_outputs:
        extra_args.extend(["--suppress-outputs"])
    if suppress_progress:
        extra_args.extend(["--suppress-progress"])
    if continue_on_error:
        extra_args.extend(["--continue-on-error"])
    if attach_debugger:
        extra_args.extend(["--attach-debugger"])
    if refresh:
        extra_args.extend(["--refresh"])
    if config_file:
        extra_args.extend(["--config-file", config_file])
    return extra_args


def fully_qualified_stack_name(org: str, project: str, stack: str) -> str:
    """
    Returns a stack name formatted with the greatest possible specificity:
    org/project/stack or user/project/stack

    Using this format avoids ambiguity in stack identity guards creating or selecting the wrong stack.

    Note that legacy diy backends (local file, S3, Azure Blob) do not support stack names in this
    format, and instead only use the stack name without an org/user or project to qualify it.
    See: https://github.com/pulumi/pulumi/issues/2522
    Non-legacy diy backends do support the org/project/stack format but org must be set to "organization".

    :param org: The name of the org or user.
    :param project: The name of the project.
    :param stack: The name of the stack.
    :returns: The fully qualified stack name.
    """
    return f"{org}/{project}/{stack}"


class _EventsServicer(events_pb2_grpc.EventsServicer):
    """gRPC servicer for handling events sent over gRPC."""

    def __init__(self, on_event: OnEvent):
        self._on_event = on_event

    def StreamEvents(self, request_iterator, context):
        """Handle a stream of events from the engine."""
        try:
            for request in request_iterator:
                try:
                    event_json = json.loads(request.event)
                    event = EngineEvent.from_json(event_json)
                    self._on_event(event)
                except Exception as e:  # noqa
                    import warnings

                    warnings.warn(
                        f"Failed to parse engine event\nEvent: {request.event}\n{e}"
                    )
        except Exception as e:  # noqa
            import warnings

            warnings.warn(f"Error in event stream: {e}")
        return empty_pb2.Empty()


def _create_log_file(command: str) -> tuple[str, tempfile.TemporaryDirectory]:
    log_dir = tempfile.TemporaryDirectory(prefix=f"automation-logs-{command}-")
    filepath = os.path.join(log_dir.name, "eventlog.txt")

    # Open and close the file to ensure it exists before we start polling for logs
    with open(filepath, "w+", encoding="utf-8"):
        pass
    return filepath, log_dir


def _watch_logs(
    filename: str, callback: OnEvent, stopEvent: Optional[threading.Event] = None
):
    partial_line = ""
    with open(filename, encoding="utf-8") as f:
        while True:
            line = f.readline()

            # If the line hasn't updated, check if we should stop the thread.
            if not line:
                if stopEvent:
                    if stopEvent.wait(0.1):
                        break
                else:
                    time.sleep(0.1)
                continue

            # we don't have a complete line yet.  sleep and try again.
            if line[-1] != "\n":
                partial_line += line
                time.sleep(0.1)
                continue

            line = partial_line + line
            partial_line = ""

            event = EngineEvent.from_json(json.loads(line))
            callback(event)

            # if this is the cancel event, stop watching logs.
            if event.cancel_event:
                break


def _cleanup(
    temp_dir: Optional[tempfile.TemporaryDirectory],
    thread: Optional[threading.Thread],
    stop_event: Optional[threading.Event],
    on_exit_fn: Optional[Callable[[], None]] = None,
    grpc_server: Optional[grpc.Server] = None,
) -> None:
    # If there's an on_exit function, execute it (used in preview/up to shut down server)
    if on_exit_fn:
        on_exit_fn()
    if grpc_server:
        grpc_server.stop(grace=5)
    # If we started a thread to watch logs, wait for it to terminate. The wait times out
    # after 5 seconds. This gives the thread some time to read the events log.
    if thread:
        thread.join(5)
    # If an error occurred before the actual Pulumi operation started, we will
    # never write a CancelEvent to the events log, and the thread will continue
    # polling forever. Set the stop_event to stop the polling loop.
    if stop_event:
        stop_event.set()
    # If we created a temp_dir for the logs, clean up.
    if temp_dir:
        temp_dir.cleanup()
