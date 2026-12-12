module github.com/keltam-labs/newman/bench/compare

go 1.26.0

require (
	github.com/google/wire v0.7.0
	github.com/keltam-labs/newman v0.0.0
	github.com/samber/do/v2 v2.1.0
	go.uber.org/dig v1.19.0
	go.uber.org/fx v1.24.0
)

require (
	github.com/google/subcommands v1.2.0 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/samber/go-type-to-string v1.8.0 // indirect
	go.uber.org/multierr v1.10.0 // indirect
	go.uber.org/zap v1.26.0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/tools v0.53.0 // indirect
)

replace github.com/keltam-labs/newman => ../..

tool github.com/google/wire/cmd/wire
