resource "res" "componentsecret:index:Component" {
    value = "hello"
}

output "secretOutput" {
    value = res.secretOutput
}
