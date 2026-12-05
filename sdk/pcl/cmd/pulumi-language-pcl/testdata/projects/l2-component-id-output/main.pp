resource "myComponent" "componentid:index:Component" {
    value = "hello"
}

output "componentId" {
    value = myComponent.id
}
