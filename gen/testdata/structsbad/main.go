// Package main has struct modules with errors.
package main

import "github.com/keltam-labs/newman"

// An interface matched by a structs rule.
type MailService interface{ Send() }

type Pair[T any] struct{ a, b T }

// A generic struct.
type PairService[T any] struct{ p Pair[T] }

// An alias.
type AliasService = PayService

type PayService struct{}

// Its constructor is declared by hand.
type CartService struct{}

func NewCartService() *CartService { return &CartService{} }

// Invalid tags.
type OrderService struct {
	pay   *PayService `newman:""`
	other *PayService `newman:"two words"`
}

// A tagged collection.
type ListService struct {
	all newman.All[*PayService] `newman:"x"`
}

// An Init with another signature.
type InitService struct{}

func (*InitService) Init(n int) bool { return false }

// Two rules match it.
type UsersController struct{}

// Directives that a struct module does not take.
//
//newman:inject pay=x
type ShopController struct {
	pay *PayService
}

// Directives on a type that is not a module.
//
//newman:named x
type Plain struct{}

func NewmanApplication() {}

func main() { _ = runApp(NewmanApplication) }
