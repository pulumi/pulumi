import pulumi
import pulumi_fail_on_create as fail_on_create

failing = fail_on_create.Resource("failing", value=False)
