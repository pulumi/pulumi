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

# pyright: strict
# pyright: reportUnnecessaryTypeIgnoreComment=true

import pulumi_cloudinit


pulumi_cloudinit.Config("name")

pulumi_cloudinit.get_config()

# A resource output can flow through either form of a nested invoke input.
config = pulumi_cloudinit.Config("config")
pulumi_cloudinit.get_config_output(parts=[{"content": config.rendered}])
pulumi_cloudinit.get_config_output(
    parts=[pulumi_cloudinit.GetConfigPartArgs(content=config.rendered)]
)

# Plain arguments retain their original property types and can still be passed
# to the synchronous invoke, including when None is passed explicitly.
plain = pulumi_cloudinit.GetConfigPartArgs(content="plain", filename=None)
content: str = plain.content
part: pulumi_cloudinit.GetConfigPartArgsDict = {"content": content}
pulumi_cloudinit.get_config(parts=[plain, part])
pulumi_cloudinit.get_config_output(parts=[plain, part])

# A plain invoke still requires resolved inputs.
dynamic = pulumi_cloudinit.GetConfigPartArgs(content=config.rendered)
pulumi_cloudinit.get_config(parts=[dynamic])  # pyright: ignore[reportArgumentType]
pulumi_cloudinit.get_config(parts=[{"content": config.rendered}])  # pyright: ignore[reportArgumentType]
