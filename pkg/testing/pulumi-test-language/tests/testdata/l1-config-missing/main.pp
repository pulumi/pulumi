config "plain" "string" {}

config "secret" "string" {
  secret = true
}

output "plainValue" {
  value = plain
}

output "secretValue" {
  value = secret
}
