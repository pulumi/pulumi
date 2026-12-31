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
import logging
import os
from concurrent import futures
from typing import Optional

import grpc
import pytest

from pulumi.runtime._grpc_auth import (
    aio_server_interceptors,
    auth_channel,
    process_run_token,
    server_interceptors,
)
from pulumi.runtime._callbacks import _CallbackServicer
from pulumi.runtime.proto import (
    callback_pb2,
    callback_pb2_grpc,
    resource_pb2,
    resource_pb2_grpc,
)


class _Monitor(resource_pb2_grpc.ResourceMonitorServicer):
    def SupportsFeature(self, request, context):
        return resource_pb2.SupportsFeatureResponse(hasSupport=True)


class _AsyncMonitor(resource_pb2_grpc.ResourceMonitorServicer):
    async def SupportsFeature(self, request, context):
        return resource_pb2.SupportsFeatureResponse(hasSupport=True)


def _call(
    monkeypatch: pytest.MonkeyPatch, port: int, token: Optional[str]
) -> Optional[grpc.StatusCode]:
    if token is None:
        monkeypatch.delenv("PULUMI_RPC_TOKEN", raising=False)
    else:
        monkeypatch.setenv("PULUMI_RPC_TOKEN", token)
    with grpc.insecure_channel(f"127.0.0.1:{port}") as channel:
        stub = resource_pb2_grpc.ResourceMonitorStub(auth_channel(channel))
        try:
            stub.SupportsFeature(resource_pb2.SupportsFeatureRequest(id="secrets"))
        except grpc.RpcError as e:
            return e.code()
    return None


def _start_server(interceptors: list) -> tuple[grpc.Server, int]:
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=1), interceptors=interceptors
    )
    resource_pb2_grpc.add_ResourceMonitorServicer_to_server(_Monitor(), server)
    port = server.add_insecure_port("127.0.0.1:0")
    server.start()
    return server, port


def test_server_requires_run_token(monkeypatch):
    monkeypatch.setenv("PULUMI_RPC_TOKEN", "run-token")
    monkeypatch.setenv("PULUMI_GRPC_AUTH", "require")
    server, port = _start_server(server_interceptors())
    try:
        assert _call(monkeypatch, port, "run-token") is None
        assert _call(monkeypatch, port, None) == grpc.StatusCode.UNAUTHENTICATED
        assert _call(monkeypatch, port, "wrong") == grpc.StatusCode.UNAUTHENTICATED
    finally:
        server.stop(None)


@pytest.mark.asyncio
async def test_aio_server_requires_run_token(monkeypatch):
    monkeypatch.setenv("PULUMI_RPC_TOKEN", "run-token")
    monkeypatch.setenv("PULUMI_GRPC_AUTH", "require")
    server = grpc.aio.server(interceptors=aio_server_interceptors())
    resource_pb2_grpc.add_ResourceMonitorServicer_to_server(_AsyncMonitor(), server)
    port = server.add_insecure_port("127.0.0.1:0")
    await server.start()
    try:
        assert await asyncio.to_thread(_call, monkeypatch, port, "run-token") is None
        assert (
            await asyncio.to_thread(_call, monkeypatch, port, None)
            == grpc.StatusCode.UNAUTHENTICATED
        )
    finally:
        await server.stop(None)


def test_server_warns_once_without_run_token(monkeypatch, caplog):
    monkeypatch.setenv("PULUMI_RPC_TOKEN", "run-token")
    monkeypatch.setenv("PULUMI_GRPC_AUTH", "warn")
    server, port = _start_server(server_interceptors())
    try:
        with caplog.at_level(logging.WARNING, logger="pulumi.runtime._grpc_auth"):
            assert _call(monkeypatch, port, None) is None
            assert _call(monkeypatch, port, "wrong") is None
    finally:
        server.stop(None)
    assert [r.getMessage() for r in caplog.records] == [
        "accepting gRPC request with missing run token for "
        "/pulumirpc.ResourceMonitor/SupportsFeature"
    ]


def test_no_run_token_disables_auth(monkeypatch):
    monkeypatch.delenv("PULUMI_RPC_TOKEN", raising=False)
    monkeypatch.setenv("PULUMI_GRPC_AUTH", "require")
    assert server_interceptors() == []
    assert aio_server_interceptors() == []
    channel = grpc.insecure_channel("127.0.0.1:1")
    assert auth_channel(channel) is channel
    channel.close()


def test_invalid_auth_mode(monkeypatch):
    monkeypatch.setenv("PULUMI_RPC_TOKEN", "run-token")
    monkeypatch.setenv("PULUMI_GRPC_AUTH", "required")
    with pytest.raises(ValueError, match='invalid gRPC auth mode "required"'):
        server_interceptors()
    with pytest.raises(ValueError, match='invalid gRPC auth mode "required"'):
        aio_server_interceptors()


def _invoke_callback(
    monkeypatch: pytest.MonkeyPatch, target: str, token: Optional[str]
) -> Optional[grpc.StatusCode]:
    if token is None:
        monkeypatch.delenv("PULUMI_RPC_TOKEN", raising=False)
    else:
        monkeypatch.setenv("PULUMI_RPC_TOKEN", token)
    with grpc.insecure_channel(target) as channel:
        stub = callback_pb2_grpc.CallbacksStub(auth_channel(channel))
        try:
            stub.Invoke(callback_pb2.CallbackInvokeRequest(token="unknown"))
        except grpc.RpcError as e:
            return e.code()
    return None


@pytest.mark.asyncio
async def test_callback_servicer_requires_run_token(monkeypatch):
    monkeypatch.setenv("PULUMI_RPC_TOKEN", "run-token")
    monkeypatch.setenv("PULUMI_GRPC_AUTH", "require")
    servicer = _CallbackServicer(None)  # type: ignore
    await servicer.serve()
    try:
        assert (
            await asyncio.to_thread(
                _invoke_callback, monkeypatch, servicer._target, None
            )
            == grpc.StatusCode.UNAUTHENTICATED
        )
        assert (
            await asyncio.to_thread(
                _invoke_callback, monkeypatch, servicer._target, "run-token"
            )
            == grpc.StatusCode.INVALID_ARGUMENT
        )
    finally:
        await _CallbackServicer.shutdown()


def test_process_run_token(monkeypatch):
    monkeypatch.setenv("PULUMI_RPC_TOKEN", "")
    token = process_run_token()
    assert len(token) == 43
    assert os.environ["PULUMI_RPC_TOKEN"] == token
    assert process_run_token() == token

    monkeypatch.setenv("PULUMI_RPC_TOKEN", "inherited-token")
    assert process_run_token() == "inherited-token"
