resource "myComponent" "componentid:index:Component" {
    id = "hello"
}

output "componentId" {
    value = myComponent.id
}
