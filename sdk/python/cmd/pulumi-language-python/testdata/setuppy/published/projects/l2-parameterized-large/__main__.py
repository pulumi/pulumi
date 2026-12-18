import pulumi
import pulumi_largeparam as largeparam

example = largeparam.Resource("example", value="hello")
pulumi.export("hash", example.hash)
