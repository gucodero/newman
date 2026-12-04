// Package main is a chain of 18 factories, T1 <- T2 <- ... <- T18, each
// also using a singleton. T17 inlines its 16 factory dependencies; T18 would
// inline 17, past the budget, so it calls t17Factory instead.
package main

import "errors"

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }

type T1 struct{ cfg *Config }

func NewT1Factory(cfg *Config) *T1 { return &T1{cfg} }

type T2 struct{ prev *T1 }

func NewT2Factory(prev *T1, cfg *Config) *T2 { return &T2{prev} }

type T3 struct{ prev *T2 }

func NewT3Factory(prev *T2, cfg *Config) *T3 { return &T3{prev} }

type T4 struct{ prev *T3 }

func NewT4Factory(prev *T3, cfg *Config) *T4 { return &T4{prev} }

type T5 struct{ prev *T4 }

func NewT5Factory(prev *T4, cfg *Config) (*T5, error) {
	if cfg == nil {
		return nil, errors.New("no config")
	}
	return &T5{prev}, nil
}

type T6 struct{ prev *T5 }

func NewT6Factory(prev *T5, cfg *Config) *T6 { return &T6{prev} }

type T7 struct{ prev *T6 }

func NewT7Factory(prev *T6, cfg *Config) *T7 { return &T7{prev} }

type T8 struct{ prev *T7 }

func NewT8Factory(prev *T7, cfg *Config) *T8 { return &T8{prev} }

type T9 struct{ prev *T8 }

func NewT9Factory(prev *T8, cfg *Config) *T9 { return &T9{prev} }

type T10 struct{ prev *T9 }

func NewT10Factory(prev *T9, cfg *Config) *T10 { return &T10{prev} }

type T11 struct{ prev *T10 }

func NewT11Factory(prev *T10, cfg *Config) *T11 { return &T11{prev} }

type T12 struct{ prev *T11 }

func NewT12Factory(prev *T11, cfg *Config) *T12 { return &T12{prev} }

type T13 struct{ prev *T12 }

func NewT13Factory(prev *T12, cfg *Config) *T13 { return &T13{prev} }

type T14 struct{ prev *T13 }

func NewT14Factory(prev *T13, cfg *Config) *T14 { return &T14{prev} }

type T15 struct{ prev *T14 }

func NewT15Factory(prev *T14, cfg *Config) *T15 { return &T15{prev} }

type T16 struct{ prev *T15 }

func NewT16Factory(prev *T15, cfg *Config) *T16 { return &T16{prev} }

type T17 struct{ prev *T16 }

func NewT17Factory(prev *T16, cfg *Config) *T17 { return &T17{prev} }

type T18 struct{ prev *T17 }

func NewT18Factory(prev *T17, cfg *Config) *T18 { return &T18{prev} }

func NewmanApplication(t *T18) {}

func main() {}
