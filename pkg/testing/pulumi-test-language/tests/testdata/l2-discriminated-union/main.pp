resource "example1" "discriminated-union:index:Example" {
  unionOf = { discriminantKind = "variant1", field1 = "v1 union" }
  arrayOfUnionOf = [{ discriminantKind = "variant1", field1 = "v1 array(union)" }]
}

resource "example2" "discriminated-union:index:Example" {
  unionOf = { discriminantKind = "variant2", field2 = "v2 union" }
  arrayOfUnionOf = [{ discriminantKind = "variant2", field2 = "v2 array(union)" }, { discriminantKind = "variant1", field1 = "v1 array(union)" }]
}

resource "example3" "discriminated-union:index:Example" {
  boolUnionOf = { kind = true, field1 = "v1 bool" }
  intUnionOf = { kind = 1, field1 = "v1 int" }
  unmappedUnionOf = { kind = "variant1", field1 = "v1 unmapped" }
}

resource "example4" "discriminated-union:index:Example" {
  boolUnionOf = { kind = false, field2 = "v2 bool" }
  intUnionOf = { kind = 2, field2 = "v2 int" }
  unmappedUnionOf = { kind = "variant2", field2 = "v2 unmapped" }
}
