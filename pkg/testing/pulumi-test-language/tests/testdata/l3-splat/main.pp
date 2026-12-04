resource "source" "nestedobject:index:Container" {
  inputs = ["a", "b"]
}

resource "sink" "nestedobject:index:Container" {
  inputs = source.details[*].value
}

resource "list" "optional-primitive-ref:index:Resource" {
  data = {}
  dataList = [{
    string = "set"
  }, {}]
}

output "listSplat" {
  value = list.dataList[*].string
}
