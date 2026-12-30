output "result" {
    value = invoke("simple-invoke:index:invokeWithDefault", {}).result
}

output "explicitResult" {
    value = invoke("simple-invoke:index:invokeWithDefault", {
        value = "explicit"
    }).result
}

resource "res" "simple-invoke:index:StringResource" {
    text = "dependent"
}

output "dependentResult" {
    value = invoke("simple-invoke:index:invokeWithDefault", {
        value = res.text
    }).result
}
