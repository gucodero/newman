package usecase

import orders "example.com/features/internal/order-history/usecase"

type Foo struct {
	OrderFoo *orders.Foo
}

func NewFooSingleton(orderFoo *orders.Foo) *Foo {
	return &Foo{OrderFoo: orderFoo}
}
