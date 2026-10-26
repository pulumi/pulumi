package "largeparam" {
    baseProviderName = "large-parameter"
    baseProviderVersion = "58.0.0"
    parameterization {
        name = "largeparam"
        version = "2.0.0"
        value = "bGFyZ2U=" // base64(utf8_bytes("large"))
    }
}

// The provider derives a parameter large enough to exceed a Java string constant.
resource example "largeparam:index:Large" { }

output "parameterSize" {
    value = example.parameterSize
}
