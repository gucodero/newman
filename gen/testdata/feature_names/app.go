package features

import (
	orders "example.com/features/internal/order-history/usecase"
	returns "example.com/features/internal/returns/usecase"
	shared "example.com/features/shared/usecase"
)

type ReservedSource struct{}

func NewOrderHistorySourceSingleton() *ReservedSource { return &ReservedSource{} }

func NewmanApplication(*orders.CreateOrderUseCase, *returns.CreateOrderUseCase, *shared.Foo) {}
