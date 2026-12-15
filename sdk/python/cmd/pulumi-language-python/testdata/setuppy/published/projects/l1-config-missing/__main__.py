import pulumi

config = pulumi.Config()
plain = config.require("plain")
secret = config.require_secret("secret")
pulumi.export("plainValue", plain)
pulumi.export("secretValue", secret)
