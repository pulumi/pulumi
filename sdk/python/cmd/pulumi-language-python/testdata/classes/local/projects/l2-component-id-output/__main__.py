import pulumi
import pulumi_componentid as componentid

my_component = componentid.Component("myComponent", id="hello")
pulumi.export("componentId", my_component.id)
