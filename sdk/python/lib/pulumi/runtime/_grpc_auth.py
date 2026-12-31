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

"""
Authenticates gRPC traffic between Pulumi components with the per-run bearer token the engine passes down in
PULUMI_RPC_TOKEN. Clients attach the token to every call; servers check it in the mode configured by
PULUMI_GRPC_AUTH ("disable", "warn" or "require").
"""

import hmac
import logging
import os
import secrets
from typing import Any, Optional

import grpc
import grpc.aio

_AUTH_METADATA_KEY = "authorization"
_BEARER_PREFIX = "Bearer "
_AUTH_MODES = ("disable", "warn", "require")

_log = logging.getLogger(__name__)


def _run_token() -> str:
    return os.environ.get("PULUMI_RPC_TOKEN", "")


def process_run_token() -> str:
    """
    Returns the run token shared by everything in this process. Reuses PULUMI_RPC_TOKEN if it is set, and otherwise
    mints a token and sets PULUMI_RPC_TOKEN so that child processes and in-process clients pick it up.
    """
    token = _run_token()
    if not token:
        token = secrets.token_urlsafe(32)
        os.environ["PULUMI_RPC_TOKEN"] = token
    return token


def _auth_mode() -> str:
    mode = os.environ.get("PULUMI_GRPC_AUTH", "") or "disable"
    if mode not in _AUTH_MODES:
        raise ValueError(
            f'invalid gRPC auth mode "{mode}": must be one of "disable", "warn" or "require"'
        )
    return mode


class _CallDetails(grpc.ClientCallDetails):
    def __init__(self, details: grpc.ClientCallDetails, metadata: tuple):
        self.method = details.method
        self.timeout = details.timeout
        self.metadata = metadata
        self.credentials = details.credentials
        self.wait_for_ready = details.wait_for_ready
        self.compression = details.compression


class _RunTokenClientInterceptor(
    grpc.UnaryUnaryClientInterceptor,
    grpc.UnaryStreamClientInterceptor,
    grpc.StreamUnaryClientInterceptor,
    grpc.StreamStreamClientInterceptor,
):
    def __init__(self, token: str):
        self._metadatum = (_AUTH_METADATA_KEY, _BEARER_PREFIX + token)

    def _details(self, details: grpc.ClientCallDetails) -> grpc.ClientCallDetails:
        return _CallDetails(details, (*(details.metadata or ()), self._metadatum))

    def intercept_unary_unary(self, continuation, client_call_details, request):
        return continuation(self._details(client_call_details), request)

    def intercept_unary_stream(self, continuation, client_call_details, request):
        return continuation(self._details(client_call_details), request)

    def intercept_stream_unary(
        self, continuation, client_call_details, request_iterator
    ):
        return continuation(self._details(client_call_details), request_iterator)

    def intercept_stream_stream(
        self, continuation, client_call_details, request_iterator
    ):
        return continuation(self._details(client_call_details), request_iterator)


def auth_channel(channel: grpc.Channel) -> grpc.Channel:
    """
    Attaches the run token in PULUMI_RPC_TOKEN as a bearer token to every call made over the given channel.
    """
    token = _run_token()
    if not token:
        return channel
    return grpc.intercept_channel(channel, _RunTokenClientInterceptor(token))


def run_token_metadata() -> dict[str, str]:
    """
    Returns gRPC metadata that carries the run token in PULUMI_RPC_TOKEN as a bearer token, for clients that take
    metadata instead of interceptors.
    """
    token = _run_token()
    if not token:
        return {}
    return {_AUTH_METADATA_KEY: _BEARER_PREFIX + token}


class _Authenticator:
    def __init__(self, expected: str, mode: str):
        self._expected = expected.encode()
        self._mode = mode
        self._warned = False

    def _problem(self, metadata: Any) -> Optional[str]:
        values = [value for key, value in metadata or () if key == _AUTH_METADATA_KEY]
        if not values:
            return "missing"
        value = values[0]
        if (
            len(values) != 1
            or not isinstance(value, str)
            or not value.startswith(_BEARER_PREFIX)
            or not hmac.compare_digest(
                value[len(_BEARER_PREFIX) :].encode(), self._expected
            )
        ):
            return "invalid"
        return None

    def rejection(self, handler_call_details: grpc.HandlerCallDetails) -> Optional[str]:
        """
        Returns the reason to reject the call with, or None if the call may proceed.
        """
        problem = self._problem(handler_call_details.invocation_metadata)
        if problem is None:
            return None
        method = handler_call_details.method
        if self._mode == "require":
            return f"{problem} run token"
        if self._mode == "warn":
            if not self._warned:
                self._warned = True
                _log.warning(
                    "accepting gRPC request with %s run token for %s", problem, method
                )
        else:
            _log.debug(
                "accepting gRPC request with %s run token for %s", problem, method
            )
        return None


def _rejecting_handler(handler: Any, behavior: Any) -> Any:
    if handler is None:
        return None
    if handler.request_streaming and handler.response_streaming:
        return grpc.stream_stream_rpc_method_handler(behavior)
    if handler.request_streaming:
        return grpc.stream_unary_rpc_method_handler(behavior)
    if handler.response_streaming:
        return grpc.unary_stream_rpc_method_handler(behavior)
    return grpc.unary_unary_rpc_method_handler(behavior)


class _RunTokenServerInterceptor(grpc.ServerInterceptor):
    def __init__(self, authenticator: _Authenticator):
        self._authenticator = authenticator

    def intercept_service(self, continuation, handler_call_details):
        handler = continuation(handler_call_details)
        reason = self._authenticator.rejection(handler_call_details)
        if reason is None:
            return handler

        def abort(_request, context):
            context.abort(grpc.StatusCode.UNAUTHENTICATED, reason)

        return _rejecting_handler(handler, abort)


class _AsyncRunTokenServerInterceptor(grpc.aio.ServerInterceptor):
    def __init__(self, authenticator: _Authenticator):
        self._authenticator = authenticator

    async def intercept_service(self, continuation, handler_call_details):
        handler = await continuation(handler_call_details)
        reason = self._authenticator.rejection(handler_call_details)
        if reason is None:
            return handler

        async def abort(_request, context):
            await context.abort(grpc.StatusCode.UNAUTHENTICATED, reason)

        return _rejecting_handler(handler, abort)


def server_interceptors() -> list[grpc.ServerInterceptor]:
    """
    Returns interceptors for a grpc.server that authenticate requests against PULUMI_RPC_TOKEN in the mode set by
    PULUMI_GRPC_AUTH.
    """
    mode = _auth_mode()
    token = _run_token()
    if not token:
        return []
    return [_RunTokenServerInterceptor(_Authenticator(token, mode))]


def aio_server_interceptors() -> list[grpc.aio.ServerInterceptor]:
    """
    Returns interceptors for a grpc.aio.server that authenticate requests against PULUMI_RPC_TOKEN in the mode set
    by PULUMI_GRPC_AUTH.
    """
    mode = _auth_mode()
    token = _run_token()
    if not token:
        return []
    return [_AsyncRunTokenServerInterceptor(_Authenticator(token, mode))]
