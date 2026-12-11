import pulumi
import pulumi_componentsecret as componentsecret

res = componentsecret.Component("res", value="hello")
pulumi.export("secretOutput", res.secret_output)
