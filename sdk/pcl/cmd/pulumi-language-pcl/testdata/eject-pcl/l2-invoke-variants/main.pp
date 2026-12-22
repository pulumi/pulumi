resource "res" "simple-invoke:index:StringResource" {
    text = "hello"
}

output "outputInput" {
    value = invoke("simple-invoke:index:myInvoke", {value=res.text}).result
}

// An invoke must accept a resource output nested inside a map argument.
// echoMap returns the map unchanged, so the result should contain the resolved text.
output "nestedOutputInput" {
    value = invoke("simple-invoke:index:echoMap", {
        stringMap = { text = res.text }
    }).stringMap["text"]
}

output "unit" {
    value = invoke("simple-invoke:index:unit", {}).result
}
