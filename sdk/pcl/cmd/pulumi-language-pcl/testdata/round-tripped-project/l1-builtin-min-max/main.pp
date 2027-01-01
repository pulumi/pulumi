config "a" "number" {}
config "b" "number" {}
config "c" "int" {}
config "d" "int" {}
config "e" "number" {}
config "rest" "list(number)" {}

output "maxResult" {
  value = max(a, b)
}

output "minResult" {
  value = min(a, b)
}

output "intMaxResult" {
  value = max(c, d)
}

output "intMinResult" {
  value = min(c, d)
}

output "multiMaxResult" {
  value = max(a, b, e)
}

output "multiMinResult" {
  value = min(a, b, e)
}

output "expandedMaxResult" {
  value = max(a, rest...)
}

output "expandedMinResult" {
  value = min(a, rest...)
}
